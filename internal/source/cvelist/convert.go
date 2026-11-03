// Package cvelist converts CVE JSON 5.x records into feed records.
package cvelist

import (
	"encoding/json"
	"fmt"
	"regexp"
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
	hintPartialRange    = "partial_version_range"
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
	// PlatformSkipped counts affected entries dropped because they name no
	// macOS platform.
	PlatformSkipped int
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
	Platforms     []string       `json:"platforms"`
	DefaultStatus string         `json:"defaultStatus"`
	Versions      []versionEntry `json:"versions"`
}

type versionEntry struct {
	Version         string            `json:"version"`
	Status          string            `json:"status"`
	LessThan        string            `json:"lessThan"`
	LessThanOrEqual string            `json:"lessThanOrEqual"`
	VersionType     string            `json:"versionType"`
	Changes         []json.RawMessage `json:"changes"`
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

	hits := matchProducts(rec, m, id, &res.Warnings, &res.PlatformSkipped)
	if len(hits) == 0 {
		return res, nil
	}
	modified, err := time.Parse(time.RFC3339, rec.Metadata.DateUpdated)
	if err != nil && rec.Metadata.DateUpdated != "" {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s: bad dateUpdated %q: %v", id, rec.Metadata.DateUpdated, err))
	}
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
		switch {
		case len(h.ranges) == 0 && len(h.versions) == 0:
			r.ConfidenceHints = appendUnique(r.ConfidenceHints, hintNoVersionRange)
		case h.skipped > 0:
			r.ConfidenceHints = appendUnique(r.ConfidenceHints, hintPartialRange)
		}
		if !h.product.Exact {
			r.ConfidenceHints = appendUnique(r.ConfidenceHints, hintMappingNotExact)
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
	skipped  int  // affected version entries that gave no range or version; placeholders count
	affected bool // some matched CNA entry says the product is affected
}

// matchProducts matches each CNA affected entry to the mapping and merges the
// entries that match the same product. The vendor and product pair wins; ADP
// CPEs are used only when it does not match. They come from the ADP entries
// that name the same vendor and product, or from all ADP entries when the CNA
// lists a single entry. A product is kept only if a matched entry has an
// affected version or defaultStatus "affected".
func matchProducts(rec cveRecord, m *mapping.Mapping, id string, warnings *[]string, platformSkipped *int) []*hit {
	var adpEntries []affectedEntry
	for _, adp := range rec.Containers.ADP {
		adpEntries = append(adpEntries, adp.Affected...)
	}
	cna := rec.Containers.CNA.Affected
	desc := summaryFull(rec.Containers.CNA)
	var hits []*hit
	byID := map[string]*hit{}
	for _, a := range cna {
		p, ok := m.Match(a.Vendor, a.Product, nil)
		if !ok {
			cpes := append([]string(nil), a.CPEs...)
			for _, e := range adpEntries {
				if len(cna) == 1 || (sameName(e.Vendor, a.Vendor) && sameName(e.Product, a.Product)) {
					cpes = append(cpes, e.CPEs...)
				}
			}
			if p, ok = m.Match("", "", cpes); !ok {
				continue
			}
		}
		if notMac(a, desc) {
			*platformSkipped++
			continue
		}
		h := byID[p.ID]
		if h == nil {
			h = &hit{product: p}
			byID[p.ID] = h
			hits = append(hits, h)
		}
		label := fmt.Sprintf("%s %s/%s", id, a.Vendor, a.Product)
		h.addEntry(a, label, warnings)
	}
	kept := hits[:0]
	for _, h := range hits {
		if h.affected {
			kept = append(kept, h)
		}
	}
	return kept
}

var (
	macWords    = regexp.MustCompile(`(?i)\b(mac|macos|mac os|os x)\b`)
	otherOSWord = regexp.MustCompile(`(?i)\bon (ios|android|windows|linux|chromeos|chrome os|fuchsia)\b`)
)

// notMac reports whether an affected entry is for another platform than
// macOS. A platforms list decides when present. Without one, the English
// description decides: it must name another operating system ("on Android")
// and not mention macOS.
func notMac(a affectedEntry, desc string) bool {
	if len(a.Platforms) > 0 {
		for _, p := range a.Platforms {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "mac", "macos", "os x", "apple", "darwin":
				return false
			}
		}
		return true
	}
	return otherOSWord.MatchString(desc) && !macWords.MatchString(desc)
}

func sameName(a, b string) bool {
	norm := func(s string) string {
		return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), " ", "_")
	}
	return norm(a) == norm(b)
}

