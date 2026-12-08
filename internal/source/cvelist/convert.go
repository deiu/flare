// Package cvelist converts CVE JSON 5.x records into feed records.
package cvelist

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/actions"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/severity"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/version"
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
	// hintFixedFromDate marks a fixed version that Flare worked out from the
	// date of the record and the maker's releases. It is never the maker's
	// own number, so a match below it is never certain.
	hintFixedFromDate = "fixed_version_from_date"
)

// makerMargin is how long after the date of a maker's record with no version
// the first release counts as fixed (design 2026-12-07, goal 2). One year is
// far more than a maker needs to ship a fix it has announced.
const makerMargin = 365 * 24 * time.Hour

const (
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
	// Waiting is true when a date rule applied to a product but no release
	// gave a bound yet. The sync keeps the record and converts it again when
	// the release list grows, so that a new release reaches it without a
	// full run of the CVE List.
	Waiting bool `json:"Waiting,omitempty"`
}

type cveRecord struct {
	Metadata struct {
		ID            string `json:"cveId"`
		State         string `json:"state"`
		DateUpdated   string `json:"dateUpdated"`
		DatePublished string `json:"datePublished"`
		Assigner      string `json:"assignerShortName"`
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
// records for the products in m. dates holds the release dates of the
// products with a date rule in m; nil gives no date bound. Malformed JSON
// returns an error.
func Convert(raw []byte, m *mapping.Mapping, dates ReleaseDates) (Result, error) {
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

	dc := dateContext{m: m, dates: dates, assigner: rec.Metadata.Assigner}
	dc.cut, dc.cutOK = publishedDay(rec.Metadata.DatePublished)
	hits := matchProducts(rec, m, dc, id, &res.Warnings, &res.PlatformSkipped)
	for _, h := range hits {
		h.makerBound(dc)
		if h.waiting {
			res.Waiting = true
		}
	}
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
		if h.fromDate {
			// The hint is on the record, so another product of the same
			// record also matches as not sure: that only adds doubt.
			r.ConfidenceHints = appendUnique(r.ConfidenceHints, hintFixedFromDate)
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
	skipped  int // affected version entries that gave no range or version; placeholders count
	// before holds the distinct bounds of the version texts "before V" and
	// "prior to V" (ruling R649) and, for Chrome, the milestone N of "before
	// [Blink] M<N>" (ruling R708), and beforeType the range type of the first.
	before     []string
	beforeN    int // how many such entries there were
	beforeType string
	affected   bool // some matched CNA entry says the product is affected
	// pubBound is the fixed version that stands for lessThan "publication",
	// and pubRule is true when the product has a date rule and the record a
	// date, so that the word may be read at all.
	pubBound string
	pubRule  bool
	fromDate bool // a range of the hit ends at a bound from release dates
	waiting  bool // a date rule applied, but no release gave a bound yet
	// namesVersion is true when a matched entry names any version, affected
	// or not, even one that the converter cannot read. Only a record that
	// names none may get the maker's date bound (goal 2).
	namesVersion bool
	// unaffectedSaid is true when a matched entry lists a version as
	// unaffected. The converter does not read such entries, but they are the
	// CNA's own data on which versions are safe, so CISA does not fill in.
	unaffectedSaid bool
}

// dateContext is what the date rules need from the record and the mapping.
type dateContext struct {
	m        *mapping.Mapping
	dates    ReleaseDates
	assigner string
	cut      time.Time // the UTC day of datePublished
	cutOK    bool
}

// publishedDay returns the UTC date part of datePublished. A record without a
// date that parses gets no date bound, so it keeps its doubt.
func publishedDay(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		// Some older records write the time with no zone; the CVE List
		// times are UTC.
		if t, err = time.Parse("2006-01-02T15:04:05.999999999", s); err != nil {
			return time.Time{}, false
		}
	}
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
}

// newHit prepares the hit of product p, with the bound of the word
// "publication" (design 2026-12-07, goal 1): the first release on or after
// the date of the record. There is no margin, because Microsoft's word means
// the fix that came out with the advisory.
func newHit(p feed.Product, dc dateContext) *hit {
	h := &hit{product: p}
	if _, ok := dc.m.DateRule(p.ID); !ok || !dc.cutOK {
		return h
	}
	h.pubRule = true
	h.pubBound, _ = boundAfter(mapping.Ecosystem(p.Kind), dc.dates[p.ID], dc.cut)
	return h
}

// makerBound gives a product whose entries name no version a bound from the
// dates when the record comes from the maker's own CNA (design 2026-12-07,
// goal 2, and docs/conventions/hide-only-on-evidence.md): the first release
// at least makerMargin after the date of the record. A record of another
// CNA, or one that names the product any version, keeps its data. That holds
// also for a version the converter cannot read (">= 1.40.0", "1.x", two
// "before" bounds): the record still says which versions have the flaw, and
// a date bound below them would hide it.
func (h *hit) makerBound(dc dateContext) {
	if len(h.ranges) > 0 || len(h.versions) > 0 || h.namesVersion || !dc.cutOK {
		return
	}
	rule, ok := dc.m.DateRule(h.product.ID)
	if !ok || rule.CNA == "" || !strings.EqualFold(rule.CNA, dc.assigner) {
		return
	}
	bound, ok := boundAfter(mapping.Ecosystem(h.product.Kind), dc.dates[h.product.ID], dc.cut.Add(makerMargin))
	if !ok {
		h.waiting = true
		return
	}
	h.ranges = append(h.ranges, feed.Range{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: bound}}})
	h.fixed = appendUnique(h.fixed, bound)
	h.fromDate = true
	// Every entry of the product was a placeholder or unusable, and the
	// date range now covers the whole product, so no part of it is missing.
	h.skipped = 0
}

