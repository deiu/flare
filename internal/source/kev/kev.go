// Package kev stores the CISA Known Exploited Vulnerabilities catalog.
package kev

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
)

const name = "kev"

type kevSource struct{}

// New returns the KEV source. Its name is "kev".
func New() source.Source { return kevSource{} }

func (kevSource) Name() string { return name }

type catalog struct {
	Vulnerabilities []struct {
		CVEID                      string `json:"cveID"`
		DateAdded                  string `json:"dateAdded"`
		RequiredAction             string `json:"requiredAction"`
		KnownRansomwareCampaignUse string `json:"knownRansomwareCampaignUse"`
	} `json:"vulnerabilities"`
}

// parse maps the catalog to KEVInfo by CVE. A catalog without entries is an
// error, so an empty answer cannot wipe the stored set.
func parse(r io.Reader, log *slog.Logger) (map[string]feed.KEVInfo, int, error) {
	var c catalog
	if err := json.NewDecoder(r).Decode(&c); err != nil {
		return nil, 0, err
	}
	out := make(map[string]feed.KEVInfo, len(c.Vulnerabilities))
	warnings := 0
	for _, v := range c.Vulnerabilities {
		if v.CVEID == "" {
			warnings++
			log.Warn("KEV entry without cveID, skipped", "source", name)
			continue
		}
		out[v.CVEID] = feed.KEVInfo{
			DateAdded:      v.DateAdded,
			RequiredAction: v.RequiredAction,
			Ransomware:     v.KnownRansomwareCampaignUse == "Known",
		}
	}
	if len(out) == 0 {
		return nil, 0, fmt.Errorf("catalog has no entries")
	}
	return out, warnings, nil
}

// Sync fetches the catalog with the stored ETag and replaces the KEV set.
// On 304 nothing changes. The ETag is saved only after the store write.
func (kevSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	start := time.Now()
	st, err := env.Store.SourceState(name)
	if err != nil {
		return source.Stats{}, err
	}
	cond := fetch.Conditional{}
	if !env.Full {
		cond.ETag = st.ETag
	}
	resp, err := env.Fetch.Get(ctx, env.Cfg.Sources.KEV, cond, nil)
	if err != nil {
		return source.Stats{}, err
	}
	if resp.Body != nil {
		defer resp.Body.Close()
	}
	if resp.Status == 304 {
		log.Info("kev not modified", "source", name)
		return source.Stats{}, nil
	}
	entries, warnings, err := parse(resp.Body, log)
	if err != nil {
		return source.Stats{}, fmt.Errorf("kev: %w", err)
	}
	if err := env.Store.ReplaceKEV(entries); err != nil {
		return source.Stats{}, err
	}
	st.ETag = resp.ETag
	if err := env.Store.SetSourceState(name, st); err != nil {
		return source.Stats{Warnings: warnings}, err
	}
	log.Info("kev sync", "source", name, "entries", len(entries), "duration", time.Since(start))
	return source.Stats{Warnings: warnings}, nil
}
