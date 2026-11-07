// Package epss stores the FIRST EPSS exploitation probabilities.
package epss

import (
	"compress/gzip"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

const name = "epss"

type epssSource struct{}

// New returns the EPSS source. Its name is "epss".
func New() source.Source { return epssSource{} }

func (epssSource) Name() string { return name }

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// round2 is used for the percentile: it moves a little every day for most
// CVEs, and 3 decimals rewrite about 40% of the epss and signals shards each day.
func round2(x float64) float64 { return math.Round(x*100) / 100 }

// parse streams the gzip CSV. Rows that do not parse are counted in bad and
// the first three are kept in examples. Zero rows is an error.
func parse(r io.Reader) (rows []store.EPSSRow, bad int, examples []string, err error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, 0, nil, err
	}
	defer zr.Close()
	cr := csv.NewReader(zr)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	noteBad := func(what string) {
		bad++
		if len(examples) < 3 {
			examples = append(examples, what)
		}
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				noteBad(err.Error())
				continue
			}
			return nil, 0, nil, err
		}
		if len(rec) > 0 && rec[0] == "cve" {
			continue // header
		}
		if len(rec) != 3 || !strings.HasPrefix(rec[0], "CVE-") {
			noteBad(strings.Join(rec, ","))
			continue
		}
		e, err1 := strconv.ParseFloat(rec[1], 64)
		p, err2 := strconv.ParseFloat(rec[2], 64)
		if err1 != nil || err2 != nil || math.IsNaN(e) || math.IsNaN(p) || e < 0 || e > 1 || p < 0 || p > 1 {
			noteBad(strings.Join(rec, ","))
			continue
		}
		rows = append(rows, store.EPSSRow{CVE: rec[0], EPSS: round3(e), Percentile: round2(p)})
	}
	if len(rows) == 0 {
		return nil, 0, nil, fmt.Errorf("file has no rows")
	}
	return rows, bad, examples, nil
}

// Sync fetches the scores with the stored ETag and replaces all EPSS rows.
// On 304 nothing changes. The ETag is saved only after the store write.
func (epssSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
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
	resp, err := env.Fetch.Get(ctx, env.Cfg.Sources.EPSS, cond, nil)
	if err != nil {
		return source.Stats{}, err
	}
	if resp.Body != nil {
		defer resp.Body.Close()
	}
	if resp.Status == 304 {
		log.Info("epss not modified", "source", name)
		return source.Stats{}, nil
	}
	rows, bad, examples, err := parse(resp.Body)
	if err != nil {
		return source.Stats{}, fmt.Errorf("epss: %w", err)
	}
	stats := source.Stats{}
	if bad > 0 {
		stats.Warnings = 1
		log.Warn("epss rows skipped", "source", name, "count", bad, "examples", examples)
	}
	if err := env.Store.ReplaceEPSS(rows); err != nil {
		return source.Stats{}, err
	}
	st.ETag = resp.ETag
	if err := env.Store.SetSourceState(name, st); err != nil {
		return stats, err
	}
	log.Info("epss sync", "source", name, "rows", len(rows), "skipped", bad, "duration", time.Since(start))
	return stats, nil
}
