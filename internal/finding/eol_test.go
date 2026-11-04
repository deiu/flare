package finding

import (
	"errors"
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
				f.Tier != List || f.Action.Type != ActionUpdateApp || f.Fix.Version != tt.wantFix {
				t.Errorf("finding = key %q kind %q confidence %q tier %q action %q fix %q", f.Key, f.Kind, f.Confidence, f.Tier, f.Action.Type, f.Fix.Version)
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

func TestBuildMergesAHomebrewFormulaAndItsRuntimeIntoOneFinding(t *testing.T) {
	path := inventory.Location{Path: "/opt/homebrew/Cellar/node/20.12.0"}
	formula := inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Homebrew", Name: "node", Version: "20.12.0", Location: path}
	runtime := runtimeComp("Flare:runtime", "node", "20.12.0", "homebrew")
	runtime.Location = path
	brew := match.Match{
		Component: formula, Version: "20.12.0", Confidence: match.Certain,
		Record:   feed.Record{ID: "BREW-node-CVE-2024-27980", Aliases: []string{"CVE-2024-27980"}, Kind: feed.KindVuln},
		Affected: feed.Affected{Action: feed.Action{Type: ActionBrewUpgrade, FixedVersions: []string{"20.12.2"}}},
	}
	upstream := match.Match{
		Component: runtime, Version: "20.12.0", Confidence: match.NotSure, Reasons: []string{match.ReasonHomebrewVsUpstream},
		Record:   feed.Record{ID: "NODE-CVE-2024-27980", Aliases: []string{"CVE-2024-27980"}, Kind: feed.KindVuln},
		Affected: feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"20.12.2"}}},
	}
	for _, ms := range [][]match.Match{{brew, upstream}, {upstream, brew}} {
		got := Build(ms, nil, now)
		if len(got) != 1 || got[0].Confidence != match.Certain || got[0].Component.Kind != inventory.KindFormula {
			t.Fatalf("got %+v, want one certain finding that keeps the formula", got)
		}
	}
}
