// Package osvjson parses OSV vulnerability JSON and converts one record into
// slim feed records, one per shard.
package osvjson

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/severity"
)

// HintNoVersionRange is the confidence hint for a record with an affected
// entry that has no version data left (the same hint the CVE List converter
// sets), so the engine does not treat it as "all versions affected" with
// certainty.
const HintNoVersionRange = "no_version_range"

const (
	severitySource = "osv"
	maxRefs        = 4
)

// Event is one range event. OSV events are one-key objects, which feed.Event
// decodes directly.
type Event = feed.Event

// Vuln is an OSV vulnerability record.
type Vuln struct {
	ID               string          `json:"id"`
	Modified         time.Time       `json:"modified"`
	Withdrawn        *time.Time      `json:"withdrawn,omitempty"`
	Aliases          []string        `json:"aliases,omitempty"`
	Upstream         []string        `json:"upstream,omitempty"`
	Summary          string          `json:"summary,omitempty"`
	Details          string          `json:"details,omitempty"`
	Severity         []Severity      `json:"severity,omitempty"`
	Affected         []Affected      `json:"affected,omitempty"`
	References       []Reference     `json:"references,omitempty"`
	DatabaseSpecific json.RawMessage `json:"database_specific,omitempty"`
}

// Severity is one OSV severity entry (CVSS_V4, CVSS_V3, CVSS_V2 or Ubuntu).
type Severity struct {
	Type  string `json:"type"`
	Score string `json:"score"`
}

// Affected is one OSV affected entry.
type Affected struct {
	Package           Package         `json:"package"`
	Ranges            []Range         `json:"ranges,omitempty"`
	Versions          []string        `json:"versions,omitempty"`
	EcosystemSpecific json.RawMessage `json:"ecosystem_specific,omitempty"`
	DatabaseSpecific  json.RawMessage `json:"database_specific,omitempty"`
}

// Package identifies the affected package.
type Package struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
	Purl      string `json:"purl,omitempty"`
}

// Range is an OSV version range.
type Range struct {
	Type   string  `json:"type"`
	Events []Event `json:"events,omitempty"`
}

// Reference is an OSV reference.
type Reference struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// Parse decodes one OSV record.
func Parse(b []byte) (Vuln, error) {
	var v Vuln
	if err := json.Unmarshal(b, &v); err != nil {
		return Vuln{}, fmt.Errorf("parse OSV record: %w", err)
	}
	return v, nil
}

// Convert returns the records that the feed ships for v: ConvertFull, then
// Slim on each record. The pipeline calls it.
func Convert(v Vuln, base string) (map[string]feed.Record, []string) {
	recs, warns := ConvertFull(v, base)
	for shard, rec := range recs {
		recs[shard] = Slim(rec)
	}
	return recs, warns
}

// Slim returns the form of r that the feed ships. Two steps of design 5
// make it smaller. B2 (design 5.2) drops from each entry the listed versions
// that the ranges of the same entry already prove affected; only the
// matcher's own range check may decide that, so it is
// match.TrimCoveredVersions and not a compare of this package (R528). B3
// (design 5.3, R529) then writes a malicious record in its compact form
// (feed.CompactRecord), after the trim, so the compact entry keeps the
// trimmed list; the engine expands it when it reads it. Slim may change
// bytes only, never what the engine finds: the same findings, keys,
// confidence, reasons, tiers and actions.
// TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed in internal/finding proves
// this (R527), so every change here must keep it green.
//
// The Homebrew source converts its advisories with Convert too, but
// match.TrimCoveredVersions leaves a Homebrew entry as it is, so B2 never
// changes a Homebrew record, also when an advisory gets a versions list.
func Slim(r feed.Record) feed.Record {
	// A new array: the caller may keep the full record beside this one,
	// and an entry written in place would change both.
	affected := slices.Clone(r.Affected)
	for i := range affected {
		affected[i] = match.TrimCoveredVersions(affected[i])
	}
	r.Affected = affected
	return feed.CompactRecord(r)
}

