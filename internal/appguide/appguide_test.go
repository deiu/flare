package appguide

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

// base is a valid file; each row of the refusal table changes it in one place.
const base = `apps:
  - id: default
    name: App
    update_steps: ["Open {name}."]
  - id: default-relaunch
    name: App
    update_steps: ["Quit {name} and open it again."]
  - id: chrome
    name: Google Chrome
    bundle_ids: [com.google.Chrome]
    description: A web browser.
    updates: self
    update_steps: ["Open {name}.", "Choose About."]
    relaunch_steps: ["Relaunch {name}."]
    casks: [google-chrome]
    release_notes_url: https://example.com/notes
    homepage_url: https://example.com
  - id: firefox
    name: Firefox
    bundle_ids: [org.mozilla.firefox]
    description: DESC
    updates: homebrew_only
    update_steps: [STEP]
    casks: [firefox, "firefox@esr"]
`

func baseWith(desc, step string) string {
	return strings.NewReplacer("DESC", desc, "STEP", step).Replace(base)
}

func TestParseAcceptsAValidFileAndKeepsItsOrder(t *testing.T) {
	desc := strings.Repeat("d", 140)
	step := strings.Repeat("é", 200)
	g, err := Parse([]byte(baseWith(desc, step)), "test")
	if err != nil {
		t.Fatal(err)
	}
	want := []feed.AppGuide{
		{ID: "default", Name: "App", UpdateSteps: []string{"Open {name}."}},
		{ID: "default-relaunch", Name: "App", UpdateSteps: []string{"Quit {name} and open it again."}},
		{ID: "chrome", Name: "Google Chrome", BundleIDs: []string{"com.google.Chrome"},
			Description: "A web browser.", Updates: feed.UpdatesSelf,
			UpdateSteps:     []string{"Open {name}.", "Choose About."},
			RelaunchSteps:   []string{"Relaunch {name}."},
			Casks:           []string{"google-chrome"},
			ReleaseNotesURL: "https://example.com/notes", HomepageURL: "https://example.com"},
		{ID: "firefox", Name: "Firefox", BundleIDs: []string{"org.mozilla.firefox"},
			Description: desc, Updates: feed.UpdatesHomebrewOnly,
			UpdateSteps: []string{step}, Casks: []string{"firefox", "firefox@esr"}},
	}
	if got := g.Entries(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestParseRefusesAFileThatBreaksARule(t *testing.T) {
	rep := func(old, new string) string {
		if !strings.Contains(base, old) {
			t.Fatalf("base lacks %q", old)
		}
		return strings.Replace(base, old, new, 1)
	}
	seven := `["a", "b", "c", "d", "e", "f", "g"]`
	rows := []struct{ name, file string }{
		{"no id", rep("  - id: chrome\n    name: Google Chrome\n", "  - name: Google Chrome\n")},
		{"uppercase id", rep("id: chrome", "id: Chrome")},
		{"id twice", rep("id: firefox", "id: chrome")},
		{"no name", rep("    name: Google Chrome\n", "")},
		{"no bundle ids", rep("    bundle_ids: [com.google.Chrome]\n", "")},
		{"bundle id in two entries", rep("[org.mozilla.firefox]", "[com.google.Chrome]")},
		{"empty bundle id", rep("[com.google.Chrome]", `[""]`)},
		{"no description", rep("    description: A web browser.\n", "")},
		{"description of 141 runes", baseWith(strings.Repeat("d", 141), "x")},
		{"no updates", rep("    updates: self\n", "")},
		{"unknown updates value", rep("updates: self", "updates: sometimes")},
		{"no update steps", rep(`    update_steps: ["Open {name}.", "Choose About."]`+"\n", "")},
		{"7 update steps", rep(`["Open {name}.", "Choose About."]`, seven)},
		{"step of 201 runes", baseWith("d", strings.Repeat("é", 201))},
		{"7 relaunch steps", rep(`["Relaunch {name}."]`, seven)},
		{"step with another placeholder", rep("Choose About.", "Open {version}.")},
		{"step with a lone brace", rep("Choose About.", "Open { now.")},
		{"tab in a step", rep("Choose About.", "Choose\\tAbout.")},
		{"newline in a step", rep("Choose About.", "Choose\\nAbout.")},
		{"control character in the name", rep("name: Google Chrome", `name: "Google\u0007 Chrome"`)},
		{"http notes link", rep("https://example.com/notes", "http://example.com/notes")},
		{"javascript homepage", rep("homepage_url: https://example.com", "homepage_url: javascript:alert(1)")},
		{"link with no host", rep("https://example.com/notes", "https://")},
		{"cask with a space", rep("[google-chrome]", `["Google Chrome"]`)},
		{"cask with a shell character", rep("[google-chrome]", `["a;rm"]`)},
		{"no default", rep("  - id: default\n    name: App\n    update_steps: [\"Open {name}.\"]\n", "")},
		{"no default-relaunch", rep("id: default-relaunch", "id: other-relaunch")},
		{"default with bundle ids", rep("  - id: default\n", "  - id: default\n    bundle_ids: [a.b]\n")},
		{"default with a description", rep("  - id: default\n", "  - id: default\n    description: x\n")},
		{"default with casks", rep("  - id: default\n", "  - id: default\n    casks: [a]\n")},
		{"default-relaunch with updates", rep("  - id: default-relaunch\n", "  - id: default-relaunch\n    updates: self\n")},
		{"unknown field", rep("    updates: self\n", "    updates: self\n    colour: red\n")},
		{"blank step", rep(`["Relaunch {name}."]`, `["  "]`)},
		{"blank name", rep("name: Google Chrome", `name: "  "`)},
		{"blank description", rep("description: A web browser.", `description: "  "`)},
		{"bidi override in a step", rep("Choose About.", "Choose\\u202eAbout.")},
		{"zero width space in the name", rep("name: Google Chrome", `name: "Google\u200bChrome"`)},
		{"line separator in the description", rep("description: A web browser.", `description: "A\u2028browser."`)},
		{"backtick in a step", rep("Choose About.", "Run `ls`.")},
		{"command substitution in a step", rep("Choose About.", "Run $(ls).")},
		{"backtick in the description", rep("description: A web browser.", "description: A `web` browser.")},
		{"command substitution in the description", rep("description: A web browser.", "description: A $(web) browser.")},
		{"second yaml document", base + "---\napps: []\n"},
		{"empty file", ""},
		{"yaml that does not parse", "apps: [\n"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			_, err := Parse([]byte(r.file), "test")
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestUncoveredNamesTheMacAppsThatNoEntryNames(t *testing.T) {
	products := []feed.Product{
		{ID: "chrome", Kind: "macapp", BundleIDs: []string{"com.google.Chrome"}},
		{ID: "firefox", Kind: "macapp", BundleIDs: []string{"org.mozilla.firefox"}},
		{ID: "firefox-esr", Kind: "macapp", BundleIDs: []string{"org.mozilla.firefox"}},
		{ID: "python", Kind: "runtime"},
		{ID: "openssl", Kind: "formula"},
	}
	onlyFirefox := `apps:
  - {id: default, name: A, update_steps: [x]}
  - {id: default-relaunch, name: A, update_steps: [x]}
  - {id: firefox, name: Firefox, bundle_ids: [org.mozilla.firefox], description: d, updates: self, update_steps: [x]}
`
	g, err := Parse([]byte(onlyFirefox), "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := Uncovered(g, products); !reflect.DeepEqual(got, []string{"chrome"}) {
		t.Fatalf("got %v", got)
	}
	g, err = Parse([]byte(base), "test")
	if err != nil {
		t.Fatal(err)
	}
	if got := Uncovered(g, products); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
