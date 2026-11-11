package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// writeCachedMod writes the go.mod of one version of a module into a fake
// module cache, where the go command keeps it.
func writeCachedMod(t *testing.T, cache, path, version, body string) {
	t.Helper()
	dir := filepath.Join(cache, "cache", "download", filepath.FromSlash(path), "@v")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, version+".mod"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// goMatch is a match of a direct Go module of /code/app/go.mod, installed at
// v1.0.0, whose flaw is fixed at fix.
func goMatch(name, fix string) match.Match {
	return match.Match{
		Component: inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: name, Version: "1.0.0",
			Location: inventory.Location{Path: "/code/app/go.mod", Repo: "/code/app"},
			Dep:      &inventory.DepInfo{LockFile: "go.mod", Direct: true, DirectKnown: true},
		},
		Record: feed.Record{ID: "GO-" + name, Kind: feed.KindVuln},
		Affected: feed.Affected{Ecosystem: "Go", Package: name,
			Action: feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{fix}}},
		Version: "1.0.0", Confidence: match.Certain,
	}
}

// goPlanOf builds the findings and the plan of the matches, as a scan does
// after applyGoRequires.
func goPlanOf(t *testing.T, ms []match.Match) ([]finding.Finding, things.PlanFolder) {
	t.Helper()
	fs := finding.Build(ms, nil, time.Unix(0, 0))
	ts := things.Build(fs)
	if len(ts) != 1 || len(ts[0].Plan) != 1 {
		t.Fatalf("things = %+v, want one repo thing with one plan folder", ts)
	}
	return fs, ts[0].Plan[0]
}

func actionOf(t *testing.T, fs []finding.Finding, name string) finding.Action {
	t.Helper()
	for _, f := range fs {
		if f.Component.Name == name {
			return f.Action
		}
	}
	t.Fatalf("no finding of %s", name)
	return finding.Action{}
}

// TestAGoTargetIsRaisedToWhatAnotherTargetNeeds checks dry run 2, P1: the fix
// of example.com/a requires example.com/b at v1.3.0, and the fix of b is
// v1.1.0, so go get refused the one command of the plan. With the go.mod of
// the fix in the module cache, the plan command and the action of b name
// v1.3.0, and both say why. The raise follows a chain of requirements.
func TestAGoTargetIsRaisedToWhatAnotherTargetNeeds(t *testing.T) {
	cache := t.TempDir()
	writeCachedMod(t, cache, "example.com/a", "v1.2.0", "module example.com/a\n\ngo 1.22\n\nrequire (\n\texample.com/b v1.3.0\n\texample.com/other v1.9.9\n)\n")
	writeCachedMod(t, cache, "example.com/b", "v1.3.0", "module example.com/b\n\nrequire example.com/c v1.4.0 // indirect\n")
	ms := []match.Match{goMatch("example.com/a", "1.2.0"), goMatch("example.com/b", "1.1.0"), goMatch("example.com/c", "1.1.0")}
	applyGoRequires(ms, cache)
	fs, folder := goPlanOf(t, ms)

	step := folder.Steps[0]
	wantCmd := "go get 'example.com/a@v1.2.0' 'example.com/b@v1.3.0' 'example.com/c@v1.4.0'"
	if step.Commands[0] != wantCmd {
		t.Errorf("plan command = %q, want %q", step.Commands[0], wantCmd)
	}
	for _, p := range step.Packages {
		if p.Name == "example.com/b" && p.To != "1.3.0" {
			t.Errorf("plan package b to = %q, want 1.3.0", p.To)
		}
	}
	b := actionOf(t, fs, "example.com/b")
	if b.Command != "go get 'example.com/b@v1.3.0'" {
		t.Errorf("action command of b = %q, want the raised version, as the plan has it", b.Command)
	}
	for _, c := range []struct {
		notes []string
		want  string
	}{
		{b.Steps, "example.com/a v1.2.0 needs example.com/b v1.3.0, so Flare moves example.com/b to v1.3.0."},
		{step.Notes, "example.com/a v1.2.0 needs example.com/b v1.3.0, so Flare moves example.com/b to v1.3.0."},
		{step.Notes, "example.com/b v1.3.0 needs example.com/c v1.4.0, so Flare moves example.com/c to v1.4.0."},
	} {
		if !slices.Contains(c.notes, c.want) {
			t.Errorf("notes = %q, want %q", c.notes, c.want)
		}
	}
	// The module that needs nothing keeps its own fix, with no raise note.
	if a := actionOf(t, fs, "example.com/a"); a.Command != "go get 'example.com/a@v1.2.0'" || slices.ContainsFunc(a.Steps, func(s string) bool { return strings.Contains(s, "so Flare moves") }) {
		t.Errorf("action of a = %+v, want its own fix and no raise note", a)
	}
	// The finding key does not hold the fix, so it stays the same.
	for _, f := range finding.Build([]match.Match{goMatch("example.com/b", "1.1.0")}, nil, time.Unix(0, 0)) {
		if got := slices.IndexFunc(fs, func(g finding.Finding) bool { return g.Key == f.Key }); got < 0 {
			t.Errorf("key %q of b changed with the raise", f.Key)
		}
	}
}

