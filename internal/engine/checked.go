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
	// lines holds, for each area, its error lines that name a path, whole.
	// A path can itself hold ": " (a folder named "a: b"), so the line is not
	// cut at the first ": "; lineCovers matches it against each thing path.
	lines map[string][]string
}

// newScanErrors returns an empty scanErrors that add can fill.
func newScanErrors() scanErrors {
	return scanErrors{wide: map[string]bool{}, lines: map[string][]string{}}
}

// add files one error line of an area. The scanners write a line about one
// input as "path: message" (see the Errors of internal/inventory/*/), so a
// line that starts with "/" and has ": " after it names a path. Any other
// line ("process list: ...", "images: ...") cannot be tied to one input, so
// it makes the whole area wide (doubt-means-not-sure).
//
// The mac app scan names a folder as the person gave it (~/Applications can
// be a link), while its components hold the resolved path. So for each
// ": " in the line, a prefix that resolves through a link is also kept in its
// resolved form. A path that no longer exists keeps only its written form.
func (e scanErrors) add(area, line string) {
	if !strings.HasPrefix(line, "/") || !strings.Contains(line, ": ") {
		e.wide[area] = true
		return
	}
	e.lines[area] = append(e.lines[area], line)
	for i := strings.Index(line, ": "); i >= 0; {
		if r, err := filepath.EvalSymlinks(line[:i]); err == nil && r != line[:i] {
			e.lines[area] = append(e.lines[area], r+line[i:])
		}
		j := strings.Index(line[i+2:], ": ")
		if j < 0 {
			break
		}
		i += 2 + j
	}
}