// ConvertFull returns one record per shard, keyed by shard ID, for the
// affected entries whose ecosystem base (text before the first ":") equals
// base, in the full form, before Slim. It also returns human-readable
// warnings. It does not look at Withdrawn. It leaves out each entry that
// leftOut names, and a shard with no entry left gets no record (R520).
func ConvertFull(v Vuln, base string) (map[string]feed.Record, []string) {
	var warns []string
	out := map[string]feed.Record{}
	var template *feed.Record // shared record fields, built on first match

	for _, a := range v.Affected {
		eco := a.Package.Ecosystem
		if b, _, _ := strings.Cut(eco, ":"); b != base {
			continue
		}
		// The check comes before the template, so that a record whose
		// entries all leave builds nothing and gives no warning.
		if leftOut(a) {
			continue
		}
		if template == nil {
			sev, w := pickSeverity(v)
			warns = append(warns, w...)
			template = &feed.Record{
				ID:       v.ID,
				Aliases:  aliases(v),
				Modified: v.Modified,
				Kind:     kind(v.ID),
				Summary:  summary(v),
				Severity: sev,
				Refs:     refs(v),
			}
		}
		shard := feed.ShardID(eco)
		rec, ok := out[shard]
		if !ok {
			rec = *template
		}
		aff, dropped := convertAffected(v.ID, a)
		if eco == "Go" {
			imports, err := goImports(a.EcosystemSpecific)
			if err != nil {
				warns = append(warns, fmt.Sprintf("%s: skipping Go imports of %s: %v", v.ID, a.Package.Name, err))
			}
			aff.Imports = imports
		}
		rec.Affected = append(rec.Affected, aff)
		if dropped && !slices.Contains(rec.ConfidenceHints, HintNoVersionRange) {
			rec.ConfidenceHints = append(rec.ConfidenceHints, HintNoVersionRange)
		}
		out[shard] = rec
	}
	return out, warns
}

// leftOut reports whether the feed leaves out the affected entry, because the
// source data shows that it can never apply to a container or a Mac
// (hide-only-on-evidence.md, ruling R520). Each filter reads only a fact of
// the entry, never a guess. An entry that leaves is skipped before the record
// is built, so a shard with no entry left gets no record, and the sweep of a
// full run or the shard delete of an incremental run removes its stored copy.
func leftOut(a Affected) bool {
	eco := a.Package.Ecosystem
	if feed.LeftOutSource(eco, a.Package.Name) {
		return true
	}
	if strings.HasPrefix(eco, "Debian:") && debianUrgency(a.EcosystemSpecific) == "unimportant" {
		return true
	}
	if strings.HasPrefix(eco, "Alpine:") && alpineNeverAffected(a) {
		return true
	}
	return false
}

// alpineNeverAffected reports whether the entry says only "0-r0", which
// Alpine's security tracker writes for "never affected in this branch"
// (design 4.4): exactly one introduced event and exactly one fixed event over
// all its ranges, the fixed event is 0-r0, and nothing else. Any other
// version data makes the entry stay, because then the 0-r0 is not the whole
// story (R520): a versions list, a second fixed event, a last_affected or
// limit event, or a second introduced event, which opens an interval that
// 0-r0 does not close (introduced 2.0 with no end says 2.0 and later are
// affected). It reads the raw ranges, so a range that convertAffected later
// drops still counts.
func alpineNeverAffected(a Affected) bool {
	if len(a.Versions) > 0 {
		return false
	}
	var introduced int
	var fixes []string
	for _, r := range a.Ranges {
		for _, e := range r.Events {
			if e.LastAffected != "" || e.Limit != "" {
				return false
			}
			if e.Introduced != "" {
				introduced++
			}
			if e.Fixed != "" {
				fixes = append(fixes, e.Fixed)
			}
		}
	}
	return introduced == 1 && len(fixes) == 1 && fixes[0] == "0-r0"
}