// matchProducts matches each CNA affected entry to the mapping and merges the
// entries that match the same product. The vendor and product pair wins; ADP
// CPEs are used only when it does not match. They come from the ADP entries
// that name the same vendor and product, or from all ADP entries when the CNA
// lists a single entry. A product is kept only if a matched entry has an
// affected version or defaultStatus "affected". A kept product whose CNA
// entries gave no version gets the versions of the CISA ADP entries
// (fillFromCISA).
func matchProducts(rec cveRecord, m *mapping.Mapping, dc dateContext, id string, warnings *[]string, platformSkipped *int) []*hit {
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
			h = newHit(p, dc)
			byID[p.ID] = h
			hits = append(hits, h)
		}
		label := fmt.Sprintf("%s %s/%s", id, a.Vendor, a.Product)
		h.addEntry(a, label, warnings)
	}
	cisa := cisaEntries(rec)
	kept := hits[:0]
	for _, h := range hits {
		h.finishBefore()
		if h.affected {
			h.fillFromCISA(cisa, m, desc, id, warnings)
			kept = append(kept, h)
		}
	}
	return kept
}

// cisaEntries returns the affected entries of the CISA ADP containers. Only
// CISA's analysts add version ranges that Flare trusts: the same provider
// that the severity reads. Other ADP containers ("CVE" holds references) are
// left out.
func cisaEntries(rec cveRecord) []affectedEntry {
	var out []affectedEntry
	for _, adp := range rec.Containers.ADP {
		if strings.EqualFold(adp.ProviderMetadata.ShortName, adpShortName) {
			out = append(out, adp.Affected...)
		}
	}
	return out
}

