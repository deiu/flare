// Package eol stores end-of-life cycles from endoflife.date.
package eol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
)

const name = "eol"

type eolSource struct{}

// New returns the end-of-life source. Its name and shard are "eol".
func New() source.Source { return eolSource{} }

func (eolSource) Name() string { return name }

type product struct {
	Result struct {
		Identifiers []struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"identifiers"`
		Releases []struct {
			Name    string `json:"name"`
			IsEOL   bool   `json:"isEol"`
			EOLFrom string `json:"eolFrom"`
			Latest  struct {
				Name string `json:"name"`
			} `json:"latest"`
		} `json:"releases"`
	} `json:"result"`
}

// parse builds the cycles of one product. Only identifiers of type purl are
// kept, in source order.
func parse(prod string, r io.Reader) ([]feed.EOLCycle, error) {
	var p product
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return nil, err
	}
	var purls []string
	for _, id := range p.Result.Identifiers {
		if id.Type == "purl" {
			purls = append(purls, id.ID)
		}
	}
	var out []feed.EOLCycle
	for _, rel := range p.Result.Releases {
		if rel.Name == "" {
			continue
		}
		out = append(out, feed.EOLCycle{
			Product: prod,
			Cycle:   rel.Name,
			EOL:     rel.IsEOL,
			EOLDate: rel.EOLFrom,
			Latest:  rel.Latest.Name,
			Purls:   purls,
		})
	}
	return out, nil
}

func fetchProduct(ctx context.Context, env *source.Env, prod string) ([]feed.EOLCycle, error) {
	resp, err := env.Fetch.Get(ctx, env.Cfg.Sources.EOL+"/"+url.PathEscape(prod), fetch.Conditional{}, nil)
	if err != nil {
		return nil, err
	}
	if resp.Body == nil {
		return nil, fmt.Errorf("empty response")
	}
	defer resp.Body.Close()
	return parse(prod, resp.Body)
}

// Sync stores the cycles of each configured product and sweeps cycles that
// disappeared. A product that failed to fetch, failed to parse or has no
// releases keeps its stored cycles; a product that left the config does not.
func (eolSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
	log := env.Log
	if log == nil {
		log = slog.Default()
	}
	var stats source.Stats
	seen := map[string]struct{}{}
	keep := map[string]bool{} // products whose stored cycles must stay
	for _, prod := range env.Cfg.EOLProducts {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		cycles, err := fetchProduct(ctx, env, prod)
		if err != nil || len(cycles) == 0 {
			if ctx.Err() != nil {
				return stats, ctx.Err()
			}
			stats.Warnings++
			if err == nil {
				err = errors.New("no releases")
			}
			log.Warn("EOL product skipped", "source", name, "product", prod, "error", err)
			keep[prod] = true
			continue
		}
		for i := range cycles {
			c := cycles[i]
			id := c.Product + ":" + c.Cycle
			seen[id] = struct{}{}
			changed, err := env.Store.Put(name, feed.ShardEOL, feed.Entry{Op: feed.OpPut, ID: id, EOL: &c}, env.Seq)
			if err != nil {
				return stats, err
			}
			if changed {
				stats.Puts++
			}
		}
	}
	if len(keep) > 0 {
		err := env.Store.All(feed.ShardEOL, func(e feed.Entry) error {
			if e.EOL != nil && keep[e.EOL.Product] {
				seen[e.ID] = struct{}{}
			}
			return nil
		})
		if err != nil {
			return stats, err
		}
	}
	n, err := env.Store.DeleteMissing(name, feed.ShardEOL, seen, env.Seq)
	stats.Deletes = n
	if err != nil {
		return stats, err
	}
	log.Info("eol sync", "source", name, "cycles", len(seen), "puts", stats.Puts, "deletes", stats.Deletes)
	return stats, nil
}
