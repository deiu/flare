package docker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

// TestAnExcludedFolderIsNotReadAndGivesNoProof checks ruling R843 for the
// Dockerfile scan: a Dockerfile in a folder that the person excluded gives no
// input and no use, the folder is listed once as not checked, and it blocks
// the proof that an image is unused for the chosen folder that holds it,
// because a file there may use one. An excluded folder inside a folder that
// the walk skips by name, and one inside a skipped worktree, are not looked
// into either, and block the proof the same way.
func TestAnExcludedFolderIsNotReadAndGivesNoProof(t *testing.T) {
	main, wt := worktreeOfMain(t, map[string]string{
		"gen/Dockerfile": "FROM alpine:3.19\n",
	})
	write := func(rel, body string) {
		p := filepath.Join(main, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Dockerfile", "FROM node:20\n")
	write("gen/Dockerfile", "FROM nginx:1.27\n")
	write("vendor/hidden/Dockerfile", "FROM redis:7\n")
	gen, hidden, wtGen := filepath.Join(main, "gen"), filepath.Join(main, "vendor/hidden"), filepath.Join(wt, "gen")

	tests := []struct {
		name     string
		excluded []string
		listed   []string
		skipped  []string
	}{
		{"a folder of the main tree", []string{gen}, []string{gen}, []string{filepath.Join(main, "vendor/hidden/Dockerfile"), gen}},
		{"a folder inside a folder skipped by name", []string{hidden}, nil, []string{filepath.Join(main, "vendor")}},
		{"a folder inside a skipped worktree", []string{wtGen}, nil, []string{filepath.Join(main, "vendor/hidden/Dockerfile"), wtGen}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := ScanDockerfiles(inventory.ResolveFolders([]string{main}).SkipWorktrees().Exclude(tt.excluded))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range res.Files {
				for _, ex := range tt.excluded {
					if f.Path == filepath.Join(ex, "Dockerfile") {
						t.Errorf("file %s of an excluded folder was read", f.Path)
					}
				}
			}
			for _, in := range res.Inputs {
				if in.Path == filepath.Join(gen, "Dockerfile") && slices.Contains(tt.excluded, gen) {
					t.Errorf("input %s of an excluded folder", in.Path)
				}
			}
			var listed []string
			for _, e := range res.NotChecked {
				if e.Reason == inventory.ReasonExcludedFolder {
					listed = append(listed, e.Location)
				}
			}
			if !slices.Equal(listed, tt.listed) {
				t.Errorf("excluded entries = %q, want %q", listed, tt.listed)
			}
			if !slices.Equal(res.Skipped, tt.skipped) {
				t.Errorf("Skipped = %q, want %q", res.Skipped, tt.skipped)
			}
		})
	}
}
