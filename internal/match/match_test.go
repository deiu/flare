package match

import (
	"context"
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/testfeed"
)

// syncedDB returns an engine database that holds the seq1 test feed.
func syncedDB(t *testing.T) *edb.DB {
	t.Helper()
	dir := t.TempDir()
	feedDir := filepath.Join(dir, "feed")
	testfeed.Build(t, feedDir, filepath.Join(testfeed.Root(), "seq1"))
	src, err := feedsync.Open(feedDir)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	db, err := edb.Open(filepath.Join(dir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	need := feedsync.NeededShards([]string{"npm", "PyPI", "Go"})
	if _, err := feedsync.Sync(context.Background(), db, src, feedsync.Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}, need, t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	return db
}

// got is the part of a match that the matcher decides.
type got struct {
	Component string
	Record    string
	Conf      string
	Reasons   []string
}

func outcomes(ms []Match) []got {
	var out []got
	for _, m := range ms {
		out = append(out, got{m.Component.Name, m.Record.ID, m.Confidence, m.Reasons})
	}
	return out
}

func runMatch(t *testing.T, db *edb.DB, comps []inventory.Component) []got {
	t.Helper()
	ms, err := MatchAll(db, comps)
	if err != nil {
		t.Fatal(err)
	}
	return outcomes(ms)
}

func pkg(eco, name, version string) inventory.Component {
	return inventory.Component{Kind: inventory.KindPackage, Ecosystem: eco, Name: name, Version: version}
}

func rt(name, version, manager string) inventory.Component {
	return inventory.Component{Kind: inventory.KindRuntime, Ecosystem: feed.EcoRuntime, Name: name, Version: version, Runtime: &inventory.RuntimeInfo{Manager: manager}}
}

func macApp(product, channel, version, running string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: product, Version: version,
		App: &inventory.AppInfo{Channel: channel, RunningVersion: running},
	}
}

func TestMatchCertainAndNotSure(t *testing.T) {
	db := syncedDB(t)
	wget := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "wget", Version: "1.24.4"}

	tests := []struct {
		name  string
		comps []inventory.Component
		want  []got
	}{
		{"a version inside the range is certain", []inventory.Component{pkg("npm", "lodash", "4.17.20")},
			[]got{{"lodash", "GHSA-35jh-r3h4-6jhm", Certain, nil}}},
		{"the fixed version does not match", []inventory.Component{pkg("npm", "lodash", "4.17.21")}, nil},
		{"a Homebrew hint is not sure, and a Homebrew record is not an upstream record", []inventory.Component{wget},
			[]got{{"wget", "BREW-wget-CVE-2024-38428", NotSure, []string{"homebrew_confidence_medium"}}}},
		{"Homebrew node against the upstream record is not sure", []inventory.Component{rt("node", "20.12.0", "homebrew")},
			[]got{{"node", "NODE-CVE-2024-27980", NotSure, []string{ReasonHomebrewVsUpstream}}}},
		{"a formula against an upstream record is not sure with no manager set", []inventory.Component{
			{Kind: inventory.KindFormula, Ecosystem: feed.EcoRuntime, Name: "node", Version: "20.12.0"},
		}, []got{{"node", "NODE-CVE-2024-27980", NotSure, []string{ReasonHomebrewVsUpstream}}}},
		{"nvm node against the upstream record is certain", []inventory.Component{rt("node", "20.12.0", "nvm")},
			[]got{{"node", "NODE-CVE-2024-27980", Certain, nil}}},
		{"a cask of a self-updating app is not sure, its version may lag", []inventory.Component{
			{Kind: inventory.KindCask, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "100.0", SelfUpdates: true},
		}, []got{
			{"chrome", "CVE-2023-4863", NotSure, []string{ReasonCaskVersionMayLag}},
			{"chrome", "CVE-2024-4671", NotSure, []string{ReasonCaskVersionMayLag}},
		}},
		{"a cask of an app that does not update itself stays certain", []inventory.Component{
			{Kind: inventory.KindCask, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "100.0"},
		}, []got{
			{"chrome", "CVE-2023-4863", Certain, nil},
			{"chrome", "CVE-2024-4671", Certain, nil},
		}},
		{"Apple's Python is a vendor build", []inventory.Component{rt("python", "3.9.6", "apple")},
			[]got{{"python", "CVE-2024-6232", NotSure, []string{ReasonVendorBuild}}}},
		{"a malicious record matches like any other", []inventory.Component{pkg("npm", "evil-pkg", "1.0.1")},
			[]got{{"evil-pkg", "MAL-2024-1001", Certain, nil}}},
		{"a version that cannot be compared counts as affected and not sure", []inventory.Component{pkg("npm", "lodash", "file:../lodash")},
			[]got{{"lodash", "GHSA-35jh-r3h4-6jhm", NotSure, []string{ReasonVersionNotComparable}}}},
		{"a match in one entry wins over an entry that cannot be compared", []inventory.Component{pkg("npm", "two-entries", "1.0.0")},
			[]got{{"two-entries", "GHSA-test-2ent-ries", Certain, nil}}},
		{"an entry that cannot be compared still matches when no other entry does", []inventory.Component{pkg("npm", "two-entries", "3.0.0")},
			[]got{{"two-entries", "GHSA-test-2ent-ries", NotSure, []string{ReasonVersionNotComparable}}}},
		// The OSV converter adds no_version_range only when it drops every
		// range, so an entry that never had one reaches the engine bare.
		{"an entry with no range is not sure even without the hint", []inventory.Component{pkg("npm", "no-range", "1.0.0")},
			[]got{{"no-range", "GHSA-test-no-ra-nge", NotSure, []string{"no_version_range"}}}},
		{"a hint with no range is not sure", []inventory.Component{macApp("vscode", "", "1.87.0", "")},
			[]got{{"vscode", "CVE-2024-26156", NotSure, []string{"no_version_range"}}}},
		{"matches come in component order, then record ID", []inventory.Component{
			pkg("npm", "lodash", "4.17.20"), macApp("chrome", "stable", "100.0", ""),
		}, []got{
			{"lodash", "GHSA-35jh-r3h4-6jhm", Certain, nil},
			{"chrome", "CVE-2023-4863", Certain, nil},
			{"chrome", "CVE-2024-4671", Certain, nil},
		}},
		{"an entry of another product in the same record does not match", []inventory.Component{macApp("chrome", "stable", "130.0", "")}, nil},
		// The go line of a go.mod is the lowest Go that may build the module,
		// not the Go that builds it: the local go command, a toolchain line or
		// GOTOOLCHAIN can pick a newer one. Live layer 2 showed govulncheck
		// and osv-scanner never report stdlib from the go line.
		{"stdlib from the go line of a go.mod is not sure", []inventory.Component{{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: "1.22.1",
			Location: inventory.Location{Path: "/repo/go.mod"},
		}}, []got{{"stdlib", "GO-2024-2887", NotSure, []string{ReasonGoLineIsAFloor}}}},
		{"stdlib whose build Go is known is certain", []inventory.Component{{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: "1.22.1",
			Location: inventory.Location{Path: "/repo/go.mod"}, Dep: &inventory.DepInfo{StdlibBuild: true},
		}}, []got{{"stdlib", "GO-2024-2887", Certain, nil}}},
		{"a stdlib package from another file than go.mod stays certain", []inventory.Component{{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "stdlib", Version: "1.22.1",
			Location: inventory.Location{Path: "/repo/bin/tool"},
		}}, []got{{"stdlib", "GO-2024-2887", Certain, nil}}},
		{"the stdlib of an installed Go stays certain", []inventory.Component{{
			Kind: inventory.KindRuntime, Ecosystem: "Go", Name: "stdlib", Version: "1.22.1",
			Location: inventory.Location{Path: "/usr/local/go/VERSION"}, Runtime: &inventory.RuntimeInfo{Manager: "official"},
		}}, []got{{"stdlib", "GO-2024-2887", Certain, nil}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runMatch(t, db, tt.comps); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MatchAll =\n %+v\nwant\n %+v", got, tt.want)
			}
		})
	}
}

