// Package nvd looks up CVSS severities at the NVD for CVEs that have no CNA
// or CISA ADP severity. It is on by default and works without an API key.
package nvd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const (
	name = "nvd"

	// Host is the NVD API host. The caller that builds the fetch client
	// registers Limit for it.
	Host = "services.nvd.nist.gov"

	recheckAfter = 7 * 24 * time.Hour
	limitWindow  = 30 * time.Second
)

// Limit returns the NVD rate limit: 5 requests per 30 s without an API key,
// 50 per 30 s with one.
func Limit(withKey bool) fetch.Limit {
	if withKey {
		return fetch.Limit{Requests: 50, Per: limitWindow}
	}
	return fetch.Limit{Requests: 5, Per: limitWindow}
}

type nvdSource struct{}

// New returns the NVD source. Its name is "nvd". It writes no records, only
// the NVD severity and check time of CVEs in the store.
func New() source.Source { return nvdSource{} }

func (nvdSource) Name() string { return name }

type metric struct {
	Type     string `json:"type"`
	CVSSData struct {
		VectorString string `json:"vectorString"`
	} `json:"cvssData"`
}

type response struct {
	Vulnerabilities []struct {
		CVE struct {
			Metrics map[string][]metric `json:"metrics"`
		} `json:"cve"`
	} `json:"vulnerabilities"`
}

// metricOrder is the order in which metric arrays are tried.
var metricOrder = []string{"cvssMetricV40", "cvssMetricV31", "cvssMetricV30", "cvssMetricV2"}

// pickVector returns the vector of a metrics object: in the first non-empty
// array of metricOrder, the first Primary entry, else the first entry. It
// returns "" if there is none.
func pickVector(m map[string][]metric) string {
	for _, key := range metricOrder {
		list := m[key]
		if len(list) == 0 {
			continue
		}
		for _, e := range list {
			if e.Type == "Primary" {
				return e.CVSSData.VectorString
			}
		}
		return list[0].CVSSData.VectorString
	}
	return ""
}

func isUnknown(s feed.Severity) bool { return s.Level == "" || s.Level == "unknown" }

// candidates lists the CVEs to look up. It collects them first so that the
// HTTP calls run outside the store iterator.
//
// CVEs that were never checked come first, then the rechecks that waited
// longest. The backlog can be larger than one recheck period of lookups; in
// CVE ID order, rechecks of low IDs would then take every place and the
// CVEs with the highest IDs would never be checked.
func candidates(st *store.Store, now time.Time, limit int) ([]store.CVEFacts, error) {
	var out []store.CVEFacts
	err := st.CVEFacts(func(f store.CVEFacts) error {
		// No record names a CVE that only KEV lists, so no severity of it is
		// published, and the lookup would cost a rate limited request (R522).
		if len(f.Shards) == 0 {
			return nil
		}
		if !isUnknown(f.CNA) || !isUnknown(f.ADP) {
			return nil
		}
		if !f.NVDChecked.IsZero() && now.Sub(f.NVDChecked) <= recheckAfter {
			return nil
		}
		out = append(out, f)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Stable: CVEs with the same check time stay in CVE ID order. A zero
	// time (never checked) is before every real time.
	slices.SortStableFunc(out, func(a, b store.CVEFacts) int { return a.NVDChecked.Compare(b.NVDChecked) })
	return out[:max(0, min(len(out), limit))], nil
}

// Sync looks up at most MaxLookupsPerRun CVEs. Reaching that number is the
// normal end of the NVD work of a run, not an error. A 404 or an answer
// without vulnerabilities records the check with an unknown severity. Other
// errors count a warning and are tried again on a later run. An answer that
// means "rate limit" (403, 429 or 503) stops the lookups of this run: see
// rateLimited.
func (nvdSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	if !env.Cfg.NVD.Enabled || env.Cfg.NVD.MaxLookupsPerRun <= 0 {
		return stats, nil
	}
	now := time.Now()
	cands, err := candidates(env.Store, now, env.Cfg.NVD.MaxLookupsPerRun)
	if err != nil {
		return stats, err
	}
	var hdr http.Header
	if env.Cfg.NVD.APIKeyEnv != "" {
		if key := os.Getenv(env.Cfg.NVD.APIKeyEnv); key != "" {
			hdr = http.Header{"apiKey": []string{key}}
		}
	}
	for i, f := range cands {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		sev, record, err := lookup(ctx, env, f.CVE, hdr)
		if err != nil {
			if ctx.Err() != nil {
				return stats, ctx.Err()
			}
			if rateLimited(err) {
				// Nothing is recorded for this CVE or the ones not tried, so
				// the next run tries them first, as after any other failure.
				stats.Warnings++
				stats.RateLimitStop, stats.Skipped = true, len(cands)-i
				// api_key_set tells a refused key (a 403 at every run) from
				// the rate limit of the keyless lookups.
				log.Warn("NVD refused a lookup, so the NVD lookups of this run stop",
					"source", name, "cve", f.CVE, "error", err,
					"lookups_done", i, "lookups_left", len(cands)-i,
					"api_key_set", hdr != nil)
				return stats, nil
			}
			stats.Warnings++
			log.Warn("NVD lookup failed", "source", name, "cve", f.CVE, "error", err)
		}
		if !record {
			continue
		}
		if err := env.Store.SetNVDSeverity(f.CVE, sev, time.Now()); err != nil {
			return stats, err
		}
		if sev != f.NVD {
			stats.Puts++
		}
	}
	log.Info("nvd sync", "source", name, "lookups", len(cands), "warnings", stats.Warnings)
	return stats, nil
}

// rateLimited reports whether err is an NVD answer that means the rate limit
// is passed. Without an API key the NVD answers 403 for this; 429 and 503 are
// the usual answers of a busy or limiting server. Every lookup after such an
// answer would fail and wait too, so the caller stops at the first one. The
// fetch client does not retry a 403. For the other two it stops after its 3
// retries, so the stop costs at most those waits (up to about 3 minutes with
// a long Retry-After), once per run.
func rateLimited(err error) bool {
	var se *fetch.StatusError
	if !errors.As(err, &se) {
		return false
	}
	switch se.Code {
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	}
	return false
}

// lookup asks the NVD about one CVE. record is false when the check must not
// be stored. A vector that does not parse gives an unknown severity that is
// recorded (so it is not asked again for recheckAfter) and an error for the
// warning.
func lookup(ctx context.Context, env *source.Env, cve string, hdr http.Header) (sev feed.Severity, record bool, err error) {
	u := env.Cfg.Sources.NVD + "?cveId=" + url.QueryEscape(cve)
	resp, err := env.Fetch.Get(ctx, u, fetch.Conditional{}, hdr)
	if err != nil {
		var se *fetch.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return feed.Severity{Level: "unknown"}, true, nil
		}
		return sev, false, err
	}
	if resp.Body == nil {
		return sev, false, fmt.Errorf("empty response")
	}
	defer resp.Body.Close()
	var r response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return sev, false, fmt.Errorf("decode: %w", err)
	}
	unknown := feed.Severity{Level: "unknown"}
	if len(r.Vulnerabilities) == 0 {
		return unknown, true, nil
	}
	vec := pickVector(r.Vulnerabilities[0].CVE.Metrics)
	if vec == "" {
		return unknown, true, nil
	}
	sev, err = severity.FromVector(vec, name)
	if err != nil {
		return unknown, true, fmt.Errorf("vector %q: %w", vec, err)
	}
	return sev, true, nil
}
