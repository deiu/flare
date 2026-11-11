package ci

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// env is one test's fake bucket and the settings that state.sh reads.
type env struct {
	t     *testing.T
	root  string
	creds string
	extra []string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if _, err := exec.LookPath("zstd"); err != nil {
		t.Skip("zstd is not installed")
	}
	// Go's test cache keys on the files that a test opens, so a change to
	// the script or the fake makes the test run again.
	for _, f := range []string{"state.sh", "testdata/aws", "testdata/date"} {
		if _, err := os.ReadFile(f); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	creds := filepath.Join(t.TempDir(), "state.credentials")
	if err := os.WriteFile(creds, []byte("access_key_id=testid\nsecret_access_key=testsecret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, root: root, creds: creds}
}

// run runs state.sh with the fake aws first on PATH. It returns the exit code
// and the output of both streams.
func (e *env) run(args ...string) (int, string) {
	e.t.Helper()
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		e.t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{"state.sh"}, args...)...)
	cmd.Env = append(os.Environ(),
		"PATH="+testdata+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_S3_ROOT="+e.root,
		"FLARE_STATE_CREDENTIALS="+e.creds,
		"FLARE_STATE_ENDPOINT=https://example.invalid",
	)
	cmd.Env = append(cmd.Env, e.extra...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err = cmd.Run()
	if err == nil {
		return 0, out.String()
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), out.String()
	}
	e.t.Fatal(err)
	return -1, ""
}

func (e *env) bucketFile(key string) string {
	return filepath.Join(e.root, "flare-state", key)
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// readTree returns every file below dir, by relative name, with its bytes.
func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		got[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func equalTrees(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got files %v, want %v", keys(got), keys(want))
	}
	for name, body := range want {
		if g, ok := got[name]; !ok || g != body {
			t.Fatalf("file %s: got %q (present %v), want %q", name, g, ok, body)
		}
	}
}

func keys(m map[string]string) []string {
	var k []string
	for name := range m {
		k = append(k, name)
	}
	sort.Strings(k)
	return k
}

func mustRun(t *testing.T, e *env, args ...string) {
	t.Helper()
	if code, out := e.run(args...); code != 0 {
		t.Fatalf("state.sh %v exited %d: %s", args, code, out)
	}
}

func TestStatePutThenGetRestoresTheSameFiles(t *testing.T) {
	e := newEnv(t)
	files := map[string]string{
		"pipeline.db":         "database",
		"pipeline.db-wal":     "wal",
		"feed/manifest.json":  "{}",
		"cache/x":             "cached",
		"feed/shards/a/1.zst": "shard",
	}
	src := t.TempDir()
	writeFiles(t, src, files)
	mustRun(t, e, "put", src)

	dst := filepath.Join(t.TempDir(), "restored")
	mustRun(t, e, "get", dst)
	equalTrees(t, readTree(t, dst), files)
}

func TestStatePutLeavesOutEveryOtherFile(t *testing.T) {
	e := newEnv(t)
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"pipeline.db":        "database",
		"feed/manifest.json": "{}",
		"feed.key":           "secret",
		"r2.credentials":     "secret",
		"pipeline.db.lock":   "lock",
	})
	mustRun(t, e, "put", src)

	dst := filepath.Join(t.TempDir(), "restored")
	mustRun(t, e, "get", dst)
	equalTrees(t, readTree(t, dst), map[string]string{"pipeline.db": "database", "feed/manifest.json": "{}"})
}

func TestStatePutRefusesAFolderWithoutADatabaseOrAFeed(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"no database": {"feed/manifest.json": "{}", "cache/x": "c"},
		"no feed":     {"pipeline.db": "database", "cache/x": "c"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			src := t.TempDir()
			writeFiles(t, src, files)
			if code, out := e.run("put", src); code != 1 {
				t.Fatalf("exit %d, want 1: %s", code, out)
			}
			if _, err := os.Stat(e.bucketFile("current")); err == nil {
				t.Fatal("the pointer was written")
			}
		})
	}
}

