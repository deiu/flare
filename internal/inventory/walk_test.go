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
	// The dependency caches hold downloaded code of other projects: Cargo
	// and rustup in the home folder, the pnpm store, and the copies of the
	// ESP-IDF component manager in a project (ruling R434).
	for _, f := range []string{
		"a/keep.txt", "a/node_modules/skip.txt", "extra/skip2.txt", "a/testdata/case/package-lock.json",
		".cargo/registry/src/index/serde-1.0.0/Cargo.lock", ".rustup/toolchains/stable/lib/rustlib/src/rust/Cargo.lock",
		".pnpm-store/v3/files/00/package.json", "a/managed_components/espressif__led/package.json",
	} {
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

// TestTheWalkSkipsTheAppDataAndTheTrashOfTheHome checks ruling R293: a walk
// that comes to <home>/Library or <home>/.Trash from a chosen folder above
// them does not enter them, because they hold app data and deleted files,
// not the person's code. They are skipped before they are opened, so a
// folder there that macOS privacy protects is never listed as not read. The
// skip is by exact path: a project folder named Library is read, and so is a
// folder that the person chose inside <home>/Library, or <home>/Library
// itself.
func TestTheWalkSkipsTheAppDataAndTheTrashOfTheHome(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder with no permissions")
	}
	// The home is given as the temp folder is written, under the macOS link
	// /var, while the walk gives resolved paths, so the skip must resolve it.
	home := t.TempDir()
	top := resolved(t, home)
	files := []string{
		"proj/package-lock.json",
		"proj/Library/z/package-lock.json",
		"Library/x/package-lock.json",
		"Library/Mail/package-lock.json",
		".Trash/y/package-lock.json",
	}
	for _, f := range files {
		p := filepath.Join(top, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Mail stands for a folder that macOS privacy protects.
	mail := filepath.Join(top, "Library", "Mail")
	if err := os.Chmod(mail, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(mail, 0o755) })

	tests := []struct {
		name   string
		chosen string
		want   []string // the files visited, relative to the home
	}{
		{"the home skips its Library and its Trash and reads a project Library", home,
			[]string{"proj/Library/z/package-lock.json", "proj/package-lock.json"}},
		{"a chosen folder inside the Library is read", filepath.Join(home, "Library", "x"),
			[]string{"Library/x/package-lock.json"}},
		{"the Library chosen itself is read", filepath.Join(home, "Library"),
			[]string{"Library/x/package-lock.json"}},
		{"the Trash chosen itself is read", filepath.Join(home, ".Trash"),
			[]string{".Trash/y/package-lock.json"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			unread, err := ResolveFolders([]string{tc.chosen}).SkipHomeData(home).Walk(nil, func(path string, d fs.DirEntry) error {
				rel, _ := filepath.Rel(top, path)
				got = append(got, filepath.ToSlash(rel))
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("walk visited %v, want %v", got, tc.want)
			}
			// The protected Mail folder is listed only when the person chose
			// the Library on purpose.
			wantUnread := []string(nil)
			if tc.chosen == filepath.Join(home, "Library") {
				wantUnread = []string{mail}
			}
			if !slices.Equal(unread.Unreadable, wantUnread) || len(unread.Missing)+len(unread.Errors) != 0 {
				t.Errorf("unreadable = %v, missing = %v, errors = %q, want unreadable %v only", unread.Unreadable, unread.Missing, unread.Errors, wantUnread)
			}
		})
	}
}

// resolved returns dir with its links resolved, as the walk gives paths.
func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestACloudFolderUnderAChosenFolderIsNotWalkedAndNotCovered checks ruling
// R293 for the cloud folders in <home>/Library: iCloud Drive and each folder
// of CloudStorage (Dropbox, Google Drive) hold the person's own files, but
// reading there can download files and make macOS ask for access. So the
// walk does not enter them from a chosen folder above them, and each one is
// not checked with its reason and not covered, so its stored findings stay.
// It is not missing or unreadable, so the area is not partial. A cloud
// folder that the person chose is read, and a chosen folder inside one is
// read and covered while the rest of the cloud folder is not.
func TestACloudFolderUnderAChosenFolderIsNotWalkedAndNotCovered(t *testing.T) {
	home := t.TempDir()
	top := resolved(t, home)
	icloud := filepath.Join(top, "Library", "Mobile Documents", "com~apple~CloudDocs")
	dropbox := filepath.Join(top, "Library", "CloudStorage", "Dropbox")
	drive := filepath.Join(top, "Library", "CloudStorage", "GoogleDrive-a")
	for _, f := range []string{
		"proj/package-lock.json",
		"Library/Mobile Documents/com~apple~CloudDocs/proj/package-lock.json",
		"Library/CloudStorage/Dropbox/proj/package-lock.json",
		"Library/CloudStorage/Dropbox/other/package-lock.json",
		"Library/CloudStorage/GoogleDrive-a/proj/package-lock.json",
		"Library/x/package-lock.json",
	} {
		p := filepath.Join(top, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(dir string) string { return filepath.Join(dir, "proj", "package-lock.json") }

	tests := []struct {
		name      string
		chosen    []string
		wantCloud []string // the cloud folders that are not checked
		wantRead  []string // the files visited, relative to the home
		covered   []string // paths the scan covers
		notCover  []string // paths the scan does not cover
	}{
		{"the home lists each cloud folder", []string{home},
			[]string{icloud, dropbox, drive},
			[]string{"proj/package-lock.json"},
			[]string{filepath.Join(top, "proj", "package-lock.json"), filepath.Join(top, "Library", "x", "package-lock.json")},
			[]string{lock(icloud), lock(dropbox), lock(drive)}},
		{"a chosen cloud folder is read", []string{home, dropbox},
			[]string{icloud, drive},
			[]string{"Library/CloudStorage/Dropbox/other/package-lock.json", "Library/CloudStorage/Dropbox/proj/package-lock.json", "proj/package-lock.json"},
			[]string{lock(dropbox)},
			[]string{lock(icloud), lock(drive)}},
		{"a chosen folder inside a cloud folder is read and the rest is not", []string{home, filepath.Join(dropbox, "proj")},
			[]string{icloud, dropbox, drive},
			[]string{"Library/CloudStorage/Dropbox/proj/package-lock.json", "proj/package-lock.json"},
			[]string{lock(dropbox)},
			[]string{filepath.Join(dropbox, "other", "package-lock.json")}},
		{"the Library chosen itself lists the cloud folders", []string{filepath.Join(home, "Library")},
			[]string{icloud, dropbox, drive},
			[]string{"Library/x/package-lock.json"},
			nil,
			[]string{lock(icloud), lock(dropbox), lock(drive)}},
		{"a chosen folder that holds no cloud folder lists none", []string{filepath.Join(home, "proj")},
			nil,
			[]string{"proj/package-lock.json"},
			nil, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := ResolveFolders(tc.chosen).SkipHomeData(home)
			var got []string
			unread, err := f.Walk(nil, func(path string, d fs.DirEntry) error {
				rel, _ := filepath.Rel(top, path)
				got = append(got, filepath.ToSlash(rel))
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.wantRead) {
				t.Errorf("walk visited %v, want %v", got, tc.wantRead)
			}
			f = f.With(unread)
			var cloud []string
			for _, e := range f.NotChecked(KindPackage) {
				if e.Reason != ReasonCloudFolderNotWalked {
					t.Errorf("not checked %+v, want only cloud folders", e)
				}
				cloud = append(cloud, e.Location)
			}
			slices.Sort(cloud)
			want := slices.Sorted(slices.Values(tc.wantCloud))
			if !slices.Equal(cloud, want) {
				t.Errorf("cloud folders not checked = %v, want %v", cloud, want)
			}
			if len(f.Missing)+len(f.Unreadable)+len(f.Errors) != 0 {
				t.Errorf("missing = %v, unreadable = %v, errors = %q, want none", f.Missing, f.Unreadable, f.Errors)
			}
			for _, p := range tc.covered {
				if !f.Covers(p) {
					t.Errorf("%s is not covered, want covered", p)
				}
			}
			for _, p := range tc.notCover {
				if f.Covers(p) {
					t.Errorf("%s is covered, want not covered", p)
				}
			}
		})
	}
}

// TestTheWalkSkipsTheHomeDataReachedThroughTheDataVolume checks ruling R293
// for a walk of /: macOS shows the home a second time under the data volume
// (/System/Volumes/Data/Users/<name>), so the walk skips the app data and
// the trash there too. The test puts the data volume in a temp folder.
func TestTheWalkSkipsTheHomeDataReachedThroughTheDataVolume(t *testing.T) {
	top := resolved(t, t.TempDir())
	home := filepath.Join(top, "home")
	data := filepath.Join(top, "data")
	old := dataVolume
	dataVolume = data
	t.Cleanup(func() { dataVolume = old })
	twin := filepath.Join(data, home)
	for _, dir := range []string{home, twin} {
		for _, f := range []string{"proj/package-lock.json", "Library/x/package-lock.json", ".Trash/y/package-lock.json"} {
			p := filepath.Join(dir, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var got []string
	if _, err := ResolveFolders([]string{top}).SkipHomeData(home).Walk(nil, func(path string, d fs.DirEntry) error {
		got = append(got, path)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{filepath.Join(twin, "proj", "package-lock.json"), filepath.Join(home, "proj", "package-lock.json")}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("walk visited %v, want %v", got, want)
	}
}

// nestedTree makes outer/lock.json and outer/<innerName>/lock.json and
// returns the resolved outer and inner folders. A test passes a skipped
// name, such as build, as innerName to check a chosen folder of that name.
func nestedTree(t *testing.T, innerName string) (outer, inner string) {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outer = filepath.Join(top, "outer")
	inner = filepath.Join(outer, innerName)
	for _, dir := range []string{outer, inner} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "lock.json"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return outer, inner
}

// TestAFolderThatIsInsideAnotherChosenFolderIsWalkedOnce checks that two
// chosen folders, one inside the other, give each file once, in either
// order, and that the same folder given twice is one root.
func TestAFolderThatIsInsideAnotherChosenFolderIsWalkedOnce(t *testing.T) {
	outer, inner := nestedTree(t, "inner")
	want := []string{filepath.Join(inner, "lock.json"), filepath.Join(outer, "lock.json")}
	slices.Sort(want)
	for name, roots := range map[string][]string{
		"outer first": {outer, inner},
		"inner first": {inner, outer},
		"twice":       {outer, inner, outer},
	} {
		got, _ := walkedLocks(t, Folders{Resolved: roots})
		if !slices.Equal(got, want) {
			t.Errorf("%s: walked %v, want %v", name, got, want)
		}
	}
}

// TestAChosenFolderWithASkippedNameInsideAnotherIsReadAndNotReportedAsSkipped
// checks that a chosen folder called "build" is read in full, and that the
// walk of the outer folder does not report it as skipped, because the
// Docker scan reads that report as a folder it did not read (R573).
func TestAChosenFolderWithASkippedNameInsideAnotherIsReadAndNotReportedAsSkipped(t *testing.T) {
	outer, inner := nestedTree(t, "build")
	for name, roots := range map[string][]string{
		"outer first": {outer, inner},
		"inner first": {inner, outer},
	} {
		var got, skipped []string
		_, err := Folders{Resolved: roots}.WalkNoting(nil, func(path string, d fs.DirEntry) error {
			got = append(got, path)
			return nil
		}, func(dir string) { skipped = append(skipped, dir) })
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		want := []string{filepath.Join(inner, "lock.json"), filepath.Join(outer, "lock.json")}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: walked %v, want %v", name, got, want)
		}
		if len(skipped) != 0 {
			t.Errorf("%s: reported as skipped: %v", name, skipped)
		}
	}
}
