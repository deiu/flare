package scripts

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The app bundle ships flare-engine and Sparkle, and their licenses ask that
// the notice go with the binary. The test writes the module part again and
// compares it with the end of the committed file, so a go.mod bump, a new
// license file of a module, or a change of the generator that is not run
// again fails here, before a release ships a module with no notice. The Go
// and Sparkle parts need a swift build, so only the Sparkle version is
// checked.
func TestTheNoticesNameEveryModuleThatTheAppShips(t *testing.T) {
	notices, err := os.ReadFile("../app/Resources/THIRD_PARTY_NOTICES.txt")
	if err != nil {
		t.Fatal(err)
	}
	text := string(notices)

	modules := filepath.Join(t.TempDir(), "modules.txt")
	cmd := exec.Command("go", "run", "./scripts/third-party-notices", "-modules-only", "-out", modules)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("third-party-notices: %v\n%s", err, out)
	}
	want, err := os.ReadFile(modules)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(text, string(want)) {
		t.Errorf("the module part of app/Resources/THIRD_PARTY_NOTICES.txt is not current; run go run ./scripts/third-party-notices")
	}

	resolved, err := os.ReadFile("../app/Package.resolved")
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Pins []struct {
			Identity string
			State    struct{ Version string }
		}
	}
	if err := json.Unmarshal(resolved, &r); err != nil {
		t.Fatal(err)
	}
	for _, p := range r.Pins {
		if p.Identity == "sparkle" && !strings.Contains(text, "==== Sparkle "+p.State.Version+" ====") {
			t.Errorf("no notice for Sparkle %s; run go run ./scripts/third-party-notices", p.State.Version)
		}
	}
}
