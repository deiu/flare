package finding

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

var now = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

func npmComp(name, version string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindPackage, Ecosystem: "npm", Name: name, Version: version,
		Location: inventory.Location{Path: "/code/app", Repo: "/code/app"},
		Dep:      &inventory.DepInfo{LockFile: "/code/app/package-lock.json", Direct: true, DirectKnown: true},
	}
}

func npmMatch(c inventory.Component, id string, fixed ...string) match.Match {
	return match.Match{
		Component: c,
		Record: feed.Record{
			ID: id, Kind: feed.KindVuln, Severity: feed.Severity{Level: feed.SeverityHigh},
			Refs: []string{"https://example.test/" + id},
		},
		Affected: feed.Affected{
			Ecosystem: c.Ecosystem, Package: c.Name,
			Action: feed.Action{Type: ActionBumpDependency, FixedVersions: fixed},
		},
		Version:    c.Version,
		Confidence: match.Certain,
	}
}

func TestKeyStable(t *testing.T) {
	c := npmComp("lodash", "4.17.0")
	k := Key(c, "vuln", "CVE-2026-0001")

	if k != Key(c, "vuln", "CVE-2026-0001") {
		t.Error("same inputs gave two keys")
	}
	if k != "vuln|npm|lodash|/code/app:package-lock.json|4.17.0|CVE-2026-0001" {
		t.Errorf("key = %q", k)
	}
	c2 := c
	c2.Version = "4.17.1"
	if k == Key(c2, "vuln", "CVE-2026-0001") {
		t.Error("another version gave the same key")
	}

	img := inventory.Component{
		Kind: inventory.KindBaseImage, Ecosystem: "Debian:12", Name: "debian", Version: "12",
		Location: inventory.Location{ImageDigest: "sha256:abc", ImageRef: "app:1"},
	}
	if got, want := Key(img, KindEOL, EOLID("debian", "12")), "eol|Debian:12|debian|sha256:abc|12|eol:debian:12"; got != want {
		t.Errorf("eol key = %q, want %q", got, want)
	}
}

func TestBuildMergesCertainWins(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "node", Version: "20.0.0",
		Location: inventory.Location{Path: "/opt/homebrew/Cellar/node/20.0.0"},
	}
	brew := match.Match{
		Component: c,
		Record:    feed.Record{ID: "BREW-1", Aliases: []string{"CVE-2026-0009"}, Kind: feed.KindVuln, Refs: []string{"https://a"}},
		Affected:  feed.Affected{Action: feed.Action{Type: ActionBrewUpgrade, FixedVersions: []string{"20.1.0"}}},
		Version:   "20.0.0", Confidence: match.NotSure, Reasons: []string{"homebrew_vs_upstream"},
	}
	rt := match.Match{
		Component: c,
		Record:    feed.Record{ID: "CVE-2026-0009", Kind: feed.KindVuln, Refs: []string{"https://b", "https://a"}},
		Affected:  feed.Affected{Action: feed.Action{Type: ActionBrewUpgrade, FixedVersions: []string{"20.1.0"}}},
		Version:   "20.0.0", Confidence: match.Certain,
	}

	// The result must not depend on which match comes first.
	for _, ms := range [][]match.Match{{brew, rt}, {rt, brew}} {
		got := Build(ms, nil, now)
		if len(got) != 1 {
			t.Fatalf("got %d findings, want 1", len(got))
		}
		f := got[0]
		if f.Confidence != match.Certain || len(f.Reasons) != 0 {
			t.Errorf("confidence = %q reasons = %v, want certain with none", f.Confidence, f.Reasons)
		}
		for _, p := range []string{"https://a", "https://b"} {
			if !slices.Contains(f.Proof, p) {
				t.Errorf("proof %v lacks %s", f.Proof, p)
			}
		}
		if len(f.Proof) != 2 {
			t.Errorf("proof = %v, want 2 links without a repeat", f.Proof)
		}
	}
}