// fillFromCISA gives a product the version ranges of the CISA ADP entries
// when the CNA entries of the product gave no range and no version. Many
// records of MITRE and of makers such as Zoom write only "n/a" or "see
// references", and CISA adds the real range in its own container
// (CVE-2024-38396 for iTerm2). The CNA wins: a CNA range, even a narrow one,
// is never replaced, because CISA's copies hold errors (CVE-2024-29944 gives
// Firefox 124 for the CNA's 124.0.1, CVE-2024-3173 starts Chrome at
// "20.0.6099.62"). This runs before makerBound, so the maker's date rule
// acts only when neither part gives a version. A CISA range is a published
// range in the record, so it gets no hint of doubt (ruling R842); the
// cost is that a CISA bound that is too low hides a real flaw that showed
// before as not sure.
//
// The gate is not makerBound's namesVersion: a CNA text that the converter
// cannot read at all ("see references", "Fixed in OpenSSL 3.0.5 (Affected
// 3.0.0-3.0.4)") says nothing that Flare can use, and CISA's range is the
// same data in a form that Flare reads (CVE-2022-2097). But any CNA data that
// the converter does read keeps CISA out, also when it gives no range.
//
// Only ranges count. A lone CISA version is often the fixed version that
// CISA copied as affected: CVE-2024-38395 lists iTerm2 3.5.2 as affected for
// "before 3.5.2", which would make the fixed version a certain match. Such an
// entry counts as skipped, and with no CISA range the product keeps its doubt.
//
// An ADP entry only fills a product that a CNA entry already matched: it never
// adds a product, because the CNA decides what the record is about. An entry
// belongs to the product when the mapping gives it the same product ID, and it
// passes the same platform filter and the same version rules as a CNA entry,
// plus cpesNotMac, because CISA names the platform only in its CPEs.
func (h *hit) fillFromCISA(entries []affectedEntry, m *mapping.Mapping, desc, id string, warnings *[]string) {
	// The CNA wins whenever it said something that the converter reads: a
	// range, a version, "before V" texts (two different ones give no range
	// on purpose, ruling R649, and keep their doubt), a "publication" bound
	// that waits for a release, or a version it lists as unaffected.
	if len(h.ranges) > 0 || len(h.versions) > 0 || h.beforeN > 0 || h.waiting || h.unaffectedSaid {
		return
	}
	// The CISA entries collect in a hit of their own, so that a "before V"
	// text of theirs is not mixed with the unreadable ones of the CNA.
	c := &hit{product: h.product, pubRule: h.pubRule, pubBound: h.pubBound}
	for _, e := range entries {
		p, ok := m.Match(e.Vendor, e.Product, e.CPEs)
		if !ok || p.ID != h.product.ID || notMac(e, desc) || cpesNotMac(e.CPEs) {
			continue
		}
		c.addEntry(e, fmt.Sprintf("%s CISA-ADP %s/%s", id, e.Vendor, e.Product), warnings)
	}
	c.finishBefore()
	if len(c.ranges) == 0 {
		return
	}
	// CISA often lists one range under two CPE names of the same app (Zoom's
	// workplace_desktop and workplace_app); one copy is enough.
	for _, r := range c.ranges {
		if !slices.ContainsFunc(h.ranges, func(o feed.Range) bool {
			return o.Type == r.Type && slices.Equal(o.Events, r.Events)
		}) {
			h.ranges = append(h.ranges, r)
		}
	}
	h.fixed = c.fixed
	h.fromDate = h.fromDate || c.fromDate
	h.waiting = h.waiting || c.waiting
	// The CNA entries said nothing that could be read, so only the CISA
	// entries that gave no range count as a missing part: the skipped ones
	// and the lone versions.
	h.skipped = c.skipped + len(c.versions)
}

// cpesNotMac reports whether every CPE of an entry names a target software
// (the eleventh field) that is another operating system. CISA writes the
// platform there and not in platforms ("...:workplace_desktop:*:*:*:*:*:windows:*:*").
// A CPE with no target, with "*" or "-", or with macOS keeps the entry.
func cpesNotMac(cpes []string) bool {
	if len(cpes) == 0 {
		return false
	}
	for _, c := range cpes {
		f := strings.Split(c, ":")
		if len(f) < 11 || macPlatform.MatchString(f[10]) || !osPlatform.MatchString(f[10]) {
			return false
		}
	}
	return true
}

// otherOS lists the non-Mac operating systems that the description rules look for.
const otherOS = `ios|android|windows|linux|chromeos|chrome os|fuchsia`

