package engine

// This file holds the things step of Run: the things of the scan, the things
// that are done since the last recorded scan, and the progress of the day
// (things design, sections 4 and 6).

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/things"
)

// thingStep makes the things of this scan from the active findings and
// compares them with the things that the last recorded scan stored. A stored
// thing that this scan does not have leaves the list in one of five ways, in
// this order (things design, section 4):
//
//   - a finding of this scan with its ID is marked, or is hidden, or one of
//     its finding keys is still a finding of this scan, active, hidden or
//     marked: the row is dropped with no done row, because an agent's mark
//     must never make a thing look done, a thing whose findings fell to
//     hidden leaves with no word, and a flaw that is still there was not
//     fixed. The last case is a thing whose ID changed while its findings
//     stayed: an image that got a tag which sorts first (its ID holds the
//     first tag, its keys the digest) is one thing under a new ID (ruling
//     R102). Such a thing gives its "Tomorrow" mark to each new thing whose
//     findings were all its own (carry, ruling R474);
//   - it is a repo whose location and paths are under none of the owner's
//     folders (placeUnderAny; ownerFolders holds
//     every form of each, inventory.Folders.All, also where the files of a
//     gone folder were): the owner removed the folder from Flare's list, so
//     the repo leaves with no word;
//   - checked says this scan did not check its place: the row is kept as it
//     is, and the stored thing stays in the list with the reason, so a thing
//     that Flare did not look at again never shows as done;
//   - the stored things were made by the rules of another build (their
//     stamp, edb.ThingsRules, is not thingsStamp), or the row was
//     last checked with another filter set (its stamp, edb.ThingRow.Filters,
//     is not the edb.FeedFilters of the synced manifest): the row is dropped
//     with no done row, because the thing may have left only because the
//     match or scan rules changed or a filter of the feed removed its
//     records, and progress must not count it as fixed (rulings R471 and
//     R521). The same holds when the row was last checked with another
//     setting "scan worktrees" (its stamp, edb.ThingRow.Worktrees, is not
//     this scan's setting, ruling R661): a thing may have left only because
//     its worktree findings were added or removed. A feed that names no set
//     differs from a stored set too, and a sync --reset empties every stamp, which is the safe side;
//   - else it is done: the row is dropped and a done row keeps its last time
//     word.
//
// The marked and hidden test takes the ID of every such finding, not only
// the things that Build would make of them: a marked finding can be hidden
// too, and either way the thing did not leave because the person fixed it.
//
// Only a scan that saves its state (save: a recording scan or a KeepState
// scan, R670) writes the rows. A dry scan computes the same list and the same
// done list, with the things that it finds done at now, and writes nothing,
// so the next scan that saves still sees them (rulings R39 and R70). Such a
// done item has NotRecorded set: each dry scan gives its own time until a
// scan that saves records the row, whose time then stays (R723).
//
// done is every thing done since the last daily summary, or since the start
// of the local day of now when no summary was recorded yet.
//
// carry maps a new thing ID to the old ID whose "Tomorrow" mark it takes. A
// recording scan or a KeepState scan stores the copies with the things; tomorrowStep applies
// carry in memory too, so that a dry scan shows the same marks.
//
// A stored thing whose own finding is still there, hidden or not, leaves with
// no done row, because present holds every active key and the thing lists its
// keys. A hidden finding of another key does not block it, even when it has
// the same thing ID: a repo whose shown flaws were fixed is done while an
// unrelated hidden flaw stays (that flaw was never in the thing). A hidden
// flaw of a package whose version changed has a new key, and the old key is
// gone, so the old flaw was fixed and the thing is rightly done. Only the
// marked findings keep their thing quiet: a mark hides a finding that is
// still there, and the finding being gone from the list must never read as
// fixed (ruling R471 and the mark rules).
//
// A stored thing that cannot be read is dropped with no done row, and a done
// row that cannot be read is left out of done (ruling R103): one damaged row
// must not stop every scan, and a thing that Flare cannot read back must not
// count as fixed.
//
// A built thing that has a stored row takes its update from it
// (carryUpdate) before its body is marshalled, so the stored body holds the
// update and the next scan, or a merge of "Check again", keeps it.
//
// Each row carries the filter set of the feed of the last scan that checked
// it (ruling R521). A thing of this scan whose place was checked takes the
// feed's set; one that was not checked, and a stored thing kept as not
// checked, keeps its old stamp, because its findings were not judged with
// the new data. The stamp is per row and not one for the table, so that a
// thing that is never checked again (an image while Docker stays off) does
// not keep every other thing from being done.
func thingStep(db *edb.DB, active, marked []finding.Finding, checked func(things.Thing) (bool, string), ownerFolders []string, excluded func(path string) bool, worktrees, save bool, now time.Time) (list []things.Thing, done []things.Done, carry map[string]string, err error) {
	stored, unreadable, err := db.Things()
	if err != nil {
		return nil, nil, nil, err
	}
	rules, err := db.ThingsRules()
	if err != nil {
		return nil, nil, nil, err
	}
	stamp := thingsStamp()
	// An unknown build (stamp "") may have other rules than any stored
	// stamp, so its things count as made by other rules.
	rulesChanged := stamp == "" || rules != stamp
	// The setting of this scan, as the row stamp has it (ruling R661).
	worktreeStamp := "off"
	if worktrees {
		worktreeStamp = "on"
	}
	feedFilters, err := db.FeedFilters()
	if err != nil {
		return nil, nil, nil, err
	}
	quiet := map[string]bool{}
	present := map[string]bool{}
	for _, f := range marked {
		id, _, _ := things.IDOf(f)
		quiet[id] = true
		present[f.Key] = true
	}
	for _, f := range active {
		present[f.Key] = true
	}

	built := things.BuildAt(active, now)
	put := make([]edb.ThingRow, 0, len(built))
	inScan := map[string]bool{}
	for i := range built {
		t := &built[i]
		inScan[t.ID] = true
		// The place of a thing is every path it had, not only the paths of
		// this scan's findings: when one lock file of a repo cannot be read,
		// its findings are gone from this scan, and the repo must not look
		// checked because only its other lock file was read. While the
		// place is not checked, the row keeps every path, so that a later
		// scan cannot find the repo done while that lock file is still
		// broken.
		paths := t.Paths
		old, wasStored := stored[t.ID]
		if wasStored {
			paths = unionPaths(t.Paths, old.Paths)
			carryUpdate(t, old.Body, now)
		}
		check := *t
		check.Paths = paths
		ok, reason := checked(check)
		stamp, wtStamp := old.Filters, old.Worktrees
		if ok {
			paths = t.Paths
			stamp, wtStamp = feedFilters, worktreeStamp
		}
		// The body is marshalled before NotChecked is set, because the flag
		// is about this scan and must not come back from the store.
		body, err := json.Marshal(t)
		if err != nil {
			return nil, nil, nil, err
		}
		put = append(put, edb.ThingRow{ID: t.ID, Place: t.Place, Paths: paths, Body: body, SeenAt: now, Filters: stamp, Worktrees: wtStamp})
		if !ok {
			t.NotChecked = reason
		}
	}

	var kept []things.Thing
	carry = map[string]string{}
	drop := slices.Clone(unreadable)
	var doneRows []edb.DoneRow
	var newDone []things.Done
	for _, id := range slices.Sorted(maps.Keys(stored)) {
		if inScan[id] {
			continue
		}
		row := stored[id]
		var t things.Thing
		if json.Unmarshal(row.Body, &t) != nil {
			drop = append(drop, id)
			continue
		}
		t.Paths = row.Paths
		switch {
		case quiet[id] || slices.ContainsFunc(t.FindingKeys, func(k string) bool { return present[k] }):
			drop = append(drop, id)
			carryMark(carry, built, id, t.FindingKeys)
		case t.Place == things.PlaceCode && !placeUnderAny(t, ownerFolders):
			drop = append(drop, id)
		case placeExcluded(t, excluded):
			// The person excluded a folder of its place, so its findings
			// there left with no fix, like those of a folder that the
			// person removed: no done row (ruling R843). A thing with a
			// path outside the excluded folder gets none either, because
			// its findings there may have left with the exclusion too.
			drop = append(drop, id)
		default:
			if ok, reason := checked(t); !ok {
				t.NotChecked = reason
				kept = append(kept, t)
				continue
			}
			drop = append(drop, id)
			if rulesChanged || row.Filters != feedFilters || row.Worktrees != worktreeStamp {
				continue
			}
			doneRows = append(doneRows, edb.DoneRow{ID: id, Body: row.Body, When: t.When, DoneAt: now})
			d := doneOf(t, t.When, now)
			// A dry scan writes no row, so the next scan finds the thing done
			// again at its own time; the flag tells the reader that this time
			// is not the recorded one (R723).
			d.NotRecorded = !save
			newDone = append(newDone, d)
		}
	}

	since, err := dayStart(db, now)
	if err != nil {
		return nil, nil, nil, err
	}
	// The done rows of earlier scans are read before this scan writes its
	// own, and this scan's are added from memory, so that a dry scan and a
	// recording scan give the same list.
	rows, err := db.DoneSince(since)
	if err != nil {
		return nil, nil, nil, err
	}
	if save {
		if err := db.SaveThings(put, drop, doneRows, stamp, carry); err != nil {
			return nil, nil, nil, err
		}
	}
	done = make([]things.Done, 0, len(rows)+len(newDone))
	for _, r := range rows {
		var t things.Thing
		if json.Unmarshal(r.Body, &t) != nil {
			continue
		}
		done = append(done, doneOf(t, r.When, r.DoneAt))
	}
	// DoneSince leaves out a row done at exactly since, so this scan's
	// rows follow the same rule.
	if now.After(since) {
		done = append(done, newDone...)
	}
	return things.Merge(built, kept), done, carry, nil
}

