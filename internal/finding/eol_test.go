package finding

import (
	"errors"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func runtimeComp(eco, name, version, manager string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindRuntime, Ecosystem: eco, Name: name, Version: version,
		Location: inventory.Location{Path: "/x/" + name + "/" + version},
		Runtime:  &inventory.RuntimeInfo{Manager: manager},
	}
}

func eolData(product string) ([]feed.EOLCycle, error) {
	switch product {
	case "nodejs":
		return []feed.EOLCycle{
			{Product: "nodejs", Cycle: "0.12", EOL: true, Latest: "0.12.18"},
			{Product: "nodejs", Cycle: "16", EOL: true, EOLDate: "2023-09-11", Latest: "16.20.2"},
			{Product: "nodejs", Cycle: "18", EOL: false, Latest: "18.20.4"},
			{Product: "nodejs", Cycle: "22", EOL: false, Latest: "22.9.0"},
		}, nil
	case "python":
		return []feed.EOLCycle{
			{Product: "python", Cycle: "3.8", EOL: true, Latest: "3.8.20"},
			{Product: "python", Cycle: "3.9", EOL: false, Latest: "3.9.20"},
			{Product: "python", Cycle: "3.12", EOL: false, Latest: "3.12.7"},
		}, nil
	case "go":
		return []feed.EOLCycle{
			{Product: "go", Cycle: "1.20", EOL: true, Latest: "1.20.14"},
			{Product: "go", Cycle: "1.22", EOL: false, Latest: "1.22.8"},
		}, nil
	}
	return nil, nil
}

func TestBuildEOLOneFindingPerRuntimeOnAnEndedLine(t *testing.T) {
	tests := []struct {
		name    string
		comp    inventory.Component
		wantKey string // empty: no finding
		wantFix string
	}{
		{"node 16 is out of support", runtimeComp("Flare:runtime", "node", "16.20.0", "nvm"),
			"eol|Flare:runtime|node|/x/node/16.20.0|16.20.0|eol:nodejs:16", "22.9.0"},
		{"node 0.12 keeps its two number cycle", runtimeComp("Flare:runtime", "node", "0.12.7", "nvm"),
			"eol|Flare:runtime|node|/x/node/0.12.7|0.12.7|eol:nodejs:0.12", "22.9.0"},
		{"a supported node line gives none", runtimeComp("Flare:runtime", "node", "22.3.0", "nvm"), "", ""},
		{"a Homebrew node on an ended line gives one too", runtimeComp("Flare:runtime", "node", "16.1.0", "homebrew"),
			"eol|Flare:runtime|node|/x/node/16.1.0|16.1.0|eol:nodejs:16", "22.9.0"},
		{"python 3.8 uses a two number line", runtimeComp("Flare:runtime", "python", "3.8.10", "pyenv"),
			"eol|Flare:runtime|python|/x/python/3.8.10|3.8.10|eol:python:3.8", "3.12.7"},
		{"python 3.9 is still supported in the data", runtimeComp("Flare:runtime", "python", "3.9.6", "apple"), "", ""},
		{"the Go standard library uses the Go line", runtimeComp("Go", "stdlib", "1.20.1", "official"),
			"eol|Go|stdlib|/x/stdlib/1.20.1|1.20.1|eol:go:1.20", "1.22.8"},
		{"a line the data does not know gives none", runtimeComp("Flare:runtime", "node", "10.0.0", "nvm"), "", ""},
		{"a version with no line gives none", runtimeComp("Flare:runtime", "node", "latest", "asdf"), "", ""},
		{"a package is not a runtime", inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "node", Version: "16.0.0"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs, err := BuildEOL([]inventory.Component{tt.comp}, eolData, now)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantKey == "" {
				if len(fs) != 0 {
					t.Fatalf("got %d findings, want none", len(fs))
				}
				return
			}
			if len(fs) != 1 {
				t.Fatalf("got %d findings, want 1", len(fs))
			}
			f := fs[0]
			if f.Key != tt.wantKey || f.Kind != KindEOL || f.Confidence != match.Certain ||
				f.Tier != List || f.Action.Type != ActionUpdateApp || f.Fix.Version != tt.wantFix || !f.Fix.OtherMajor || f.Fix.NoFix {
				t.Errorf("finding = key %q kind %q confidence %q tier %q action %q fix %+v", f.Key, f.Kind, f.Confidence, f.Tier, f.Action.Type, f.Fix)
			}
		})
	}
}

func TestBuildEOLFailsWhenTheDataCannotBeRead(t *testing.T) {
	boom := errors.New("boom")
	_, err := BuildEOL([]inventory.Component{runtimeComp("Flare:runtime", "node", "16.20.0", "nvm")},
		func(string) ([]feed.EOLCycle, error) { return nil, boom }, now)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap the lookup error", err)
	}
}

