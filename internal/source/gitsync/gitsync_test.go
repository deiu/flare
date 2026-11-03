package gitsync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.email=t@t", "-c", "user.name=t", "-c", "commit.gpgsign=false", "-C", dir}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	return repo
}

func commit(t *testing.T, repo string) {
	t.Helper()
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "c")
}

func TestGitSyncChanges(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/a.json", `{"a":1}`)
	write(t, repo, "advisories/b.json", `{"b":1}`)
	write(t, repo, "advisories/notes.txt", `x`)
	write(t, repo, "other/c.json", `{}`)
	commit(t, repo)
	url := "file://" + repo
	dir := filepath.Join(t.TempDir(), "git", "clone")
	ctx := context.Background()

	ch, err := Sync(ctx, url, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ch.Changed)
	if !ch.Full || !reflect.DeepEqual(ch.Changed, []string{"advisories/a.json", "advisories/b.json"}) || len(ch.Deleted) != 0 {
		t.Fatalf("first sync = %+v", ch)
	}

	write(t, repo, "advisories/a.json", `{"a":2}`)
	write(t, repo, "advisories/new.json", `{"n":1}`)
	if err := os.Remove(filepath.Join(repo, "advisories", "b.json")); err != nil {
		t.Fatal(err)
	}
	commit(t, repo)
	ch, err = Sync(ctx, url, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ch.Changed)
	if ch.Full || !reflect.DeepEqual(ch.Changed, []string{"advisories/a.json", "advisories/new.json"}) ||
		!reflect.DeepEqual(ch.Deleted, []string{"advisories/b.json"}) {
		t.Fatalf("second sync = %+v", ch)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "advisories", "a.json")); string(b) != `{"a":2}` {
		t.Errorf("working tree not updated: %q", b)
	}

	ch, err = Sync(ctx, url, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	if ch.Full || len(ch.Changed) != 0 || len(ch.Deleted) != 0 {
		t.Fatalf("no-op sync = %+v", ch)
	}
}

func TestGitSyncRename(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/old.json", `{"content":"long enough content to be detected as a rename"}`)
	commit(t, repo)
	url := "file://" + repo
	dir := filepath.Join(t.TempDir(), "clone")
	if _, err := Sync(context.Background(), url, dir, "advisories"); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "mv", "advisories/old.json", "advisories/new.json")
	commit(t, repo)
	ch, err := Sync(context.Background(), url, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ch.Changed, []string{"advisories/new.json"}) || !reflect.DeepEqual(ch.Deleted, []string{"advisories/old.json"}) {
		t.Fatalf("rename = %+v", ch)
	}
}

func TestGitSyncBrokenCloneIsReplaced(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/a.json", `{}`)
	commit(t, repo)
	dir := filepath.Join(t.TempDir(), "clone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "junk", "x")
	ch, err := Sync(context.Background(), "file://"+repo, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Full || len(ch.Changed) != 1 {
		t.Fatalf("sync = %+v", ch)
	}
}

func TestGitSyncErrorOnBadURL(t *testing.T) {
	newRepo(t)
	dir := filepath.Join(t.TempDir(), "clone")
	if _, err := Sync(context.Background(), "file://"+filepath.Join(t.TempDir(), "missing"), dir, "advisories"); err == nil {
		t.Fatal("want error")
	}
}

func TestGitSyncNestedDirDoesNotTouchParent(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/a.json", `{}`)
	commit(t, repo)

	parent := t.TempDir()
	git(t, parent, "init", "-q")
	write(t, parent, "work.txt", "mine")
	commit(t, parent)
	write(t, parent, "work.txt", "uncommitted")
	head, _ := exec.Command("git", "-C", parent, "rev-parse", "HEAD").Output()

	dir := filepath.Join(parent, "cache", "clone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ch, err := Sync(context.Background(), "file://"+repo, dir, "advisories")
	if err != nil {
		t.Fatal(err)
	}
	if !ch.Full || len(ch.Changed) != 1 {
		t.Fatalf("sync = %+v", ch)
	}
	if b, _ := os.ReadFile(filepath.Join(parent, "work.txt")); string(b) != "uncommitted" {
		t.Errorf("parent file = %q", b)
	}
	if got, _ := exec.Command("git", "-C", parent, "rev-parse", "HEAD").Output(); string(got) != string(head) {
		t.Errorf("parent HEAD moved")
	}
}

func TestGitSyncOriginChangeReclones(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/a.json", `{}`)
	commit(t, repo)
	other := newRepo(t)
	write(t, other, "advisories/z.json", `{}`)
	commit(t, other)
	dir := filepath.Join(t.TempDir(), "clone")
	if _, err := Sync(context.Background(), "file://"+repo, dir, "advisories"); err != nil {
		t.Fatal(err)
	}
	ch, err := Sync(context.Background(), "file://"+other, dir, "advisories")
	if err != nil || !ch.Full || !reflect.DeepEqual(ch.Changed, []string{"advisories/z.json"}) {
		t.Fatalf("sync = %+v, %v", ch, err)
	}
}

func TestGitSyncSkipsSymlinksAndEmptySubdir(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, "advisories/a.json", `{}`)
	if err := os.Symlink("a.json", filepath.Join(repo, "advisories", "link.json")); err != nil {
		t.Fatal(err)
	}
	commit(t, repo)
	dir := filepath.Join(t.TempDir(), "clone")
	ch, err := Sync(context.Background(), "file://"+repo, dir, "advisories")
	if err != nil || !reflect.DeepEqual(ch.Changed, []string{"advisories/a.json"}) {
		t.Fatalf("sync = %+v, %v", ch, err)
	}
	if _, err := Sync(context.Background(), "file://"+repo, dir, ""); err == nil {
		t.Error("empty subdir: want error")
	}
}

func TestGitArgsLowSpeedOnNetworkCommands(t *testing.T) {
	cases := []struct {
		dir  string
		args []string
		want string
	}{
		{"", []string{"clone", "--depth", "1", "u", "d"}, "-c core.hooksPath=/dev/null -c http.lowSpeedLimit=1000 -c http.lowSpeedTime=60 clone --depth 1 u d"},
		{"d", []string{"fetch", "--depth", "1", "origin", "HEAD"}, "-c core.hooksPath=/dev/null -c http.lowSpeedLimit=1000 -c http.lowSpeedTime=60 -C d fetch --depth 1 origin HEAD"},
		{"d", []string{"diff", "HEAD"}, "-c core.hooksPath=/dev/null -C d diff HEAD"},
	}
	for _, c := range cases {
		if got := strings.Join(gitArgs(c.dir, c.args), " "); got != c.want {
			t.Errorf("gitArgs(%q, %v) = %q, want %q", c.dir, c.args, got, c.want)
		}
	}
}
