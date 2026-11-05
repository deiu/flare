// Package chromerel reads Google's Chrome Releases blog and marks each CVE
// that Google says "an exploit exists in the wild" for. Flare treats such a
// CVE like a KEV one, because Chrome zero-days often reach KEV only later.
package chromerel

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/source"
)

const name = "chromerel"

type chromeSource struct{}

// New returns the Chrome Releases source. Its name is "chromerel"; it writes
// only CVE facts, no records.
func New() source.Source { return chromeSource{} }

func (chromeSource) Name() string { return name }

var (
	// A block tag ends a line; an inline tag (Blogger wraps the words of one
	// sentence in many spans) joins its neighbours without a break.
	blockTag = regexp.MustCompile(`(?i)</?(p|div|br|li|ul|ol|tr|td|th|table|h[1-6])\b[^>]*>`)
	anyTag   = regexp.MustCompile(`<[^>]*>`)
	// A sentence ends at a line break, or at a full stop, "!" or "?" before
	// white space. A CVE ID has none of these inside.
	sentenceEnd = regexp.MustCompile(`[.!?]\s+|\n+`)
	cveID       = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)
	spaces      = regexp.MustCompile(`[ \t\r\f\v\x{a0}]+`)
)

// plainText removes the HTML tags of a post and turns its block tags into
// line breaks.
func plainText(h string) string {
	h = blockTag.ReplaceAllString(h, "\n")
	h = anyTag.ReplaceAllString(h, "")
	return spaces.ReplaceAllString(html.UnescapeString(h), " ")
}

// exploitedCVEs returns, sorted and without repeats, every CVE ID in a
// sentence of text that has both "exploit" and "in the wild".
func exploitedCVEs(text string) []string {
	var out []string
	for _, s := range sentenceEnd.Split(text, -1) {
		low := strings.ToLower(s)
		if !strings.Contains(low, "exploit") || !strings.Contains(low, "in the wild") {
			continue
		}
		out = append(out, cveID.FindAllString(s, -1)...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

type atom struct {
	Entries []struct {
		Content string `xml:"content"`
		Summary string `xml:"summary"`
	} `xml:"entry"`
}

// parse reads an Atom page and returns the CVEs that its posts say are
// exploited in the wild. A page without entries is an error, so a wrong
// answer (an error page, a changed format) is not taken for "no CVEs".
func parse(body []byte) ([]string, error) {
	var a atom
	if err := xml.Unmarshal(body, &a); err != nil {
		return nil, err
	}
	if len(a.Entries) == 0 {
		return nil, fmt.Errorf("no entries")
	}
	var out []string
	for _, e := range a.Entries {
		out = append(out, exploitedCVEs(plainText(e.Content))...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// Sync fetches the blog feed with the stored ETag and marks the CVEs. On 304
// nothing changes. The ETag is saved only after the store write. No CVE found
// is not an error: most weeks have none.
func (chromeSource) Sync(ctx context.Context, env *source.Env) (source.Stats, error) {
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
	resp, err := env.Fetch.Get(ctx, env.Cfg.Sources.ChromeReleases, cond, nil)
	if err != nil {
		return source.Stats{}, err
	}
	if resp.Body != nil {
		defer resp.Body.Close()
	}
	if resp.Status == 304 {
		log.Info("chromerel not modified", "source", name)
		return source.Stats{}, nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return source.Stats{}, err
	}
	cves, err := parse(body)
	if err != nil {
		return source.Stats{}, fmt.Errorf("chromerel: %w", err)
	}
	if err := env.Store.AddGoogleExploited(cves); err != nil {
		return source.Stats{}, err
	}
	st.ETag = resp.ETag
	if err := env.Store.SetSourceState(name, st); err != nil {
		return source.Stats{}, err
	}
	log.Info("chromerel sync", "source", name, "exploited", len(cves), "duration", time.Since(start))
	return source.Stats{}, nil
}