// checkedPlace returns the test of whether this scan checked the place of a
// thing again (things design, section 4). Only a checked thing can be done;
// one that is not checked keeps its last findings and shows the reason.
//
// covered is the result of coverage over the areas that ran (thingChecked),
// and stale holds the stale and missing shards, the same gaps that
// findingCoverage gets, so that a thing whose old data may be why its
// findings are gone is never done. The test is about "done", not about the
// store: the store keeps every stored finding of an area with any error line,
// while this test judges each input on its own. A stored finding that the
// store keeps does not bring a done thing back, because things are made from
// the active findings and the store is read only for first_seen.
//
// The rules run in a fixed order, so that a thing with two problems always
// shows the same reason: coverage, then the error lines, then the not
// checked list, then the stale shards. A specific reason
// (docker_not_running, a reason of keepsPlace or a not checked reason) wins
// over scan_incomplete only inside its own rule.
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
					// So has a repo in a chosen folder that is gone (an
					// unplugged volume) or cannot be read, and a repo in a
					// cloud folder that the walk did not enter: coverage
					// leaves that folder out (rulings R290 and R293).
					for _, e := range nc {
						if keepsPlace(e.Reason) && entryCovers(e, path) {
							return false, e.Reason
						}
					}
					return false, things.NotCheckedScanIncomplete
				}
				if errs.wide[area] {
					return false, things.NotCheckedScanIncomplete
				}
				for _, line := range errs.lines[area] {
					if lineCovers(line, path) {
						return false, things.NotCheckedScanIncomplete
					}
				}
				for _, e := range nc {
					if blocksDone(e) && entryCovers(e, path) && stageCovers(e, t) {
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

// keepsPlace says whether a not checked reason names a place that the scan
// did not read at all, so that the stored findings under it stay (rulings
// R290, R292, R293 and R709). A thing there gets this reason, which tells
// the person what to do, in place of scan_incomplete: for a code folder in
// the branch of checkedPlace where coverage leaves the folder out, and for
// a browser folder through blocksDone, because only the store leaves that
// folder out (withoutUnreadMac). A check keeps the marks of a thing there
// that the person ignored whole (placeUnread).
func keepsPlace(reason string) bool {
	switch reason {
	case inventory.ReasonFolderNotFound, inventory.ReasonFolderNotReadable,
		inventory.ReasonCloudFolderNotWalked, inventory.ReasonBrowserDataNotReadable:
		return true
	}
	return false
}

// withoutUnreadMac narrows the coverage that the store uses: a path of the
// mac area that is the location of a not checked entry with the reason
// browser_data_not_readable, or under it (ruling R709), is not covered. A
// scanner gives that entry for a browser folder that it could not list,
// with no error line, so without this the mac area would be clean, and the
// store would delete the stored findings, inputs and matches of the
// extensions under that folder as fixed (hide-only-on-evidence). The things
// step needs no such rule: checkedPlace keeps a thing under the entry
// through blocksDone, with the same reason. The code area needs none either:
// its unread folders are in Folders (ruling R292). A nil coverage stays nil,
// because nil means that the scan covers nothing.
func withoutUnreadMac(covered func(area, path string) bool, nc []inventory.NotChecked) func(area, path string) bool {
	if covered == nil {
		return nil
	}
	var unread []string
	for _, e := range nc {
		if e.Reason == inventory.ReasonBrowserDataNotReadable && filepath.IsAbs(e.Location) {
			unread = append(unread, e.Location)
		}
	}
	if len(unread) == 0 {
		return covered
	}
	return func(area, path string) bool {
		if area == AreaMac && slices.ContainsFunc(unread, func(loc string) bool { return path == loc || under(path, loc) }) {
			return false
		}
		return covered(area, path)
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
	case inventory.ReasonSourceLeftOut, inventory.ReasonKernelHeaders:
		// The feed holds no record of these packages (R517, R523), so they
		// never gave a finding that is now gone. Say it here, so that the
		// entry's name format is not what decides whether an image is done.
		return false
	case inventory.ReasonLinkedWorktree, inventory.ReasonExcludedFolder:
		// The person turned worktrees off, or excluded the folder. A thing
		// that only such a folder held leaves with no done row (R661,
		// R843), and a thing that is kept as not checked for ever would
		// never leave (R659).
		return false
	case inventory.ReasonImageNotPulled:
		// The image of the FROM line is not on this Mac, so it has no
		// package to give a finding; the entry hides none (R565).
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

// stageCovers says whether a not checked FROM line (no_tag,
// eol_product_unknown) is about a thing at its Dockerfile. It is only when
// the thing is an entry of the same stage: a stage has one FROM line, so the
// entry is one that this line gave before the person changed it, and doubt
// keeps it. A line of another stage says nothing about the entry, and a
// fixed line next to a line that Flare cannot check must be able to be done
// (controller ruling on Task 8). An entry of an older build with no stage,
// an entry with no stage in the not checked entry, and any thing that is not
// a FROM line entry stay covered, as before, on the side of doubt.
func stageCovers(e inventory.NotChecked, t things.Thing) bool {
	if e.Kind != inventory.KindBaseImage || e.Reason != inventory.ReasonNoTag && e.Reason != inventory.ReasonEOLProductUnknown {
		return true
	}
	en := t.Entry
	if t.Kind != things.KindDockerEntry || en == nil || en.Entry != things.EntryFromTag && en.Entry != things.EntryFromPull {
		return true
	}
	if e.Stage == "" || en.StageID == "" {
		return true
	}
	return en.Dockerfile == e.Location && en.StageID == e.Stage
}

// entryCovers says whether a not checked entry is about the place of a
// thing. An entry of a whole image (too large, no package database it can
// read) has the digest as its Location, while the thing path is the image
// ref; the docker scan puts the ref in Name, so Name is matched too.
func entryCovers(e inventory.NotChecked, path string) bool {
	if overlaps(e.Location, path) {
		return true
	}
	return e.Kind == inventory.KindImagePackage && e.Name == path
}

// lineCovers says whether an error line "errpath: message" is about the
// place of a thing at path. The error path can be the thing path or a
// folder above it (a folder that could not be listed), a file under it (a
// bad Info.plist of an app), or the file that lists the thing: a Firefox
// profile lists its extensions in <profile>/extensions.json, while each
// extension has the path <profile>/extensions. That last case is the
// narrowest rule that covers it: the same folder and name, with an extension
// of letters only, so that a line about the version folder 3.12.1 does not
// cover the thing at 3.12 (".1" is not letters).
// A path that is not absolute (an image ref) has no error line of its own.
func lineCovers(line, path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	for q := path; ; q = filepath.Dir(q) {
		if strings.HasPrefix(line, q+": ") {
			return true
		}
		if q == filepath.Dir(q) {
			break
		}
	}
	if strings.HasPrefix(line, strings.TrimSuffix(path, string(filepath.Separator))+string(filepath.Separator)) {
		return true
	}
	if rest, ok := strings.CutPrefix(line, path+"."); ok {
		ext, _, found := strings.Cut(rest, ": ")
		return found && ext != "" && strings.IndexFunc(ext, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
		}) < 0
	}
	return false
}

// overlaps says whether two places are the same, or one holds the other: a
// not checked entry about a folder covers the things under it, and one about
// a file inside a thing's folder covers that thing. A place that is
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
func thingChecked(o Options, folders inventory.Folders, ran map[string]bool, dock dockerCoverage, gaps map[string]string, missing []string, errs scanErrors, nc []inventory.NotChecked) func(things.Thing) (bool, string) {
	return checkedPlace(coverage(o, folders, ran, dock, gaps, missing), gaps, errs, nc)
}
