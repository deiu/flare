package watch

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// mkdirs makes each folder under base.
func mkdirs(t *testing.T, base string, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// real resolves a temp folder, because macOS gives t.TempDir under a link.
func real(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBuildListsOnlyFoldersThatExist(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	mkdirs(t, root, "Applications", "opt/homebrew/Cellar")
	got := Build(home, root, filepath.Join(t.TempDir(), "engine"), nil, nil)
	r := real(t, root)
	want := []string{filepath.Join(r, "Applications"), filepath.Join(r, "opt/homebrew/Cellar")}
	if !slices.Equal(got.AppFolders, want) {
		t.Errorf("app folders = %v, want %v (no ~/Applications, no Caskroom, no /usr/local)", got.AppFolders, want)
	}
	// A list is never null: the app decodes one shape.
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"code_folders", "exclude"} {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if string(m[k]) != "[]" {
			t.Errorf("%s = %s with no code folder, want []", k, m[k])
		}
	}
}

func TestExcludeHoldsOnlyFoldersInsideACodeFolder(t *testing.T) {
	tests := []struct {
		name  string
		cloud bool
		// chosen is the chosen folder, relative to the home.
		chosen string
		// want names the exclusions, relative to the home; "data" is the
		// engine data folder.
		want []string
	}{
		{"the home chosen gives the data folder, Library and .Trash, in that order", false, ".",
			[]string{"data", "Library", ".Trash"}},
		{"the home chosen also gives the cloud folders, after those", true, ".",
			[]string{"data", "Library", ".Trash", "Library/CloudStorage/Drive"}},
		{"a project folder gives none", true, "work/app", nil},
		{"a chosen folder inside Library is a root and Library is not excluded", false, "Library/Code", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := real(t, t.TempDir())
			mkdirs(t, home, "work/app", "Library/Code", "Library/Application Support/Flare/engine")
			if tt.cloud {
				mkdirs(t, home, "Library/CloudStorage/Drive")
			}
			data := filepath.Join(home, "Library/Application Support/Flare/engine")
			got := Build(home, t.TempDir(), data, []string{filepath.Join(home, tt.chosen)}, nil)
			var want []string
			for _, w := range tt.want {
				if w == "data" {
					want = append(want, data)
				} else {
					want = append(want, filepath.Join(home, w))
				}
			}
			if !slices.Equal(got.Exclude, want) {
				t.Errorf("exclude = %v, want %v", got.Exclude, want)
			}
			if got.DataFolder != data {
				t.Errorf("data folder = %q, want %q", got.DataFolder, data)
			}
		})
	}
}

// TestTheExcludedFoldersComeAfterTheOtherExclusions checks ruling R843: an
// excluded folder strictly below a code folder is in exclude, resolved, after
// the data folder, Library and .Trash, so the first 8 that FSEvents takes
// still hold those. An excluded folder that is no folder below a code
// folder, or that is a code folder itself, is left out.
func TestTheExcludedFoldersComeAfterTheOtherExclusions(t *testing.T) {
	home := real(t, t.TempDir())
	mkdirs(t, home, "work/app/gen", "other", "Library/Application Support/Flare/engine")
	// A link to the excluded folder is stored as the person chose it; the
	// list gives the resolved path, which the walk compares.
	if err := os.Symlink(filepath.Join(home, "work/app/gen"), filepath.Join(home, "gen-link")); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(home, "Library/Application Support/Flare/engine")
	got := Build(home, t.TempDir(), data, []string{home, filepath.Join(home, "work/app")},
		[]string{filepath.Join(home, "gen-link"), filepath.Join(home, "work/app")})
	want := []string{data, filepath.Join(home, "Library"), filepath.Join(home, ".Trash"), filepath.Join(home, "work/app/gen")}
	if !slices.Equal(got.Exclude, want) {
		t.Errorf("exclude = %v, want %v", got.Exclude, want)
	}
	got = Build(home, t.TempDir(), data, []string{filepath.Join(home, "work")}, []string{filepath.Join(home, "other")})
	if len(got.Exclude) != 0 {
		t.Errorf("exclude = %v, want none for a folder outside the code folders", got.Exclude)
	}
}

// fixtureDir is where the app's tests keep the fixtures that the engine
// writes the same way.
const fixtureDir = "../../app/Tests/FlareKitTests/Fixtures/"

// TestTheAppFixturesHoldTheNamesOfThisEngine checks that the fixtures that
// the Swift tests read hold the folder names and the file names of this
// engine, so that the app's own rules are tested against the real lists, and
// that every case of a name counts as the Go rule says: no skip name and a
// glob that matches.
func TestTheAppFixturesHoldTheNamesOfThisEngine(t *testing.T) {
	raw, err := os.ReadFile(fixtureDir + "watchlist.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture List
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&fixture); err != nil {
		t.Fatalf("watchlist.json: %v", err)
	}
	engineList := Build(t.TempDir(), t.TempDir(), t.TempDir(), nil, nil)
	if !slices.Equal(fixture.SkipNames, engineList.SkipNames) {
		t.Errorf("fixture skip_names = %v, the engine's = %v", fixture.SkipNames, engineList.SkipNames)
	}
	if !slices.Equal(fixture.CodeNames, engineList.CodeNames) {
		t.Errorf("fixture code_names = %v, the engine's = %v", fixture.CodeNames, engineList.CodeNames)
	}

	// The row "the engine data folder" can fail on its own only when no other
	// rule hides that folder: it lies inside a code folder and inside no
	// other exclusion, and none of its parts below the code folder is a skip
	// name.
	if !insideOne(fixture.DataFolder, fixture.CodeFolders) {
		t.Errorf("fixture data_folder %q is inside no code folder", fixture.DataFolder)
	}
	for _, e := range fixture.Exclude {
		if e != fixture.DataFolder && insideOne(fixture.DataFolder, []string{e}) {
			t.Errorf("fixture data_folder %q is inside the exclusion %q, so another rule hides it", fixture.DataFolder, e)
		}
	}
	for _, part := range strings.Split(fixture.DataFolder, "/") {
		if slices.Contains(fixture.SkipNames, part) {
			t.Errorf("fixture data_folder %q has the skip name %q", fixture.DataFolder, part)
		}
	}

	raw, err = os.ReadFile(fixtureDir + "watch-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Names []struct {
			Name   string `json:"name"`
			Counts bool   `json:"counts"`
		} `json:"names"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("watch-cases.json: %v", err)
	}
	if len(cases.Names) == 0 {
		t.Fatal("watch-cases.json has no names")
	}
	for _, c := range cases.Names {
		counts := !slices.Contains(engineList.SkipNames, c.Name) &&
			slices.ContainsFunc(engineList.CodeNames, func(g string) bool {
				ok, err := path.Match(g, c.Name)
				return err == nil && ok
			})
		if counts != c.Counts {
			t.Errorf("name %q: the fixture says counts = %v, the Go rule says %v", c.Name, c.Counts, counts)
		}
	}
}