func TestHomebrewRuntimeAndFormulaOfOneFolderAreOneFinding(t *testing.T) {
	path := inventory.Location{Path: "/opt/homebrew/Cellar/node/20.12.0_1"}
	formula := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "node", Version: "20.12.0_1", Location: path}
	// The runtime scan removes the revision from the version, and names the
	// runtime as the feed does.
	runtime := inventory.Component{
		Kind: inventory.KindRuntime, Ecosystem: feed.EcoRuntime, Name: "node", Version: "20.12.0", Location: path,
		Runtime: &inventory.RuntimeInfo{Manager: "homebrew"},
	}
	brew := match.Match{
		Component: formula, Version: "20.12.0_1", Confidence: match.Certain,
		Record:   feed.Record{ID: "BREW-node-CVE-2024-27980", Aliases: []string{"CVE-2024-27980"}, Kind: feed.KindVuln},
		Affected: feed.Affected{Action: feed.Action{Type: ActionBrewUpgrade, FixedVersions: []string{"20.12.2"}}},
	}
	upstream := match.Match{
		Component: runtime, Version: "20.12.0", Confidence: match.NotSure, Reasons: []string{match.ReasonHomebrewVsUpstream},
		Record:   feed.Record{ID: "NODE-CVE-2024-27980", Aliases: []string{"CVE-2024-27980"}, Kind: feed.KindVuln},
		Affected: feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"20.12.2"}}},
	}
	want := "vuln|Homebrew|node|/opt/homebrew/Cellar/node/20.12.0_1|20.12.0_1|CVE-2024-27980"

	tests := []struct {
		name       string
		ms         []match.Match
		confidence string
	}{
		{"a runtime match alone has the formula key", []match.Match{upstream}, match.NotSure},
		{"a formula match alone has the formula key", []match.Match{brew}, match.Certain},
		{"both, formula first, give one certain finding", []match.Match{brew, upstream}, match.Certain},
		{"both, runtime first, give one certain finding", []match.Match{upstream, brew}, match.Certain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.ms, nil, now)
			if len(got) != 1 || got[0].Key != want || got[0].Confidence != tt.confidence {
				t.Fatalf("got %d findings, first key %q confidence %q; want one with key %q and confidence %q",
					len(got), got[0].Key, got[0].Confidence, want, tt.confidence)
			}
		})
	}

	// A runtime of another manager keeps its own identity.
	nvm := runtime
	nvm.Runtime = &inventory.RuntimeInfo{Manager: "nvm"}
	if k := Key(nvm, "vuln", "CVE-2024-27980"); k == want {
		t.Errorf("an nvm runtime got the formula key %q", k)
	}
}

func TestRelaunch(t *testing.T) {
	tests := []struct {
		name          string
		disk, running string
		pending       bool
		decided       string // the version that decided the match
		want          string
	}{
		{"running copy old, disk still below the fix", "128.2", "127.0", true, "127.0", ActionUpdateApp},
		{"running copy old, disk has the fix", "130.0", "127.0", true, "127.0", ActionRelaunch},
		{"disk copy decided the match", "128.2", "127.0", true, "128.2", ActionUpdateApp},
		{"no pending update", "130.0", "127.0", false, "127.0", ActionUpdateApp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := inventory.Component{
				Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "Firefox", Version: tt.disk,
				Location: inventory.Location{Path: "/Applications/Firefox.app"},
				App:      &inventory.AppInfo{UpdatePending: tt.pending, RunningVersion: tt.running},
			}
			m := match.Match{
				Component: c,
				Record:    feed.Record{ID: "CVE-2026-0002", Kind: feed.KindVuln},
				Affected:  feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"128.5"}}},
				Version:   tt.decided, Confidence: match.Certain,
			}
			got := Build([]match.Match{m}, nil, now)[0]
			if got.Action.Type != tt.want {
				t.Errorf("action = %+v, want type %s", got.Action, tt.want)
			}
			// The key carries the version that decided the match.
			if want := "vuln|Flare:macapp|Firefox|/Applications/Firefox.app|" + tt.decided + "|CVE-2026-0002"; got.Key != want {
				t.Errorf("key = %q, want %q", got.Key, want)
			}
		})
	}
}

func TestMergeTieLowestRecordID(t *testing.T) {
	c := npmComp("a", "1.0.0")
	m1 := npmMatch(c, "CVE-2026-0010", "1.1.0")
	m1.Record.Aliases = []string{"CVE-2026-0010"}
	m1.Record.ID, m1.Record.Summary, m1.Record.Refs = "GHSA-b", "second", []string{"https://z"}
	m2 := npmMatch(c, "CVE-2026-0010", "1.1.0")
	m2.Record.Summary, m2.Record.Refs = "first", []string{"https://y"}
	// GHSA-b sorts after CVE-2026-0010, so the CVE record must win.
	for _, ms := range [][]match.Match{{m1, m2}, {m2, m1}} {
		f := Build(ms, nil, now)
		if len(f) != 1 || f[0].Summary != "first" || !slices.Equal(f[0].Proof, []string{"https://y", "https://z"}) {
			t.Errorf("got %+v", f)
		}
	}
}

