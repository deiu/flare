package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/things"
)

// TestWriteTheAppDockerFixture writes the app's Docker fixture,
// app/Tests/FlareKitTests/Fixtures/docker-output.json, from a scan of the
// Mac of groupMac with a fake Docker (ruling R572). The CLI never fakes
// Docker, so scripts/app-fixture.sh cannot make this output; it runs this
// test after the main fixture. The test runs only with FLARE_WRITE_FIXTURE=1,
// because it writes into the app's tests and a normal go test must not.
func TestWriteTheAppDockerFixture(t *testing.T) {
	if os.Getenv("FLARE_WRITE_FIXTURE") != "1" {
		t.Skip("set FLARE_WRITE_FIXTURE=1 to write the app's Docker fixture")
	}
	// Every temp folder of the test sits under one parent, so one rewrite
	// gives each path the /tmp/flare-fixture form of scripts/app-fixture.sh.
	base := filepath.Dir(t.TempDir())
	o, repo, d := groupMac(t)
	// The running container is a Compose service of the repo with a port
	// open to the network, so the fixture holds a container folder, its
	// Compose command and the exposed flag. A stopped container of the same
	// image gives the view both states and the summary one of each.
	d.containers[0].Project, d.containers[0].WorkingDir = "app", repo
	d.containers[0].ConfigFiles = filepath.Join(repo, "compose.yaml")
	d.containers[0].Ports = []docker.Port{{IP: "0.0.0.0", PublicPort: 8080}}
	d.containers = append(d.containers, docker.Container{Name: "api-old", State: "exited", ImageRef: "web:1", ImageID: "sha256:web"})
	// Only the docker area: the Mac of the test has no app or runtime, and
	// an empty mac area would add nothing but not checked lines.
	o.Areas = []string{AreaDocker}
	out := scanAt(t, o, 1, false)

	// A thin fixture would let the app's tests pass on a group with an
	// empty section, so each section that the app reads must have an entry.
	_, group := outGroup(t, out)
	if group == nil || group.Docker == nil {
		t.Fatal("the scan gave no Docker group")
	}
	g := group.Docker
	if len(g.Repos) == 0 || len(g.Containers) == 0 || len(g.NoFix) == 0 || len(g.Unused) == 0 || len(g.NotChecked) == 0 {
		t.Fatalf("group = %+v, want repos, containers, no fix, unused and not checked lines", g)
	}
	if g.Summary.Running == 0 || g.Summary.Stopped == 0 {
		t.Fatalf("summary = %+v, want a running and a stopped container", g.Summary)
	}
	if c := g.Containers[0].Entry; c == nil || len(c.Containers) == 0 || c.Containers[0].Folder == "" || !c.Containers[0].Exposed {
		t.Fatalf("containers entry = %+v, want a container with its folder that is exposed", g.Containers[0].Entry)
	}
	alsoUsed := false
	for _, e := range things.Flatten([]things.Thing{*group}) {
		alsoUsed = alsoUsed || (e.Entry != nil && len(e.Entry.AlsoUsedBy) > 0)
	}
	if !alsoUsed {
		t.Fatal("no entry names another entry that uses its image, want one")
	}
	if out.Banner == nil || len(out.Notifications) == 0 {
		t.Fatal("the scan recorded no alert, want one so that the app's alert tests read a Docker alert")
	}
	if group.When != things.Today {
		t.Fatalf("group when = %s, want today", group.When)
	}

	// The CLI writes the output with this encoder and indent
	// (cmd/flare-engine/scan.go), so the fixture has the same bytes.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		t.Fatal(err)
	}
	// The resolved form (/private/var/...) goes first, because the other
	// form is a part of it.
	text := strings.ReplaceAll(buf.String(), resolved(t, base), "/tmp/flare-fixture")
	text = strings.ReplaceAll(text, base, "/tmp/flare-fixture")
	// The fixture goes into Git, so it must not name this Mac
	// (inventory-stays-on-the-mac), as the guard of scripts/app-fixture.sh.
	home, _ := os.UserHomeDir()
	for _, mac := range []string{"/Users/", "/private/", "/var/folders", home} {
		if mac != "" && strings.Contains(text, mac) {
			t.Fatalf("the output still names this Mac (%s); no fixture written", mac)
		}
	}
	path := filepath.Join("..", "..", "app", "Tests", "FlareKitTests", "Fixtures", "docker-output.json")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}