// carryUpdate sets UpdatedFrom and UpdatedAt of t from the stored body of
// the same thing, so a card can say "Updated to <version>". When both
// versions are known and differ, t was updated at now, also to a lower
// version. When they are the same, t keeps the update of the stored thing,
// so the words stay until the version changes again. Every other case gives
// no update: a stored thing of an older build has no version, and a thing
// whose findings do not agree on one has none either. A stored body that
// cannot be read gives no update and does not stop the scan (ruling R103).
// The body is stored after this call, so the next scan reads the update
// back, and a merge of "Check again" finds it in the things of the check
// and in the saved output.
func carryUpdate(t *things.Thing, storedBody []byte, now time.Time) {
	var old things.Thing
	if json.Unmarshal(storedBody, &old) != nil {
		return
	}
	switch {
	case t.Version == "" || old.Version == "":
	case t.Version != old.Version:
		at := now
		t.UpdatedFrom, t.UpdatedAt = old.Version, &at
	case old.UpdatedAt != nil:
		at := *old.UpdatedAt
		t.UpdatedFrom, t.UpdatedAt = old.UpdatedFrom, &at
	}
}

// carryMark records in carry that each thing of built whose finding keys
// are all among keys, the keys of the old thing oldID, takes the "Tomorrow"
// mark of oldID (ruling R474). The old thing left with no done row because
// its findings are still there under a new ID: a worktree that joined its
// main repo, a project of a home folder repo, a toolchain with a new
// manager. A new thing that holds a finding the old one did not have does
// not take the mark: the end rule of a mark (finding.EndsTomorrow) ends it
// only for a finding that alerts or is more urgent, so the mark would hide
// findings that the person never put aside. The stored things are read in
// sorted order, so when two old things qualify, the first ID wins in every
// scan.
func carryMark(carry map[string]string, built []things.Thing, oldID string, keys []string) {
	own := make(map[string]bool, len(keys))
	for _, k := range keys {
		own[k] = true
	}
	for _, t := range built {
		if t.ID == oldID || len(t.FindingKeys) == 0 {
			continue
		}
		if _, ok := carry[t.ID]; ok {
			continue
		}
		if !slices.ContainsFunc(t.FindingKeys, func(k string) bool { return !own[k] }) {
			carry[t.ID] = oldID
		}
	}
}