var (
	macWords = regexp.MustCompile(`(?i)\b(mac|macos|mac os|os x)\b`)
	// notMacText holds the phrasings that limit a whole description to
	// another operating system: "on Android", "only affected Windows
	// operating systems", "only affects Firefox for Linux" or "Only Windows
	// is affected".
	notMacText = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\bon (` + otherOS + `)\b`),
		regexp.MustCompile(`(?i)\bonly affect(s|ed)?\b[^.]{0,80}?\b(` + otherOS + `)\b`),
		regexp.MustCompile(`(?i)\bonly (` + otherOS + `) (is|are|was|were) (affected|vulnerable)\b`),
	}
	// othersUnaffected says that other systems are unaffected. It counts
	// only when the sentence before it names another operating system:
	// "only affected Armv7-A systems" or "Apple M series hardware" names
	// none, and an OS word elsewhere ("Firefox for Android < 133" in the
	// list of fixed products) does not count.
	othersUnaffected = regexp.MustCompile(`(?i)\bother (operating systems|platforms) (are|were) (unaffected|not affected)\b`)
	otherOSWord      = regexp.MustCompile(`(?i)\b(` + otherOS + `)\b`)
	// forOS matches "<name> for <OS>" in a product name ("Firefox for iOS"),
	// forOSAfter the same words right after a product name in a description.
	forOS      = regexp.MustCompile(`(?i)\bfor (` + otherOS + `)\b`)
	forOSAfter = regexp.MustCompile(`(?i)^\s+for\s+(` + otherOS + `)\b`)
	// macPlatform matches a platforms value that includes macOS. Unix and
	// POSIX count, because macOS is both.
	macPlatform = regexp.MustCompile(`(?i)\b(mac|macos|mac os|os x|osx|darwin|apple|unix|posix)\b`)
	// osPlatform matches a platforms value that names a non-Mac operating
	// system. Other values (architectures, "Unknown", "All", hardware lines)
	// do not name an operating system.
	osPlatform = regexp.MustCompile(`(?i)\b(windows|linux|android|ios|ipados|chromeos|chrome os|fuchsia)\b`)
)

// notMac reports whether an affected entry is for another platform than
// macOS. A platforms list decides when at least one value names an operating
// system: the entry is kept if a value includes macOS. Otherwise the product
// name and the English description decide; neither may mention macOS. The
// entry is skipped when the product name reads "<name> for <OS>", when the
// description limits the issue to another operating system (notMacText, or
// othersUnaffected with an operating system named), or when every mention of
// the product in the description reads "<product> for <OS>" ("Docker Desktop
// for Windows"; but not "Firefox < 80 and Firefox for Android < 80").
func notMac(a affectedEntry, desc string) bool {
	namesOS := false
	for _, p := range a.Platforms {
		if macPlatform.MatchString(p) {
			return false
		}
		if osPlatform.MatchString(p) {
			namesOS = true
		}
	}
	if namesOS {
		return true
	}
	if macWords.MatchString(desc) || macWords.MatchString(a.Product) {
		return false
	}
	if forOS.MatchString(a.Product) {
		return true
	}
	for _, re := range notMacText {
		if re.MatchString(desc) {
			return true
		}
	}
	if othersUnaffectedAfterOS(desc) {
		return true
	}
	return onlyForOtherOS(a.Product, desc)
}

// othersUnaffectedAfterOS reports whether desc says that other systems are
// unaffected and the sentence before names another operating system. An OS
// named in the same sentence is one of the unaffected ones ("32-bit Windows
// and other operating systems are unaffected").
func othersUnaffectedAfterOS(desc string) bool {
	loc := othersUnaffected.FindStringIndex(desc)
	if loc == nil {
		return false
	}
	end := strings.LastIndex(desc[:loc[0]], ".")
	if end < 0 {
		return false
	}
	prev := desc[:end]
	if i := strings.LastIndex(prev, "."); i >= 0 {
		prev = prev[i+1:]
	}
	return otherOSWord.MatchString(prev)
}

// onlyForOtherOS reports whether product occurs in desc (case-insensitive,
// as whole words) and every occurrence is followed by "for <OS>".
func onlyForOtherOS(product, desc string) bool {
	name := strings.ToLower(strings.TrimSpace(product))
	if name == "" {
		return false
	}
	text := strings.ToLower(desc)
	found := false
	for i := 0; ; {
		j := strings.Index(text[i:], name)
		if j < 0 {
			return found
		}
		start, end := i+j, i+j+len(name)
		i = end
		if !wordEdge(text, start-1) || !wordEdge(text, end) {
			continue
		}
		if !forOSAfter.MatchString(text[end:]) {
			return false
		}
		found = true
	}
}

// wordEdge reports whether text[i] is not a letter or digit (or i is outside text).
func wordEdge(text string, i int) bool {
	if i < 0 || i >= len(text) {
		return true
	}
	c := text[i]
	return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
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
		if !namesNoVersion(v) {
			h.namesVersion = true
		}
		if v.Status == "unaffected" && !namesNoVersion(v) {
			h.unaffectedSaid = true
		}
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

// comparison is one operator and the version after it, and cmpText is one
// or two of them joined by a comma or "and" (">= 8.5.0, <= 10.0.1").
const comparison = `(<=|>=|<|>|=)\s*([^\s,<>=]+)`

var cmpText = regexp.MustCompile(`^` + comparison + `(?:(?:\s*,\s*|\s+(?i:and)\s+)` + comparison + `)?$`)

// cmpRange is what a version text of comparisons says: a range from
// introduced to end, or one exact version.
type cmpRange struct {
	introduced string
	end        feed.Event
	exact      string
}

// parseComparisons reads version text such as "< 83", "<= 1.2" or
// ">= 8.5.0, <= 10.0.1" (ruling R65). It accepts one upper bound (< or <=),
// a lower bound (>=) with an upper bound, or one exact version (=). Anything
// else is not read: two bounds of one side, "=" beside another bound, ">",
// because OSV has no event that leaves its own version out (introduced
// includes it), so "> 1.0" would make 1.0 itself affected, and a lone ">=",
// because authors often write ">= V" for "from V, fix not known", and an
// open range would make every later, fixed version a certain match.
func parseComparisons(text string) (cmpRange, bool) {
	m := cmpText.FindStringSubmatch(text)
	if m == nil {
		return cmpRange{}, false
	}
	r := cmpRange{introduced: "0"}
	lower, upper := false, false
	for _, c := range [][2]string{{m[1], m[2]}, {m[3], m[4]}} {
		op, v := c[0], c[1]
		if op == "" {
			continue
		}
		if isPlaceholder(v, true) || badVersion(v) {
			return cmpRange{}, false
		}
		switch {
		case op == "=" && m[3] == "":
			r.exact = v
		case (op == "<" || op == "<=") && !upper:
			upper = true
			if op == "<" {
				r.end = feed.Event{Fixed: v}
			} else {
				r.end = feed.Event{LastAffected: v}
			}
		case op == ">=" && !lower:
			lower = true
			r.introduced = v
		default:
			return cmpRange{}, false
		}
	}
	if lower && !upper {
		return cmpRange{}, false
	}
	return r, true
}

// noInfo is the skip reason of an entry with no version at all. It counts as
// skipped but needs no warning.
const noInfo = "no version information"

// addVersion converts one affected version entry. It returns why the entry
// was skipped, or "" when it was used.
func (h *hit) addVersion(v versionEntry) string {
	version := strings.TrimSpace(v.Version)
	lt, lte := strings.TrimSpace(v.LessThan), strings.TrimSpace(v.LessThanOrEqual)
	if lt == "" && lte == "" {
		// Version text such as "< 83" or ">= 8.5.0, <= 10.0.1" is a range
		// in words.
		if r, ok := parseComparisons(version); ok {
			if reason := unusable(v, ""); reason != "" {
				return reason
			}
			if r.exact != "" {
				h.versions = appendUnique(h.versions, r.exact)
				return ""
			}
			events := []feed.Event{{Introduced: r.introduced}, r.end}
			if r.end.Fixed != "" {
				h.fixed = appendUnique(h.fixed, r.end.Fixed)
			}
			h.ranges = append(h.ranges, feed.Range{Type: rangeType(v), Events: events})
			return ""
		}
	}
	if lt == "" && lte == "" {
		// "before 54.0.2840.59" and "prior to 73.0.3683.75" are an upper
		// bound in words (ruling R649). finishBefore makes the range.
		m := boundText.FindStringSubmatch(version)
		if m == nil {
			// Mozilla writes "All versions prior to Firefox 54". The words
			// before the version name the product of the entry, which the
			// entry already names, so they are not checked.
			m = allVersionsText.FindStringSubmatch(version)
		}
		if m == nil && h.product.ID == "chrome" {
			// A Chrome milestone is the major version, so "before Blink
			// M12" is the bound 12, and "fixed 12" is at or below every
			// release of major 12 and of later majors (12 is 12.0.0.0,
			// which is below 12.0.742.91). "M<N>" means a milestone only
			// for Chrome, so no other product reads it (ruling R708).
			m = milestoneText.FindStringSubmatch(version)
		}
		if m != nil {
			if reason := unusable(v, ""); reason != "" {
				return reason
			}
			if h.beforeN == 0 {
				h.beforeType = rangeType(v)
			}
			h.beforeN++
			h.before = appendUnique(h.before, m[1])
			return ""
		}
	}
	if lt == "" && lte == "" {
		// "1.5.0.3 and earlier" names the last affected version in words.
		if m := andEarlierText.FindStringSubmatch(version); m != nil && !badVersion(m[1]) {
			if reason := unusable(v, ""); reason != "" {
				return reason
			}
			h.ranges = append(h.ranges, feed.Range{Type: rangeType(v), Events: []feed.Event{{Introduced: "0"}, {LastAffected: m[1]}}})
			return ""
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
	if lte == "" && strings.EqualFold(lt, "publication") && h.pubRule {
		if h.pubBound == "" {
			// No release came out on or after the date yet: the entry
			// stays unusable (R426) until the list grows.
			h.waiting = true
		} else {
			h.addPublication(v, introduced)
			return ""
		}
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
	h.ranges = append(h.ranges, feed.Range{Type: rangeType(v), Events: []feed.Event{{Introduced: introduced}, end}})
	return ""
}

// addPublication adds the range of an entry whose bound is the word
// "publication", ending at the bound from the release dates. A start that
// does not compare below the bound (CVE-2020-16977 has "2020", the version of
// an extension) would give an inverted range, which the engine reads as not
// sure for every version; the start 0 is the wider, safe side.
func (h *hit) addPublication(v versionEntry, introduced string) {
	if introduced != "0" {
		if c, err := version.Compare(mapping.Ecosystem(h.product.Kind), introduced, h.pubBound); err != nil || c >= 0 {
			introduced = "0"
		}
	}
	h.fixed = appendUnique(h.fixed, h.pubBound)
	h.fromDate = true
	h.ranges = append(h.ranges, feed.Range{Type: rangeType(v), Events: []feed.Event{{Introduced: introduced}, {Fixed: h.pubBound}}})
}

// boundText is a whole version text that only gives an upper bound in words.
var boundText = regexp.MustCompile(`(?i)^(?:before|prior to)\s+(\d+(?:\.\d+)*)$`)

// allVersionsText is a whole version text "All versions prior to [words] V"
// or "All versions before [words] V": the same bound as "prior to V". The
// words may hold no digit, so that a number among them is never the bound:
// in "All versions prior to 12.1 Update 1" the last number is not a version,
// and "before 9.0.55 and 10.0.2" names two lines.
var allVersionsText = regexp.MustCompile(`(?i)^all\s+versions\s+(?:before|prior\s+to)\s+(?:[^\s\d]+\s+)*?(\d+(?:\.\d+)*)$`)

// andEarlierText is a whole version text "V and earlier" or "V and prior":
// V is the last affected version, so the range ends with last_affected V.
var andEarlierText = regexp.MustCompile(`(?i)^(\S+)\s+and\s+(?:earlier|prior)$`)

// milestoneText is a whole version text that bounds Chrome by a milestone.
var milestoneText = regexp.MustCompile(`(?i)^(?:before|prior to)\s+(?:blink\s+)?m(\d+)$`)

// finishBefore turns the "before V" version texts of the hit into a range.
// One bound gives the range from 0 up to, but not including, V. Two or more
// different bounds give none, because one range from 0 to each would make a
// version that a later branch fixed a certain match: the entries count as
// skipped, so the record keeps its doubt (doubt-means-not-sure). The same
// bound twice is one bound.
func (h *hit) finishBefore() {
	switch {
	case h.beforeN == 0:
	case len(h.before) == 1:
		h.fixed = appendUnique(h.fixed, h.before[0])
		h.ranges = append(h.ranges, feed.Range{Type: h.beforeType, Events: []feed.Event{{Introduced: "0"}, {Fixed: h.before[0]}}})
	default:
		h.skipped += h.beforeN
	}
}

// rangeType is the OSV range type of a version entry.
func rangeType(v versionEntry) string {
	if strings.EqualFold(v.VersionType, "semver") {
		return "SEMVER"
	}
	return "ECOSYSTEM"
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

// namesNoVersion reports whether a version entry gives no version at all:
// only placeholders ("unspecified", "n/a", "*", "-", "0"), no git range and
// no changes. CVE-2024-43488 writes "-". Goal 2 of the design of 2026-12-07
// needs every entry of a product to be like this.
func namesNoVersion(v versionEntry) bool {
	none := func(s string) bool {
		s = strings.TrimSpace(s)
		return isPlaceholder(s, true) || s == "-"
	}
	return none(v.Version) && none(v.LessThan) && none(v.LessThanOrEqual) &&
		!strings.EqualFold(v.VersionType, "git") && len(v.Changes) == 0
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
//
// A word with no digit at all is not a version either (ruling R426).
// Microsoft writes lessThan "publication" for "the versions before the fix
// of the publication date", and other authors write "unknown" or "next". As
// a bound such a word gave a fixed version that no installed version can be
// compared with, and a fix action that named the word as the version to
// update to. The callers check isPlaceholder first, so "n/a", "*" and
// "unspecified" keep their own meaning. The one exception is "publication"
// for a product with a date rule: addVersion reads it before this check, as
// the first release on or after the date of the record (addPublication).
func badVersion(s string) bool {
	if !strings.ContainsAny(s, "0123456789") {
		return true
	}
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
			return feed.CutSummary(strings.TrimSpace(d.Value))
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
