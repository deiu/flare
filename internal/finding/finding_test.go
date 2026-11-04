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

func TestRelaunch(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "Firefox", Version: "130.0",
		Location: inventory.Location{Path: "/Applications/Firefox.app"},
		App:      &inventory.AppInfo{UpdatePending: true, RunningVersion: "128.0"},
	}
	m := match.Match{
		Component: c,
		Record:    feed.Record{ID: "CVE-2026-0002", Kind: feed.KindVuln},
		Affected:  feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"128.5"}}},
		Version:   "128.0", Confidence: match.Certain,
	}
	got := Build([]match.Match{m}, nil, now)[0]
	if got.Action.Type != ActionRelaunch || got.Action.Title != "Relaunch Firefox" {
		t.Errorf("action = %+v", got.Action)
	}
	// The key carries the running version that decided the match.
	if got.Key != "vuln|Flare:macapp|Firefox|/Applications/Firefox.app|128.0|CVE-2026-0002" {
		t.Errorf("key = %q", got.Key)
	}

	c.App.UpdatePending = false
	m.Component = c
	if a := Build([]match.Match{m}, nil, now)[0].Action; a.Type != ActionUpdateApp || a.Title != "Update Firefox to 128.5" {
		t.Errorf("without a pending update, action = %+v", a)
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
	t.Run("malicious is removed and notifies", func(t *testing.T) {
		m := npmMatch(npmComp("evil", "1.0.0"), "MAL-1", "1.1.0")
		m.Record.Kind = feed.KindMalicious
		m.Confidence = match.NotSure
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
		want := "No fix in your major version: upgrade to a supported major, or remove a"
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
		{"formula", inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "wget", SourceID: "wget", Version: "1.0.0"},
			ActionBrewUpgrade, []string{"1.1.0"}, "brew upgrade wget", ""},
		{"cask", inventory.Component{Kind: inventory.KindCask, Ecosystem: "Flare:macapp", Name: "Zoom", SourceID: "zoom", Version: "1.0.0"},
			ActionBrewUpgrade, []string{"1.1.0"}, "brew upgrade --cask zoom", ""},
		{"npm", npmComp("lodash", "4.0.0"), ActionBumpDependency, []string{"4.1.0"}, "npm install lodash@4.1.0", ""},
		{"pypi", inventory.Component{Kind: inventory.KindPackage, Ecosystem: "PyPI", Name: "requests", Version: "2.0.0"},
			ActionBumpDependency, []string{"2.1.0"}, "pip install 'requests>=2.1.0'", ""},
		{"go", inventory.Component{Kind: inventory.KindPackage, Ecosystem: "Go", Name: "golang.org/x/net", Version: "0.1.0"},
			ActionBumpDependency, []string{"0.2.0"}, "go get golang.org/x/net@v0.2.0", ""},
		{"macos", inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: "macOS", Version: "15.0"},
			ActionUpdateOS, []string{"15.1"}, "", "Update macOS to 15.1"},
		{"safari", inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: "Safari", Version: "18.0"},
			ActionUpdateOS, []string{"18.1"}, "", "Update Safari to 18.1"},
		{"image", inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "openssl", Version: "3.0.1",
			Location: inventory.Location{ImageRef: "myapp:latest", ImageDigest: "sha256:abc"}},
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
	if !f.Fix.OtherMajor || f.Action.Title != "Upgrade to a supported major (2.0.0)" {
		t.Errorf("fix = %+v title = %q", f.Fix, f.Action.Title)
	}
	if f.Action.Command != "npm install a@2.0.0" {
		t.Errorf("command = %q", f.Action.Command)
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

func TestOutputJSON(t *testing.T) {
	c := npmComp("lodash", "4.17.0")
	m := npmMatch(c, "CVE-2026-0001", "4.17.21")
	m.Record.Summary = "Prototype pollution"
	m.Record.Aliases = []string{"GHSA-1"}
	fs := Build([]match.Match{m}, nil, now)
	fs[0].Mark = nil

	out := Output{
		Schema: SchemaVersion, Generated: now, FeedSeq: 42,
		Stale:         map[string]string{"kev": "older than 3 days"},
		Actions:       Group(fs),
		Findings:      fs,
		Marked:        []Finding{},
		NotChecked:    []inventory.NotChecked{},
		Notifications: []Notification{{VulnID: "CVE-2026-0001", Title: "t", Severity: "high", Action: "a", FindingKeys: []string{fs[0].Key}}},
		Errors:        []string{},
	}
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