func TestMatchRunningVersion(t *testing.T) {
	db := syncedDB(t)
	// decided is a match with the version that decided it.
	type decided struct {
		Record  string
		Version string
		Conf    string
		Reasons []string
	}
	tests := []struct {
		name string
		comp inventory.Component
		want []decided
	}{
		{"a lower running version inside the range matches with that version", macApp("chrome", "stable", "125.0", "120.0"),
			[]decided{{"CVE-2024-4671", "120.0", Certain, nil}}},
		{"a higher running version outside the range keeps the match of the version on disk", macApp("chrome", "stable", "120.0", "125.0"),
			[]decided{{"CVE-2024-4671", "120.0", Certain, nil}}},
		{"a running version before the range keeps the match of the version on disk", macApp("docker-desktop", "", "125.0", "119.0"),
			[]decided{{"CVE-2024-99002", "125.0", Certain, nil}}},
		{"when both versions match, the running version decides", macApp("docker-desktop", "", "125.0", "121.0"),
			[]decided{{"CVE-2024-99002", "121.0", Certain, nil}}},
		{"a running version that cannot be compared is affected and not sure", macApp("docker-desktop", "", "127.0", "abc"),
			[]decided{{"CVE-2024-99002", "abc", NotSure, []string{ReasonVersionNotComparable}}}},
		{"a proven match on disk wins over a running version that cannot be compared", macApp("docker-desktop", "", "125.0", "abc"),
			[]decided{{"CVE-2024-99002", "125.0", Certain, nil}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ms, err := MatchAll(db, []inventory.Component{tt.comp})
			if err != nil {
				t.Fatal(err)
			}
			var got []decided
			for _, m := range ms {
				got = append(got, decided{m.Record.ID, m.Version, m.Confidence, m.Reasons})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MatchAll = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMatchAllRefusesAComponentWithNoEcosystem(t *testing.T) {
	db := syncedDB(t)
	base := inventory.Component{Kind: inventory.KindBaseImage, Name: "debian", Version: "12", SourceID: "debian:12"}
	if ms, err := MatchAll(db, []inventory.Component{base}); err != nil || len(ms) != 0 {
		t.Errorf("MatchAll(base image) = %+v, %v; want no match and no error", ms, err)
	}
	if _, err := MatchAll(db, []inventory.Component{base, pkg("", "lodash", "4.17.20")}); !errors.Is(err, ErrNoEcosystem) {
		t.Errorf("MatchAll(package with no ecosystem) error = %v, want ErrNoEcosystem", err)
	}
}

func TestMatchFirefoxExactWithChannel(t *testing.T) {
	db := syncedDB(t)
	products, ecos := mappingOf(t, db)
	tests := []struct {
		name string
		comp inventory.Component
		want []got
	}{
		{"release channel is certain", app("org.mozilla.firefox", "release", "125.0", "/Applications/Firefox.app"),
			[]got{{"firefox", "CVE-2024-4367", Certain, nil}}},
		{"esr channel is certain against the ESR record", app("org.mozilla.firefox", "esr", "115.10", "/Applications/Firefox.app"),
			[]got{{"firefox-esr", "CVE-2024-4777", Certain, nil}}},
		{"unknown channel is not sure", app("org.mozilla.firefox", "", "125.0", "/Applications/Firefox.app"),
			[]got{{"firefox", "CVE-2024-4367", NotSure, []string{"mapping_not_exact"}}}},
		// A beta build is neither the release nor the ESR product, so the
		// channel does not pick the product the record names.
		{"beta channel is not sure", app("org.mozilla.firefox", "beta", "125.0", "/Applications/Firefox.app"),
			[]got{{"firefox", "CVE-2024-4367", NotSure, []string{"mapping_not_exact"}}}},
		{"a cask has no channel and is not sure, and its version may lag", cask("firefox", "125.0"),
			[]got{{"firefox", "CVE-2024-4367", NotSure, []string{"mapping_not_exact", ReasonCaskVersionMayLag}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			comps, _ := Resolve(products, ecos, nil, []inventory.Component{tt.comp})
			if got := runMatch(t, db, comps); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MatchAll = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMatchChromeExtended(t *testing.T) {
	db := syncedDB(t)
	tests := []struct {
		name    string
		channel string
		want    []got
	}{
		{"extended stable is not sure", "extended", []got{{"chrome", "CVE-2024-4671", NotSure, []string{"chrome_channel_extended"}}}},
		{"beta is not sure", "beta", []got{{"chrome", "CVE-2024-4671", NotSure, []string{"chrome_channel_beta"}}}},
		{"stable is certain", "stable", []got{{"chrome", "CVE-2024-4671", Certain, nil}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runMatch(t, db, []inventory.Component{macApp("chrome", tt.channel, "120.0", "")}); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MatchAll = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMatchPyPINormalized(t *testing.T) {
	db := syncedDB(t)
	want := []got{{"Foo_Bar", "PYSEC-2024-9001", Certain, nil}}
	if got := runMatch(t, db, []inventory.Component{pkg("PyPI", "Foo_Bar", "1.0.0")}); !reflect.DeepEqual(got, want) {
		t.Errorf("MatchAll = %+v, want %+v", got, want)
	}
}

func TestEngineComponentIsNotSureAndKeyedByTheHostApp(t *testing.T) {
	db := syncedDB(t)
	products, ecos := mappingOf(t, db)
	products = withEngines(products)
	arc := appWithEngine("company.thebrowser.Browser", "1.167.1", "/Applications/Arc.app", feed.EngineChromium, "120.0")
	chrome := appWithEngine("com.google.Chrome", "120.0", "/Applications/Google Chrome.app", feed.EngineChromium, "120.0")
	chrome.App.Channel = "stable"

	alone, _ := Resolve(products, ecos, nil, []inventory.Component{chrome})
	both, _ := Resolve(products, ecos, nil, []inventory.Component{arc, chrome})
	ms, err := MatchAll(db, both)
	if err != nil {
		t.Fatal(err)
	}
	var viaArc, viaChrome []Match
	for _, m := range ms {
		switch m.Component.Location.Path {
		case "/Applications/Arc.app":
			viaArc = append(viaArc, m)
		case "/Applications/Google Chrome.app":
			viaChrome = append(viaChrome, m)
		}
	}
	if len(viaArc) == 0 {
		t.Fatal("the Chromium of Arc matched no Chrome record")
	}
	for _, m := range viaArc {
		if m.Confidence != NotSure || !reflect.DeepEqual(m.Reasons, []string{ReasonBrowserEngine}) {
			t.Errorf("%s through Arc: %s %v, want not_sure with only %s", m.Record.ID, m.Confidence, m.Reasons, ReasonBrowserEngine)
		}
		if m.Component.App.HostProduct != "arc" {
			t.Errorf("the finding must name its host app, got %q", m.Component.App.HostProduct)
		}
	}
	// The real Chrome of the same scan matches as before, with no doubt added.
	want, err := MatchAll(db, alone)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(outcomes(viaChrome), outcomes(want)) || len(want) == 0 {
		t.Errorf("Chrome findings changed: %+v, want %+v", outcomes(viaChrome), outcomes(want))
	}
	for _, g := range outcomes(viaChrome) {
		if g.Conf != Certain {
			t.Errorf("a real Chrome 120.0 must stay certain, got %+v", g)
		}
	}
}

func TestAMappedFormulaIsNotSure(t *testing.T) {
	db := syncedDB(t)
	_, ecos := mappingOf(t, db)
	// The test feed has records for the product chrome only, so a formula is
	// mapped to it for the test.
	products := []feed.Product{{ID: "chrome", Kind: "formula", Formulas: []string{"chrome-brew"}}}
	f := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "chrome-brew", SourceID: "chrome-brew", Version: "120.0_1"}
	comps, _ := Resolve(products, ecos, nil, []inventory.Component{f})
	want := []got{{"chrome", "CVE-2024-4671", NotSure, []string{ReasonHomebrewVsUpstream}}}
	if got := runMatch(t, db, comps); !reflect.DeepEqual(got, want) {
		t.Errorf("MatchAll = %+v, want %+v", got, want)
	}
}

// TestMatchRecordReadsTheNumericPartBeforeALetterSuffix holds the three
// records of the live check (C1): openssl 3.6.4 and CVE-2026-28387, whose
// 1.1.1 line ends at a letter release, Zen 1.14.11b below a fix of 1.19.9b,
// and a 1.1.1 letter release that only the suffix can place.
func TestMatchRecordReadsASuffixOnTheLastPart(t *testing.T) {
	openssl := feed.Record{ID: "CVE-2026-28387", Affected: []feed.Affected{{
		Ecosystem: feed.EcoMacApp, Package: "openssl", Ranges: []feed.Range{
			rng("SEMVER", intro("3.6.0"), fixed("3.6.2")),
			rng("SEMVER", intro("3.5.0"), fixed("3.5.6")),
			rng("SEMVER", intro("3.4.0"), fixed("3.4.5")),
			rng("SEMVER", intro("3.3.0"), fixed("3.3.7")),
			rng("SEMVER", intro("3.0.0"), fixed("3.0.20")),
			rng("ECOSYSTEM", intro("1.1.1"), fixed("1.1.1zg")),
		},
	}}}
	zen := feed.Record{ID: "CVE-2026-41431", Affected: []feed.Affected{{
		Ecosystem: feed.EcoMacApp, Package: "zen", Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("1.19.9b"))},
	}}}
	// A whole pre-release word is below its release, so a fix in a beta
	// holds for the release (CVE-2026-123014 of iTerm2).
	iterm := feed.Record{ID: "CVE-2026-123014", Affected: []feed.Affected{{
		Ecosystem: feed.EcoMacApp, Package: "iterm2", Ranges: []feed.Range{rng("ECOSYSTEM", intro("0"), fixed("3.7.7beta2"))},
	}}}
	itermApp := func(v string) inventory.Component {
		return inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "iterm2", Version: v}
	}
	formula := func(v string) inventory.Component {
		return inventory.Component{Kind: inventory.KindFormula, Ecosystem: feed.EcoMacApp, Name: "openssl", Version: v}
	}
	app := inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "zen", Version: "1.14.11b"}
	tests := []struct {
		name        string
		comp        inventory.Component
		rec         feed.Record
		wantMatch   bool
		wantReasons []string
	}{
		{"openssl 3.6.4 is outside every range", formula("3.6.4"), openssl, false, nil},
		{"Zen 1.14.11b is below the fix 1.19.9b", app, zen, true, nil},
		{"openssl 1.1.1za stays not comparable", formula("1.1.1za"), openssl, true,
			[]string{ReasonVersionNotComparable, ReasonHomebrewVsUpstream}},
		{"iTerm2 3.7.7 is above the fix 3.7.7beta2", itermApp("3.7.7"), iterm, false, nil},
		{"iTerm2 3.7.6 is below the fix 3.7.7beta2", itermApp("3.7.6"), iterm, true, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, ok, err := matchRecord(tc.comp, tc.rec)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.wantMatch {
				t.Fatalf("match = %v (%v), want %v", ok, m.Reasons, tc.wantMatch)
			}
			if ok && !slices.Equal(m.Reasons, tc.wantReasons) {
				t.Errorf("reasons = %v, want %v", m.Reasons, tc.wantReasons)
			}
		})
	}
}

// TestMatchRecordWithAnInvertedRange holds the Cursor record of the agent dry
// run (M2): "introduced 1.17, fixed 1.3". An inverted pair proves nothing,
// so the record is a doubt unless something else in it proves a hit, and
// its fixed version is never offered as a fix (rulings R430, R431 and R470).
func TestMatchRecordWithAnInvertedRange(t *testing.T) {
	entry := func(fixes []string, ranges ...feed.Range) feed.Affected {
		return feed.Affected{
			Ecosystem: feed.EcoMacApp, Package: "cursor", Ranges: ranges,
			Action: feed.Action{Type: feed.ActionUpdateApp, FixedVersions: fixes},
		}
	}
	record := func(entries ...feed.Affected) feed.Record {
		return feed.Record{ID: "CVE-2026-0001", Affected: entries}
	}
	cursor := func(v string) inventory.Component {
		return inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "cursor", Version: v}
	}
	inverted := rng("ECOSYSTEM", intro("1.17"), fixed("1.3"))
	tests := []struct {
		name        string
		comp        inventory.Component
		rec         feed.Record
		wantMatch   bool
		wantConf    string
		wantReasons []string
		wantFixes   []string
	}{
		{"the Cursor record is a doubt with the reason range_inverted", cursor("3.29.9"),
			record(entry([]string{"1.3"}, inverted)),
			true, NotSure, []string{ReasonRangeInverted}, []string{}},
		{"the fixed version of an inverted range is not a fix above the installed version", cursor("1.0"),
			record(entry([]string{"1.3"}, inverted)),
			true, NotSure, []string{ReasonRangeInverted}, []string{}},
		{"a range that misses beside an inverted range leaves a doubt", cursor("3.29.9"),
			record(entry([]string{"1.3", "1.0"}, inverted, rng("ECOSYSTEM", intro("0"), fixed("1.0")))),
			true, NotSure, []string{ReasonRangeInverted}, []string{"1.0"}},
		{"a range that hits decides beside an inverted range, with its own fix only", cursor("3.29.9"),
			record(entry([]string{"1.3", "3.30"}, inverted, rng("ECOSYSTEM", intro("3.0"), fixed("3.30")))),
			true, Certain, nil, []string{"3.30"}},
		{"a fixed version that a usable range also has stays a fix", cursor("1.2"),
			record(entry([]string{"1.5"}, rng("ECOSYSTEM", intro("2.0"), fixed("1.5")), rng("ECOSYSTEM", intro("1.0"), fixed("1.5")))),
			true, Certain, nil, []string{"1.5"}},
		{"an entry that misses beside an entry with only an inverted range leaves a doubt", cursor("3.29.9"),
			record(entry([]string{"1.3"}, inverted), entry([]string{"1.0"}, rng("ECOSYSTEM", intro("0"), fixed("1.0")))),
			true, NotSure, []string{ReasonRangeInverted}, []string{}},
		{"a well-ordered pair of a range with an inverted pair proves a hit, with its own fix only", cursor("1.2"),
			record(entry([]string{"1.5", "1.9", "3.1"},
				rng("ECOSYSTEM", intro("1.0"), fixed("1.5"), intro("2.0"), fixed("1.9")),
				rng("ECOSYSTEM", intro("3.0"), fixed("3.1")))),
			true, Certain, nil, []string{"1.5", "3.1"}},
		{"an entry that cannot be compared names its reason beside an inverted entry", cursor("3.29.9"),
			record(entry([]string{"1.3"}, inverted), entry(nil, rng("ECOSYSTEM", intro("x")))),
			true, NotSure, []string{ReasonVersionNotComparable}, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, ok, err := matchRecord(tc.comp, tc.rec)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.wantMatch {
				t.Fatalf("match = %v (%v), want %v", ok, m.Reasons, tc.wantMatch)
			}
			if !ok {
				return
			}
			if m.Confidence != tc.wantConf || !slices.Equal(m.Reasons, tc.wantReasons) {
				t.Errorf("confidence, reasons = %s %v, want %s %v", m.Confidence, m.Reasons, tc.wantConf, tc.wantReasons)
			}
			if got := append([]string{}, m.Affected.Action.FixedVersions...); !slices.Equal(got, tc.wantFixes) {
				t.Errorf("fixed versions = %v, want %v", got, tc.wantFixes)
			}
		})
	}
}