// TestAGoTargetStaysWhenTheModuleCacheHasNoGoMod checks that a fix version
// that is not in the module cache moves nothing, which is the usual case, and
// that the plan and the action have the notes of R642 instead: one for a
// command with several modules, one for a command of a single module.
func TestAGoTargetStaysWhenTheModuleCacheHasNoGoMod(t *testing.T) {
	ms := []match.Match{goMatch("example.com/a", "1.2.0"), goMatch("example.com/b", "1.1.0")}
	applyGoRequires(ms, t.TempDir())
	for _, m := range ms {
		if m.Target != nil {
			t.Errorf("target of %s = %+v, want none", m.Component.Name, m.Target)
		}
	}
	fs, folder := goPlanOf(t, ms)
	step := folder.Steps[0]
	if want := "go get 'example.com/a@v1.2.0' 'example.com/b@v1.1.0'"; step.Commands[0] != want {
		t.Errorf("plan command = %q, want %q", step.Commands[0], want)
	}
	if !slices.Contains(step.Notes, finding.GoGetNamesNote) {
		t.Errorf("plan notes = %q, want the note about a newer version that go get names", step.Notes)
	}
	for _, name := range []string{"example.com/a", "example.com/b"} {
		if a := actionOf(t, fs, name); !slices.Contains(a.Steps, finding.GoGetSetsNote) {
			t.Errorf("action steps of %s = %q, want the note that go get sets the exact version", name, a.Steps)
		}
	}

	// A go.mod with one module with a fix has no sibling to undo.
	one := []match.Match{goMatch("example.com/a", "1.2.0")}
	fs, folder = goPlanOf(t, one)
	if a := actionOf(t, fs, "example.com/a"); slices.Contains(a.Steps, finding.GoGetSetsNote) {
		t.Errorf("action steps = %q, want no sibling note for the only module", a.Steps)
	}
	if notes := folder.Steps[0].Notes; slices.Contains(notes, finding.GoGetSetsNote) || slices.Contains(notes, finding.GoGetNamesNote) {
		t.Errorf("plan notes = %q, want no go get note for the only module", notes)
	}
}

// TestTheGoGetSetsNoteIsInTheSingleModuleStepsOfAPlan checks the plan side of
// R642: two steps, each with one module (one fix is a new major), are each
// a go get that can lower the module of the other.
func TestTheGoGetSetsNoteIsInTheSingleModuleStepsOfAPlan(t *testing.T) {
	a, b := goMatch("example.com/a", "1.2.0"), goMatch("example.com/b", "2.0.0")
	// b has a fix only in a higher major, so its step is the major step.
	_, folder := goPlanOf(t, []match.Match{a, b})
	if len(folder.Steps) != 2 {
		t.Fatalf("steps = %+v, want an update step and a major step", folder.Steps)
	}
	for _, s := range folder.Steps {
		if !slices.Contains(s.Notes, finding.GoGetSetsNote) || slices.Contains(s.Notes, finding.GoGetNamesNote) {
			t.Errorf("%s step notes = %q, want only the note that go get sets the exact version", s.Kind, s.Notes)
		}
	}
}

