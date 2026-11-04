package engine

// This file chooses the go command of the Go call check: the newest Go that
// is installed on the Mac (ruling R56). It reads the VERSION file of each Go
// and starts no process.

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/deiu/flare/internal/version"
)

// goCandidatesFunc is goCandidates. Tests replace it.
var goCandidatesFunc = goCandidates

// goCandidates returns the paths of the go commands that Flare can find: the
// first on PATH, then the places where the official installer, Homebrew, go
// install and the sdk folder put it, then the toolchains that the go command
// downloaded into the module cache. launchd and the app start the engine with
// a minimal PATH (ruling R45), so PATH alone is not enough. goLookPath checks
// that each file can be run.
func goCandidates(home, modCache string) []string {
	var found []string
	add := func(p string) {
		if p, err := goLookPath(p); err == nil {
			found = append(found, p)
		}
	}
	add("go")
	for _, p := range []string{"/usr/local/go/bin/go", "/opt/homebrew/bin/go", "/usr/local/bin/go"} {
		add(p)
	}
	var globs []string
	if home != "" {
		add(filepath.Join(home, "go", "bin", "go"))
		globs = append(globs, filepath.Join(home, "sdk", "go*", "bin", "go"))
	}
	if modCache != "" {
		globs = append(globs, filepath.Join(modCache, "golang.org", "toolchain@*", "bin", "go"))
	}
	for _, g := range globs {
		matches, _ := filepath.Glob(g)
		for _, m := range matches {
			add(m)
		}
	}
	return found
}

// goVersionOf returns the version of the go command at goPath, such as
// "go1.27.1": the first line of the VERSION file in its GOROOT, the parent
// of the bin folder of the real path. It starts no process, because a
// toolchain in the module cache may not run at all.
func goVersionOf(goPath string) (string, error) {
	real, err := filepath.EvalSymlinks(goPath)
	if err != nil {
		return "", err
	}
	f, err := os.Open(filepath.Join(filepath.Dir(filepath.Dir(real)), "VERSION"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return "", errors.New("empty VERSION file")
	}
	return line, nil
}

// newestGo returns the candidate with the highest version. A candidate whose
// version cannot be read or compared is left out. On a tie the first wins,
// so PATH keeps its place.
func newestGo(cands []string) (path, ver string, ok bool) {
	for _, c := range cands {
		v, err := goVersionOf(c)
		if err != nil {
			continue
		}
		if ok {
			if cmp, err := version.Compare("Go:toolchain", v, ver); err != nil || cmp <= 0 {
				continue
			}
		} else if _, err := version.Compare("Go:toolchain", v, v); err != nil {
			continue
		}
		path, ver, ok = c, v, true
	}
	return path, ver, ok
}

// goModNeeds returns the lowest Go that can build the module of goMod: the
// higher of its go line and its toolchain line, as "1.25.5", or "" when it
// has neither. ok is false when goMod cannot be parsed: then the need is not
// known, which is not the same as "needs nothing" (ruling R50). The go
// command of GOTOOLCHAIN=local refuses a module that needs a newer Go.
func goModNeeds(goMod []byte) (need string, ok bool) {
	// Parse, not ParseLax: the lax parser drops the toolchain line.
	f, err := modfile.Parse("go.mod", goMod, nil)
	if err != nil {
		return "", false
	}
	if f.Go != nil {
		need = strings.TrimPrefix(f.Go.Version, "go")
	}
	if f.Toolchain != nil {
		tc := strings.TrimPrefix(f.Toolchain.Name, "go")
		if need == "" {
			need = tc
		} else if c, err := version.Compare("Go:toolchain", tc, need); err == nil && c > 0 {
			need = tc
		}
	}
	return need, true
}