// doneOf gives the done item of a thing. The finding count comes from the
// keys of the stored thing, which every stored body holds, so a done row of
// an older build gets it too.
func doneOf(t things.Thing, when string, at time.Time) things.Done {
	return things.Done{ID: t.ID, Name: t.Name, Place: t.Place, Kind: t.Kind, When: when, DoneAt: at, FindingCount: len(t.FindingKeys)}
}

// dayStart returns the start of the day of the done list: the last daily
// summary, or, before the first summary, the start of the local day of now
// (things design, section 4).
func dayStart(db *edb.DB, now time.Time) (time.Time, error) {
	st, err := db.AlertState()
	if err != nil {
		return time.Time{}, err
	}
	if !st.LastSummary.IsZero() {
		return st.LastSummary, nil
	}
	y, m, d := now.Local().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local), nil
}

// unionPaths joins the paths of two things by area, sorted, with no path
// twice.
func unionPaths(a, b map[string][]string) map[string][]string {
	out := map[string][]string{}
	for _, m := range []map[string][]string{a, b} {
		for area, ps := range m {
			out[area] = append(out[area], ps...)
		}
	}
	for area, ps := range out {
		slices.Sort(ps)
		out[area] = slices.Compact(ps)
	}
	return out
}

// placeUnderAny says whether a thing is at one of the folders: its location,
// or any absolute path of it, is one of them or inside one. A repo whose .git
// is above the chosen folder (the person chose repo/sub) has its location
// above the folder and its lock files inside it, so its location alone would
// make it look removed when repo/sub is gone (ruling R290).
func placeUnderAny(t things.Thing, folders []string) bool {
	if underAny(t.Location, folders) {
		return true
	}
	for _, ps := range t.Paths {
		for _, p := range ps {
			if filepath.IsAbs(p) && underAny(p, folders) {
				return true
			}
		}
	}
	return false
}

