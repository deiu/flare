package inventory

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestWalkSkipsLinksAndSkipFolders(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// The temp folder is itself behind a link on macOS; Walk resolves it.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a/keep.txt", "a/node_modules/skip.txt", "extra/skip2.txt", "a/testdata/case/package-lock.json"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A loop back to the root, a link to a folder outside it and a link to a
	// file outside it.
	if err := os.Symlink(root, filepath.Join(root, "a", "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	var got []string
	_, err = Walk([]string{root}, map[string]bool{"extra": true}, func(path string, d fs.DirEntry) error {
		rel, _ := filepath.Rel(root, path)
		got = append(got, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != filepath.Join("a", "keep.txt") {
		t.Fatalf("walk visited %v, want only a/keep.txt", got)
	}
}

// TestWalkListsTheFoldersItCannotList checks ruling R292: a folder inside a
// chosen folder that the walk cannot list (no permission, as macOS privacy
// gives for Documents when the person chose the home folder) is listed as
// unreadable, once, and the walk still reads its readable siblings. A folder
// that the walk skips by name is never opened, so it is not listed, and a
// file that cannot be read is still given to fn, which has its own error
// path. A chosen folder that is listed already is not listed again.
func TestWalkListsTheFoldersItCannotList(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder with no permissions")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"ok/a.txt", "shut/b.txt", "deep/x/shut/c.txt", "node_modules/d.txt", "secret.txt"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{"shut", "deep/x/shut", "node_modules", "secret.txt"} {
		p = filepath.Join(root, p)
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(p, 0o755) })
	}
	shut, deep := filepath.Join(root, "shut"), filepath.Join(root, "deep", "x", "shut")

	tests := []struct {
		name           string
		folders        Folders
		wantUnreadable []string
	}{
		{"one chosen folder", ResolveFolders([]string{root}), []string{deep, shut}},
		{"a chosen folder inside another lists the inner folder once", ResolveFolders([]string{root, filepath.Join(root, "deep")}), []string{deep, shut}},
		{"a chosen folder that cannot be read is not listed again", ResolveFolders([]string{root, shut}), []string{deep}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			unread, err := tc.folders.Walk(nil, func(path string, d fs.DirEntry) error {
				rel, _ := filepath.Rel(root, path)
				got = append(got, rel)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(got, filepath.Join("ok", "a.txt")) || !slices.Contains(got, "secret.txt") {
				t.Errorf("walk visited %v, want ok/a.txt and the unreadable secret.txt", got)
			}
			if slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "shut") }) {
				t.Errorf("walk visited %v inside a folder that it cannot list", got)
			}
			slices.Sort(unread.Unreadable)
			if !slices.Equal(unread.Unreadable, tc.wantUnreadable) || len(unread.Missing)+len(unread.Errors) != 0 {
				t.Errorf("unreadable = %v, missing = %v, errors = %q, want unreadable %v only", unread.Unreadable, unread.Missing, unread.Errors, tc.wantUnreadable)
			}
		})
	}
}

// TestAFolderThatMacOSPrivacyProtectsIsUnreadable checks that the refusal
// of macOS privacy (EPERM, where a mode gives EACCES) files a folder as
// unreadable, not as an error line, so that the person gets the sentence
// that tells them to give Flare access (ruling R292).
func TestAFolderThatMacOSPrivacyProtectsIsUnreadable(t *testing.T) {
	var f Folders
	f.notReadAt("/Users/a/Documents", &fs.PathError{Op: "open", Path: "/Users/a/Documents", Err: syscall.EPERM})
	if !slices.Equal(f.Unreadable, []string{"/Users/a/Documents"}) || len(f.Errors) != 0 {
		t.Errorf("unreadable = %v, errors = %q, want the folder as unreadable", f.Unreadable, f.Errors)
	}
}