func TestBuildDecisions(t *testing.T) {
	kev := map[string]feed.Signal{
		"CVE-2026-0003": {CVE: "CVE-2026-0003", Severity: feed.Severity{Level: feed.SeverityCritical},
			KEV: &feed.KEVInfo{DateAdded: "2026-11-01"}, EPSS: 0.4, Percentile: 0.8},
		"CVE-2026-0004": {CVE: "CVE-2026-0004", AppleExploited: true, EPSS: 0.9, Percentile: 0.95},
	}
	t.Run("KEV and signals from every ID", func(t *testing.T) {
		m := npmMatch(npmComp("a", "1.0.0"), "GHSA-x", "1.1.0")
		m.Record.Aliases = []string{"CVE-2026-0004", "CVE-2026-0003"}
		f := Build([]match.Match{m}, kev, now)[0]
		if f.VulnID != "CVE-2026-0003" || f.RecordID != "GHSA-x" {
			t.Errorf("ids = %q %q", f.VulnID, f.RecordID)
		}
		if f.KEV == nil || f.KEV.DateAdded != "2026-11-01" || !f.AppleExploited || f.EPSS != 0.9 || f.Percentile != 0.95 {
			t.Errorf("signals = %+v", f)
		}
		if f.Tier != Notify {
			t.Errorf("tier = %q, want notify for a certain KEV", f.Tier)
		}
	})
	t.Run("certain malicious is removed and notifies", func(t *testing.T) {
		m := npmMatch(npmComp("evil", "1.0.0"), "MAL-1", "1.1.0")
		m.Record.Kind = feed.KindMalicious
		m.Confidence = match.Certain
		f := Build([]match.Match{m}, nil, now)[0]
		if f.Action.Type != ActionRemovePackage || len(f.Action.Steps) != 3 || f.Tier != Notify {
			t.Errorf("action = %+v tier = %q", f.Action, f.Tier)
		}
	})
	t.Run("no fixed version", func(t *testing.T) {
		f := Build([]match.Match{npmMatch(npmComp("a", "1.0.0"), "CVE-2026-0005")}, nil, now)[0]
		if f.Action.Type != ActionRemoveOrMitigate || f.Action.Title != "No fix exists: remove a or limit its use" {
			t.Errorf("action = %+v", f.Action)
		}
	})
	t.Run("fix only in a lower major", func(t *testing.T) {
		f := Build([]match.Match{npmMatch(npmComp("a", "3.0.0"), "CVE-2026-0005", "2.5.0")}, nil, now)[0]
		want := "No fix in your major version: update to a new major version, or remove a"
		if !f.Fix.NoFix || f.Action.Type != ActionRemoveOrMitigate || f.Action.Title != want {
			t.Errorf("fix = %+v action = %+v", f.Fix, f.Action)
		}
	})
	t.Run("places count the same flaw in the same version", func(t *testing.T) {
		c1, c2 := npmComp("a", "1.0.0"), npmComp("a", "1.0.0")
		c2.Location.Path, c2.Location.Repo = "/code/other", "/code/other"
		c2.Dep = &inventory.DepInfo{LockFile: "/code/other/package-lock.json"}
		c3 := npmComp("a", "1.0.1")
		got := Build([]match.Match{
			npmMatch(c1, "CVE-2026-0006", "1.2.0"),
			npmMatch(c2, "CVE-2026-0006", "1.2.0"),
			npmMatch(c3, "CVE-2026-0006", "1.2.0"),
		}, nil, now)
		places := map[string]int{}
		for _, f := range got {
			places[f.Component.Version+f.Component.Location.Repo] = f.Blast.Places
		}
		if places["1.0.0/code/app"] != 2 || places["1.0.0/code/other"] != 2 || places["1.0.1/code/app"] != 1 {
			t.Errorf("places = %v", places)
		}
	})
}

// imageComp is an image package of myapp:latest with the given Docker use.
func imageComp(use *inventory.DockerUse) inventory.Component {
	return inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "openssl", Version: "3.0.1",
		Location: inventory.Location{ImageRef: "myapp:latest", ImageDigest: "sha256:abc"}, Docker: use}
}