// TestABadGoModInTheModuleCacheChangesNothing checks that a go.mod that
// cannot be read (not Go syntax, too big, a link) is skipped, so a damaged or
// planted cache never changes a command or stops a scan.
func TestABadGoModInTheModuleCacheChangesNothing(t *testing.T) {
	good := "module example.com/a\n\nrequire example.com/b v1.3.0\n"
	tests := []struct {
		name  string
		setup func(t *testing.T, cache string)
	}{
		{"not go.mod syntax", func(t *testing.T, c string) {
			writeCachedMod(t, c, "example.com/a", "v1.2.0", "require (\n\texample.com/b")
		}},
		{"a version that is not valid", func(t *testing.T, c string) {
			writeCachedMod(t, c, "example.com/a", "v1.2.0", "module example.com/a\n\nrequire example.com/b banana\n")
		}},
		{"too big", func(t *testing.T, c string) {
			writeCachedMod(t, c, "example.com/a", "v1.2.0", good+"// "+strings.Repeat("x", maxGoModFile)+"\n")
		}},
		{"a link", func(t *testing.T, c string) {
			writeCachedMod(t, c, "example.com/a", "v1.2.0.real", good)
			dir := filepath.Join(c, "cache", "download", "example.com", "a", "@v")
			if err := os.Rename(filepath.Join(dir, "v1.2.0.real.mod"), filepath.Join(c, "real.mod")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(c, "real.mod"), filepath.Join(dir, "v1.2.0.mod")); err != nil {
				t.Fatal(err)
			}
		}},
		{"a requirement in another major version", func(t *testing.T, c string) {
			writeCachedMod(t, c, "example.com/a", "v1.2.0", "module example.com/a\n\nrequire example.com/b v2.0.0+incompatible\n")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cache := t.TempDir()
			tt.setup(t, cache)
			ms := []match.Match{goMatch("example.com/a", "1.2.0"), goMatch("example.com/b", "1.1.0")}
			applyGoRequires(ms, cache)
			for _, m := range ms {
				if m.Target != nil {
					t.Errorf("target of %s = %+v, want none", m.Component.Name, m.Target)
				}
			}
		})
	}
}

// TestARaisedGoTargetKeepsTheWalkAndNeverChangesTheStoredTarget checks that the
// raise works on a copy (the target of the match cache is shared) and keeps
// the versions that the walk to a clean target left, so that the note of the
// action still says why the fix is above the lowest one.
func TestARaisedGoTargetKeepsTheWalkAndNeverChangesTheStoredTarget(t *testing.T) {
	cache := t.TempDir()
	writeCachedMod(t, cache, "example.com/a", "v1.2.0", "module example.com/a\n\nrequire example.com/b v1.5.0\n")
	b := goMatch("example.com/b", "1.1.0")
	stored := &match.Target{From: "1.1.0", Version: "1.2.0", Passed: []match.TargetHit{{Version: "1.1.0", IDs: []string{"GO-2"}}}}
	b.Target = stored
	ms := []match.Match{goMatch("example.com/a", "1.2.0"), b}
	applyGoRequires(ms, cache)

	if stored.Version != "1.2.0" || stored.NeededBy != "" {
		t.Errorf("stored target = %+v, want it unchanged", stored)
	}
	fs := finding.Build(ms, nil, time.Unix(0, 0))
	act := actionOf(t, fs, "example.com/b")
	if act.Command != "go get 'example.com/b@v1.5.0'" {
		t.Errorf("command = %q, want v1.5.0", act.Command)
	}
	notes := strings.Join(act.Steps, "\n")
	for _, want := range []string{"1.1.0 has GO-2", "example.com/a v1.2.0 needs example.com/b v1.5.0"} {
		if !strings.Contains(notes, want) {
			t.Errorf("steps = %q, want %q", act.Steps, want)
		}
	}
	if strings.Contains(notes, "has no known flaw") {
		t.Errorf("steps = %q, want no claim about the raised version", act.Steps)
	}
}