// TestWalkSortsAFolderThatGoesAwayDuringTheScan checks ruling R292 for a
// folder that the resolve saw and the walk did not. A chosen folder that is
// gone or replaced at the walk was not read, so it is listed and the scan
// covers nothing in it; when no chosen folder is left, the walk fails, as a
// scan that read no folder did not run (R290). A folder inside a chosen
// folder that is deleted during the walk (a cache, app data) holds nothing
// installed, so it is skipped with no entry and the scan covers it.
func TestWalkSortsAFolderThatGoesAwayDuringTheScan(t *testing.T) {
	type result struct {
		missing, errs []string // the paths that the error lines start with
		noFolder      bool
	}
	tests := []struct {
		name string
		// setup makes the folders, resolves the chosen ones and changes
		// them after the resolve. It returns the folders and the fn of the
		// walk.
		setup func(t *testing.T, top string) (Folders, func(string, fs.DirEntry) error, result)
	}{
		{"a chosen folder that is gone at the walk is missing", func(t *testing.T, top string) (Folders, func(string, fs.DirEntry) error, result) {
			here, gone := mkdirs(t, top, "here"), mkdirs(t, top, "gone")
			f := ResolveFolders([]string{here, gone})
			removeAll(t, gone)
			return f, nil, result{missing: []string{gone}}
		}},
		{"a chosen folder that is a file at the walk is an error line", func(t *testing.T, top string) (Folders, func(string, fs.DirEntry) error, result) {
			here, swapped := mkdirs(t, top, "here"), mkdirs(t, top, "swapped")
			f := ResolveFolders([]string{here, swapped})
			removeAll(t, swapped)
			if err := os.WriteFile(swapped, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			return f, nil, result{errs: []string{swapped}}
		}},
		{"no chosen folder left at the walk fails it", func(t *testing.T, top string) (Folders, func(string, fs.DirEntry) error, result) {
			gone := mkdirs(t, top, "gone")
			f := ResolveFolders([]string{gone})
			removeAll(t, gone)
			return f, nil, result{missing: []string{gone}, noFolder: true}
		}},
		{"a folder inside a chosen folder that is deleted during the walk is skipped", func(t *testing.T, top string) (Folders, func(string, fs.DirEntry) error, result) {
			mkdirs(t, top, "a")
			later := mkdirs(t, top, "b")
			if err := os.WriteFile(filepath.Join(top, "a", "x.txt"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			// WalkDir reads a before b, so b is deleted after the walk listed
			// the top folder and before it lists b.
			fn := func(string, fs.DirEntry) error { return os.RemoveAll(later) }
			return ResolveFolders([]string{top}), fn, result{}
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			top, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			f, fn, want := tc.setup(t, top)
			if fn == nil {
				fn = func(string, fs.DirEntry) error { return nil }
			}
			unread, err := f.Walk(nil, fn)
			if errors.Is(err, ErrNoFolder) != want.noFolder || (err != nil && !want.noFolder) {
				t.Fatalf("err = %v, want ErrNoFolder %v", err, want.noFolder)
			}
			if !slices.Equal(unread.Missing, want.missing) || len(unread.Unreadable) != 0 {
				t.Errorf("missing = %v, unreadable = %v, want missing %v", unread.Missing, unread.Unreadable, want.missing)
			}
			if len(unread.Errors) != len(want.errs) {
				t.Fatalf("errors = %q, want one line for each of %v", unread.Errors, want.errs)
			}
			for i, p := range want.errs {
				if !strings.HasPrefix(unread.Errors[i], p+": ") {
					t.Errorf("error line %q does not name %s as its path", unread.Errors[i], p)
				}
			}
		})
	}
}

// mkdirs makes the folder name under top and returns its path.
func mkdirs(t *testing.T, top, name string) string {
	t.Helper()
	p := filepath.Join(top, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// removeAll removes a folder that a test made.
func removeAll(t *testing.T, p string) {
	t.Helper()
	if err := os.RemoveAll(p); err != nil {
		t.Fatal(err)
	}
}