// TestActionCommands checks the command and the title of each action. The
// title of an image package follows the use of its image, so an alert, the
// banner and the summary say what the entry of the Docker group says (the
// controller's ruling on Task 10); no command changes.
func TestActionCommands(t *testing.T) {
	mk := func(c inventory.Component, typ string, fixed ...string) match.Match {
		return match.Match{
			Component: c, Record: feed.Record{ID: "CVE-2026-1", Kind: feed.KindVuln},
			Affected: feed.Affected{Action: feed.Action{Type: typ, FixedVersions: fixed}},
			Version:  c.Version, Confidence: match.Certain,
		}
	}
	tests := []struct {
		name        string
		c           inventory.Component
		typ         string
		fixed       []string
		wantCommand string
		wantTitle   string
	}{
		{"formula", inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "wget", SourceID: "wget", Version: "1.0.0",
			Location: inventory.Location{Path: "/opt/homebrew/Cellar/wget/1.0.0"}},
			ActionBrewUpgrade, []string{"1.1.0"}, "brew upgrade wget", ""},
		{"cask", inventory.Component{Kind: inventory.KindCask, Ecosystem: "Flare:macapp", Name: "Zoom", SourceID: "zoom", Version: "1.0.0"},
			ActionBrewUpgrade, []string{"1.1.0"}, "brew upgrade --cask zoom", ""},
		{"npm", npmComp("lodash", "4.0.0"), ActionBumpDependency, []string{"4.1.0"}, "npm install 'lodash@4.1.0'", ""},
		{"pypi", inventory.Component{Kind: inventory.KindPackage, Ecosystem: "PyPI", Name: "requests", Version: "2.0.0"},
			ActionBumpDependency, []string{"2.1.0"}, "pip install 'requests>=2.1.0'", ""},
		{"go", inventory.Component{Kind: inventory.KindPackage, Ecosystem: "Go", Name: "golang.org/x/net", Version: "0.1.0"},
			ActionBumpDependency, []string{"0.2.0"}, "go get 'golang.org/x/net@v0.2.0'", ""},
		{"macos", inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: "macOS", Version: "15.0"},
			ActionUpdateOS, []string{"15.1"}, "", "Update macOS to 15.1"},
		{"safari", inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: "Safari", Version: "18.0"},
			ActionUpdateOS, []string{"18.1"}, "", "Update Safari to 18.1"},
		{"image of an older build, whose use is not known", imageComp(nil),
			ActionRebuildImage, []string{"3.0.2"}, "", "Rebuild myapp:latest on a newer tag"},
		{"image whose use is not proven", imageComp(&inventory.DockerUse{}),
			ActionRebuildImage, []string{"3.0.2"}, "", "Rebuild myapp:latest on a newer tag"},
		{"pulled image in use", imageComp(&inventory.DockerUse{Use: inventory.UseUsed, Pull: "myapp:latest"}),
			ActionRebuildImage, []string{"3.0.2"}, "", "Pull a new copy of myapp:latest"},
		{"image built on this Mac", imageComp(&inventory.DockerUse{Use: inventory.UseUsed, Built: true}),
			ActionRebuildImage, []string{"3.0.2"}, "", "Rebuild myapp:latest"},
		{"unused image", imageComp(&inventory.DockerUse{Use: inventory.UseUnused}),
			ActionRebuildImage, []string{"3.0.2"}, "", "Remove myapp:latest, or pull a new copy before you use it"},
		{"image of a build stage only", imageComp(&inventory.DockerUse{Use: inventory.UseBuildStage}),
			ActionRebuildImage, []string{"3.0.2"}, "", "Rebuild myapp:latest on a newer tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Build([]match.Match{mk(tt.c, tt.typ, tt.fixed...)}, nil, now)[0].Action
			if a.Type != tt.typ || a.Command != tt.wantCommand {
				t.Errorf("action = %+v, want command %q", a, tt.wantCommand)
			}
			if tt.wantTitle != "" && a.Title != tt.wantTitle {
				t.Errorf("title = %q, want %q", a.Title, tt.wantTitle)
			}
		})
	}

	t.Run("bump has the lock file in its steps", func(t *testing.T) {
		a := Build([]match.Match{mk(npmComp("lodash", "4.0.0"), ActionBumpDependency, "4.1.0")}, nil, now)[0].Action
		if len(a.Steps) != 1 || !bytes.Contains([]byte(a.Steps[0]), []byte("/code/app/package-lock.json")) {
			t.Errorf("steps = %v", a.Steps)
		}
	})
}

func TestOtherMajorTitle(t *testing.T) {
	f := Build([]match.Match{npmMatch(npmComp("a", "1.0.0"), "CVE-2026-7", "2.0.0")}, nil, now)[0]
	if !f.Fix.OtherMajor || f.Action.Title != "Update a to 2.0.0 (a new major version)" {
		t.Errorf("fix = %+v title = %q", f.Fix, f.Action.Title)
	}
	if f.Action.Command != "npm install 'a@2.0.0'" {
		t.Errorf("command = %q", f.Action.Command)
	}
}

// Node.js release lines are majors of one number ("26"), while Python lines
// are two ("3.12"). The live QA saw a Homebrew node 26 told to "upgrade to
// a supported major (26.12.1)".
func TestRuntimeFixKeepsTheReleaseLineOfEachRuntime(t *testing.T) {
	cases := []struct {
		name, runtime, installed, fixed string
		otherMajor                      bool
	}{
		{"node fix in the same major", "node", "26.8.2", "26.12.1", false},
		{"node fix in a later major", "node", "24.8.2", "26.12.1", true},
		{"node 0.x keeps its two number line", "node", "0.10.48", "0.12.18", true},
		{"python fix in a later line", "python", "3.12.14", "3.13.1", true},
		{"python fix in the same line", "python", "3.12.14", "3.12.15", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			comp := runtimeComp(feed.EcoRuntime, c.runtime, c.installed, "homebrew")
			m := npmMatch(comp, "CVE-2026-8", c.fixed)
			f := Build([]match.Match{m}, nil, now)[0]
			if f.Fix.Version != c.fixed || f.Fix.OtherMajor != c.otherMajor {
				t.Errorf("fix = %+v, want %s with other_major %v", f.Fix, c.fixed, c.otherMajor)
			}
		})
	}
}

// imageFinding makes a finding of an image package for the group tests.
func imageFinding(i int, digest, tier, sev string) Finding {
	return Finding{
		Key: fmt.Sprintf("vuln|Debian:12|pkg%d|%s|1|CVE-%d", i, digest, i),
		Component: inventory.Component{
			Kind: inventory.KindImagePackage, Name: "myapp",
			Location: inventory.Location{ImageDigest: digest},
		},
		Severity: feed.Severity{Level: sev},
		Action:   Action{Type: ActionRebuildImage},
		Fix:      match.Fix{Version: "x"},
		Tier:     tier,
	}
}

