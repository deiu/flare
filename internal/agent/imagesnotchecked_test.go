package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// notPulled is a base image of a Dockerfile that is not on the Mac, as the
// Docker scan lists it.
func notPulled(dockerfile, ref string) inventory.NotChecked {
	return inventory.NotChecked{Kind: inventory.KindBaseImage, Name: ref, Location: dockerfile, Reason: inventory.ReasonImageNotPulled}
}

// imagesOf reads the images_not_checked fields of a tool answer: the pairs
// "dockerfile image", the count, and whether the note is there.
func imagesOf(t *testing.T, r toolResult) (pairs []string, count int, note bool) {
	t.Helper()
	if r.isError {
		t.Fatalf("error result: %s (%s)", r.body["error"], r.code())
	}
	var list []imageNotChecked
	if raw, ok := r.body["images_not_checked"]; ok {
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
	}
	for _, i := range list {
		pairs = append(pairs, i.Dockerfile+" "+i.Image)
	}
	if raw, ok := r.body["images_not_checked_count"]; ok {
		if err := json.Unmarshal(raw, &count); err != nil {
			t.Fatal(err)
		}
	}
	_, note = r.body["images_not_checked_note"]
	return pairs, count, note
}

// TestARepoUpdateGivesTheBaseImagesThatWereNotChecked is P6 of dry run 5: the
// plan named only the npm folder, and the repo then read as clean although
// its Dockerfile's base image was not on the Mac and so was not checked. The
// sibling folder with a shared name prefix must not match.
func TestARepoUpdateGivesTheBaseImagesThatWereNotChecked(t *testing.T) {
	saved := `[{"id":"repo|/repos/seed","kind":"repo","finding_keys":["k1"],"plan":[{"folder":"/repos/seed","steps":[{"kind":"update","commands":["npm install 'a@1.0.1'"]}]}]},` +
		`{"id":"repo|/repos/seedling","kind":"repo","finding_keys":["k2"],"plan":[{"folder":"/repos/seedling","steps":[{"kind":"update","commands":["npm install 'b@1.0.1'"]}]}]},` +
		`{"id":"repo|/repos/clean","kind":"repo","finding_keys":["k3"]}]`
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Things = json.RawMessage(saved)
	out.Done = json.RawMessage(`[{"id":"repo|/repos/gone","name":"gone","place":"code","kind":"repo","when":"today","done_at":"2026-11-02T10:00:00Z","finding_count":1}]`)
	out.NotChecked = []inventory.NotChecked{
		notPulled("/repos/seed/Dockerfile", "node:24-alpine"),
		notPulled("/repos/seed/services/api/Dockerfile", "golang:1.25"),
		notPulled("/repos/seedling/Dockerfile", "python:3.13"),
		notPulled("/repos/gone/Dockerfile", "node:22"),
		notPulled("relative/Dockerfile", "node:20"),
		{Kind: inventory.KindBaseImage, Name: "node:18", Location: "/repos/seed/old/Dockerfile", Reason: inventory.ReasonNotInMapping},
	}
	saveOutput(t, o, out)
	c := startServer(t, o)

	for _, tool := range []string{"flare_repo_plan", "flare_update"} {
		pairs, count, note := imagesOf(t, c.tool(tool, map[string]any{"update_id": "repo|/repos/seed"}))
		want := []string{"/repos/seed/Dockerfile node:24-alpine", "/repos/seed/services/api/Dockerfile golang:1.25"}
		if !slices.Equal(pairs, want) || count != 2 || !note {
			t.Errorf("%s of seed: images %q, count %d, note %v; want %q, 2, a note", tool, pairs, count, note, want)
		}
		pairs, count, _ = imagesOf(t, c.tool(tool, map[string]any{"update_id": "repo|/repos/seedling"}))
		if want := []string{"/repos/seedling/Dockerfile python:3.13"}; !slices.Equal(pairs, want) || count != 1 {
			t.Errorf("%s of seedling: images %q, count %d; want %q, 1", tool, pairs, count, want)
		}
		if r := c.tool(tool, map[string]any{"update_id": "repo|/repos/clean"}); tool == "flare_update" {
			if _, ok := r.body["images_not_checked"]; ok {
				t.Errorf("%s of a repo with no such image gives the field", tool)
			}
		}
	}

	// The harm is after the fix, when the repo is done.
	r := c.tool("flare_update", map[string]any{"update_id": "repo|/repos/gone"})
	if _, ok := r.body["done_update"]; !ok {
		t.Fatalf("flare_update of the done repo: %v", r.body)
	}
	if pairs, count, note := imagesOf(t, r); !slices.Equal(pairs, []string{"/repos/gone/Dockerfile node:22"}) || count != 1 || !note {
		t.Errorf("done_update: images %q, count %d, note %v; want the one Dockerfile and a note", pairs, count, note)
	}
}

// TestTheBaseImagesThatWereNotCheckedAreCappedAndCounted checks the cap of
// the list and that the count still says how many there are.
func TestTheBaseImagesThatWereNotCheckedAreCappedAndCounted(t *testing.T) {
	var nc []inventory.NotChecked
	for i := range maxImagesNotChecked + 2 {
		nc = append(nc, notPulled(fmt.Sprintf("/repos/big/s%02d/Dockerfile", i), "node:24"))
	}
	out := finding.NewOutput()
	got := imagesNotCheckedOf(withNotChecked(out, nc), "repo|/repos/big")
	list, _ := got["images_not_checked"].([]imageNotChecked)
	if len(list) != maxImagesNotChecked || got["images_not_checked_count"] != maxImagesNotChecked+2 {
		t.Errorf("list of %d, count %v; want %d and %d", len(list), got["images_not_checked_count"], maxImagesNotChecked, maxImagesNotChecked+2)
	}
	if imagesNotCheckedOf(withNotChecked(out, nc), "app|/Applications/A.app") != nil {
		t.Error("an update that is not a repo gives the field")
	}
}

func withNotChecked(out finding.Output, nc []inventory.NotChecked) finding.Output {
	out.NotChecked = nc
	return out
}