func TestStateGetWithNoPointerExitsThree(t *testing.T) {
	e := newEnv(t)
	dst := t.TempDir()
	if code, out := e.run("get", dst); code != 3 {
		t.Fatalf("exit %d, want 3: %s", code, out)
	}
	if got := readTree(t, dst); len(got) != 0 {
		t.Fatalf("data folder holds %v, want nothing", keys(got))
	}
}

func TestStateGetRefusesAnArchiveWithOtherBytes(t *testing.T) {
	e := newEnv(t)
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"pipeline.db": "database", "feed/manifest.json": "{}"})
	mustRun(t, e, "put", src)

	archives, _ := filepath.Glob(e.bucketFile("states/*.tar.zst"))
	if len(archives) != 1 {
		t.Fatalf("got archives %v, want one", archives)
	}
	// The other bytes are a valid archive too, so that only the SHA-256
	// check can refuse them.
	other := newEnv(t)
	otherSrc := t.TempDir()
	writeFiles(t, otherSrc, map[string]string{"pipeline.db": "other database", "feed/manifest.json": "{}"})
	mustRun(t, other, "put", otherSrc)
	otherArchives, _ := filepath.Glob(other.bucketFile("states/*.tar.zst"))
	b, err := os.ReadFile(otherArchives[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archives[0], b, 0o644); err != nil {
		t.Fatal(err)
	}

	dst := t.TempDir()
	if code, out := e.run("get", dst); code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, out)
	}
	if got := readTree(t, dst); len(got) != 0 {
		t.Fatalf("data folder holds %v, want nothing", keys(got))
	}
}

// Every run of the workflow saves over a state that is already there, so the
// second put is the normal case. Run 42914312276 restored an old state
// because a put left "current" on the archive before it.
func TestStateSecondPutMovesThePointerToItsArchive(t *testing.T) {
	e := newEnv(t)
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"pipeline.db": "first", "feed/manifest.json": "{}"})
	e.extra = []string{"FAKE_NOW=20260102T030405Z"}
	mustRun(t, e, "put", src)

	second := map[string]string{"pipeline.db": "second", "feed/manifest.json": "{}"}
	writeFiles(t, src, second)
	e.extra = []string{"FAKE_NOW=20260102T030406Z"}
	mustRun(t, e, "put", src)
	e.extra = nil

	dst := filepath.Join(t.TempDir(), "restored")
	mustRun(t, e, "get", dst)
	equalTrees(t, readTree(t, dst), second)
}

func TestStateFailedArchiveUploadKeepsTheOldPointer(t *testing.T) {
	e := newEnv(t)
	first := map[string]string{"pipeline.db": "first", "feed/manifest.json": "{}"}
	src := t.TempDir()
	writeFiles(t, src, first)
	mustRun(t, e, "put", src)
	pointer, err := os.ReadFile(e.bucketFile("current"))
	if err != nil {
		t.Fatal(err)
	}

	writeFiles(t, src, map[string]string{"pipeline.db": "second", "feed/manifest.json": "{}"})
	e.extra = []string{"FAKE_S3_FAIL=states/", "FAKE_NOW=20260102T030405Z"}
	if code, out := e.run("put", src); code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, out)
	}
	e.extra = nil

	after, err := os.ReadFile(e.bucketFile("current"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(pointer) {
		t.Fatalf("pointer changed from %q to %q", pointer, after)
	}
	dst := filepath.Join(t.TempDir(), "restored")
	mustRun(t, e, "get", dst)
	equalTrees(t, readTree(t, dst), first)
}

func TestStatePruneKeepsTheNewestAndTheCurrent(t *testing.T) {
	e := newEnv(t)
	names := []string{
		"20260101T000000Z-a.tar.zst",
		"20260102T000000Z-b.tar.zst",
		"20260103T000000Z-c.tar.zst",
		"20260104T000000Z-d.tar.zst",
		"20260105T000000Z-e.tar.zst",
	}
	for _, n := range names {
		writeFiles(t, filepath.Join(e.root, "flare-state"), map[string]string{"states/" + n: "x"})
	}
	writeFiles(t, filepath.Join(e.root, "flare-state"), map[string]string{
		"current": "key=states/" + names[0] + "\nsha256=00\n",
	})
	e.extra = []string{"FLARE_STATE_KEEP=3"}
	mustRun(t, e, "prune")

	var left []string
	for k := range readTree(t, filepath.Join(e.root, "flare-state", "states")) {
		left = append(left, k)
	}
	sort.Strings(left)
	want := []string{names[0], names[2], names[3], names[4]}
	if strings.Join(left, ",") != strings.Join(want, ",") {
		t.Fatalf("left %v, want %v", left, want)
	}
}

func TestStateSendsTheR2ChecksumSettings(t *testing.T) {
	e := newEnv(t)
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"pipeline.db": "database", "feed/manifest.json": "{}"})
	mustRun(t, e, "put", src)

	log, err := os.ReadFile(filepath.Join(e.root, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("the fake aws got no call")
	}
	for _, l := range lines {
		for _, want := range []string{"request=when_required", "response=when_required", "region=auto"} {
			if !strings.Contains(l, want) {
				t.Fatalf("call %q lacks %q", l, want)
			}
		}
	}
}