func TestBuildEOLWithNoSupportedLineHasNoFix(t *testing.T) {
	onlyEnded := func(string) ([]feed.EOLCycle, error) {
		return []feed.EOLCycle{{Product: "nodejs", Cycle: "16", EOL: true, Latest: "16.20.2"}}, nil
	}
	fs, err := BuildEOL([]inventory.Component{runtimeComp("Flare:runtime", "node", "16.20.0", "nvm")}, onlyEnded, now)
	if err != nil || len(fs) != 1 {
		t.Fatalf("got %v, %v; want one finding", fs, err)
	}
	if !fs[0].Fix.NoFix || fs[0].Fix.Version != "" || fs[0].Tier != List {
		t.Errorf("fix = %+v, tier %q; want no fix and the list tier", fs[0].Fix, fs[0].Tier)
	}
}

func baseImage(name, tag, product, cycle, variant string) inventory.Component {
	return inventory.Component{
		Kind: inventory.KindBaseImage, Name: name, Version: tag, SourceID: name + ":" + tag,
		Location:  inventory.Location{Path: "/r/Dockerfile"},
		BaseImage: &inventory.BaseImageInfo{Product: product, Cycle: cycle, Variant: variant},
	}
}

func TestBuildEOLNamesTheBaseImageAsTheDockerfileWritesIt(t *testing.T) {
	c := baseImage("node", "16-alpine", "nodejs", "16", "-alpine")
	c.SourceID = "docker.io/library/node:16-alpine"
	fs, err := BuildEOL([]inventory.Component{c}, eolData, now)
	if err != nil || len(fs) != 1 {
		t.Fatalf("got %v, %v; want one finding", fs, err)
	}
	// The person edits the FROM line, so the new reference keeps the
	// registry and namespace that the line has.
	want := "docker.io/library/node:22-alpine"
	if !strings.Contains(fs[0].Action.Title, want) || !strings.Contains(strings.Join(fs[0].Action.Steps, " "), "FROM "+c.SourceID) {
		t.Errorf("action = %+v, want it to name %s and the line FROM %s", fs[0].Action, want, c.SourceID)
	}
}

func TestBuildEOLRebuildsAnEndedBaseImageOnTheHighestSupportedCycle(t *testing.T) {
	data := func(product string) ([]feed.EOLCycle, error) {
		switch product {
		case "debian":
			return []feed.EOLCycle{
				{Product: "debian", Cycle: "10", EOL: true, Latest: "10.13"},
				{Product: "debian", Cycle: "12", EOL: false, Latest: "12.7"},
				{Product: "debian", Cycle: "11", EOL: false, Latest: "11.11"},
			}, nil
		case "ubuntu":
			return []feed.EOLCycle{
				{Product: "ubuntu", Cycle: "20.04", EOL: true, Latest: "20.04.6"},
				{Product: "ubuntu", Cycle: "24.04", EOL: false, Latest: "24.04.1"},
				{Product: "ubuntu", Cycle: "22.04", EOL: false, Latest: "22.04.5"},
			}, nil
		}
		return eolData(product)
	}
	tests := []struct {
		name    string
		comp    inventory.Component
		wantKey string // empty: no finding
		wantFix string
	}{
		{"node 16 alpine keeps the alpine flavour", baseImage("node", "16-alpine", "nodejs", "16", "-alpine"),
			"eol||node|/r/Dockerfile|16-alpine|eol:nodejs:16", "22-alpine"},
		{"debian buster moves to the highest cycle, not the next", baseImage("debian", "buster", "debian", "10", ""),
			"eol||debian|/r/Dockerfile|buster|eol:debian:10", "12"},
		{"ubuntu cycles compare as numbers", baseImage("ubuntu", "focal", "ubuntu", "20.04", ""),
			"eol||ubuntu|/r/Dockerfile|focal|eol:ubuntu:20.04", "24.04"},
		{"a supported cycle gives none", baseImage("node", "22", "nodejs", "22", ""), "", ""},
		{"a base image with no end-of-life identity gives none",
			inventory.Component{Kind: inventory.KindBaseImage, Name: "nginx", Version: "1.25"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs, err := BuildEOL([]inventory.Component{tt.comp}, data, now)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantKey == "" {
				if len(fs) != 0 {
					t.Fatalf("got %d findings, want none", len(fs))
				}
				return
			}
			if len(fs) != 1 {
				t.Fatalf("got %d findings, want 1", len(fs))
			}
			f := fs[0]
			if f.Key != tt.wantKey || f.Confidence != match.Certain || f.Tier != List ||
				f.Action.Type != ActionRebuildImage || f.Fix.Version != tt.wantFix || f.Fix.NoFix {
				t.Errorf("finding = key %q confidence %q tier %q action %q fix %+v", f.Key, f.Confidence, f.Tier, f.Action.Type, f.Fix)
			}
		})
	}
}

