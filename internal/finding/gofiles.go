package finding

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/deiu/flare/internal/inventory"
)

// goLineFilesShown is how many Dockerfiles the go line note names before it
// says "and N more".
const goLineFilesShown = 3

// GoLineNoteWith is GoLineNote with the Dockerfiles that use a golang base
// image named, so that the person knows which files to change. Flare reads no
// CI file, so the note keeps "and your CI". The file names are folder names
// of this Mac and go into this sentence only (dry run 2, P12, R653).
func GoLineNoteWith(files []string) string {
	if len(files) == 0 {
		return GoLineNote
	}
	// The list is not whole: Flare does not know an image that is not
	// mapped (a Chainguard Go image), a FROM line with a variable, or a file
	// outside the folders it scans, and it reads no CI file. So the note says
	// what Flare saw and keeps the words for the rest.
	return GoLineNotePrefix + " Flare saw a golang base image in " + nameFiles(files) +
		". If go get does raise it, raise the Go version there, and in the rest of your Dockerfiles and CI, to match."
}

// goImageStepPrefix starts the step of a Go version action that tells a
// person to give their Dockerfiles and CI the fixed Go. goImageStep builds it.
const goImageStepPrefix = "A Dockerfile or a CI job has its own Go: give it go"

func goImageStep(num string) string {
	return goImageStepPrefix + num + " or later too."
}

// goImageStepWith is goImageStep with the Dockerfiles that Flare saw named.
func goImageStepWith(num string, files []string) string {
	if len(files) == 0 {
		return goImageStep(num)
	}
	return "Flare saw a golang base image in " + nameFiles(files) + ": give it go" + num +
		" or later. Give the rest of your Dockerfiles and your CI the same."
}

// nameFiles joins at most goLineFilesShown file names and says how many more.
func nameFiles(files []string) string {
	if len(files) <= goLineFilesShown {
		return strings.Join(files, ", ")
	}
	return strings.Join(files[:goLineFilesShown], ", ") + " and " + strconv.Itoa(len(files)-goLineFilesShown) + " more"
}

// GoLineNoteOf returns the go line note that the actions of fs carry, which
// NameGoDockerfiles may have changed, else the plain GoLineNote. The repo plan
// reads it, because the plan does not see the Dockerfiles itself.
func GoLineNoteOf(fs []Finding) string {
	for _, f := range fs {
		for _, s := range f.Action.Steps {
			if strings.HasPrefix(s, GoLineNotePrefix) {
				return s
			}
		}
	}
	return GoLineNote
}

// NameGoDockerfiles puts the Dockerfiles that use a golang base image into
// the go line note of each finding of a Go module in the same repo, or in the
// same group when the scan set one (R436). The names are relative to that
// repo or group, as the "Run this in" step is. It is a pass over the built
// findings, as ApplyAppGuides is, because an action is built from one match
// and does not see the Dockerfiles. Nothing else of a finding changes.
func NameGoDockerfiles(fs []Finding, comps []inventory.Component) {
	byScope := map[string][]string{}
	for _, c := range comps {
		if c.Kind != inventory.KindBaseImage || c.BaseImage == nil || c.BaseImage.Product != "go" {
			continue
		}
		scope, base := goScope(c)
		if scope == "" || c.Location.Path == "" {
			continue
		}
		name := c.Location.Path
		if r, err := filepath.Rel(base, name); err == nil && r != "." && !strings.HasPrefix(r, "..") {
			name = r
		}
		if !slices.Contains(byScope[scope], name) {
			byScope[scope] = append(byScope[scope], name)
		}
	}
	for i := range fs {
		steps := fs[i].Action.Steps
		note := slices.Index(steps, GoLineNote)
		image := slices.IndexFunc(steps, func(s string) bool { return strings.HasPrefix(s, goImageStepPrefix) })
		if note < 0 && image < 0 {
			continue
		}
		scope, _ := goScope(fs[i].Component)
		files := slices.Clone(byScope[scope])
		slices.Sort(files)
		if len(files) == 0 {
			continue
		}
		// The slice is copied, because Group shares the steps of an action.
		steps = slices.Clone(steps)
		if note >= 0 {
			steps[note] = GoLineNoteWith(files)
		}
		if image >= 0 {
			num := strings.TrimSuffix(strings.TrimPrefix(steps[image], goImageStepPrefix), " or later too.")
			steps[image] = goImageStepWith(num, files)
		}
		fs[i].Action.Steps = steps
	}
}

// goScope is the key that joins a Go module to the Dockerfiles that build it,
// and the folder that their names are relative to. It is the repo, which for
// a linked worktree is the worktree itself, so a worktree never names the
// files of another one. Only when the group lies inside the repo (the home
// folder kept in Git, or a repo above the chosen folder, R436) is it the
// group, the project that the person sees. It is "" for a component with
// neither.
func goScope(c inventory.Component) (key, base string) {
	g, r := c.Location.Group, c.Location.Repo
	if g != "" && r != "" {
		if rel, err := filepath.Rel(r, g); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return "group|" + g, g
		}
	}
	if r != "" {
		return "repo|" + r, r
	}
	return "", ""
}