func TestGroupOneImageManyCVEs(t *testing.T) {
	var fs []Finding
	for i := range 40 {
		tier := List
		if i == 17 {
			tier = Notify
		}
		fs = append(fs, imageFinding(i, "sha256:abc", tier, feed.SeverityHigh))
	}
	fs = append(fs, imageFinding(99, "sha256:abc", Hidden, feed.SeverityLow))

	got := Group(fs)
	if len(got) != 1 {
		t.Fatalf("got %d groups, want 1", len(got))
	}
	if got[0].Tier != Notify || len(got[0].FindingKeys) != 40 {
		t.Errorf("tier = %q keys = %d, want notify and 40 (hidden makes no group)", got[0].Tier, len(got[0].FindingKeys))
	}
}

func TestGroupOrder(t *testing.T) {
	top := imageFinding(1, "sha256:top", Top, feed.SeverityCritical)
	top.Component.Name = "a-top"
	exposed := imageFinding(2, "sha256:exposed", Notify, feed.SeverityCritical)
	exposed.Component.Name = "b-exposed"
	exposed.Exposed = true
	kev := imageFinding(3, "sha256:kev", Notify, feed.SeverityMedium)
	kev.Component.Name = "c-kev"
	kev.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"}

	got := Group([]Finding{top, exposed, kev})
	var names []string
	for _, g := range got {
		names = append(names, g.FindingKeys[0])
	}
	want := []string{kev.Key, exposed.Key, top.Key}
	if !slices.Equal(names, want) {
		t.Errorf("order = %v, want %v", names, want)
	}
}

func TestGroupOrderTieBreaks(t *testing.T) {
	mk := func(i int, name string, exposed bool, sev string, epss float64) Finding {
		f := imageFinding(i, "sha256:"+name, Notify, sev)
		f.Component.Name, f.Exposed, f.EPSS = name, exposed, epss
		return f
	}
	// Each finding beats the next on one rule only, and loses on the later
	// rules, so a rule that is out of order puts them in the wrong place.
	exposedLowSev := mk(1, "z-exposed", true, feed.SeverityHigh, 0.1)
	critical := mk(2, "y-critical", false, feed.SeverityCritical, 0.1)
	highEPSS := mk(3, "x-epss", false, feed.SeverityHigh, 0.9)
	lowEPSS := mk(4, "b-name", false, feed.SeverityHigh, 0.2)
	sameEPSSA := mk(5, "a-name", false, feed.SeverityHigh, 0.2)

	got := Group([]Finding{sameEPSSA, lowEPSS, highEPSS, critical, exposedLowSev})
	var keys []string
	for _, g := range got {
		keys = append(keys, g.FindingKeys[0])
	}
	want := []string{exposedLowSev.Key, critical.Key, highEPSS.Key, sameEPSSA.Key, lowEPSS.Key}
	if !slices.Equal(keys, want) {
		t.Errorf("order = %v, want %v", keys, want)
	}
}

func TestOutputJSON(t *testing.T) {
	c := npmComp("lodash", "4.17.0")
	m := npmMatch(c, "CVE-2026-0001", "4.17.21")
	m.Record.Summary = "Prototype pollution"
	m.Record.Aliases = []string{"GHSA-1"}
	fs := Build([]match.Match{m}, nil, now)

	out := NewOutput()
	out.Generated, out.FeedSeq = now, 42
	fed := now.Add(-2 * time.Hour)
	out.FeedGenerated = &fed
	out.Stale["kev"] = "older than 3 days"
	out.Missing = []string{"ubuntu-24.04"}
	out.Storage = Storage{DataBytes: 1048576, LimitBytes: 524288000}
	out.Actions, out.Findings = Group(fs), fs
	out.Notifications = []Notification{{VulnID: "CVE-2026-0001", Title: "t", Severity: "high", Action: "a", FindingKeys: []string{fs[0].Key}}}
	out.Banner = BannerFor(out.Notifications, nil)
	got, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	want, err := os.ReadFile("testdata/output.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("JSON differs from testdata/output.golden.json:\n%s", got)
	}
}

// A finding with no fix version keeps its title in the group key: two no-fix
// titles of one component say two different things to do.
func TestGroupSplitsOnTitleWithNoFix(t *testing.T) {
	a := imageFinding(1, "sha256:abc", List, feed.SeverityHigh)
	a.Action.Title, a.Fix = "one", match.Fix{NoFix: true}
	b := imageFinding(2, "sha256:abc", List, feed.SeverityHigh)
	b.Action.Title, b.Fix = "two", match.Fix{NoFix: true}
	if got := Group([]Finding{a, b}); len(got) != 2 {
		t.Errorf("got %d groups, want 2 for two titles", len(got))
	}
}