// TestBuildEOLKeepsTheActionOfARuntimeManager checks that an ended line of
// the Command Line Tools Python or of a Go toolchain in the module cache gets
// the same action as its flaws (agent dry run, T3), so that its thing has one
// action and never "Update stdlib".
func TestBuildEOLKeepsTheActionOfARuntimeManager(t *testing.T) {
	tests := []struct {
		name      string
		c         inventory.Component
		wantType  string
		wantTitle string
	}{
		{"the Command Line Tools Python", runtimeComp(feed.EcoRuntime, "python", "3.8.10", "apple"), ActionUpdateOS, "Update the Command Line Tools"},
		{"a Go toolchain in the module cache", runtimeComp("Go", "stdlib", "1.20.1", "gotoolchain"), ActionUpdateApp, "Raise the Go toolchain line to 1.22.8"},
		{"another runtime keeps the update", runtimeComp("Go", "stdlib", "1.20.1", "official"), ActionUpdateApp, "Update stdlib to 1.22.8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs, err := BuildEOL([]inventory.Component{tt.c}, eolData, now)
			if err != nil || len(fs) != 1 {
				t.Fatalf("got %v, %v; want one finding", fs, err)
			}
			if a := fs[0].Action; a.Type != tt.wantType || a.Title != tt.wantTitle {
				t.Errorf("action = %s %q, want %s %q", a.Type, a.Title, tt.wantType, tt.wantTitle)
			}
		})
	}
}

// TestBuildEOLRebuildChangesThePartThatNamesTheCycle checks the two base
// image forms of ruling R437, whose cycle is not at the start of the tag: a
// distroless image names its Debian release in the image name, and an image
// such as postgres names it as the last part of the tag. The rebuild changes
// only that part, so the new reference is one that the maker publishes, and
// a release with no name in the table gives no guessed tag. The reference in
// the title is the contract: the person writes it in the FROM line.
func TestBuildEOLRebuildChangesThePartThatNamesTheCycle(t *testing.T) {
	debian := func(supported string) EOLLookup {
		return func(string) ([]feed.EOLCycle, error) {
			return []feed.EOLCycle{
				{Product: "debian", Cycle: "10", EOL: true, Latest: "10.13"},
				{Product: "debian", Cycle: "11", EOL: true, Latest: "11.11"},
				{Product: "debian", Cycle: supported, EOL: false, Latest: supported + ".1"},
			}, nil
		}
	}
	form := func(name, tag, cycle, in string) inventory.Component {
		c := baseImage(name, tag, "debian", cycle, "")
		c.BaseImage.CycleIn = in
		return c
	}
	tests := []struct {
		name      string
		comp      inventory.Component
		supported string
		wantTo    string // the new reference in the title
		wantFrom  string // the old FROM line in the steps
		wantFix   string
	}{
		{"a distroless image changes its name and keeps its tag", form("gcr.io/distroless/static-debian11", "nonroot", "11", inventory.CycleInName), "12",
			"gcr.io/distroless/static-debian12:nonroot", "FROM gcr.io/distroless/static-debian11:nonroot ", "gcr.io/distroless/static-debian12:nonroot"},
		{"a distroless image with no tag gets no tag", form("gcr.io/distroless/base-debian11", "", "11", inventory.CycleInName), "12",
			"gcr.io/distroless/base-debian12", "FROM gcr.io/distroless/base-debian11 ", "gcr.io/distroless/base-debian12"},
		{"a release name tag changes its last part", form("postgres", "16-bullseye", "11", inventory.CycleInCodename), "13",
			"postgres:16-trixie", "FROM postgres:16-bullseye ", "16-trixie"},
		{"a release with no name gives no guessed tag", form("postgres", "16-bullseye", "11", inventory.CycleInCodename), "15",
			"Debian 15", "FROM postgres:16-bullseye ", "15"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs, err := BuildEOL([]inventory.Component{tt.comp}, debian(tt.supported), now)
			if err != nil || len(fs) != 1 {
				t.Fatalf("got %v, %v; want one finding", fs, err)
			}
			f := fs[0]
			if !strings.HasSuffix(f.Action.Title, " "+tt.wantTo) || f.Fix.Version != tt.wantFix || f.Fix.NoFix {
				t.Errorf("title %q fix %+v, want a rebuild on %s with the fix %s", f.Action.Title, f.Fix, tt.wantTo, tt.wantFix)
			}
			if steps := strings.Join(f.Action.Steps, " "); !strings.Contains(steps, tt.wantFrom) {
				t.Errorf("steps = %q, want them to name %q", f.Action.Steps, tt.wantFrom)
			}
		})
	}
}

// TestFactsOfAnEOLFindingAreTheFactsBuildEOLGives checks that a mark on an
// end-of-life finding, which stores FactsOf of the stored JSON, keeps the
// facts that the next scan compares with (engine design 6.3). An exposed
// runtime is used, so every fact that FactsOf reads is set.
func TestFactsOfAnEOLFindingAreTheFactsBuildEOLGives(t *testing.T) {
	c := runtimeComp("Flare:runtime", "node", "16.20.0", "nvm")
	c.Exposure = inventory.Exposure{Exposed: true, Reason: "port 3000"}
	fs, err := BuildEOL([]inventory.Component{c}, eolData, now)
	if err != nil || len(fs) != 1 {
		t.Fatalf("BuildEOL = %v, %v, want one finding", fs, err)
	}
	if got := FactsOf(fs[0]); got != fs[0].Facts {
		t.Errorf("FactsOf = %+v, want the facts of BuildEOL %+v", got, fs[0].Facts)
	}
}
