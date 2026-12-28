package things

import (
	"maps"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func epss(v float64) func(*finding.Finding) {
	return func(f *finding.Finding) { f.EPSS = v }
}

func appleNote(f *finding.Finding) { f.AppleExploited = true }

func flawIDs(fl []Flaw) []string {
	out := []string{}
	for _, f := range fl {
		out = append(out, f.ID)
	}
	return out
}

// TestTheFlawListPutsExploitedFirstThenLevelThenLikelyThenEPSS checks the
// order of the flaw list: used in real attacks first, then the level, then
// likely to be used soon, then EPSS from high to low, then the ID. The order
// must not depend on the order of the findings.
func TestTheFlawListPutsExploitedFirstThenLevelThenLikelyThenEPSS(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	fs := []finding.Finding{
		fnd(zed, "CVE-2026-1001", feed.SeverityLow, kev),
		fnd(zed, "CVE-2026-1002", feed.SeverityMedium, appleNote),
		fnd(zed, "CVE-2026-1003", feed.SeverityCritical),
		fnd(zed, "CVE-2026-1004", feed.SeverityHigh, epss(0.30)),
		fnd(zed, "CVE-2026-1005", feed.SeverityHigh, epss(0.05)),
		fnd(zed, "CVE-2026-1006", feed.SeverityHigh, epss(0.08)),
		fnd(zed, "CVE-2026-1007", feed.SeverityHigh, epss(0.05)),
		fnd(zed, "CVE-2026-1008", feed.SeverityUnknown, epss(0.90)),
		fnd(zed, "CVE-2026-1009", feed.SeverityMedium, epss(0.12)),
	}
	want := []string{
		"CVE-2026-1002", // exploited, medium
		"CVE-2026-1001", // exploited, low
		"CVE-2026-1003", // critical
		"CVE-2026-1004", // high, likely
		"CVE-2026-1006", // high, EPSS 0.08
		"CVE-2026-1005", // high, EPSS 0.05, the lower ID
		"CVE-2026-1007", // high, EPSS 0.05
		"CVE-2026-1009", // medium, likely
		"CVE-2026-1008", // unknown, although its EPSS is the highest
	}
	// Build sorts the findings by key before flawList sees them, so the
	// list is given both orders here directly: the ID must break the tie.
	reversed := slices.Clone(fs)
	slices.Reverse(reversed)
	for _, in := range [][]finding.Finding{fs, reversed} {
		got, _ := flawList(in, "Zed")
		if !slices.Equal(flawIDs(got), want) {
			t.Errorf("flaw order = %q, want %q", flawIDs(got), want)
		}
	}
}

// TestAFlawTitleDropsOnlyAProductSelfDescription checks the title rule: a
// first sentence that says what the product is goes, when another sentence
// follows; any other first sentence stays; a long title is cut at a word; an
// empty summary says so. The title is the contract here, because the app
// shows it as written.
func TestAFlawTitleDropsOnlyAProductSelfDescription(t *testing.T) {
	long := "Heap buffer overflow in the WebGPU implementation allowed a remote attacker who had compromised the renderer process to potentially perform a sandbox breakout via a crafted HTML page."
	tests := []struct {
		name    string
		summary string
		names   []string
		want    string
	}{
		{"the Cursor self-description goes",
			"Cursor is a code editor built for programming with AI. In versions 1.3 and below, a crafted prompt can run commands.",
			[]string{"Cursor", "cursor"},
			"In versions 1.3 and below, a crafted prompt can run commands."},
		{"a name with an article goes too",
			"Lodash is an open source utility library. Versions before 4.17.21 allow command injection.",
			[]string{"app", "lodash"},
			"Versions before 4.17.21 allow command injection."},
		{"a Chromium sentence stays whole",
			"Inappropriate implementation in V8 in Google Chrome prior to 155.0.8059.84 allowed a remote attacker to run code via a crafted HTML page.",
			[]string{"Arc", "chrome", "arc"},
			"Inappropriate implementation in V8 in Google Chrome prior to 155.0.8059.84 allowed a remote attacker to run code via a crafted HTML page."},
		{"a first sentence that does not start with the name stays",
			"A crafted page is able to read memory. Chrome fixed it in 155.",
			[]string{"chrome"},
			"A crafted page is able to read memory. Chrome fixed it in 155."},
		{"a self-description with no other sentence stays",
			"Cursor is a code editor built for programming with AI.",
			[]string{"cursor"},
			"Cursor is a code editor built for programming with AI."},
		{"the name followed by other words stays",
			"Cursor is vulnerable to prompt injection. Update to 1.4.",
			[]string{"cursor"},
			"Cursor is vulnerable to prompt injection. Update to 1.4."},
		{"a long one is cut at a word",
			long, []string{"chrome"},
			"Heap buffer overflow in the WebGPU implementation allowed a remote attacker who had compromised the renderer process to potentially perform a sandbox..."},
		{"an empty one", "", []string{"chrome"}, "No description in the record"},
		{"a blank one", " \n\t ", []string{"chrome"}, "No description in the record"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := flawTitle(tt.summary, tt.names)
			if got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
			if n := len([]rune(got)); n > 160 {
				t.Errorf("title has %d characters, want at most 160", n)
			}
		})
	}
}

