package finding

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// The go line note names the Dockerfiles of the same repo that use a golang
// base image (dry run 2, P12).
func TestTheGoLineNoteNamesTheDockerfilesOfTheRepo(t *testing.T) {
	goMod := func(repo, group string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "example.com/a", Version: "0.1.0",
			Dep:      &inventory.DepInfo{LockFile: "go.mod", Direct: true, DirectKnown: true},
			Location: inventory.Location{Repo: repo, Group: group, Path: repo + "/go.mod"},
		}
	}
	image := func(repo, group, file, product string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindBaseImage, Name: "golang",
			BaseImage: &inventory.BaseImageInfo{Product: product},
			Location:  inventory.Location{Repo: repo, Group: group, Path: file},
		}
	}
	build := func(c inventory.Component) []Finding {
		return Build([]match.Match{npmMatch(c, "GO-2026-0001", "0.2.0")}, nil, now)
	}
	t.Run("files of the repo are named", func(t *testing.T) {
		fs := build(goMod("/w/app", ""))
		NameGoDockerfiles(fs, []inventory.Component{
			image("/w/app", "", "/w/app/Dockerfile", "go"),
			image("/w/app", "", "/w/app/deploy/api.Dockerfile", "go"),
			image("/w/app", "", "/w/app/web/Dockerfile", "nodejs"),
			image("/w/other", "", "/w/other/Dockerfile", "go"),
		})
		note := GoLineNoteOf(fs)
		for _, want := range []string{"Dockerfile", "deploy/api.Dockerfile", "CI"} {
			if !strings.Contains(note, want) {
				t.Errorf("note = %q, want it to name %q", note, want)
			}
		}
		for _, bad := range []string{"web/", "other", "/w/app"} {
			if strings.Contains(note, bad) {
				t.Errorf("note = %q, must not hold %q", note, bad)
			}
		}
		if !strings.HasPrefix(note, GoLineNotePrefix) {
			t.Errorf("note = %q, want it to keep its first sentence", note)
		}
	})
	t.Run("more than three files are cut", func(t *testing.T) {
		fs := build(goMod("/w/app", ""))
		var comps []inventory.Component
		for _, n := range []string{"a", "b", "c", "d", "e"} {
			comps = append(comps, image("/w/app", "", "/w/app/"+n+"/Dockerfile", "go"))
		}
		NameGoDockerfiles(fs, comps)
		if note := GoLineNoteOf(fs); !strings.Contains(note, "and 2 more") || strings.Contains(note, "e/Dockerfile") {
			t.Errorf("note = %q, want three files and 'and 2 more'", note)
		}
	})
	t.Run("files are named from the group when the scan set one", func(t *testing.T) {
		fs := build(goMod("/w", "/w/app"))
		NameGoDockerfiles(fs, []inventory.Component{image("/w", "/w/app", "/w/app/Dockerfile", "go")})
		if note := GoLineNoteOf(fs); !strings.Contains(note, "Dockerfile") || strings.Contains(note, "app/Dockerfile") {
			t.Errorf("note = %q, want Dockerfile relative to the group", note)
		}
	})
	t.Run("no golang image keeps the plain note", func(t *testing.T) {
		fs := build(goMod("/w/app", ""))
		NameGoDockerfiles(fs, []inventory.Component{image("/w/app", "", "/w/app/Dockerfile", "nodejs")})
		if note := GoLineNoteOf(fs); note != GoLineNote {
			t.Errorf("note = %q, want the plain note", note)
		}
	})
	t.Run("a linked worktree names its own files, not those of another worktree or of the main tree", func(t *testing.T) {
		// Both worktrees have the main folder as their group (R436), and
		// they are inside it, so the repo is the scope.
		a := goMod("/w/app/.wt/a", "/w/app")
		fs := build(a)
		NameGoDockerfiles(fs, []inventory.Component{
			image("/w/app/.wt/a", "/w/app", "/w/app/.wt/a/Dockerfile", "go"),
			image("/w/app/.wt/b", "/w/app", "/w/app/.wt/b/other/Dockerfile", "go"),
			image("/w/app", "", "/w/app/main.Dockerfile", "go"),
		})
		note := GoLineNoteOf(fs)
		if !strings.Contains(note, "image in Dockerfile.") && !strings.Contains(note, "image in Dockerfile,") {
			t.Errorf("note = %q, want only the Dockerfile of this worktree, relative to it", note)
		}
		if strings.Contains(note, "other/") || strings.Contains(note, "main.Dockerfile") {
			t.Errorf("note = %q, must not name files of another tree", note)
		}
	})
	t.Run("the note says what Flare saw and not that the list is whole", func(t *testing.T) {
		note := GoLineNoteWith([]string{"Dockerfile"})
		if !strings.Contains(note, "Flare saw") || strings.Contains(note, "these Dockerfiles") || !strings.Contains(note, "rest of your Dockerfiles and CI") {
			t.Errorf("note = %q", note)
		}
	})
}
