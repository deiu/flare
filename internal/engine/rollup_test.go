package engine

import (
	"fmt"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func extNC(path, reason string) inventory.NotChecked {
	return inventory.NotChecked{Kind: inventory.KindExtension, Name: "x", Location: path, Reason: reason}
}

func TestRollupMakesOneEntryForEachBrowserWithTheCount(t *testing.T) {
	chrome := "/h/Library/Application Support/Google/Chrome"
	var in []inventory.NotChecked
	for i := 0; i < 12; i++ {
		profile := "Default"
		if i%2 == 1 {
			profile = "Profile 1"
		}
		in = append(in, extNC(fmt.Sprintf("%s/%s/Extensions/id%d", chrome, profile, i), inventory.ReasonNotInMapping))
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
		extNC("/h/.vscode/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNC("/h/.vscode/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNC("/h/.cursor/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
		extNC("/h/.vscode-insiders/extensions/extensions.json", inventory.ReasonEcosystemNotInFeed),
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