func TestStatePutWithATakenKeyKeepsTheCurrentState(t *testing.T) {
	e := newEnv(t)
	first := map[string]string{"pipeline.db": "first", "feed/manifest.json": "{}"}
	src := t.TempDir()
	writeFiles(t, src, first)
	e.extra = []string{"FAKE_NOW=20260102T030405Z"}
	mustRun(t, e, "put", src)
	pointer, err := os.ReadFile(e.bucketFile("current"))
	if err != nil {
		t.Fatal(err)
	}
	archives, _ := filepath.Glob(e.bucketFile("states/*.tar.zst"))
	archive, err := os.ReadFile(archives[0])
	if err != nil {
		t.Fatal(err)
	}

	writeFiles(t, src, map[string]string{"pipeline.db": "second", "feed/manifest.json": "{}"})
	if code, out := e.run("put", src); code != 1 {
		t.Fatalf("exit %d, want 1: %s", code, out)
	}
	after, _ := os.ReadFile(e.bucketFile("current"))
	archiveAfter, _ := os.ReadFile(archives[0])
	if string(after) != string(pointer) || !bytes.Equal(archiveAfter, archive) {
		t.Fatal("the pointer or its archive changed")
	}
	dst := filepath.Join(t.TempDir(), "restored")
	mustRun(t, e, "get", dst)
	equalTrees(t, readTree(t, dst), first)
}

func TestStatePutLeavesNoMacMetadataInTheArchive(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS tar writes extended attributes")
	}
	e := newEnv(t)
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"feed/manifest.json": "{}", "pipeline.db": "database"})
	if out, err := exec.Command("xattr", "-w", "com.example.test", "x", filepath.Join(src, "feed/manifest.json")).CombinedOutput(); err != nil {
		t.Fatalf("xattr: %v: %s", err, out)
	}
	mustRun(t, e, "put", src)

	archives, _ := filepath.Glob(e.bucketFile("states/*.tar.zst"))
	raw, err := exec.Command("sh", "-c", `zstd -dc "$1"`, "sh", archives[0]).Output()
	if err != nil {
		t.Fatal(err)
	}
	// The pax headers of extended attributes (macOS tar writes them for
	// the provenance mark of every file) are in the raw bytes, not in the
	// list of members.
	if bytes.Contains(raw, []byte("xattr")) {
		t.Fatal("the archive holds extended attributes")
	}
	list, err := exec.Command("sh", "-c", `zstd -dc "$1" | tar -tf -`, "sh", archives[0]).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Split(string(list), "\n") {
		if strings.HasPrefix(filepath.Base(name), "._") {
			t.Fatalf("the archive holds %s", name)
		}
	}
}
