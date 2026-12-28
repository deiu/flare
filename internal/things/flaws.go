package things

// This file holds the flaws of a thing for the detail view: one row for each
// vulnerability ID, the counts above them, and the note of a host browser
// (stage 1 polish plan, Task 1). The rules stay here, so the app only shows
// what the engine says.

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// FlawCounts counts the flaws of a thing for the detail view. The levels
// count every flaw once, so they add up to Thing.Flaws. Exploited and Likely
// are on top of the levels and never count the same flaw.
type FlawCounts struct {
	// Exploited counts the flaws used in real attacks: in the KEV list, or
	// with Apple's or Google's note (ruling R69).
	Exploited int `json:"exploited"`
	// Likely counts the flaws that are likely to be used soon (EPSS of 0.10
	// or more) and not already used in real attacks.
	Likely   int `json:"likely"`
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
}

// Flaw is one flaw of a thing, in the words of the detail view.
type Flaw struct {
	// ID is the vulnerability ID of the findings (finding.PrimaryID).
	ID string `json:"id"`
	// Title is the record summary in plain words (flawTitle).
	Title string `json:"title"`
	// Level is critical, high, medium, low or unknown.
	Level     string `json:"level"`
	Exploited bool   `json:"exploited"`
	Likely    bool   `json:"likely"`
	// Fixed is the version that fixes the flaw, or "" when none does.
	Fixed string `json:"fixed"`
	// URL is the page with the details of the flaw (flawURL).
	URL string `json:"url"`
	// AttackURL is the CISA catalog page of a flaw in the KEV list, else "".
	AttackURL string `json:"attack_url"`
	// FixedIn names the browser whose version Fixed is, for an engine flaw
	// of a host browser: "Chrome" for Chromium, "Firefox" for Gecko. It is
	// empty for every other flaw, whose Fixed is a version of the thing
	// itself. A host browser thing holds both kinds (ruling R60), so the
	// app cannot tell them apart without it.
	FixedIn string `json:"fixed_in,omitempty"`
	// Malicious is true for a malicious package record. Such a record has
	// no fixed version, because the whole package is the problem, so the
	// app shows "Remove this package" and not "No fix yet".
	Malicious bool `json:"malicious,omitempty"`
	// NotSure is true when no finding of the flaw is certain, so the app can
	// say that the match is a doubt (doubt-means-not-sure).
	NotSure bool `json:"not_sure,omitempty"`
	// FixUnknown is true when the flaw's fix is unknown (check_advisory):
	// Fixed is empty in that case too, and the app must not call it "no fix
	// yet" (ruling R450).
	FixUnknown bool `json:"fix_unknown,omitempty"`
}

// likelyEPSS is the EPSS from which a flaw is likely to be used soon: a 10%
// chance of use in the next 30 days, which is in the top few percent of all
// flaws (ruling of the stage 1 polish plan).
const likelyEPSS = 0.10

// titleMax is the most characters a flaw title has, "..." included, so that
// a row of the detail view stays two lines at most.
const titleMax = 160

// noDescription is the title of a flaw whose record has no summary.
const noDescription = "No description in the record"

// kevCatalog is the search page of the CISA KEV catalog. A search link stays
// valid, while the catalog has no page of its own for one entry.
const kevCatalog = "https://www.cisa.gov/known-exploited-vulnerabilities-catalog?search_api_fulltext="

// levels are the levels a flaw can have, from the strongest. A level that
// the feed does not name is unknown.
var levels = []string{feed.SeverityCritical, feed.SeverityHigh, feed.SeverityMedium, feed.SeverityLow, feed.SeverityUnknown}