// placeExcluded says whether the location of t, or one of its absolute
// paths, lies in a folder that the person excluded (ruling R843). Only a
// thing that the code walk finds can leave with an exclusion: a repo, or a
// Docker entry of a Dockerfile. An app, a runtime or an extension in an
// excluded folder is still read by its own scan, so its fix must still give
// a done row.
func placeExcluded(t things.Thing, excluded func(path string) bool) bool {
	if excluded == nil {
		return false
	}
	if t.Place != things.PlaceCode && t.Kind != things.KindDockerEntry && t.Kind != things.KindDocker {
		return false
	}
	if t.Location != "" && excluded(t.Location) {
		return true
	}
	for _, ps := range t.Paths {
		for _, p := range ps {
			if filepath.IsAbs(p) && excluded(p) {
				return true
			}
		}
	}
	return false
}

// underAny says whether path is one of the folders or inside one of them.
func underAny(path string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return path == f || under(path, f) })
}

// reasonCodes gives every reason code of the output that has a plain
// sentence: the confidence reasons of the findings, active and marked, the
// reason and the not checked reason of each thing, and the reasons of the
// not checked list (things design, section 3.4).
func reasonCodes(active, marked []finding.Finding, list []things.Thing, nc []inventory.NotChecked) []string {
	set := map[string]bool{}
	for _, fs := range [][]finding.Finding{active, marked} {
		for _, f := range fs {
			for _, r := range f.Reasons {
				set[r] = true
			}
		}
	}
	for _, t := range list {
		set[t.Reason.Code] = true
		if t.NotChecked != "" {
			set[t.NotChecked] = true
		}
	}
	for _, e := range nc {
		set[e.Reason] = true
	}
	return slices.Sorted(maps.Keys(set))
}

// updateFindings keeps advisories out of actions and reminders. The scan
// still needs every key to distinguish a change in confidence from a fix.
func updateFindings(active []finding.Finding) []finding.Finding {
	if !slices.ContainsFunc(active, things.IsAdvisory) {
		return active
	}
	return slices.DeleteFunc(slices.Clone(active), things.IsAdvisory)
}

// fillThings puts the things, the done things and the progress into the
// output as JSON. package finding cannot name the things types (things
// imports finding), so Output holds them raw. Only here do the entries of
// the Docker group go into the one group thing (ruling R568): the things
// step, the "Tomorrow" step and the ignored list work on the flat list, in
// which an entry is a thing, and the progress counts the entries of it, so
// that a done entry and a Today entry are one unit each. nc is the not
// checked list of the scan, which gives the group its FROM lines that are
// not pulled and the Docker not running line.
func fillThings(out *finding.Output, list []things.Thing, done []things.Done, ignored []things.Ignored, nc []inventory.NotChecked) error {
	var err error
	// A merge starts with the saved output. Clear its last advisory too
	// when the check finally found a fix.
	out.Advisories = nil
	if rows := things.Advisories(out.Findings); len(rows) > 0 {
		if out.Advisories, err = json.Marshal(rows); err != nil {
			return err
		}
	}
	if out.Things, err = json.Marshal(things.Compose(list, nc)); err != nil {
		return err
	}
	if out.Done, err = json.Marshal(done); err != nil {
		return err
	}
	if out.Ignored, err = json.Marshal(ignored); err != nil {
		return err
	}
	out.Progress, err = json.Marshal(things.Count(list, done))
	return err
}

// actionGroups gives the actions of the output: one for each entry of the
// Docker group, in place of the groups of its findings (spec 4, "one action
// per entry"; ruling R568), and the groups of finding.Group for every other
// finding. They are sorted by tier, and the sort is stable: within a tier
// the groups of finding.Group keep their order and come first, and the
// entries follow in the order of the list, which is the urgency of Build.
func actionGroups(list []things.Thing, active []finding.Finding) []finding.ActionGroup {
	rest := make([]finding.Finding, 0, len(active))
	for _, f := range active {
		if _, _, kind := things.IDOf(f); kind != things.KindDockerEntry {
			rest = append(rest, f)
		}
	}
	out := append(finding.Group(rest), things.EntryActions(list, active)...)
	slices.SortStableFunc(out, func(a, b finding.ActionGroup) int { return actionTierRank[b.Tier] - actionTierRank[a.Tier] })
	return out
}

// actionTierRank is the order of the tiers, as package finding has it, which
// does not export it.
var actionTierRank = map[string]int{finding.Hidden: 1, finding.List: 2, finding.Top: 3, finding.Notify: 4}
