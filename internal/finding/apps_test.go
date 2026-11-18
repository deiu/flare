package finding

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// TestApplyAppGuidesGivesEachAppActionItsSteps is the one decision of app
// guidance (spec 5.3 and 5.4): which entry an app action reads, which steps
// it gets, and when it gets the one Homebrew command. Each row names the
// Review Focus point or ruling it guards.
func TestApplyAppGuidesGivesEachAppActionItsSteps(t *testing.T) {
	entries := append([]feed.AppGuide{
		{
			ID: "chrome", Name: "Google Chrome", BundleIDs: []string{"com.google.Chrome"},
			Updates:       feed.UpdatesSelf,
			UpdateSteps:   []string{"Open {name}.", "Choose {name}, then About."},
			RelaunchSteps: []string{"Click Relaunch in {name}."},
			Casks:         []string{"google-chrome"},
		},
		{
			ID: "arc", Name: "Arc", BundleIDs: []string{"company.thebrowser.Browser"},
			Updates:     feed.UpdatesSelf,
			UpdateSteps: []string{"Open {name} and choose Check for Updates."},
			Casks:       []string{"arc"},
		},
		{
			ID: "brewonly", Name: "Brew Only", BundleIDs: []string{"com.example.brew"},
			Updates:     feed.UpdatesHomebrewOnly,
			UpdateSteps: []string{"Run the command below."},
			Casks:       []string{"example-brew"},
		},
		{
			ID: "firefox", Name: "Firefox", BundleIDs: []string{"org.mozilla.firefox"},
			Updates:     feed.UpdatesSelf,
			UpdateSteps: []string{"Open {name}."},
			Casks:       []string{"firefox", "firefox@esr"},
		},
		{
			ID: "intellij-idea", Name: "IntelliJ IDEA", BundleIDs: []string{"com.jetbrains.intellij"},
			Updates:     feed.UpdatesSelf,
			UpdateSteps: []string{"Open {name}."},
			Casks:       []string{"intellij-idea"},
		},
		{
			ID: "intellij-idea-ce", Name: "IntelliJ IDEA CE", BundleIDs: []string{"com.jetbrains.intellij.ce"},
			Updates:     feed.UpdatesSelf,
			UpdateSteps: []string{"Open {name}."},
			Casks:       []string{"intellij-idea-ce"},
		},
		{
			ID: "bad", Name: "Bad", BundleIDs: []string{"com.example.bad"},
			UpdateSteps: []string{"Open {name}."},
			Casks:       []string{"a;rm"},
		},
	}, BuiltInAppDefaults()...)
	products := []feed.Product{
		{ID: "chrome", Kind: "macapp", BundleIDs: []string{"com.google.Chrome"}, Casks: []string{"google-chrome"}},
		{ID: "arc", Kind: "macapp", BundleIDs: []string{"company.thebrowser.Browser"}},
		{ID: "mystery", Kind: "macapp", BundleIDs: []string{"com.example.mystery"}, Casks: []string{"mystery"}},
		// As in mapping/products.yaml: Firefox and Firefox ESR share a
		// bundle ID and differ in their cask, and one IntelliJ product
		// names the casks of both editions.
		{ID: "firefox", Kind: "macapp", BundleIDs: []string{"org.mozilla.firefox"}, Casks: []string{"firefox"}},
		{ID: "firefox-esr", Kind: "macapp", BundleIDs: []string{"org.mozilla.firefox"}, Casks: []string{"firefox@esr"}},
		{
			ID: "intellij-idea", Kind: "macapp", BundleIDs: []string{"com.jetbrains.intellij", "com.jetbrains.intellij.ce"},
			Casks: []string{"intellij-idea", "intellij-idea-ce"},
		},
	}
	app := func(name, bundle, path string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: name, Version: "1.0",
			Location: inventory.Location{Path: path},
			App:      &inventory.AppInfo{BundleID: bundle},
		}
	}
	chrome := app("chrome", "com.google.Chrome", "/Applications/Google Chrome.app")
	arcEngine := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "130.0",
		Location: inventory.Location{Path: "/Applications/Arc.app"},
		App:      &inventory.AppInfo{HostProduct: "arc"},
	}
	// Resolve names an ESR copy by the product that its channel picks.
	esr := app("firefox-esr", "org.mozilla.firefox", "/Applications/Firefox.app")
	esr.App.Channel = "esr"
	// R737: an App Store copy has its own App, because the rows share the
	// chrome component through its pointer.
	appStore := func(c inventory.Component) inventory.Component {
		a := *c.App
		a.AppStore = true
		c.App = &a
		return c
	}
	storeSteps := func(name string) []string {
		return []string{"Open the App Store.", "Click Updates in the sidebar.", "Find " + name + " and click Update."}
	}
	npm := inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "lodash", Version: "4.17.0"}
	update := Action{Type: ActionUpdateApp, Title: "Update it to 2.0", Steps: []string{}}

	defaultSteps := func(name string) []string {
		return []string{
			"Open " + name + ".",
			"In the menu bar, choose " + name + ", then Check for Updates. Some apps put it under Help or in Settings.",
			"If " + name + " came from the App Store, open the App Store and choose Updates instead.",
		}
	}
	orStep := func(name string) string { return "Or, because Homebrew installed " + name + ", run the command below." }

	tests := []struct {
		name        string
		comp        inventory.Component
		action      Action
		noEntries   bool // an older feed with no apps shard
		caskroom    []string
		wantSteps   []string
		wantCommand string
		wantApp     string // the ID of Finding.App, "" for nil
		unchanged   bool   // the action must stay as it was
	}{
		{
			name: "chrome update with an empty Caskroom", comp: chrome, action: update,
			wantSteps: []string{"Open Google Chrome.", "Choose Google Chrome, then About."}, wantApp: "chrome",
		},
		{
			name: "chrome update that Homebrew installed", comp: chrome, action: update,
			caskroom:    []string{"google-chrome"},
			wantSteps:   []string{"Open Google Chrome.", "Choose Google Chrome, then About.", orStep("Google Chrome")},
			wantCommand: "brew upgrade --cask google-chrome", wantApp: "chrome",
		},
		{
			// Review Focus 4: a relaunch never gets a command (R506).
			name: "relaunch with the cask installed", comp: chrome,
			action:    Action{Type: ActionRelaunch, Title: "Relaunch Google Chrome", Steps: []string{}},
			caskroom:  []string{"google-chrome"},
			wantSteps: []string{"Click Relaunch in Google Chrome."}, wantApp: "chrome",
		},
		{
			name:      "relaunch of an entry with no relaunch steps",
			comp:      app("arc", "company.thebrowser.Browser", "/Applications/Arc.app"),
			action:    Action{Type: ActionRelaunch, Title: "Relaunch Arc", Steps: []string{}},
			wantSteps: []string{"Quit Arc and open it again, so the downloaded update is used."}, wantApp: "arc",
		},
		{
			// Review Focus 2: the engine of Arc is named chrome, and must
			// never get Chrome's cask (R505).
			name: "host engine of Arc with google-chrome in the Caskroom", comp: arcEngine,
			action: Action{
				Type: ActionUpdateApp, Title: "Check Arc for an update",
				Steps: []string{"Open Arc and look for an update."},
			},
			caskroom:  []string{"google-chrome"},
			wantSteps: []string{"Open Arc and choose Check for Updates."}, wantApp: "arc",
		},
		{
			// The positive half of R505: the host's own cask gives the
			// command, never the cask of its engine.
			name: "host engine of Arc with the arc cask", comp: arcEngine,
			action: Action{
				Type: ActionUpdateApp, Title: "Check Arc for an update",
				Steps: []string{"Open Arc and look for an update."},
			},
			caskroom:    []string{"google-chrome", "arc"},
			wantSteps:   []string{"Open Arc and choose Check for Updates.", orStep("Arc")},
			wantCommand: "brew upgrade --cask arc", wantApp: "arc",
		},
		{
			name: "homebrew_only gets the command and no Or step",
			comp: app("brewonly", "com.example.brew", "/Applications/Brew Only.app"), action: update,
			caskroom:    []string{"example-brew"},
			wantSteps:   []string{"Run the command below."},
			wantCommand: "brew upgrade --cask example-brew", wantApp: "brewonly",
		},
		{
			name: "Firefox ESR gets its own cask", comp: esr, action: update,
			caskroom:    []string{"firefox@esr"},
			wantSteps:   []string{"Open Firefox.", orStep("Firefox")},
			wantCommand: "brew upgrade --cask firefox@esr", wantApp: "firefox",
		},
		{
			name: "Firefox ESR with both Firefox casks gets its own", comp: esr, action: update,
			caskroom:    []string{"firefox", "firefox@esr"},
			wantSteps:   []string{"Open Firefox.", orStep("Firefox")},
			wantCommand: "brew upgrade --cask firefox@esr", wantApp: "firefox",
		},
		{
			// An ESR copy installed by hand is not what the firefox cask
			// upgrades, so it gets no command and no Homebrew step.
			name: "Firefox ESR next to a firefox cask", comp: esr, action: update,
			caskroom:  []string{"firefox"},
			wantSteps: []string{"Open Firefox."}, wantApp: "firefox",
		},
		{
			// Ultimate installed by hand next to the Community cask: the
			// product names both casks, the entry only Ultimate's.
			name: "IntelliJ Ultimate next to the Community cask",
			comp: app("intellij-idea", "com.jetbrains.intellij", "/Applications/IntelliJ IDEA.app"), action: update,
			caskroom:  []string{"intellij-idea-ce"},
			wantSteps: []string{"Open IntelliJ IDEA."}, wantApp: "intellij-idea",
		},
		{
			// Review Focus 3: a token with a shell character never makes a
			// command (spec 5.4).
			name: "a token that fails the pattern",
			comp: app("bad", "com.example.bad", "/Applications/Bad.app"), action: update,
			caskroom:  []string{"a;rm"},
			wantSteps: []string{"Open Bad."}, wantApp: "bad",
		},
		{
			name: "a mapped app with no entry",
			comp: app("mystery", "com.example.mystery", "/Applications/Mystery.app"), action: update,
			caskroom:    []string{"mystery"},
			wantSteps:   append(defaultSteps("Mystery"), orStep("Mystery")),
			wantCommand: "brew upgrade --cask mystery",
		},
		{
			// R737: the App Store updates this copy, so its steps say so and
			// the cask, which installs another copy, gives no command. The
			// entry stays for the description and the links.
			name: "an App Store copy of chrome with its cask installed", comp: appStore(chrome), action: update,
			caskroom:  []string{"google-chrome"},
			wantSteps: storeSteps("Google Chrome"), wantApp: "chrome",
		},
		{
			name: "an App Store copy of a homebrew_only entry",
			comp: appStore(app("brewonly", "com.example.brew", "/Applications/Brew Only.app")), action: update,
			caskroom:  []string{"example-brew"},
			wantSteps: storeSteps("Brew Only"), wantApp: "brewonly",
		},
		{
			name: "an App Store copy of a mapped app with no entry",
			comp: appStore(app("mystery", "com.example.mystery", "/Applications/Mystery.app")), action: update,
			caskroom:  []string{"mystery"},
			wantSteps: storeSteps("Mystery"),
		},
		{
			name: "an App Store copy waiting for a relaunch keeps the relaunch steps", comp: appStore(chrome),
			action:    Action{Type: ActionRelaunch, Title: "Relaunch Google Chrome", Steps: []string{}},
			wantSteps: []string{"Click Relaunch in Google Chrome."}, wantApp: "chrome",
		},
		{
			// Review Focus 1: an older feed still gives the default steps.
			name: "an older feed with no entries", comp: chrome, action: update, noEntries: true,
			wantSteps: defaultSteps("Google Chrome"),
		},
		{
			name: "a cask that neither the entry nor the product names", comp: chrome, action: update,
			caskroom:  []string{"google-chrome@beta"},
			wantSteps: []string{"Open Google Chrome.", "Choose Google Chrome, then About."}, wantApp: "chrome",
		},
		{
			// R514: an update would not help, so the action stays, but the
			// entry is still set for the description and the links.
			name: "chrome with no fix keeps its action", comp: chrome,
			action:   Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove Google Chrome or limit its use", Steps: []string{}},
			caskroom: []string{"google-chrome"}, unchanged: true, wantApp: "chrome",
		},
		{
			name: "chrome with an unknown fix keeps its action", comp: chrome,
			action:   Action{Type: ActionCheckAdvisory, Title: "Flare cannot tell", Steps: []string{"Read the advisory."}},
			caskroom: []string{"google-chrome"}, unchanged: true, wantApp: "chrome",
		},
		{
			name: "the host engine of Arc with an unknown fix keeps its action", comp: arcEngine,
			action:   Action{Type: ActionCheckAdvisory, Title: "Flare cannot tell", Steps: []string{"Read the advisory."}},
			caskroom: []string{"arc"}, unchanged: true, wantApp: "arc",
		},
		{
			name: "a mapped app with no entry and an unknown fix keeps its action", comp: app("mystery", "com.example.mystery", "/Applications/Mystery.app"),
			action:   Action{Type: ActionCheckAdvisory, Title: "Flare cannot tell", Steps: []string{"Read the advisory."}},
			caskroom: []string{"mystery"}, unchanged: true,
		},
		{
			// The kind decides, not the action type: only an app or the
			// engine of a host browser gets app guidance.
			name: "an npm package is not an app", comp: npm,
			action:   Action{Type: ActionUpdateApp, Title: "Update lodash to 4.17.21", Steps: []string{}},
			caskroom: []string{"google-chrome"}, unchanged: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			caskroom := map[string]bool{}
			for _, c := range tc.caskroom {
				caskroom[c] = true
			}
			es := entries
			if tc.noEntries {
				es = nil
			}
			g := NewAppGuides(es, products, caskroom)
			before := Action{Type: tc.action.Type, Title: tc.action.Title, Command: tc.action.Command, Steps: slices.Clone(tc.action.Steps)}
			fs := []Finding{{Component: tc.comp, Action: tc.action}}
			ApplyAppGuides(fs, g)
			got := fs[0]
			if tc.unchanged {
				if got.Action.Command != before.Command || got.Action.Title != before.Title || !slices.Equal(got.Action.Steps, before.Steps) || got.Action.Type != before.Type {
					t.Errorf("action = %+v, want it unchanged: %+v", got.Action, before)
				}
				switch {
				case tc.wantApp == "" && got.App != nil:
					t.Errorf("App = %s, want nil", got.App.ID)
				case tc.wantApp != "" && (got.App == nil || got.App.ID != tc.wantApp):
					t.Errorf("App = %+v, want %s", got.App, tc.wantApp)
				}
				return
			}
			if got.Action.Type != before.Type || got.Action.Title != before.Title {
				t.Errorf("type and title = %q %q, want %q %q", got.Action.Type, got.Action.Title, before.Type, before.Title)
			}
			if !slices.Equal(got.Action.Steps, tc.wantSteps) {
				t.Errorf("steps = %q\nwant %q", got.Action.Steps, tc.wantSteps)
			}
			if got.Action.Command != tc.wantCommand {
				t.Errorf("command = %q, want %q", got.Action.Command, tc.wantCommand)
			}
			switch {
			case tc.wantApp == "" && got.App != nil:
				t.Errorf("App = %s, want nil", got.App.ID)
			case tc.wantApp != "" && (got.App == nil || got.App.ID != tc.wantApp):
				t.Errorf("App = %+v, want %s", got.App, tc.wantApp)
			}
		})
	}
}
