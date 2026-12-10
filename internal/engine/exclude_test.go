package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// excludeRepos makes a code folder with two repos, keep and gen, each with a
// vulnerable lock file, saves the folder as the code folder, and returns the
// options, the code folder and the gen folder.
func excludeRepos(t *testing.T) (Options, string, string) {
	t.Helper()
	o := thingOptions(t, AreaCode, AreaDocker)
	base := resolved(t, t.TempDir())
	keep, gen := filepath.Join(base, "keep"), filepath.Join(base, "gen")
	for _, dir := range []string{keep, gen} {
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeLodash(t, dir)
	}
	if err := os.WriteFile(filepath.Join(gen, "Dockerfile"), []byte("FROM alpine:3.19\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	saveFolders(t, o, base)
	return o, base, gen
}

// setExcluded stores the excluded folders as the owner did, and keeps the
// code folders.
func setExcluded(t *testing.T, o Options, folders ...string) {
	t.Helper()
	err := withDB(o, func(db *edb.DB) error {
		s, err := db.Settings()
		if err != nil {
			return err
		}
		s.ExcludedFolders = folders
		return db.SaveSettings(s)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func excludedEntries(out finding.Output) []inventory.NotChecked {
	var got []inventory.NotChecked
	for _, e := range out.NotChecked {
		if e.Reason == inventory.ReasonExcludedFolder {
			got = append(got, e)
		}
	}
	return got
}

// TestTheScanDoesNotReadAnExcludedFolder checks ruling R843 end to end: the
// findings of a lock file in an excluded folder leave the scan, the folder is
// listed once as not checked (the code and the docker area both list it)
// with its sentence in texts, the repo thing that only that folder held
// leaves with no done row, also after a dry scan, and taking the exclusion
// away reads the folder again. A scan given its own folders keeps the
// exclusion too.
func TestTheScanDoesNotReadAnExcludedFolder(t *testing.T) {
	o, base, gen := excludeRepos(t)
	list, _, _ := outThings(t, mustRun(t, at(o, 0)))
	if !hasKeyAt(mustRun(t, at(o, 0)).Findings, gen) || len(list) != 2 {
		t.Fatalf("things = %+v, want the repos keep and gen before the exclusion", list)
	}

	setExcluded(t, o, gen)
	dry := at(o, 1)
	dry.NoNotifyState = true
	if _, done, _ := outThings(t, mustRun(t, dry)); len(done) != 0 {
		t.Errorf("done of the dry scan = %+v, want none", done)
	}
	out := mustRun(t, at(o, 2))
	if hasKeyAt(out.Findings, gen) {
		t.Errorf("findings = %v, want none of the excluded folder", keysOf(out.Findings))
	}
	if got := excludedEntries(out); len(got) != 1 || got[0].Location != gen {
		t.Errorf("excluded_folder entries = %+v, want one for %s", got, gen)
	}
	if out.Texts[inventory.ReasonExcludedFolder] == "" {
		t.Errorf("texts = %v, want the sentence of %s", out.Texts, inventory.ReasonExcludedFolder)
	}
	list, done, _ := outThings(t, out)
	if len(list) != 1 || len(done) != 0 {
		t.Errorf("things %+v and done %+v, want only keep and no done row: nothing was fixed", list, done)
	}
	if _, doneRows := thingState(t, o); len(doneRows) != 0 {
		t.Errorf("%d done rows, want none", len(doneRows))
	}

	own := at(o, 3)
	own.Folders = []string{base, filepath.Join(base, "keep")}
	if out := mustRun(t, own); hasKeyAt(out.Findings, gen) {
		t.Errorf("findings of a scan given its folders = %v, want none of the excluded folder", keysOf(out.Findings))
	}

	setExcluded(t, o)
	out = mustRun(t, at(o, 4))
	if !hasKeyAt(out.Findings, gen) || len(excludedEntries(out)) != 0 {
		t.Errorf("findings = %v and entries %+v, want the folder read again", keysOf(out.Findings), excludedEntries(out))
	}
}

// TestAnExcludedSubfolderOfARepoGivesNoDoneRow checks the usual case of
// ruling R843: the person excludes a folder inside a repo, and the repo
// thing held only the lock file there. The thing leaves with no done row,
// because its stored paths lie in the excluded folder.
func TestAnExcludedSubfolderOfARepoGivesNoDoneRow(t *testing.T) {
	o := thingOptions(t, AreaCode)
	repo := resolved(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	gen := filepath.Join(repo, "tools", "gen")
	writeLodash(t, gen)
	saveFolders(t, o, repo)
	if list, _, _ := outThings(t, mustRun(t, at(o, 0))); len(list) != 1 {
		t.Fatalf("things = %+v, want the repo", list)
	}
	setExcluded(t, o, gen)
	list, done, _ := outThings(t, mustRun(t, at(o, 1)))
	if len(list) != 0 || len(done) != 0 {
		t.Errorf("things %+v and done %+v, want neither: nothing was fixed", list, done)
	}
}

// TestAnExcludedFolderStillGivesADoneRowForAFixElsewhere checks that the
// exclusion keeps only the done rows of its own folder away: a real fix in
// another repo is still done.
func TestAnExcludedFolderStillGivesADoneRowForAFixElsewhere(t *testing.T) {
	o, base, gen := excludeRepos(t)
	setExcluded(t, o, gen)
	mustRun(t, at(o, 0))
	fixed := `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
		"":{"name":"app","dependencies":{"lodash":"4.17.21"}},
		"node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz","integrity":"sha512-a"}}}`
	if err := os.WriteFile(filepath.Join(base, "keep", "package-lock.json"), []byte(fixed), 0o644); err != nil {
		t.Fatal(err)
	}
	list, done, _ := outThings(t, mustRun(t, at(o, 1)))
	if len(list) != 0 || len(done) != 1 {
		t.Errorf("things %+v and done %+v, want keep gone and one done row", list, done)
	}
}

// TestOnlyACodeThingLeavesWithAnExclusion checks that an exclusion keeps the
// done rows away only from what the code walk finds. An app or a runtime in
// an excluded folder is still read by its own scan, so its real fix (an
// update, or the rm -rf of a Go toolchain) must still be done.
func TestOnlyACodeThingLeavesWithAnExclusion(t *testing.T) {
	gen := "/Users/me/gen"
	excluded := func(p string) bool { return p == gen || strings.HasPrefix(p, gen+"/") }
	in := gen + "/x"
	for _, tt := range []struct {
		name string
		t    things.Thing
		want bool
	}{
		{"a repo", things.Thing{Place: things.PlaceCode, Kind: things.KindRepo, Location: in}, true},
		{"a Docker entry of a Dockerfile", things.Thing{Place: things.PlaceMac, Kind: things.KindDockerEntry, Paths: map[string][]string{"docker": {in + "/Dockerfile"}}}, true},
		{"an app", things.Thing{Place: things.PlaceMac, Kind: things.KindApp, Location: in + "/Example.app"}, false},
		{"a runtime", things.Thing{Place: things.PlaceMac, Kind: things.KindRuntime, Paths: map[string][]string{"runtimes": {in + "/go1.22"}}}, false},
		{"a repo elsewhere", things.Thing{Place: things.PlaceCode, Kind: things.KindRepo, Location: "/Users/me/app"}, false},
	} {
		if got := placeExcluded(tt.t, excluded); got != tt.want {
			t.Errorf("%s: placeExcluded = %v, want %v", tt.name, got, tt.want)
		}
	}
}
