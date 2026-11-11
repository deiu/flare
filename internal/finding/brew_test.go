package finding

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// A formula that the mapping links to a product is matched with upstream
// records, whose action is update_app. Its fix is still brew upgrade, built
// from the Cellar folder (dry run 2, P19).
func TestAMappedFormulaGetsTheBrewUpgradeCommand(t *testing.T) {
	mk := func(c inventory.Component) Action {
		m := match.Match{
			Component: c, Record: feed.Record{ID: "CVE-2026-1", Kind: feed.KindVuln},
			Affected: feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"2.0.0"}}},
			Version:  c.Version, Confidence: match.Certain,
		}
		return Build([]match.Match{m}, nil, now)[0].Action
	}
	formula := func(path string) inventory.Component {
		return inventory.Component{Kind: inventory.KindFormula, Ecosystem: "Flare:runtime", Name: "libfoo", SourceID: "libfoo",
			Version: "1.0.0", Location: inventory.Location{Path: path}}
	}
	runtime := inventory.Component{Kind: inventory.KindRuntime, Ecosystem: "Flare:runtime", Name: "foolang", Version: "1.0.0",
		Runtime:  &inventory.RuntimeInfo{Manager: "homebrew"},
		Location: inventory.Location{Path: "/opt/homebrew/Cellar/foolang@3/1.0.0"}}
	tests := []struct {
		name        string
		c           inventory.Component
		wantCommand string
	}{
		{"formula in the Cellar", formula("/opt/homebrew/Cellar/libfoo/1.0.0"), "brew upgrade libfoo"},
		{"Homebrew runtime", runtime, "brew upgrade foolang@3"},
		{"folder name that is not a safe word", formula("/opt/homebrew/Cellar/--cask/1.0.0"), ""},
		{"path outside a Cellar", formula("/tmp/libfoo/1.0.0"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := mk(tt.c)
			if a.Command != tt.wantCommand {
				t.Errorf("command = %q, want %q", a.Command, tt.wantCommand)
			}
			if tt.wantCommand == "" && len(a.Steps) == 0 {
				t.Errorf("an action with no command has no steps: %+v", a)
			}
		})
	}
}

// A cask or a formula whose name is not a safe word has no command on its
// card either, as the thing leaves it out (dry run 2, P19).
func TestABrewUpgradeCardChecksTheNameLikeTheThing(t *testing.T) {
	mk := func(c inventory.Component) Action {
		m := match.Match{
			Component: c, Record: feed.Record{ID: "CVE-2026-1", Kind: feed.KindVuln},
			Affected: feed.Affected{Action: feed.Action{Type: ActionBrewUpgrade, FixedVersions: []string{"2.0.0"}}},
			Version:  c.Version, Confidence: match.Certain,
		}
		return Build([]match.Match{m}, nil, now)[0].Action
	}
	cask := func(id string) inventory.Component {
		return inventory.Component{Kind: inventory.KindCask, Ecosystem: "Flare:macapp", Name: "Zoom", SourceID: id, Version: "1.0.0"}
	}
	if a := mk(cask("zoom")); a.Command != "brew upgrade --cask zoom" {
		t.Errorf("command = %q, want the cask command", a.Command)
	}
	for _, id := range []string{"--force", "a b", "Zoom;x"} {
		a := mk(cask(id))
		if a.Command != "" || len(a.Steps) == 0 || strings.Contains(strings.Join(a.Steps, " "), id) {
			t.Errorf("cask %q: action = %+v, want no command, a step and no name in it", id, a)
		}
	}
}