// TestAFlawLinksToTheFirstPageWithDetails checks the link rule: the first
// reference that is not an index page or a closed bug tracker, else the
// first reference. Only a web link can be chosen, because the app opens it.
func TestAFlawLinksToTheFirstPageWithDetails(t *testing.T) {
	const (
		cve      = "https://www.cve.org/CVERecord?id=CVE-2026-1"
		ghsa     = "https://github.com/cursor/cursor/security/advisories/GHSA-abcd-1234-wxyz"
		blog     = "https://chromereleases.googleblog.com/2026/10/stable-channel-update-for-desktop.html"
		tracker  = "https://issues.chromium.org/issues/123456"
		osvPage  = "https://osv.dev/vulnerability/GHSA-abcd-1234-wxyz"
		nvdPage  = "https://nvd.nist.gov/vuln/detail/CVE-2026-1"
		advisory = "https://www.openwall.com/lists/oss-security/2026/10/01/1"
	)
	tests := []struct {
		name string
		refs []string
		want string
	}{
		{"cve.org first, then a GHSA advisory", []string{cve, ghsa}, ghsa},
		{"a Chromium record gives the release blog, not the bug tracker", []string{cve, blog, tracker}, blog},
		{"a tracker before the blog is still skipped", []string{tracker, blog}, blog},
		{"osv.dev and NVD are index pages", []string{osvPage, nvdPage, advisory}, advisory},
		{"only cve.org gives cve.org", []string{cve}, cve},
		{"only index pages give the first", []string{nvdPage, cve}, nvdPage},
		{"a reference that is not a web link is never chosen", []string{"ftp://ftp.example.org/advisory.txt", "vscode://file/etc/hosts", "javascript:alert(1)", cve}, cve},
		{"no reference gives no link", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := flawURL(tt.refs); got != tt.want {
				t.Errorf("link = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestTheFlawCountsCountEachFlawOnce checks the counts of the detail view: a
// flaw counts once by its strongest level, however many findings it has;
// exploited and likely never overlap; EPSS 0.10 is likely and 0.0999 is not.
func TestTheFlawCountsCountEachFlawOnce(t *testing.T) {
	const repo = "/r/app"
	fs := []finding.Finding{
		fnd(pkg(repo, "lodash"), "CVE-2026-2001", feed.SeverityCritical, kev),
		fnd(pkg(repo, "minimist"), "CVE-2026-2002", feed.SeverityHigh, epss(0.5)),
		// The high finding is not sure, so it is at tier top and more urgent
		// than the critical one of a dev dependency at tier list; the flaw
		// is still critical.
		fnd(pkg(repo, "lodash"), "CVE-2026-2003", feed.SeverityHigh, notSure),
		fnd(devPkg(repo, "minimist"), "CVE-2026-2003", feed.SeverityCritical),
		fnd(pkg(repo, "qs"), "CVE-2026-2004", feed.SeverityMedium, appleNote),
		fnd(pkg(repo, "qs"), "CVE-2026-2005", feed.SeverityMedium, epss(0.10)),
		fnd(pkg(repo, "qs"), "CVE-2026-2006", feed.SeverityMedium, epss(0.0999)),
		fnd(pkg(repo, "qs"), "CVE-2026-2007", feed.SeverityLow, kev),
		fnd(pkg(repo, "ws"), "CVE-2026-2008", feed.SeverityHigh, kev, epss(0.4)),
		fnd(pkg(repo, "ws"), "CVE-2026-2009", feed.SeverityUnknown),
	}
	got := Build(fs)
	if len(got) != 1 {
		t.Fatalf("things = %q, want one repo thing", ids(got))
	}
	th := got[0]
	want := FlawCounts{Exploited: 4, Likely: 2, Critical: 2, High: 2, Medium: 3, Low: 1, Unknown: 1}
	if th.Counts != want {
		t.Errorf("counts = %+v, want %+v", th.Counts, want)
	}
	// The detail view and the list row must never disagree.
	if len(th.FlawList) != th.Flaws || th.Counts.Critical != th.Critical {
		t.Errorf("flaw list %d and critical %d, want the flaws %d and critical %d of the thing",
			len(th.FlawList), th.Counts.Critical, th.Flaws, th.Critical)
	}
}

// TestAFlawInTheKEVListLinksToTheCISACatalog checks the fields of a flaw
// from the findings: the KEV list gives the catalog link, and a vendor note
// marks the flaw as used in real attacks with no catalog link, because the
// flaw is not in the catalog.
func TestAFlawInTheKEVListLinksToTheCISACatalog(t *testing.T) {
	cursor := app("/Applications/Cursor.app", "1.3")
	inKEV := fnd(cursor, "CVE-2026-3001", feed.SeverityCritical, kev, fix("1.4"), func(f *finding.Finding) {
		f.Summary = "Cursor is a code editor built for programming with AI. In versions 1.3 and below, a crafted prompt can run commands."
		f.Proof = []string{
			"https://www.cve.org/CVERecord?id=CVE-2026-3001",
			"https://github.com/cursor/cursor/security/advisories/GHSA-abcd-1234-wxyz",
		}
	})
	noted := fnd(cursor, "CVE-2026-3002", feed.SeverityHigh, appleNote, fix("1.4"), func(f *finding.Finding) {
		f.Summary = "A crafted file can crash the editor."
		f.Proof = []string{"https://support.apple.com/en-us/100100"}
	})
	got := Build([]finding.Finding{noted, inKEV})
	if len(got) != 1 {
		t.Fatalf("things = %q, want one", ids(got))
	}
	want := []Flaw{
		{
			ID: "CVE-2026-3001", Title: "In versions 1.3 and below, a crafted prompt can run commands.",
			Level: feed.SeverityCritical, Exploited: true, Fixed: "1.4",
			URL:       "https://github.com/cursor/cursor/security/advisories/GHSA-abcd-1234-wxyz",
			AttackURL: "https://www.cisa.gov/known-exploited-vulnerabilities-catalog?search_api_fulltext=CVE-2026-3001",
		},
		{
			ID: "CVE-2026-3002", Title: "A crafted file can crash the editor.",
			Level: feed.SeverityHigh, Exploited: true, Fixed: "1.4",
			URL: "https://support.apple.com/en-us/100100",
		},
	}
	if !slices.Equal(got[0].FlawList, want) {
		t.Errorf("flaws = %+v, want %+v", got[0].FlawList, want)
	}
}

// TestTheNoteOfAHostBrowserNamesItsEngineAndTheHighestUpstreamFix checks the
// note of a thing with engine findings of a host browser (ruling R60): the
// engine version, the highest upstream fix by version and not by text, and
// the doubt that the app may already have the fixes (doubt-means-not-sure).
// Every other thing has no note.
func TestTheNoteOfAHostBrowserNamesItsEngineAndTheHighestUpstreamFix(t *testing.T) {
	engine := func(path, name, host, version string) inventory.Component {
		c := engineOf(path, host)
		c.Name, c.Version = name, version
		return c
	}
	be := func(f *finding.Finding) { f.Reasons = []string{match.ReasonBrowserEngine} }
	arc := engine("/Applications/Arc.app", "chrome", "arc", "155.0.8059.80")
	zen := engine("/Applications/Zen.app", "firefox", "zen", "140.0")
	chrome := app("/Applications/Google Chrome.app", "155.0.8059.80")
	chrome.Name = "chrome"
	tests := []struct {
		name string
		fs   []finding.Finding
		want string
	}{
		{"Arc with two Chrome fixes", []finding.Finding{
			fnd(arc, "CVE-2026-4001", feed.SeverityHigh, notSure, be, fix("155.0.8059.84")),
			fnd(arc, "CVE-2026-4002", feed.SeverityHigh, notSure, be, fix("157.0.8103.38")),
			fnd(app("/Applications/Arc.app", "1.169.0"), "CVE-2026-4003", feed.SeverityHigh, fix("1.170.0")),
		}, "Arc uses Chromium 155.0.8059.80. Chrome has fixes up to 157.0.8103.38. Arc may already have some of these fixes, " +
			"because Flare compares its Chromium version only. If Arc says it is up to date, it has not shipped a newer Chromium yet."},
		{"a fix whose last number sorts wrong as text", []finding.Finding{
			fnd(arc, "CVE-2026-4001", feed.SeverityHigh, notSure, be, fix("155.0.8059.84")),
			fnd(arc, "CVE-2026-4002", feed.SeverityHigh, notSure, be, fix("155.0.8059.100")),
		}, "Arc uses Chromium 155.0.8059.80. Chrome has fixes up to 155.0.8059.100. Arc may already have some of these fixes, " +
			"because Flare compares its Chromium version only. If Arc says it is up to date, it has not shipped a newer Chromium yet."},
		{"Zen and Gecko", []finding.Finding{
			fnd(zen, "CVE-2026-4004", feed.SeverityHigh, notSure, be, fix("141.0")),
		}, "Zen uses Gecko 140.0. Firefox has fixes up to 141.0. Zen may already have some of these fixes, " +
			"because Flare compares its Gecko version only. If Zen says it is up to date, it has not shipped a newer Gecko yet."},
		{"an engine with no fix has no note", []finding.Finding{
			fnd(arc, "CVE-2026-4005", feed.SeverityHigh, notSure, be, action(finding.ActionRemoveOrMitigate)),
		}, ""},
		{"Chrome itself has no note", []finding.Finding{
			fnd(chrome, "CVE-2026-4006", feed.SeverityHigh, fix("157.0.8103.38")),
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			if got[0].Note != tt.want {
				t.Errorf("note = %q, want %q", got[0].Note, tt.want)
			}
		})
	}
}

// TestAnEngineFlawNamesTheBrowserOfItsFix checks that a host browser thing,
// which holds the app's own flaws next to its engine flaws (ruling R60),
// names the browser of each engine fix and nothing for its own fixes, so the
// app does not call an Arc version a Chrome version.
func TestAnEngineFlawNamesTheBrowserOfItsFix(t *testing.T) {
	arcEngine := engineOf("/Applications/Arc.app", "arc")
	zenEngine := engineOf("/Applications/Zen.app", "zen")
	zenEngine.Name = "firefox"
	tests := []struct {
		name string
		fs   []finding.Finding
		want map[string]string
	}{
		{"Arc with its own flaw and a Chromium flaw", []finding.Finding{
			fnd(arcEngine, "CVE-2026-5001", feed.SeverityHigh, notSure, fix("157.0.8103.38")),
			fnd(app("/Applications/Arc.app", "1.169.0"), "CVE-2026-5002", feed.SeverityHigh, fix("1.170.0")),
		}, map[string]string{"CVE-2026-5001": "Chrome", "CVE-2026-5002": ""}},
		{"Zen with a Gecko flaw", []finding.Finding{
			fnd(zenEngine, "CVE-2026-5003", feed.SeverityHigh, notSure, fix("141.0")),
		}, map[string]string{"CVE-2026-5003": "Firefox"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.fs)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			for _, f := range got[0].FlawList {
				want, ok := tt.want[f.ID]
				if !ok {
					t.Errorf("unexpected flaw %s", f.ID)
				}
				if f.FixedIn != want {
					t.Errorf("%s fixed_in = %q, want %q", f.ID, f.FixedIn, want)
				}
			}
			if len(got[0].FlawList) != len(tt.want) {
				t.Errorf("flaws = %q, want %d", flawIDs(got[0].FlawList), len(tt.want))
			}
		})
	}
}

// TestAMaliciousPackageFlawIsMarkedMalicious checks that a flaw row of a
// malicious package says so, because it has no fixed version and the app
// would otherwise read it as "no fix yet" next to an action that says to
// remove the package.
func TestAMaliciousPackageFlawIsMarkedMalicious(t *testing.T) {
	repo := inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: "evil-pkg", Version: "1.0.0",
		Location: inventory.Location{Path: "/tmp/web/package-lock.json"},
	}
	got := Build([]finding.Finding{
		fnd(repo, "MAL-2026-1", feed.SeverityCritical, malicious),
		fnd(inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: "left-pad", Version: "1.0.0",
			Location: inventory.Location{Path: "/tmp/web/package-lock.json"},
		}, "CVE-2026-7001", feed.SeverityHigh, fix("1.1.0")),
	})
	want := map[string]bool{"MAL-2026-1": true, "CVE-2026-7001": false}
	seen := 0
	for _, th := range got {
		for _, f := range th.FlawList {
			seen++
			if f.Malicious != want[f.ID] {
				t.Errorf("%s malicious = %v, want %v", f.ID, f.Malicious, want[f.ID])
			}
		}
	}
	if seen != len(want) {
		t.Errorf("flaws = %d, want %d", seen, len(want))
	}
}

func TestAFlawIsNotSureOnlyWhenNoFindingOfItIsCertain(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	other := app("/Applications/Zed Preview.app", "1")
	got, _ := flawList([]finding.Finding{
		fnd(zed, "CVE-2026-1", feed.SeverityHigh, notSure),
		fnd(other, "CVE-2026-1", feed.SeverityHigh),
		fnd(zed, "CVE-2026-2", feed.SeverityHigh, notSure),
	}, "Zed")
	notSureOf := map[string]bool{}
	for _, f := range got {
		notSureOf[f.ID] = f.NotSure
	}
	want := map[string]bool{"CVE-2026-1": false, "CVE-2026-2": true}
	if !maps.Equal(notSureOf, want) {
		t.Errorf("not_sure by flaw = %v, want %v", notSureOf, want)
	}
}

// TestAFlawWithAnUnknownFixSetsFixUnknown checks ruling R450: an unknown fix
// leaves Fixed empty just like a proven no-fix, so Flaw.FixUnknown tells the
// app not to call it "no fix yet".
func TestAFlawWithAnUnknownFixSetsFixUnknown(t *testing.T) {
	zed := app("/Applications/Zed.app", "1")
	unknownFix := func(f *finding.Finding) {
		f.Fix = match.Fix{Unknown: true, LastAffected: "1.0"}
	}
	noFix := func(f *finding.Finding) {
		f.Fix = match.Fix{NoFix: true}
	}
	got, _ := flawList([]finding.Finding{
		fnd(zed, "CVE-2026-1", feed.SeverityMedium, unknownFix),
		fnd(zed, "CVE-2026-2", feed.SeverityMedium, noFix),
		fnd(zed, "CVE-2026-3", feed.SeverityMedium, fix("2.0")),
	}, "Zed")
	fixUnknownOf := map[string]bool{}
	for _, f := range got {
		fixUnknownOf[f.ID] = f.FixUnknown
	}
	want := map[string]bool{"CVE-2026-1": true, "CVE-2026-2": false, "CVE-2026-3": false}
	if !maps.Equal(fixUnknownOf, want) {
		t.Errorf("fix_unknown by flaw = %v, want %v", fixUnknownOf, want)
	}
}
