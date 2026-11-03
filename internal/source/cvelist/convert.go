// Package cvelist converts CVE JSON 5.x records into feed records.
package cvelist

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/store"
)

// Severity source strings.
const (
	sourceCNA = "cna"
	sourceADP = "cisa-adp"
)

// Confidence hints set by this package.
const (
	hintNoVersionRange  = "no_version_range"
	hintMappingNotExact = "mapping_not_exact"
)

const (
	summaryRunes = 200
	maxRefs      = 4
	adpShortName = "CISA-ADP"
)

// metricKeys lists the CVSS fields of a CVE 5.x metric in order of preference.
var metricKeys = []string{"cvssV4_0", "cvssV3_1", "cvssV3_0", "cvssV2_0"}

// Result is the outcome of converting one CVE record.
type Result struct {
	CVE      string
	Rejected bool
	Severity store.CVESeverity
	// Records holds one record per matched ecosystem, keyed by shard ID.
	Records  map[string]feed.Record
	Warnings []string
}

type cveRecord struct {
	Metadata struct {
		ID          string `json:"cveId"`
		State       string `json:"state"`
		DateUpdated string `json:"dateUpdated"`
	} `json:"cveMetadata"`
	Containers struct {
		CNA cnaContainer   `json:"cna"`
		ADP []adpContainer `json:"adp"`
	} `json:"containers"`
}

type cnaContainer struct {
	Descriptions []struct {
		Lang  string `json:"lang"`
		Value string `json:"value"`
	} `json:"descriptions"`
	Metrics    []map[string]json.RawMessage `json:"metrics"`
	Affected   []affectedEntry              `json:"affected"`
	References []struct {
		URL string `json:"url"`
	} `json:"references"`
}

type adpContainer struct {
	ProviderMetadata struct {
		ShortName string `json:"shortName"`
	} `json:"providerMetadata"`
	Metrics  []map[string]json.RawMessage `json:"metrics"`
	Affected []affectedEntry              `json:"affected"`
}

type affectedEntry struct {
	Vendor        string         `json:"vendor"`
	Product       string         `json:"product"`
	CPEs          []string       `json:"cpes"`
	DefaultStatus string         `json:"defaultStatus"`
	Versions      []versionEntry `json:"versions"`
}

type versionEntry struct {
	Version         string `json:"version"`
	Status          string `json:"status"`
	LessThan        string `json:"lessThan"`
	LessThanOrEqual string `json:"lessThanOrEqual"`
	VersionType     string `json:"versionType"`
}

// Convert turns one CVE JSON 5.x record into its severities and the feed
// records for the products in m. Malformed JSON returns an error.
func Convert(raw []byte, m *mapping.Mapping) (Result, error) {
	var rec cveRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return Result{}, fmt.Errorf("cvelist: parse record: %w", err)
	}
	id := rec.Metadata.ID
	res := Result{CVE: id, Severity: store.CVESeverity{CVE: id}}
	if rec.Metadata.State == "REJECTED" {
		res.Rejected = true
		return res, nil
	}

	cna := rec.Containers.CNA
	res.Severity.CNA = pickSeverity(cna.Metrics, sourceCNA, &res.Warnings)
	for _, adp := range rec.Containers.ADP {
		if !strings.EqualFold(adp.ProviderMetadata.ShortName, adpShortName) {
			continue
		}
		res.Severity.ADP = pickSeverity(adp.Metrics, sourceADP, &res.Warnings)
		break
	}

	hits := matchProducts(rec, m)
	if len(hits) == 0 {
		return res, nil
	}
	modified, _ := time.Parse(time.RFC3339, rec.Metadata.DateUpdated)
	base := feed.Record{
		ID:       id,
		Modified: modified,
		Kind:     feed.KindVuln,
		Summary:  summary(cna),
		Severity: severity.Best(res.Severity.CNA, res.Severity.ADP),
		Refs:     refs(id, cna),
	}
	res.Records = map[string]feed.Record{}
	for _, h := range hits {
		eco := mapping.Ecosystem(h.product.Kind)
		if eco == "" {
			continue
		}
		shard := feed.ShardID(eco)
		r, ok := res.Records[shard]
		if !ok {
			r = base
		}
		aff := feed.Affected{Ecosystem: eco, Package: h.product.ID, Ranges: h.ranges, Versions: h.versions}
		aff.Action = actions.For(eco, h.product.ID, id, h.fixed)
		r.Affected = append(r.Affected, aff)
		if len(h.ranges) == 0 && len(h.versions) == 0 {
			r.ConfidenceHints = addHint(r.ConfidenceHints, hintNoVersionRange)
		}
		if !h.product.Exact {
			r.ConfidenceHints = addHint(r.ConfidenceHints, hintMappingNotExact)
		}
		res.Records[shard] = r
	}
	return res, nil
}