// TestGroupMakesOneActionPerPackageLine checks T2 of the agent dry run: the
// flaws of one component in one place that one update fixes are one action,
// to the highest fix that they need, with the title and command of that fix.
// A fix in another major is a bigger step, so those flaws make their own
// action, also to the highest fix. Each place keeps its own action.
func TestGroupMakesOneActionPerPackageLine(t *testing.T) {
	nanoid := npmComp("nanoid", "3.3.4")
	other := nanoid
	other.Location = inventory.Location{Path: "/code/other", Repo: "/code/other"}
	other.Dep = &inventory.DepInfo{LockFile: "/code/other/package-lock.json", Direct: true, DirectKnown: true}
	python := runtimeComp(feed.EcoRuntime, "python", "3.10.4", "pyenv")
	runtime := func(id string, fixed ...string) match.Match {
		m := npmMatch(python, id, fixed...)
		m.Affected.Action.Type = ActionUpdateApp
		return m
	}
	// An app version has no major in the dotted compare, so every fix of one
	// app is one line, and only the compare of the fixes keeps two apart.
	app := func(installed, id string, fixed ...string) match.Match {
		c := inventory.Component{Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "tool", Version: installed,
			Location: inventory.Location{Path: "/Applications/Tool.app"}, App: &inventory.AppInfo{}}
		m := npmMatch(c, id, fixed...)
		m.Affected.Action.Type = ActionUpdateApp
		return m
	}
	tests := []struct {
		name string
		ms   []match.Match
		// want maps the fix of each group to the vulnerability IDs of its
		// findings. The fixes are unique among the findings of a row.
		want map[string][]string
	}{
		{"two fixes in one place give one action to the higher", []match.Match{
			npmMatch(nanoid, "CVE-2026-1", "3.3.16"),
			npmMatch(nanoid, "CVE-2026-2", "3.3.18"),
		}, map[string][]string{"3.3.18": {"CVE-2026-1", "CVE-2026-2"}}},
		{"two places stay two actions", []match.Match{
			npmMatch(nanoid, "CVE-2026-1", "3.3.16"),
			npmMatch(other, "CVE-2026-2", "3.3.18"),
		}, map[string][]string{"3.3.16": {"CVE-2026-1"}, "3.3.18": {"CVE-2026-2"}}},
		{"a fix in another major is its own action, to the highest major fix", []match.Match{
			runtime("CVE-2026-1", "3.10.12", "3.12.1"),
			runtime("CVE-2026-2", "3.12.1"),
			runtime("CVE-2026-3", "3.11.5"),
		}, map[string][]string{"3.10.12": {"CVE-2026-1"}, "3.12.1": {"CVE-2026-2", "CVE-2026-3"}}},
		{"two app fixes that compare give one action to the higher", []match.Match{
			app("1.0", "CVE-2026-1", "1.2"),
			app("1.0", "CVE-2026-2", "1.3"),
		}, map[string][]string{"1.3": {"CVE-2026-1", "CVE-2026-2"}}},
		// Ruling R473: no two fixes are joined on a guess, so a line whose
		// fixes cannot all be compared gives one action for each fix.
		{"two fixes that differ only in a suffix stay two actions", []match.Match{
			app("1.1.0", "CVE-2026-1", "1.1.1za"),
			app("1.1.0", "CVE-2026-2", "1.1.1zg"),
		}, map[string][]string{"1.1.1za": {"CVE-2026-1"}, "1.1.1zg": {"CVE-2026-2"}}},
		{"a beta fix and the release fix stay two actions", []match.Match{
			app("2.9", "CVE-2026-1", "3.0.0-beta1"),
			app("2.9", "CVE-2026-2", "3.0.0"),
		}, map[string][]string{"3.0.0-beta1": {"CVE-2026-1"}, "3.0.0": {"CVE-2026-2"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := Build(tt.ms, nil, now)
			groups := Group(fs)
			if len(groups) != len(tt.want) {
				t.Fatalf("groups = %+v, want %d", groups, len(tt.want))
			}
			for fix, ids := range tt.want {
				// The group takes the whole action of the finding with its
				// fix, so the title and the command name the same version.
				var src Finding
				var keys []string
				for _, f := range fs {
					if f.Fix.Version == fix {
						src = f
					}
					if slices.Contains(ids, f.VulnID) {
						keys = append(keys, f.Key)
					}
				}
				slices.Sort(keys)
				found := slices.ContainsFunc(groups, func(g ActionGroup) bool {
					return slices.Equal(g.FindingKeys, keys) && g.Action.Title == src.Action.Title && g.Action.Command == src.Action.Command
				})
				if !found {
					t.Errorf("groups = %+v, want one with the action %+v and the keys %v", groups, src.Action, keys)
				}
			}
		})
	}
}

func TestNewOutputHasNoNull(t *testing.T) {
	b, err := json.Marshal(NewOutput())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range m {
		// An unknown feed time is null on purpose; the app reads it as "no time".
		if k == "feed_generated" {
			continue
		}
		if string(v) == "null" {
			t.Errorf("%s is null", k)
		}
	}
}

// TestGroupPutsTheEngineOfAHostBrowserInOneAction checks ruling R66: the
// engine findings of Arc that one Arc update fixes are one action, whatever
// their Chrome fix, and an engine finding with no fix keeps its own action.
func TestGroupPutsTheEngineOfAHostBrowserInOneAction(t *testing.T) {
	be := match.ReasonBrowserEngine
	a := arcEngine("CVE-2026-0001", "155.0.7800.10", feed.SeverityCritical, false, be)
	b := arcEngine("CVE-2026-0002", "155.0.7700.1", feed.SeverityHigh, false, be)
	noFix := arcEngine("CVE-2026-0003", "", feed.SeverityHigh, false, be)
	noFix.Action = Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove arc or limit its use"}

	got := Group([]Finding{a, b, noFix})
	if len(got) != 2 {
		t.Fatalf("groups = %+v, want one update and one no-fix action", got)
	}
	byType := map[string]ActionGroup{}
	for _, g := range got {
		byType[g.Action.Type] = g
	}
	up := byType[ActionUpdateApp]
	if up.Action.Title != "Check Arc for an update" || !slices.Equal(up.FindingKeys, []string{a.Key, b.Key}) {
		t.Errorf("update group = %+v, want Check Arc for an update with both engine findings that have a fix", up)
	}
	if rm := byType[ActionRemoveOrMitigate]; !slices.Equal(rm.FindingKeys, []string{noFix.Key}) {
		t.Errorf("no-fix group = %+v, want the engine finding with no fix alone", rm)
	}
}

// A vendor note must reach the tier and the alert facts through the real
// build path, from the signal of an alias.
func TestBuildReadsTheVendorNotesFromTheSignals(t *testing.T) {
	sig := map[string]feed.Signal{
		"CVE-2026-0010": {CVE: "CVE-2026-0010", GoogleExploited: true},
		"CVE-2026-0011": {CVE: "CVE-2026-0011", AppleExploited: true},
	}
	tests := []struct {
		name, alias           string
		wantGoogle, wantApple bool
	}{
		{"Google", "CVE-2026-0010", true, false},
		{"Apple", "CVE-2026-0011", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := npmMatch(npmComp("a", "1.0.0"), "GHSA-y")
			m.Record.Aliases = []string{tt.alias}
			f := Build([]match.Match{m}, sig, now)[0]
			if f.GoogleExploited != tt.wantGoogle || f.AppleExploited != tt.wantApple {
				t.Errorf("notes = google %v apple %v", f.GoogleExploited, f.AppleExploited)
			}
			if !f.Facts.VendorExploited || !f.Facts.NoFix || f.Tier != Notify {
				t.Errorf("facts = %+v, tier = %q, want a vendor note, no fix, notify", f.Facts, f.Tier)
			}
		})
	}
}