// flawList makes the flaws of a thing and their counts. fs is most urgent
// first, so the first finding of a vulnerability ID gives its title, its fix
// and the start of its links. A flaw with findings on several components (one
// CVE in two packages of a repo) takes the strongest facts of all of them, as
// Thing.Critical does, so the counts and the list row agree.
func flawList(fs []finding.Finding, thingName string) ([]Flaw, FlawCounts) {
	type entry struct {
		flaw Flaw
		epss float64
		refs []string
	}
	byID := map[string]*entry{}
	var all []*entry
	for _, f := range fs {
		e, ok := byID[f.VulnID]
		if !ok {
			e = &entry{flaw: Flaw{
				ID:      f.VulnID,
				Title:   flawTitle(f.Summary, namesOf(f.Component, thingName)),
				Level:   feed.SeverityUnknown,
				Fixed:   f.Fix.OwnVersion(),
				FixedIn: fixedIn(f.Component),
				// A vulnerability ID is one record, so the kind of the first
				// finding is the kind of every finding of the flaw.
				Malicious:  f.Kind == finding.KindMalicious,
				NotSure:    f.Confidence != match.Certain,
				FixUnknown: f.Fix.Unknown,
			}}
			byID[f.VulnID] = e
			all = append(all, e)
		}
		if f.Confidence == match.Certain {
			e.flaw.NotSure = false
		}
		if l := levelOf(f); severityRank[l] > severityRank[e.flaw.Level] {
			e.flaw.Level = l
		}
		// A flaw in an image that nothing uses is neither used in real
		// attacks nor likely to be used here: nothing runs it and nothing
		// ships it (spec 2, anti-goal 2; ruling R563). The finding keeps its
		// KEV data, so the catalog link stays.
		facts := finding.FactsOf(f)
		if !facts.ImageUnused {
			e.flaw.Exploited = e.flaw.Exploited || finding.Exploited(facts)
			e.epss = max(e.epss, f.EPSS)
		}
		if f.KEV != nil && e.flaw.AttackURL == "" {
			e.flaw.AttackURL = kevCatalog + url.QueryEscape(cveOf(f))
		}
		for _, r := range f.Proof {
			if !slices.Contains(e.refs, r) {
				e.refs = append(e.refs, r)
			}
		}
	}
	for _, e := range all {
		e.flaw.Likely = !e.flaw.Exploited && e.epss >= likelyEPSS
		e.flaw.URL = flawURL(e.refs)
	}
	// Used in real attacks first, then the level, then likely to be used
	// soon, then EPSS, then the ID, so the list is the same on every scan.
	slices.SortFunc(all, func(a, b *entry) int {
		switch {
		case a.flaw.Exploited != b.flaw.Exploited:
			return firstIf(a.flaw.Exploited)
		case a.flaw.Level != b.flaw.Level:
			return cmp.Compare(severityRank[b.flaw.Level], severityRank[a.flaw.Level])
		case a.flaw.Likely != b.flaw.Likely:
			return firstIf(a.flaw.Likely)
		case a.epss != b.epss:
			return cmp.Compare(b.epss, a.epss)
		}
		return strings.Compare(a.flaw.ID, b.flaw.ID)
	})

	list := make([]Flaw, 0, len(all))
	var c FlawCounts
	for _, e := range all {
		list = append(list, e.flaw)
		if e.flaw.Exploited {
			c.Exploited++
		}
		if e.flaw.Likely {
			c.Likely++
		}
		switch e.flaw.Level {
		case feed.SeverityCritical:
			c.Critical++
		case feed.SeverityHigh:
			c.High++
		case feed.SeverityMedium:
			c.Medium++
		case feed.SeverityLow:
			c.Low++
		default:
			c.Unknown++
		}
	}
	return list, c
}

// fixedIn returns the upstream browser of an engine component of a host
// browser, whose fixes are versions of that browser, else "".
func fixedIn(c inventory.Component) string {
	if c.App == nil || c.App.HostProduct == "" {
		return ""
	}
	return engineNames[c.Name].upstream
}

// firstIf turns "a comes first" into the -1 or 1 of a sort function.
func firstIf(aFirst bool) int {
	if aFirst {
		return -1
	}
	return 1
}

// levelOf returns the level of a finding, with unknown for a level that the
// feed does not name, so that the counts always add up.
func levelOf(f finding.Finding) string {
	if slices.Contains(levels, f.Severity.Level) {
		return f.Severity.Level
	}
	return feed.SeverityUnknown
}

// cveOf returns the CVE ID that the KEV list knows the flaw by: the
// vulnerability ID, which is the first CVE of the record when it has one,
// else the first CVE among the aliases.
func cveOf(f finding.Finding) string {
	if strings.HasPrefix(f.VulnID, "CVE-") {
		return f.VulnID
	}
	for _, a := range f.Aliases {
		if strings.HasPrefix(a, "CVE-") {
			return a
		}
	}
	return f.VulnID
}

// namesOf returns the names that a record summary can call the product by:
// the name of the thing, the component name, the raw identity the scanner
// saw, and the host of an engine.
func namesOf(c inventory.Component, thingName string) []string {
	names := []string{thingName, c.Name, c.SourceID}
	if c.App != nil {
		names = append(names, c.App.HostProduct)
	}
	return names
}

// flawTitle turns a record summary into the title of a flaw. Many advisories
// begin with a sentence that says what the product is ("Cursor is a code
// editor built for programming with AI."), which tells the person nothing
// about the flaw, so that sentence goes. Only a first sentence that starts
// with one of the names and "is a" or "is an" goes, and only when another
// sentence follows: any other first sentence is about the flaw. The title is
// cut at a word to titleMax characters.
func flawTitle(summary string, names []string) string {
	s := strings.Join(strings.Fields(summary), " ")
	if s == "" {
		return noDescription
	}
	if first, rest, ok := splitFirstSentence(s); ok && selfDescription(first, names) {
		s = rest
	}
	return cutAtWord(s, titleMax)
}

