package inventory

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestResolveFoldersSortsEachFolderByWhatItFound checks the rule that keeps
// one chosen folder from stopping the scan of the others (ruling R290): a
// folder that is gone is listed as missing at the path where its files were,
// a folder that cannot be read is listed as unreadable, a folder that cannot
// be opened for another reason gives an error line about its path, the rest
// are read, and only when no folder can be read does the whole scan fail.
func TestResolveFoldersSortsEachFolderByWhatItFound(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mkdir := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	here := mkdir(filepath.Join(top, "here"))
	gone := filepath.Join(top, "gone")
	file := filepath.Join(top, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A folder under a file cannot exist, and the error is not "not
	// found", so it stands for every other error.
	underFile := filepath.Join(file, "sub")
	// A folder that Flare has no permission to read: chmod 000 here, or a
	// folder that macOS privacy protects (Documents, a removable volume).
	locked := mkdir(filepath.Join(top, "locked"))
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	// A gone folder reached through a link in its parent path (as /tmp is
	// on macOS), and a chosen link whose target is gone (an unplugged
	// volume). The scans stored their files under the resolved path.
	real := mkdir(filepath.Join(top, "real"))
	if err := os.Symlink(real, filepath.Join(top, "parentlink")); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(top, "dangling")
	if err := os.Symlink(filepath.Join(top, "disk", "code"), dangling); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name           string
		roots          []string
		wantResolved   []string
		wantMissing    []string
		wantUnreadable []string
		wantErrors     []string // the paths that the error lines start with
		wantNone       bool
		root           bool // the row needs a user that permissions stop
	}{
		{"a present folder is read", []string{here}, []string{here}, nil, nil, nil, false, false},
		{"a gone folder is missing and the present one is read", []string{gone, here}, []string{here}, []string{gone}, nil, nil, false, false},
		{"a folder that cannot be read is unreadable and the present one is read", []string{locked, here}, []string{here}, nil, []string{locked}, nil, false, true},
		{"a folder that cannot be opened is an error line and the present one is read", []string{underFile, here}, []string{here}, nil, nil, []string{underFile}, false, false},
		{"a gone folder behind a parent link is missing at its resolved path", []string{filepath.Join(top, "parentlink", "gone"), here}, []string{here}, []string{filepath.Join(real, "gone")}, nil, nil, false, false},
		{"a link whose target is gone is missing at the target", []string{dangling, here}, []string{here}, []string{filepath.Join(top, "disk", "code")}, nil, nil, false, false},
		{"a scan with no folder it can read fails", []string{gone, underFile}, nil, nil, nil, nil, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.root && os.Geteuid() == 0 {
				t.Skip("root reads a folder with no permissions")
			}
			got := ResolveFolders(tc.roots)
			if tc.wantNone {
				if !errors.Is(got.Err(), ErrNoFolder) {
					t.Fatalf("Err = %v, want ErrNoFolder", got.Err())
				}
				return
			}
			if err := got.Err(); err != nil {
				t.Fatalf("Err = %v", err)
			}
			if !slices.Equal(got.Resolved, tc.wantResolved) {
				t.Errorf("resolved = %v, want %v", got.Resolved, tc.wantResolved)
			}
			if !slices.Equal(got.Missing, tc.wantMissing) {
				t.Errorf("missing = %v, want %v", got.Missing, tc.wantMissing)
			}
			if !slices.Equal(got.Unreadable, tc.wantUnreadable) {
				t.Errorf("unreadable = %v, want %v", got.Unreadable, tc.wantUnreadable)
			}
			if len(got.Errors) != len(tc.wantErrors) {
				t.Fatalf("errors = %q, want one line for each of %v", got.Errors, tc.wantErrors)
			}
			for i, p := range tc.wantErrors {
				if !strings.HasPrefix(got.Errors[i], p+": ") {
					t.Errorf("error line %q does not name %s as its path", got.Errors[i], p)
				}
			}
		})
	}
}

// TestFoldersCoverOnlyWhatTheScanRead checks that a scan covers a path
// only when the deepest chosen folder that holds it was read (ruling R290).
// A gone /a/sub inside a read /a is not covered, or the scan of /a would
// delete the stored findings of /a/sub as fixed; a read /a/b inside an /a
// that cannot be listed is covered, or its things would never be checked.
func TestFoldersCoverOnlyWhatTheScanRead(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, c := filepath.Join(top, "a"), filepath.Join(top, "c")
	for _, d := range []string{a, filepath.Join(c, "b")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// c can be passed through but not listed.
	if err := os.Chmod(c, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(c, 0o755) })
	goneInside := ResolveFolders([]string{a, filepath.Join(a, "sub")})
	readInside := ResolveFolders([]string{c, filepath.Join(c, "b")})
	tests := []struct {
		name    string
		folders Folders
		path    string
		want    bool
		perms   bool // the row needs a user that permissions stop
	}{
		{"a file in a folder that was read", goneInside, filepath.Join(a, "x", "package-lock.json"), true, false},
		{"the folder that was read", goneInside, a, true, false},
		{"a file in a gone folder inside it", goneInside, filepath.Join(a, "sub", "package-lock.json"), false, false},
		{"a file outside every folder", goneInside, filepath.Join(top, "b", "package-lock.json"), false, false},
		{"a file in a folder whose name starts the same", goneInside, a + "2/package-lock.json", false, false},
		{"a file in a read folder inside one that cannot be listed", readInside, filepath.Join(c, "b", "package-lock.json"), true, true},
		{"a file in the folder that cannot be listed", readInside, filepath.Join(c, "package-lock.json"), false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.perms && os.Geteuid() == 0 {
				t.Skip("root lists a folder with no read permission")
			}
			if got := tc.folders.Covers(tc.path); got != tc.want {
				t.Errorf("Covers(%s) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

// TestChosenGivesEachChosenFolderButNoCloudFolder checks the folders that
// the proof that nothing uses an image needs (ruling R574): every chosen
// folder, also one that is gone, cannot be read or cannot be opened, but
// not a cloud folder in the home that the walk does not enter, which would
// block the proof for good.
func TestChosenGivesEachChosenFolderButNoCloudFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder with no permissions")
	}
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(top, "home")
	icloud := filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs")
	locked := filepath.Join(top, "locked")
	for _, p := range []string{icloud, locked} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	file := filepath.Join(top, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gone, underFile := filepath.Join(top, "gone"), filepath.Join(file, "sub")

	got := ResolveFolders([]string{home, gone, locked, underFile}).SkipHomeData(home)
	if !slices.Contains(got.Cloud, icloud) {
		t.Fatalf("cloud = %v, want iCloud Drive: the test needs a cloud folder", got.Cloud)
	}
	want := []string{home, gone, locked, underFile}
	if c := got.Chosen(); !slices.Equal(slices.Sorted(slices.Values(c)), slices.Sorted(slices.Values(want))) {
		t.Errorf("Chosen = %v, want %v", c, want)
	}
}