func TestAVendorNoteSortsLikeKEV(t *testing.T) {
	note := Finding{Key: "b", AppleExploited: true, Severity: feed.Severity{Level: feed.SeverityMedium}}
	exposed := Finding{Key: "a", Exposed: true, Severity: feed.Severity{Level: feed.SeverityCritical}}
	if !moreUrgentFinding(note, exposed) || moreUrgentFinding(exposed, note) {
		t.Error("a finding with a vendor note must sort before a critical exposed one")
	}
	mk := func(key string, f Finding) Finding {
		f.Key, f.Tier = key, Notify
		f.Action = Action{Type: ActionUpdateApp, Title: "Update " + key}
		return f
	}
	groups := Group([]Finding{
		mk("a", Finding{Exposed: true, Severity: feed.Severity{Level: feed.SeverityCritical}}),
		mk("b", Finding{GoogleExploited: true, Severity: feed.Severity{Level: feed.SeverityMedium}}),
	})
	if len(groups) != 2 || groups[0].FindingKeys[0] != "b" {
		t.Errorf("groups = %+v, want the vendor note group first", groups)
	}
}

func TestAnEmptyOutputHasNoFeedTimeAndAnEmptyFailedAreaList(t *testing.T) {
	raw, err := json.Marshal(NewOutput())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if string(got["feed_generated"]) != "null" {
		t.Errorf("feed_generated = %s, want null", got["feed_generated"])
	}
	if string(got["failed_areas"]) != "[]" {
		t.Errorf("failed_areas = %s, want []", got["failed_areas"])
	}
}

