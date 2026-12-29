package engine

// This file holds the merge of a check of one area into the saved output
// (R671). "Check again" scans one area, and the saved output, which `last`,
// `mark --thing` and the MCP tools read, must then show that area as the
// check saw it and the other areas as the last full scan saw them: Ignore
// compares the seen keys with the saved output (R538), and a restart must
// keep a fixed thing fixed.

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// mergeArea returns the saved output with the part of one area taken from
// the output of a check of that area (R671). From the check come the things
// of the area (things.KindArea), the findings, marked findings and not
// checked entries whose kind is of the area (areaOf), the done things, the
// notifications and the banner. From the saved output come the parts of the
// other areas and the scan state (generated, the feed fields, stale,
// missing, errors, failed areas and storage), so the header time and the
// status view stay those of the last full scan. The order of the things, the
// Docker group, the progress, the ignored things, the actions and the texts
// are made again from the merged parts with the functions of Run, so they
// agree with them. AreaScans says when each part was scanned, and Check
// gives the check's own state (R672). A check whose area failed as a whole
// keeps the saved time and not checked entries of the area.
func mergeArea(saved, check finding.Output, area string) (finding.Output, error) {
	if !slices.Contains(allAreas, area) {
		return finding.Output{}, fmt.Errorf("engine: no scan area %q to merge", area)
	}
	savedList, err := flatThingsOf(saved)
	if err != nil {
		return finding.Output{}, fmt.Errorf("engine: the things of the saved output: %w", err)
	}
	checkList, err := flatThingsOf(check)
	if err != nil {
		return finding.Output{}, fmt.Errorf("engine: the things of the check: %w", err)
	}
	var done []things.Done
	if err := json.Unmarshal(check.Done, &done); err != nil {
		return finding.Output{}, fmt.Errorf("engine: the done things of the check: %w", err)
	}
	if done == nil {
		done = []things.Done{}
	}

	checkKeys := map[string]bool{}
	for _, f := range check.Findings {
		checkKeys[f.Key] = true
	}
	savedIDs := map[string]bool{}
	for _, t := range savedList {
		savedIDs[t.ID] = true
	}
	// A thing that the check kept as not checked has no active finding of
	// its keys: the check could not read its place, so it says nothing about
	// the thing. The saved thing then stays, with its findings, so a check
	// that could not look changes nothing and nothing reads as fixed (spec
	// 2, anti-goals). A built thing whose place was only partly read has
	// active findings and comes from the check.
	notChecked := map[string]string{}
	keepSaved := map[string]bool{}
	fromCheck := map[string]things.Thing{}
	var checkOrder []string
	for _, t := range checkList {
		if things.KindArea(t.Kind) != area {
			continue
		}
		if t.NotChecked != "" && !slices.ContainsFunc(t.FindingKeys, func(k string) bool { return checkKeys[k] }) {
			notChecked[t.ID] = t.NotChecked
			if savedIDs[t.ID] {
				keepSaved[t.ID] = true
				continue
			}
		}
		fromCheck[t.ID] = t
		checkOrder = append(checkOrder, t.ID)
	}
	// A saved thing of the area that the check does not have left the area.
	list := make([]things.Thing, 0, len(savedList)+len(checkOrder))
	carried := map[string]bool{}
	for _, t := range savedList {
		switch {
		case things.KindArea(t.Kind) != area:
			list = append(list, t)
		case keepSaved[t.ID]:
			list = append(list, t)
			for _, k := range t.FindingKeys {
				carried[k] = true
			}
		}
	}
	for _, id := range checkOrder {
		list = append(list, fromCheck[id])
	}

	// A saved thing that the check could not check keeps every finding and
	// every marked finding that builds it, of any tier, matched by the
	// thing that each finding builds and not only by its finding_keys,
	// which hold no hidden or marked key. A thing that the person ignored
	// whole has no thing in either list, so its marked findings stay when
	// the check holds nothing of it and could not read its place. Both
	// follow the anti-goal that a check never shows less than the saved
	// output (spec 2) and hide-only-on-evidence: a place that was not read
	// is no evidence (controller ruling on the Task 1 review).
	inCheck := map[string]bool{}
	for _, t := range checkList {
		inCheck[t.ID] = true
	}
	for _, f := range slices.Concat(check.Findings, check.Marked) {
		inCheck[thingIDOf(f)] = true
		checkKeys[f.Key] = true
	}
	// An advisory has no stored update to carry it through an unread
	// place. Keep it until the check can say whether it still applies.
	carry := func(f finding.Finding) bool {
		if things.IsAdvisory(f) {
			return !checkKeys[f.Key] && (keepSaved[thingIDOf(f)] || placeUnread(check, area, f))
		}
		return carried[f.Key] || keepSaved[thingIDOf(f)]
	}
	carryMarked := func(f finding.Finding) bool {
		return carry(f) || (!inCheck[thingIDOf(f)] && placeUnread(check, area, f))
	}
	active := mergeFindings(saved.Findings, check.Findings, area, carry)
	marked := mergeFindings(saved.Marked, check.Marked, area, carryMarked)
	// A check whose area failed as a whole read nothing of it, so the area
	// keeps its saved not checked entries and its saved time in AreaScans:
	// the agent must not read a failed area as fresh (spec 2, anti-goal 3;
	// controller ruling of 2026-11-16 in R671).
	failed := slices.Contains(check.FailedAreas, area)
	nc := []inventory.NotChecked{}
	for _, e := range saved.NotChecked {
		if failed || areaOf(e.Kind) != area {
			nc = append(nc, e)
		}
	}
	for _, e := range check.NotChecked {
		if !failed && areaOf(e.Kind) == area {
			nc = append(nc, e)
		}
	}
	// The code area and the Docker area both list a skipped worktree and an
	// excluded folder, as in Run (rulings R659 and R843).
	nc = dedupeSkippedFolders(nc)
	// Order keeps the things that no finding ranks in their given order.
	// Run gives them by ID, because thingStep reads the stored things
	// sorted, but Flatten gives the Docker entries in the order of the
	// group view; without this sort a check that changed nothing could
	// change the main entry of the group, and so its words and action.
	slices.SortFunc(list, func(a, b things.Thing) int { return strings.Compare(a.ID, b.ID) })
	updates := updateFindings(active)
	list = things.Order(list, updates)

	out := saved
	out.Check = nil
	out.Findings, out.Marked, out.NotChecked = active, marked, nc
	shown := make(map[string]bool, len(list))
	for _, t := range list {
		shown[t.ID] = true
	}
	if err := fillThings(&out, list, done, things.IgnoredThings(marked, shown), nc); err != nil {
		return finding.Output{}, err
	}
	if err := mergeNetwork(&out, saved.Network, check, area, failed); err != nil {
		return finding.Output{}, err
	}
	out.Texts = things.Texts(reasonCodes(active, marked, list, nc))
	out.Actions = actionGroups(list, updates)
	out.Notifications = check.Notifications
	if out.Notifications == nil {
		out.Notifications = []finding.Notification{}
	}
	out.Banner = check.Banner

	// An output with no AreaScans is a full scan of each area at its
	// Generated; a new map, so the saved output is never changed.
	out.AreaScans = make(map[string]time.Time, len(allAreas))
	for _, a := range allAreas {
		out.AreaScans[a] = saved.Generated
	}
	maps.Copy(out.AreaScans, saved.AreaScans)
	if !failed {
		out.AreaScans[area] = check.Generated
		// Whether Docker is on this Mac is a fact of the docker area, so a
		// check of that area brings the check's answer.
		if area == AreaDocker {
			out.DockerNotInstalled = check.DockerNotInstalled
		}
	}

	errs := check.Errors
	if errs == nil {
		errs = []string{}
	}
	out.Check = &finding.CheckInfo{Area: area, Generated: check.Generated, Errors: errs, NotChecked: notChecked, FeedSeq: check.FeedSeq}
	return out, nil
}

