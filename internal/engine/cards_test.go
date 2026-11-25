package engine

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
)

// The banner counts the cards of the Urgent tab, and an entry of the Docker
// group is not a card of its own: the group is (spec 2026-11-25, Part 2).
// The input is made by Compose, so the test reads the shape that the app
// reads.
func TestEachKeyMapsToItsCard(t *testing.T) {
	list := []things.Thing{
		{ID: "repo|/code/api", Kind: things.KindRepo, FindingKeys: []string{"k-api-1", "k-api-2"}},
		{ID: "docker|web:1", Kind: things.KindDockerEntry, FindingKeys: []string{"k-web"}},
		{ID: "docker|redis:7", Kind: things.KindDockerEntry, FindingKeys: []string{"k-redis"}},
	}
	raw, err := json.Marshal(things.Compose(list, nil))
	if err != nil {
		t.Fatal(err)
	}
	got, err := cardsByKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"k-api-1": "repo|/code/api", "k-api-2": "repo|/code/api",
		"k-web": things.GroupID, "k-redis": things.GroupID,
	}
	if !maps.Equal(got, want) {
		t.Fatalf("cards = %v, want %v", got, want)
	}
}

// A scan gives the banner the cards of its things: two new alerts of one
// repo are one card, so the banner has the words of the most urgent alert
// and not "2 new urgent items" (spec 2026-11-25, Part 2, point 3).
func TestTwoNewAlertsOfOneRepoGiveTheBannerOfOneCard(t *testing.T) {
	repo := resolved(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The lodash flaw and the malicious package, in two folders of one repo.
	for dir, from := range map[string]string{"app": "code-npm/input/code/app", "tool": "code-malicious/input/code"} {
		for _, f := range []string{"package.json", "package-lock.json"} {
			body, err := os.ReadFile(filepath.Join(filepath.Dir(testfeed.Root()), "layer1", from, f))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(repo, dir, f), string(body))
		}
	}
	o := codeOptions(t, builtFeed(t, "seq1"))
	runFirstScan(t, o)
	o.Folders, o.NoNotifyState = []string{repo}, false
	out := mustRun(t, o)
	if len(out.Notifications) != 2 {
		t.Fatalf("notifications = %+v, want the lodash flaw and the malicious package", out.Notifications)
	}
	b := out.Banner
	if b == nil || b.Count != 1 || b.Title == "" || !b.Threat {
		t.Fatalf("banner = %+v, want the one card of the repo, with a threat", b)
	}
	for _, n := range out.Notifications {
		if n.Malicious && (b.Title != n.Title || b.Body != n.Action) {
			t.Errorf("banner = %+v, want the words of the malicious alert %+v", b, n)
		}
	}
}