// splitFirstSentence splits s after its first sentence. A sentence ends at a
// period that a space and a capital letter or a digit follow, so that a
// period inside a sentence before a lower case word ("Acme Inc. and", "e.g.
// a file") does not end it. A period before a capital still ends it ("e.g.
// Chrome"), which can cut a self-description short; the title then keeps the
// rest of it. It is false when no sentence follows.
func splitFirstSentence(s string) (first, rest string, ok bool) {
	for i := 0; i+2 < len(s); i++ {
		if s[i] != '.' || s[i+1] != ' ' {
			continue
		}
		r, _ := utf8.DecodeRuneInString(s[i+2:])
		if unicode.IsUpper(r) || unicode.IsDigit(r) {
			return s[:i+1], s[i+2:], true
		}
	}
	return "", "", false
}

// selfDescription reports whether a sentence says what the product is: it
// starts with one of the names, in any case, and then "is a" or "is an".
func selfDescription(sentence string, names []string) bool {
	lower := strings.ToLower(sentence)
	for _, n := range names {
		if n == "" {
			continue
		}
		n = strings.ToLower(n)
		if strings.HasPrefix(lower, n+" is a ") || strings.HasPrefix(lower, n+" is an ") {
			return true
		}
	}
	return false
}

// cutAtWord returns s when it has at most limit characters, else its start up
// to the end of a word, with "...", in at most limit characters. A first word
// longer than that is cut inside the word, because a title is never empty.
// s has single spaces only.
func cutAtWord(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	const more = "..."
	keep := limit - len(more)
	end := keep
	if r[keep] != ' ' {
		// The cut falls inside a word: go back to the space before it.
		for end > 0 && r[end-1] != ' ' {
			end--
		}
		if end == 0 {
			end = keep
		}
	}
	head := strings.TrimRight(string(r[:end]), " ,;:.")
	return head + more
}

// skippedHosts are the hosts whose page is not the details of a flaw: the
// index pages of cve.org, osv.dev and NVD, which only repeat the record, and
// the Chromium bug tracker, which keeps security bugs closed for months
// (ruling of the stage 1 polish plan). crbug.com is the short name of the
// same tracker, which older Chromium records use.
var skippedHosts = []string{"cve.org", "osv.dev", "nvd.nist.gov", "issues.chromium.org", "bugs.chromium.org", "crbug.com"}

// flawURL returns the link of a flaw: the first reference that is not on a
// skipped host, else the first reference. The records list their references
// best first. Only an http or https link can be chosen, because the app
// opens it, and a link of another scheme in a record could open a program
// on the Mac. With no such link, it is "".
func flawURL(refs []string) string {
	first := ""
	for _, r := range refs {
		u, err := url.Parse(r)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
			continue
		}
		if first == "" {
			first = r
		}
		if !skippedHost(u.Hostname()) {
			return r
		}
	}
	return first
}

// skippedHost reports whether host is one of skippedHosts or below one, so
// that www.cve.org is skipped too.
func skippedHost(host string) bool {
	host = strings.ToLower(host)
	return slices.ContainsFunc(skippedHosts, func(h string) bool {
		return host == h || strings.HasSuffix(host, "."+h)
	})
}

// engineNames copies the engine and upstream names of finding.engines, which
// is not exported: the engine that a host browser ships, and the browser
// whose releases fix it.
var engineNames = map[string]struct{ engine, upstream string }{
	"chrome":  {"Chromium", "Chrome"},
	"firefox": {"Gecko", "Firefox"},
}

// engineNote says why an update of a host browser may not fix its engine
// findings (rulings R60 and R66): the app's engine version, the highest fix
// of the upstream browser, and the doubt that the browser_engine sentence of
// Texts also gives (doubt-means-not-sure). Flare cannot know what the maker
// has shipped, so the note tells the person how to read "up to date". It is
// empty for a thing with no engine findings, and for one whose engine
// findings have no fix, because then no newer engine would help.
func engineNote(app string, fs []finding.Finding) string {
	var engine *inventory.Component
	high := ""
	for _, f := range fs {
		c := f.Component
		if c.App == nil || c.App.HostProduct == "" {
			continue
		}
		if engine == nil {
			engine = &c
		}
		if f.Fix.Version == "" {
			continue
		}
		// A fix that cannot be compared leaves the highest in place, as
		// finding.higherFix does.
		if high == "" {
			high = f.Fix.Version
		} else if n, err := version.Compare(compareEcosystem(c), f.Fix.Version, high); err == nil && n > 0 {
			high = f.Fix.Version
		}
	}
	if engine == nil || high == "" {
		return ""
	}
	e, ok := engineNames[engine.Name]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s uses %s %s. %s has fixes up to %s. %s may already have some of these fixes, "+
		"because Flare compares its %s version only. If %s says it is up to date, it has not shipped a newer %s yet.",
		app, e.engine, engine.Version, e.upstream, high, app, e.engine, app, e.engine)
}
