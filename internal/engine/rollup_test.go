package engine

import (
	"fmt"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func extNC(path, reason string) inventory.NotChecked {
	return extNamed("x", path, reason)
}

func extNamed(name, path, reason string) inventory.NotChecked {
	return inventory.NotChecked{Kind: inventory.KindExtension, Name: name, Location: path, Reason: reason}
}

func TestRollupMakesOneEntryForEachBrowserWithTheCount(t *testing.T) {
	chrome := "/h/Library/Application Support/Google/Chrome"
	var in []inventory.NotChecked
	for i := 0; i < 12; i++ {
		profile := "Default"
		if i%2 == 1 {
			profile = "Profile 1"
		}
		id := fmt.Sprintf("id%d", i)
		in = append(in, extNamed(id, fmt.Sprintf("%s/%s/Extensions/%s", chrome, profile, id), inventory.ReasonNotInMapping))
	}
	in = append(in, extNC("/h/Library/Application Support/Firefox/Profiles/p.default/extensions", inventory.ReasonNotInMapping))
	got := rollupExtensions(in)
	if len(got) != 2 {
		t.Fatalf("want one entry for Chrome and one for Firefox, got %+v", got)
	}
	want := map[string]string{"12 Chrome extensions": chrome, "1 Firefox extension": "/h/Library/Application Support/Firefox"}
	for _, e := range got {
		if loc, ok := want[e.Name]; !ok || loc != e.Location || e.Reason != inventory.ReasonNotInMapping {
			t.Errorf("unexpected entry %+v", e)
		}
	}
}

func TestRollupMakesOneEntryForEachEditorWhenTheFeedHasNoShard(t *testing.T) {
	in := []inventory.NotChecked{
		extNamed("a.one", "/h/.vscode/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNamed("b.two", "/h/.vscode/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNamed("a.one", "/h/.cursor/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNamed("a.one", "/h/.vscode-insiders/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
	}
	names := map[string]bool{}
	for _, e := range rollupExtensions(in) {
		names[e.Name] = true
		if e.Reason != inventory.ReasonEcosystemNotInFeed {
			t.Errorf("reason lost: %+v", e)
		}
	}
	for _, n := range []string{"2 VS Code extensions", "1 Cursor extension", "1 VS Code Insiders extension"} {
		if !names[n] {
			t.Errorf("missing %q in %v", n, names)
		}
	}
}

func TestRollupKeepsEveryOtherEntryAsItIs(t *testing.T) {
	in := []inventory.NotChecked{
		{Kind: inventory.KindApp, Name: "Foo", Location: "/Applications/Foo.app", Reason: inventory.ReasonNotInMapping},
		// A mapped extension whose ecosystem is missing from the feed is one
		// item, not a browser count.
		extNC("/h/Library/Application Support/Google/Chrome/Default/Extensions/id", inventory.ReasonEcosystemNotInFeed),
		extNC("/h/.vscode/extensions/odd-folder", inventory.ReasonUnparsed),
	}
	got := rollupExtensions(in)
	if len(got) != len(in) {
		t.Fatalf("got %+v", got)
	}
	for i := range in {
		if got[i] != in[i] {
			t.Errorf("entry %d changed: %+v", i, got[i])
		}
	}
}

func TestRollupCountsOneExtensionInTwoChromeProfilesOnce(t *testing.T) {
	chrome := "/h/Library/Application Support/Google/Chrome"
	in := []inventory.NotChecked{
		extNamed("same", chrome+"/Default/Extensions/same", inventory.ReasonNotInMapping),
		extNamed("same", chrome+"/Profile 1/Extensions/same", inventory.ReasonNotInMapping),
		extNamed("other", chrome+"/Profile 1/Extensions/other", inventory.ReasonNotInMapping),
	}
	got := rollupExtensions(in)
	if len(got) != 1 || got[0].Name != "2 Chrome extensions" {
		t.Errorf("want one entry that counts 2 distinct extensions, got %+v", got)
	}
}

func TestRollupOnlyReadsPathsAnchoredToTheBrowserAndEditorFolders(t *testing.T) {
	in := []inventory.NotChecked{
		// A project folder that happens to be named Firefox, or .vscode, is
		// not a browser or an editor folder.
		extNC("/h/code/Firefox/x", inventory.ReasonNotInMapping),
		extNC("/h/code/.vscode/other/x", inventory.ReasonEcosystemNotInFeed),
	}
	got := rollupExtensions(in)
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Errorf("entries must stay as they are: %+v", got)
	}
}