// TestAFixIsUnknownOnlyWhenTheDataCannotTell checks M3 of the agent dry run:
// "no fix" needs a comparable installed version, a usable range and no fixed
// version above the installed one. A match whose entry has no range, whose
// version cannot be compared or whose record has an inverted range says
// nothing about a fix, so its fix is unknown, not missing. The record hint
// no_version_range alone does not decide: the converters set it on the whole
// record when one product lost its ranges (ruling R472).
func TestAFixIsUnknownOnlyWhenTheDataCannotTell(t *testing.T) {
	usable := []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}}}}
	cases := []struct {
		name             string
		ranges           []feed.Range
		reasons          []string
		fixed            []string
		wantNoFix        bool
		wantUnknown      bool
		wantFixedVersion string
	}{
		{"a usable range with no fix above is no fix", usable, nil, nil, true, false, ""},
		{"a fix only below is no fix", usable, nil, []string{"0.9.0"}, true, false, ""},
		{"a fix above is a fix", usable, nil, []string{"1.1.0"}, false, false, "1.1.0"},
		{"an entry with no range and no fix is unknown", nil, []string{match.HintNoVersionRange}, nil, false, true, ""},
		{"a version that cannot be compared is unknown", usable, []string{match.ReasonVersionNotComparable}, nil, false, true, ""},
		{"an inverted range is unknown", usable, []string{match.ReasonRangeInverted}, nil, false, true, ""},
		{"an entry with no range and a fix above keeps the fix", nil, []string{match.HintNoVersionRange}, []string{"1.1.0"}, false, false, "1.1.0"},
		{"another doubt with no fix stays no fix", usable, []string{match.ReasonVendorBuild}, nil, true, false, ""},
		{"the record hint of no range beside an entry with a usable range stays no fix", usable, []string{match.HintNoVersionRange}, nil, true, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := npmMatch(npmComp("a", "1.0.0"), "CVE-2026-9", c.fixed...)
			m.Affected.Ranges = c.ranges
			if len(c.reasons) > 0 {
				m.Reasons, m.Confidence = c.reasons, match.NotSure
			}
			f := Build([]match.Match{m}, nil, now)[0]
			if f.Fix.NoFix != c.wantNoFix || f.Fix.Unknown != c.wantUnknown || f.Fix.Version != c.wantFixedVersion {
				t.Errorf("fix = %+v, want no_fix %v, unknown %v, version %q", f.Fix, c.wantNoFix, c.wantUnknown, c.wantFixedVersion)
			}
			if f.Facts.NoFix != c.wantNoFix || f.Facts.FixUnknown != c.wantUnknown {
				t.Errorf("facts = %+v, want no_fix %v and fix_unknown %v", f.Facts, c.wantNoFix, c.wantUnknown)
			}
		})
	}
}

func TestFactsOfSetsImageUnusedOnlyOnProvenNonUse(t *testing.T) {
	for use, want := range map[string]bool{
		inventory.UseUnused: true, inventory.UseBuildStage: true,
		inventory.UseUsed: false, "": false,
	} {
		c := inventory.Component{Kind: inventory.KindImagePackage, Docker: &inventory.DockerUse{Use: use}}
		if got := FactsOf(Finding{Component: c}).ImageUnused; got != want {
			t.Errorf("use %q: ImageUnused = %v, want %v", use, got, want)
		}
	}
	if FactsOf(Finding{Component: inventory.Component{Kind: inventory.KindImagePackage}}).ImageUnused {
		t.Error("an image package with no use data is unused, want used")
	}
}

func TestMarkPlaceOfAnImagePackageNamesTheImage(t *testing.T) {
	pkg := func(ref, digest string) Finding {
		return Finding{Kind: KindVuln, Component: inventory.Component{
			Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "glibc",
			Location: inventory.Location{ImageRef: ref, ImageDigest: digest},
		}}
	}
	if MarkPlace(pkg("node:22", "sha256:a")) == MarkPlace(pkg("redis:7", "sha256:a")) {
		t.Error("two images give one place, want two")
	}
	if MarkPlace(pkg("node:22", "sha256:a")) != MarkPlace(pkg("node:22", "sha256:b")) {
		t.Error("a new digest of one tag gives a new place, want the same place")
	}
	// An ignore holds when the version changes (popover spec 4.2), and the
	// tag of an image is its version.
	if MarkPlace(pkg("node:22", "sha256:a")) != MarkPlace(pkg("node:24", "sha256:b")) {
		t.Error("a new tag of one image gives a new place, want the same place")
	}
	if MarkPlace(pkg("localhost:5000/app:1", "sha256:a")) == MarkPlace(pkg("localhost:5001/app:1", "sha256:a")) {
		t.Error("two registries give one place, want two")
	}
}

func TestImageNameDropsTheTagAndTheDigest(t *testing.T) {
	tests := []struct{ ref, want string }{
		{"node:22", "node"},
		{"node", "node"},
		{"node:22@sha256:abc", "node"},
		{"node@sha256:abc", "node"},
		{"docker.io/library/node:22-alpine", "docker.io/library/node"},
		{"localhost:5000/app:1", "localhost:5000/app"},
		{"localhost:5000/app", "localhost:5000/app"},
	}
	for _, tt := range tests {
		if got := ImageName(tt.ref); got != tt.want {
			t.Errorf("ImageName(%q) = %q, want %q", tt.ref, got, tt.want)
		}
	}
}
