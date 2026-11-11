package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// worktreeRepos makes a folder with a main repo that has no lock file and a
// linked worktree of it with a vulnerable lock file, saves the folder as the
// code folder, and returns the options with the worktree folder.
func worktreeRepos(t *testing.T) (Options, string, string) {
	t.Helper()
	o := thingOptions(t, AreaCode)
	base := resolved(t, t.TempDir())
	main, wt := filepath.Join(base, "main"), filepath.Join(base, "main", ".claude", "worktrees", "wt")
	for _, dir := range []string{filepath.Join(main, ".git", "worktrees", "wt"), wt} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := "gitdir: " + filepath.Join(main, ".git", "worktrees", "wt") + "\n"
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte(link), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLodash(t, wt)
	saveFolders(t, o, base)
	return o, main, wt
}

// setWorktrees stores the setting "scan worktrees" as the owner did.
func setWorktrees(t *testing.T, o Options, on bool) {
	t.Helper()
	err := withDB(o, func(db *edb.DB) error {
		s, err := db.Settings()
		if err != nil {
			return err
		}
		s.ScanWorktrees = on
		return db.SaveSettings(s)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func hasKeyAt(fs []finding.Finding, dir string) bool {
	for _, f := range fs {
		if strings.Contains(f.Key, ":package-lock.json|") && strings.Contains(f.Key, dir) {
			return true
		}
	}
	return false
}

func worktreeEntries(out finding.Output) []inventory.NotChecked {
	var got []inventory.NotChecked
	for _, e := range out.NotChecked {
		if e.Reason == inventory.ReasonLinkedWorktree {
			got = append(got, e)
		}
	}
	return got
}

// TestTheScanSkipsLinkedWorktreesUnlessTheSettingIsOn checks ruling R659 end
// to end: with the setting off (the default) the findings of a lock file in
// a linked worktree are not in the scan and the worktree is listed once as
// not checked with its folder; turning the setting on reads the lock file
// again, and turning it off again removes it, with the stored findings, so a
// skipped worktree's cached lock file never comes back.
func TestTheScanSkipsLinkedWorktreesUnlessTheSettingIsOn(t *testing.T) {
	o, _, wt := worktreeRepos(t)

	out := mustRun(t, at(o, 0))
	if hasKeyAt(out.Findings, wt) {
		t.Errorf("findings = %v, want none of the worktree with the setting off", keysOf(out.Findings))
	}
	if got := worktreeEntries(out); len(got) != 1 || got[0].Location != wt {
		t.Errorf("linked_worktree entries = %+v, want one for %s", got, wt)
	}
	// The app shows the sentence of a reason only from texts.
	if out.Texts[inventory.ReasonLinkedWorktree] == "" {
		t.Errorf("texts = %v, want the sentence of %s", out.Texts, inventory.ReasonLinkedWorktree)
	}

	setWorktrees(t, o, true)
	out = mustRun(t, at(o, 1))
	if !hasKeyAt(out.Findings, wt) {
		t.Errorf("findings = %v, want the worktree lock file with the setting on", keysOf(out.Findings))
	}
	if got := worktreeEntries(out); len(got) != 0 {
		t.Errorf("linked_worktree entries = %+v, want none with the setting on", got)
	}

	setWorktrees(t, o, false)
	out = mustRun(t, at(o, 2))
	if hasKeyAt(out.Findings, wt) {
		t.Errorf("findings = %v, want the worktree gone again with the setting off", keysOf(out.Findings))
	}
	if got := worktreeEntries(out); len(got) != 1 {
		t.Errorf("linked_worktree entries = %+v, want one", got)
	}
}

// TestAThingThatLeavesWhenTheWorktreeSettingChangesIsNotDone checks ruling
// R661: a change of the setting takes the worktree findings away, and that
// is no fix. The repo thing that only the worktree held gets no done row,
// also when a dry scan comes first. With the same setting, a real fix still
// gives a done row.
func TestAThingThatLeavesWhenTheWorktreeSettingChangesIsNotDone(t *testing.T) {
	t.Run("the setting goes off", func(t *testing.T) {
		o, _, _ := worktreeRepos(t)
		setWorktrees(t, o, true)
		list, _, _ := outThings(t, mustRun(t, at(o, 0)))
		if len(list) != 1 {
			t.Fatalf("things = %+v, want the repo of the worktree", list)
		}
		setWorktrees(t, o, false)
		dry := at(o, 1)
		dry.NoNotifyState = true
		if _, done, _ := outThings(t, mustRun(t, dry)); len(done) != 0 {
			t.Errorf("done of the dry scan = %+v, want none", done)
		}
		list, done, _ := outThings(t, mustRun(t, at(o, 2)))
		if len(list) != 0 || len(done) != 0 {
			t.Errorf("things %+v and done %+v, want neither: nothing was fixed", list, done)
		}
		if rows, doneRows := thingState(t, o); len(rows) != 0 || len(doneRows) != 0 {
			t.Errorf("%d stored things and %d done rows, want the row dropped with no done row", len(rows), len(doneRows))
		}
	})
	t.Run("a thing kept as not checked in the scan that flips the setting", func(t *testing.T) {
		o, _, _ := worktreeRepos(t)
		setWorktrees(t, o, true)
		mustRun(t, at(o, 0))
		setWorktrees(t, o, false)
		// This scan does not run the code area, so the repo is kept as it
		// was, with the stamp of the scan that checked it.
		macOnly := at(o, 1)
		macOnly.Areas = []string{AreaMac}
		list, _, _ := outThings(t, mustRun(t, macOnly))
		if len(list) != 1 || list[0].NotChecked == "" {
			t.Fatalf("things = %+v, want the repo kept as not checked", list)
		}
		// The next scan has the same setting, but the row was not judged
		// with it, so the repo leaves with no done row.
		list, done, _ := outThings(t, mustRun(t, at(o, 2)))
		if len(list) != 0 || len(done) != 0 {
			t.Errorf("things %+v and done %+v, want neither: nothing was fixed", list, done)
		}
	})
	t.Run("a fix with the same setting is done", func(t *testing.T) {
		o, _, wt := worktreeRepos(t)
		setWorktrees(t, o, true)
		mustRun(t, at(o, 0))
		fixed := `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"lodash":"4.17.21"}},
			"node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz","integrity":"sha512-a"}}}`
		if err := os.WriteFile(filepath.Join(wt, "package-lock.json"), []byte(fixed), 0o644); err != nil {
			t.Fatal(err)
		}
		list, done, _ := outThings(t, mustRun(t, at(o, 1)))
		if len(list) != 0 || len(done) != 1 {
			t.Errorf("things %+v and done %+v, want the repo gone and one done row", list, done)
		}
	})
	t.Run("a fix with the setting off is done", func(t *testing.T) {
		o, main, _ := worktreeRepos(t)
		writeLodash(t, main)
		mustRun(t, at(o, 0))
		fixed := `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"lodash":"4.17.21"}},
			"node_modules/lodash":{"version":"4.17.21","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.21.tgz","integrity":"sha512-a"}}}`
		if err := os.WriteFile(filepath.Join(main, "package-lock.json"), []byte(fixed), 0o644); err != nil {
			t.Fatal(err)
		}
		list, done, _ := outThings(t, mustRun(t, at(o, 1)))
		if len(list) != 0 || len(done) != 1 {
			t.Errorf("things %+v and done %+v, want the repo gone and one done row", list, done)
		}
	})
}

// TestSkippedWorktreesAreListedOnceWhateverTheAreas checks that a scan of the
// docker area alone lists a skipped worktree as not checked too (ruling
// R659), and that a scan of both areas lists it once.
func TestSkippedWorktreesAreListedOnceWhateverTheAreas(t *testing.T) {
	o, _, wt := worktreeRepos(t)
	if err := os.WriteFile(filepath.Join(wt, "Dockerfile"), []byte("FROM alpine:3.19\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, areas := range [][]string{{AreaDocker}, {AreaCode}, {AreaCode, AreaDocker}} {
		o.Areas = areas
		got := worktreeEntries(mustRun(t, at(o, 0)))
		if len(got) != 1 || got[0].Location != wt {
			t.Errorf("areas %v: linked_worktree entries = %+v, want one for %s", areas, got, wt)
		}
	}
}
