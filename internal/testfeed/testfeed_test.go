package testfeed

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

// fileSHA returns the SHA-256 of a published file, and fails when it is absent.
func fileSHA(t *testing.T, outDir, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(outDir, rel))
	if err != nil {
		t.Fatalf("published file is missing: %v", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// verified reads manifest.json in outDir and checks it against the committed
// test public key, as an engine would.
func verified(t *testing.T, outDir string) feed.Manifest {
	t.Helper()
	pub, err := feed.LoadPublicKey(PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(outDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := feed.VerifyManifest(env, pub)
	if err != nil {
		t.Fatalf("the manifest is not signed by the test key: %v", err)
	}
	return m
}

func TestBuildVerifies(t *testing.T) {
	out := t.TempDir()
	built := Build(t, out, "seq1")
	m := verified(t, out)
	if m.Seq != 1 || built.Seq != 1 {
		t.Fatalf("seq = %d (built %d), want 1", m.Seq, built.Seq)
	}
	wantShards := []string{"npm", "pypi", "go", "homebrew", "flare-macapp", "flare-runtime",
		"flare-apple-os", "debian-12", "alpine-v3.20", "kev", "epss", "severity", "epss-alpine", "severity-alpine", "eol", "mapping", "vscode", "apps"}
	for _, s := range wantShards {
		if _, ok := m.Shards[s]; !ok {
			t.Errorf("shard %s is not in the manifest", s)
		}
	}
	if len(m.Shards) != len(wantShards) {
		t.Errorf("manifest has %d shards, want %d", len(m.Shards), len(wantShards))
	}
	for name, sh := range m.Shards {
		if got := fileSHA(t, out, sh.Snapshot.Path); got != sh.Snapshot.SHA256 {
			t.Errorf("snapshot of %s has SHA-256 %s, manifest says %s", name, got, sh.Snapshot.SHA256)
		}
	}
}

func TestBuildAppliesAFolderOfChangesAsADelta(t *testing.T) {
	out := t.TempDir()
	Build(t, out, "seq1", "seq2")
	m := verified(t, out)
	if m.Seq != 2 {
		t.Fatalf("seq = %d, want 2", m.Seq)
	}
	npm := m.Shards["npm"]
	if len(npm.Deltas) != 1 || npm.Deltas[0].From != 1 || npm.Deltas[0].To != 2 {
		t.Fatalf("npm deltas = %+v, want one from seq 1 to 2", npm.Deltas)
	}
	if got := fileSHA(t, out, npm.Deltas[0].Path); got != npm.Deltas[0].SHA256 {
		t.Errorf("npm delta has SHA-256 %s, manifest says %s", got, npm.Deltas[0].SHA256)
	}
	for name, sh := range m.Shards {
		if name != "npm" && len(sh.Deltas) != 0 {
			t.Errorf("shard %s has deltas %+v, but seq2 changes only npm", name, sh.Deltas)
		}
	}
}

func TestBuildGivesTheSameBytesFromAnyFolderOnEveryRun(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	Build(t, first, "seq1", "seq2")
	// Other packages run their tests in their own folder, so the paths of the
	// feed must not depend on where the test runs.
	t.Chdir(t.TempDir())
	Build(t, second, "seq1", "seq2")
	a, err := os.ReadFile(filepath.Join(first, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(second, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Error("two builds of the same folders gave different manifests")
	}
}