// debianUrgency is the urgency that the Debian security tracker gives the
// entry. Debian rates a flaw "unimportant" when it does not matter in Debian
// (design 4.3); "end-of-life" and "not yet assigned" are real flaws and stay.
// A block that does not parse gives "", so the entry stays (R520).
func debianUrgency(raw json.RawMessage) string {
	var es struct {
		Urgency string `json:"urgency"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &es) != nil {
		return ""
	}
	return es.Urgency
}

func kind(id string) string {
	if strings.HasPrefix(id, "MAL-") {
		return feed.KindMalicious
	}
	return feed.KindVuln
}

func aliases(v Vuln) []string {
	all := append(slices.Clone(v.Aliases), v.Upstream...)
	sort.Strings(all)
	return slices.Compact(all)
}

func summary(v Vuln) string {
	s := strings.TrimSpace(v.Summary)
	if s == "" {
		s, _, _ = strings.Cut(strings.TrimSpace(v.Details), "\n")
		s = strings.TrimSpace(s)
	}
	return feed.CutSummary(s)
}

func refs(v Vuln) []string {
	// The link comes first in every record: the compact form of a
	// malicious record leaves out exactly this ref (feed.CompactRecord).
	first := feed.OSVLinkPrefix + v.ID
	out := []string{first}
	seen := map[string]bool{first: true}
	add := func(wantPriority bool) {
		for _, r := range v.References {
			priority := r.Type == "ADVISORY" || r.Type == "FIX"
			if priority != wantPriority || r.URL == "" || seen[r.URL] || len(out) > maxRefs {
				continue
			}
			seen[r.URL] = true
			out = append(out, r.URL)
		}
	}
	add(true)
	add(false)
	return out
}

// pickSeverity chooses the best valid CVSS vector (v4, v3, v2), then the
// database_specific label, then an Ubuntu severity entry.
func pickSeverity(v Vuln) (feed.Severity, []string) {
	var warns []string
	var cands []feed.Severity
	for _, typ := range []string{"CVSS_V4", "CVSS_V3", "CVSS_V2"} {
		for _, s := range v.Severity {
			if s.Type != typ {
				continue
			}
			sev, err := severity.FromVector(s.Score, severitySource)
			if err != nil {
				warns = append(warns, fmt.Sprintf("%s: skipping invalid %s vector %q: %v", v.ID, typ, s.Score, err))
				continue
			}
			cands = append(cands, sev)
		}
	}
	var ds struct {
		Severity string `json:"severity"`
	}
	if len(v.DatabaseSpecific) > 0 && json.Unmarshal(v.DatabaseSpecific, &ds) == nil && ds.Severity != "" {
		cands = append(cands, severity.FromLabel(ds.Severity, severitySource))
	}
	for _, s := range v.Severity {
		if s.Type == "Ubuntu" {
			cands = append(cands, severity.FromLabel(s.Score, severitySource))
		}
	}
	best := severity.Best(cands...)
	if best.Level == feed.SeverityUnknown {
		best.Source = severitySource
	}
	return best, warns
}

// goImports reads the vulnerable import paths and symbols from the Go
// ecosystem_specific block. A block that cannot be read gives an error and no
// imports, so the record stays in the feed without them.
func goImports(raw json.RawMessage) ([]feed.GoImport, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var es struct {
		Imports []struct {
			Path    string   `json:"path"`
			Symbols []string `json:"symbols"`
		} `json:"imports"`
	}
	if err := json.Unmarshal(raw, &es); err != nil {
		return nil, err
	}
	var out []feed.GoImport
	for _, im := range es.Imports {
		if im.Path == "" {
			continue
		}
		out = append(out, feed.GoImport{Path: im.Path, Symbols: slices.Clone(im.Symbols)})
	}
	return out, nil
}

// convertAffected converts one affected entry. Only SEMVER and ECOSYSTEM
// ranges are kept: a GIT range holds commit hashes, which are no use as a
// fixed version and which the engine cannot compare with an installed
// version. dropped reports that ranges were removed and that the entry is left
// with no ranges and no versions list.
func convertAffected(id string, a Affected) (aff feed.Affected, dropped bool) {
	var fixed []string
	var ranges []feed.Range
	for _, r := range a.Ranges {
		if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
			continue
		}
		ranges = append(ranges, feed.Range{Type: r.Type, Events: slices.Clone(r.Events)})
		for _, e := range r.Events {
			if e.Fixed != "" && !slices.Contains(fixed, e.Fixed) {
				fixed = append(fixed, e.Fixed)
			}
		}
	}
	dropped = len(a.Ranges) > 0 && len(ranges) == 0 && len(a.Versions) == 0
	return feed.Affected{
		Ecosystem: a.Package.Ecosystem,
		Package:   a.Package.Name,
		Ranges:    ranges,
		Versions:  slices.Clone(a.Versions),
		Action:    actions.For(a.Package.Ecosystem, a.Package.Name, id, fixed),
	}, dropped
}