// flatThingsOf reads the things of an output with the Docker group replaced
// by its entries, because an entry is the unit that a check keeps, drops or
// takes (ruling R577).
func flatThingsOf(out finding.Output) ([]things.Thing, error) {
	var list []things.Thing
	if err := json.Unmarshal(out.Things, &list); err != nil {
		return nil, err
	}
	return things.Flatten(list), nil
}

// thingIDOf gives the ID of the thing that a finding builds.
func thingIDOf(f finding.Finding) string {
	id, _, _ := things.IDOf(f)
	return id
}

// placeUnread says whether the check could not read the place of a saved
// finding of the area: the area failed as a whole, Docker did not run or
// was not found (for an image; a Dockerfile is read without Docker; a guess
// that Docker is gone is no proof that its images are), or a chosen folder that
// holds its path is gone, cannot be read or is a cloud folder that the walk
// does not enter, or a browser folder that holds it cannot be listed
// (rulings R290, R293 and R709). The merge keeps the marks of a
// thing ignored whole only for these; checkedPlace also gives the reasons
// scan_incomplete and feed_stale, which do not keep them.
func placeUnread(check finding.Output, area string, f finding.Finding) bool {
	if slices.Contains(check.FailedAreas, area) {
		return true
	}
	if check.DockerNotInstalled && f.Component.Kind == inventory.KindImagePackage {
		return true
	}
	for _, e := range check.NotChecked {
		switch e.Reason {
		case inventory.ReasonDockerNotRunning:
			if f.Component.Kind == inventory.KindImagePackage {
				return true
			}
		default:
			if keepsPlace(e.Reason) && overlaps(e.Location, f.Component.Location.Path) {
				return true
			}
		}
	}
	return false
}

// mergeFindings gives the findings of the area from the check, and from the
// saved output those of the other areas and those of the area that carry
// keeps. A key is there once, and the list is sorted by key, as Run sorts
// it.
func mergeFindings(saved, check []finding.Finding, area string, carry func(finding.Finding) bool) []finding.Finding {
	out := []finding.Finding{}
	have := map[string]bool{}
	for _, f := range check {
		if areaOf(f.Component.Kind) == area {
			out = append(out, f)
			have[f.Key] = true
		}
	}
	for _, f := range saved {
		if (areaOf(f.Component.Kind) != area || carry(f)) && !have[f.Key] {
			out = append(out, f)
			have[f.Key] = true
		}
	}
	slices.SortFunc(out, func(a, b finding.Finding) int { return strings.Compare(a.Key, b.Key) })
	return out
}