// addEntry adds the affected versions of one CNA entry to the hit.
func (h *hit) addEntry(a affectedEntry, label string, warnings *[]string) {
	if a.DefaultStatus == "affected" {
		h.affected = true
	}
	for _, v := range a.Versions {
		if v.Status != "affected" {
			continue
		}
		h.affected = true
		reason := h.addVersion(v)
		if reason != "" {
			h.skipped++
		}
		if reason != "" && reason != noInfo {
			*warnings = append(*warnings, fmt.Sprintf("%s: skipped version entry %q: %s", label, v.Version, reason))
		}
	}
}

var cmpVersion = regexp.MustCompile(`^(<=?)\s*(\S+)$`)

// noInfo is the skip reason of an entry with no version at all. It counts as
// skipped but needs no warning.
const noInfo = "no version information"

// addVersion converts one affected version entry. It returns why the entry
// was skipped, or "" when it was used.
func (h *hit) addVersion(v versionEntry) string {
	version := strings.TrimSpace(v.Version)
	lt, lte := strings.TrimSpace(v.LessThan), strings.TrimSpace(v.LessThanOrEqual)
	if lt == "" && lte == "" {
		// Version text such as "< 83" or "<= 1.2" is a range from 0.
		if m := cmpVersion.FindStringSubmatch(version); m != nil && !isPlaceholder(m[2], true) && !badVersion(m[2]) {
			version = ""
			if m[1] == "<" {
				lt = m[2]
			} else {
				lte = m[2]
			}
		}
	}
	if lt == "" && lte == "" {
		if isPlaceholder(version, false) {
			return noInfo
		}
		if reason := unusable(v, version); reason != "" {
			return reason
		}
		h.versions = appendUnique(h.versions, version)
		return ""
	}
	if reason := unusable(v, version); reason != "" {
		return reason
	}
	introduced := "0"
	if !isPlaceholder(version, true) {
		introduced = version
	}
	var end feed.Event
	if lt != "" {
		if isPlaceholder(lt, true) || badVersion(lt) {
			return "unusable lessThan " + lt
		}
		// Chrome repeats the fixed version in "version"; that is not a start.
		if introduced == lt {
			introduced = "0"
		}
		end = feed.Event{Fixed: lt}
		h.fixed = appendUnique(h.fixed, lt)
	} else {
		if isPlaceholder(lte, true) || badVersion(lte) {
			return "unusable lessThanOrEqual " + lte
		}
		end = feed.Event{LastAffected: lte}
	}
	typ := "ECOSYSTEM"
	if strings.EqualFold(v.VersionType, "semver") {
		typ = "SEMVER"
	}
	h.ranges = append(h.ranges, feed.Range{Type: typ, Events: []feed.Event{{Introduced: introduced}, end}})
	return ""
}

// unusable returns why a version entry cannot be converted, or "".
func unusable(v versionEntry, version string) string {
	switch {
	case strings.EqualFold(v.VersionType, "git"):
		return "git version type"
	case len(v.Changes) > 0:
		return "has changes, the range would be too wide"
	case !isPlaceholder(version, true) && badVersion(version):
		return "unusable version"
	}
	return ""
}

// isPlaceholder reports whether s says "no version given". With zeroCounts a
// version of "0" also counts, which is right for a range start but not for an
// exact version.
func isPlaceholder(s string, zeroCounts bool) bool {
	switch strings.ToLower(s) {
	case "", "*", "n/a", "unspecified":
		return true
	case "0":
		return zeroCounts
	}
	return false
}

// badVersion reports whether s is not one plain version. Text such as
// ">= 1.0, < 2.0" is a range in words, and a component of "*" or "x" (6.1.*,
// 1.x) is a wildcard; this package parses neither.
func badVersion(s string) bool {
	if strings.ContainsAny(s, " ,<>=") {
		return true
	}
	for _, c := range strings.Split(s, ".") {
		if c == "*" || strings.EqualFold(c, "x") {
			return true
		}
	}
	return false
}

func appendUnique(list []string, s string) []string {
	for _, e := range list {
		if e == s {
			return list
		}
	}
	return append(list, s)
}

// summaryFull returns the first English description, whole.
func summaryFull(c cnaContainer) string {
	for _, d := range c.Descriptions {
		if strings.HasPrefix(strings.ToLower(d.Lang), "en") {
			return strings.TrimSpace(d.Value)
		}
	}
	return ""
}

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