// pickSeverity returns the first valid vector in metricKeys order. An invalid
// vector adds a warning and is skipped.
func pickSeverity(metrics []map[string]json.RawMessage, source string, warnings *[]string) feed.Severity {
	for _, key := range metricKeys {
		for _, metric := range metrics {
			rawCVSS, ok := metric[key]
			if !ok {
				continue
			}
			var c struct {
				VectorString string `json:"vectorString"`
			}
			if err := json.Unmarshal(rawCVSS, &c); err != nil || strings.TrimSpace(c.VectorString) == "" {
				continue
			}
			sev, err := severity.FromVector(c.VectorString, source)
			if err != nil {
				*warnings = append(*warnings, fmt.Sprintf("%s %s vector %q skipped: %v", source, key, c.VectorString, err))
				continue
			}
			return sev
		}
	}
	return feed.Severity{}
}

// hit is one matched product with the version data collected for it.
type hit struct {
	product  feed.Product
	ranges   []feed.Range
	versions []string
	fixed    []string
}

// matchProducts matches each CNA affected entry to the mapping and merges the
// entries that match the same product. A CNA entry also uses the CPEs of the
// ADP entries that name the same vendor and product, or all ADP CPEs when the
// CNA lists a single entry.
func matchProducts(rec cveRecord, m *mapping.Mapping) []*hit {
	var adpEntries []affectedEntry
	for _, adp := range rec.Containers.ADP {
		adpEntries = append(adpEntries, adp.Affected...)
	}
	cna := rec.Containers.CNA.Affected
	var hits []*hit
	byID := map[string]*hit{}
	for _, a := range cna {
		cpes := append([]string(nil), a.CPEs...)
		for _, e := range adpEntries {
			if len(cna) == 1 || (sameName(e.Vendor, a.Vendor) && sameName(e.Product, a.Product)) {
				cpes = append(cpes, e.CPEs...)
			}
		}
		p, ok := m.Match(a.Vendor, a.Product, cpes)
		if !ok {
			continue
		}
		h := byID[p.ID]
		if h == nil {
			h = &hit{product: p}
			byID[p.ID] = h
			hits = append(hits, h)
		}
		h.addVersions(a.Versions)
	}
	return hits
}

func sameName(a, b string) bool {
	norm := func(s string) string {
		return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "_")
	}
	return norm(a) == norm(b)
}

// addVersions converts the affected versions entries into ranges and exact versions.
func (h *hit) addVersions(entries []versionEntry) {
	for _, v := range entries {
		if v.Status != "affected" {
			continue
		}
		version := strings.TrimSpace(v.Version)
		switch {
		case v.LessThan != "" || v.LessThanOrEqual != "":
			h.addRange(v, version)
		case usable(version) && !noVersion(version):
			h.versions = appendUnique(h.versions, version)
		}
	}
}

func (h *hit) addRange(v versionEntry, version string) {
	introduced := "0"
	if usable(version) && !isPlaceholder(version) {
		introduced = version
	}
	var end feed.Event
	switch {
	case strings.TrimSpace(v.LessThan) != "":
		bound := strings.TrimSpace(v.LessThan)
		if !usable(bound) || isPlaceholder(bound) {
			return
		}
		// Chrome repeats the fixed version in "version"; that is not a start.
		if introduced == bound {
			introduced = "0"
		}
		end = feed.Event{Fixed: bound}
		h.fixed = appendUnique(h.fixed, bound)
	default:
		bound := strings.TrimSpace(v.LessThanOrEqual)
		if !usable(bound) || isPlaceholder(bound) {
			return
		}
		end = feed.Event{LastAffected: bound}
	}
	if version != "" && !usable(version) {
		return
	}
	typ := "ECOSYSTEM"
	if strings.EqualFold(v.VersionType, "semver") {
		typ = "SEMVER"
	}
	h.ranges = append(h.ranges, feed.Range{Type: typ, Events: []feed.Event{{Introduced: introduced}, end}})
}

// noVersion reports whether s says "no exact version given".
func noVersion(s string) bool {
	switch strings.ToLower(s) {
	case "", "*", "n/a", "unspecified":
		return true
	}
	return false
}

// isPlaceholder reports whether a version string says "no version given".
func isPlaceholder(s string) bool {
	switch strings.ToLower(s) {
	case "", "0", "*", "n/a", "unspecified":
		return true
	}
	return false
}

// usable reports whether s looks like one version. Text such as ">= 1.0, < 2.0"
// is a range in words, which this package does not parse.
func usable(s string) bool {
	return !strings.ContainsAny(s, " ,<>=")
}

func appendUnique(list []string, s string) []string {
	for _, e := range list {
		if e == s {
			return list
		}
	}
	return append(list, s)
}

func addHint(hints []string, hint string) []string { return appendUnique(hints, hint) }

func summary(c cnaContainer) string {
	for _, d := range c.Descriptions {
		if strings.HasPrefix(strings.ToLower(d.Lang), "en") {
			r := []rune(strings.TrimSpace(d.Value))
			if len(r) > summaryRunes {
				r = r[:summaryRunes]
			}
			return string(r)
		}
	}
	return ""
}

func refs(id string, c cnaContainer) []string {
	out := []string{"https://www.cve.org/CVERecord?id=" + id}
	n := 0
	for _, r := range c.References {
		u := strings.TrimSpace(r.URL)
		if u == "" || n == maxRefs {
			continue
		}
		out = append(out, u)
		n++
	}
	return out
}
