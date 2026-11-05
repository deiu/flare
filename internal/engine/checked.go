package engine

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// scanErrors keeps the error lines of each area apart, before Run adds the
// area prefix to them. A thing is done only when the scan checked its place
// again (things design, section 4), and errors are kept per input so that one
// broken lock file does not stop every other repo from being done.
type scanErrors struct {
	// wide holds each area that failed as a whole, or gave an error line
	// that names no path. Such an area checks none of its things.
	wide map[string]bool
	// paths holds, for each area, the paths that its error lines name.
	paths map[string][]string
}

// newScanErrors returns an empty scanErrors that add can fill.
func newScanErrors() scanErrors {
	return scanErrors{wide: map[string]bool{}, paths: map[string][]string{}}
}

// add files one error line of an area. The scanners write a line about one
// input as "path: message" (see the Errors of internal/inventory/*/), so a
// line that starts with "/" and has ": " after the path names that path. Any
// other line ("process list: ...", "images: ...") cannot be tied to one
// input, so it makes the whole area wide (doubt-means-not-sure).
func (e scanErrors) add(area, line string) {
	if strings.HasPrefix(line, "/") {
		if i := strings.Index(line, ": "); i > 0 {
			e.paths[area] = append(e.paths[area], line[:i])
			return
		}
	}
	e.wide[area] = true
}

// checkedPlace returns the test of whether this scan checked the place of a
// thing again (things design, section 4). Only a checked thing can be done;
// one that is not checked keeps its last findings and shows the reason.
//
// covered is the result of coverage and stale holds the stale and missing
// shards (the gaps that findingCoverage gets). The test must be at least as
// strict as the store of findings: a thing that read as done while its stored
// finding was kept would come back in the next scan as a new item.
//
// The rules run in a fixed order, so that a thing with two problems always
// shows the same reason: coverage, then the error lines, then the not
// checked list, then the stale shards. A specific reason (docker_not_running
// or a not checked reason) wins over scan_incomplete only inside its own rule.
func checkedPlace(covered func(area, path string) bool, stale map[string]string, errs scanErrors, nc []inventory.NotChecked) func(t things.Thing) (ok bool, reason string) {
	dockerOff := slices.ContainsFunc(nc, func(e inventory.NotChecked) bool {
		return e.Reason == inventory.ReasonDockerNotRunning
	})
	return func(t things.Thing) (bool, string) {
		// No coverage means a NoSync scan or a stale core shard: the scan
		// cannot tell a fixed thing from one that its old data missed.
		if covered == nil {
			return false, things.NotCheckedScanIncomplete
		}
		for _, area := range slices.Sorted(maps.Keys(t.Paths)) {
			for _, path := range t.Paths[area] {
				if !covered(area, path) {
					// An image (its path is the image ref, not absolute)
					// that Docker could not show has the reason the person
					// can act on.
					if area == AreaDocker && !filepath.IsAbs(path) && dockerOff {
						return false, inventory.ReasonDockerNotRunning
					}
					return false, things.NotCheckedScanIncomplete
				}
				if errs.wide[area] {
					return false, things.NotCheckedScanIncomplete
				}
				for _, p := range errs.paths[area] {
					if overlaps(p, path) {
						return false, things.NotCheckedScanIncomplete
					}
				}
				for _, e := range nc {
					if blocksDone(e) && overlaps(e.Location, path) {
						return false, e.Reason
					}
				}
			}
		}
		for _, key := range t.FindingKeys {
			if eco := finding.KeyEcosystem(key); eco != "" {
				if _, ok := stale[feed.ShardID(eco)]; ok {
					return false, things.NotCheckedFeedStale
				}
			}
		}
		return true, ""
	}
}

// blocksDone says whether a not checked entry keeps a thing at its place
// from being done. By default it does, so a reason added later is doubt and
// blocks (doubt-means-not-sure). The exceptions are entries that say one
// component was skipped that could never give a finding, or that only an
// extra check failed (controller ruling on the things plan, Task 3). Without
// them a repo with one git dependency, or every Chrome extension next to one
// that is not in the mapping, could never be done.
func blocksDone(e inventory.NotChecked) bool {
	switch e.Reason {
	case inventory.ReasonGoCallCheckFailed, inventory.ReasonGoCallMemoryLimit, inventory.ReasonGoModulesNotDownloaded:
		// The Go call check only lowers findings; when it fails the findings
		// stay as they are, so the lock file was still read in full.
		return false
	case inventory.ReasonNotInMapping, inventory.ReasonNotFromRegistry:
		// The component has no records to match, so it could never have
		// given a finding that is now gone.
		return false
	case inventory.ReasonUnparsed, inventory.ReasonEcosystemNotInFeed:
		// These reasons are used for a whole lock file and for one package in
		// it. The lock file scan names a whole-file entry after the file
		// (its Name is the base name of its Location); a package entry has
		// the package name. Only the whole file blocks. An entry of another
		// kind (an app that could not be read) always blocks.
		return e.Kind != inventory.KindPackage || e.Name == filepath.Base(e.Location)
	}
	return true
}

// overlaps says whether two places are the same, or one holds the other: an
// error or not checked entry about a folder covers the things under it, and
// one about a file inside a thing's folder covers that thing. A place that is
// not absolute (an image ref) overlaps only itself, because "nginx" does not
// hold "nginx:1.25". An empty place (Docker not running, no code folders)
// names no input, so it overlaps nothing; those cases have their own rules.
func overlaps(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	return under(a, b) || under(b, a)
}

// under says whether child is inside the folder parent. The separator is
// trimmed first, so that the root folder holds every absolute path.
func under(child, parent string) bool {
	sep := string(filepath.Separator)
	return strings.HasPrefix(child, strings.TrimSuffix(parent, sep)+sep)
}

// thingChecked is the test that the things step uses: checkedPlace over the
// coverage of the areas that ran. It is not the coverage of the store, which
// takes clean: an error line about one input makes its area unclean, so the
// store keeps every stored finding of that area, but here only the things at
// the place of that input are not checked (controller ruling on the things
// plan, Task 3). A thing can then be done while the store still keeps its
// finding until a clean scan; the list does not show that row again, because
// things are made from the active findings.
//
// The docker parts are judged by dock as in the store, so one Dockerfile that
// cannot be read still keeps every Dockerfile thing from being done.
func thingChecked(o Options, ran map[string]bool, dock dockerCoverage, gaps map[string]string, missing []string, errs scanErrors, nc []inventory.NotChecked) func(things.Thing) (bool, string) {
	return checkedPlace(coverage(o, ran, dock, gaps, missing), gaps, errs, nc)
}
