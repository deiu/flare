package agent

// This file holds the change that flare_scan gives against the saved scan
// before it (ruling R725). In dry run 4 the agent fixed one update and saw
// the findings of flare_status go down by 21 while the update had 19, and had
// no way to see where the other 2 went.

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/things"
)

// scanChange is what changed between the saved scan before a flare_scan and
// the scan that it ran. It gives counts and update IDs only, never finding
// keys, so it stays small on a Mac with hundreds of findings; flare_updates
// and flare_update give the details.
//
// A finding that is gone from the findings of the scan is counted in exactly
// one of five places: it is marked now (Marked, also by an ignore of its
// update), its update was not checked by the scan (NotCheckedGone: the
// update is still listed with not_checked, also for a hidden finding of that
// place, by things.IDOf), it was in an update that left (the updates of
// UpdatesLeft), in an update that is still open (LeftInOpenUpdates), or in no
// update (LeftOutsideUpdates: a finding of tier hidden, which no update
// shows). FindingsLeft is the sum of the last three. A finding that is new in
// the findings was marked before (Unmarked) or came (FindingsCame). So the
// findings of flare_status went down by FindingsLeft + NotCheckedGone +
// Marked - FindingsCame - Unmarked. CameOutsideUpdates counts the findings
// that came and are in no update.
type scanChange struct {
	// Since is the time of the saved scan that this scan is compared with.
	Since              time.Time    `json:"since"`
	FindingsLeft       int          `json:"findings_left"`
	FindingsCame       int          `json:"findings_came"`
	UpdatesLeft        []leftUpdate `json:"updates_left"`
	UpdatesLeftMore    int          `json:"updates_left_more,omitempty"`
	UpdatesCame        int          `json:"updates_came"`
	LeftInOpenUpdates  int          `json:"findings_left_in_open_updates"`
	LeftOutsideUpdates int          `json:"findings_left_outside_updates"`
	CameOutsideUpdates int          `json:"findings_came_outside_updates"`
	// NotCheckedGone counts the findings that are gone from the scan only
	// because it could not check their place: their update is still in the
	// list with not_checked set. They are not in FindingsLeft, because
	// Flare did not look, so they must never read as fixed.
	NotCheckedGone int `json:"findings_not_checked"`
	// Marked counts the findings that are marked or ignored now, and
	// Unmarked those that were marked and are back. Neither is a fix or a
	// new flaw.
	Marked   int `json:"findings_marked"`
	Unmarked int `json:"findings_unmarked"`
}

// leftUpdate is one update of the saved scan that the new scan does not
// have. FindingCount is the number of its findings in the saved scan. Done
// is true only when this scan found the update done. False means that Flare
// did not record a fix: it can have left with no fix (a mark, a new ID, a
// change of the rules, R471), so "left" never reads as fixed.
type leftUpdate struct {
	ID           string `json:"id"`
	FindingCount int    `json:"finding_count"`
	Done         bool   `json:"done"`
}

// The list of updates that left is cut by its size and by its number, because
// flare_scan is not a read tool and the budget loop of the handler does not
// make its answer again (R479): a scan run twice would compare with itself.
// An ID holds the path of a repo, so the bytes decide on a Mac with long
// paths. The status fields are about 1 KB, so the answer stays far within
// answerBudget.
const (
	changeListBytes = 8000
	changeListMax   = 25
)

// scanChangeOf compares the saved scan before a flare_scan with the scan that
// it ran. The updates are read flat, with each entry of the Docker group as an
// update, as the agent reads them (flattenRaw). An update that left is done
// only when the done list of after has its ID at the time of that scan: the
// done list also holds the updates done earlier in the day, and such an
// update can have come back and left again with no fix.
//
// A saved scan of another schema gives errOtherSchema, as the engine's merge
// refuses one (savedForMerge): its fields may not mean what this build reads.
// Since is the newest time of the saved scan: after a check of one area, the
// time of that area (area_scans) is newer than the time of the scan (R671).
func scanChangeOf(before, after finding.Output) (scanChange, error) {
	if before.Schema != finding.SchemaVersion {
		return scanChange{}, errOtherSchema
	}
	since := before.Generated
	for _, at := range before.AreaScans {
		if at.After(since) {
			since = at
		}
	}
	ch := scanChange{Since: since, UpdatesLeft: []leftUpdate{}}
	flat := func(out finding.Output) ([]map[string]json.RawMessage, error) {
		list, err := thingsOf(orEmpty(out.Things, `[]`))
		if err != nil {
			return nil, err
		}
		return flattenRaw(list)
	}
	was, err := flat(before)
	if err != nil {
		return scanChange{}, fmt.Errorf("the saved scan before: %w", err)
	}
	now, err := flat(after)
	if err != nil {
		return scanChange{}, err
	}
	var done []things.Done
	if len(after.Done) > 0 {
		if err := json.Unmarshal(after.Done, &done); err != nil {
			return scanChange{}, fmt.Errorf("read the done updates of the scan: %w", err)
		}
	}
	doneNow := map[string]bool{}
	for _, d := range done {
		if !d.DoneAt.Before(after.Generated) {
			doneNow[d.ID] = true
		}
	}

	nowIDs, notChecked := map[string]bool{}, map[string]bool{}
	for _, t := range now {
		nowIDs[field(t, "id")] = true
		notChecked[field(t, "id")] = field(t, "not_checked") != ""
	}
	wasIDs := map[string]bool{}
	size := 0
	for _, t := range was {
		id := field(t, "id")
		wasIDs[id] = true
		if nowIDs[id] {
			continue
		}
		// The field names and the numbers of one entry are about 50 bytes.
		size += len(id) + 50
		if len(ch.UpdatesLeft) >= changeListMax || size > changeListBytes {
			ch.UpdatesLeftMore++
			continue
		}
		ch.UpdatesLeft = append(ch.UpdatesLeft, leftUpdate{ID: id, FindingCount: len(keysOf(t)), Done: doneNow[id]})
	}
	for id := range nowIDs {
		if !wasIDs[id] {
			ch.UpdatesCame++
		}
	}

	wasKeys, nowKeys := keySet(before.Findings), keySet(after.Findings)
	wasMarked, nowMarked := keySet(before.Marked), keySet(after.Marked)
	wasUpdate, nowUpdate := thingOfKeys(was), thingOfKeys(now)
	wasFinding := make(map[string]finding.Finding, len(before.Findings))
	for _, f := range before.Findings {
		wasFinding[f.Key] = f
	}
	for k := range wasKeys {
		if nowKeys[k] {
			continue
		}
		if nowMarked[k] {
			ch.Marked++
			continue
		}
		// A hidden finding is in no update, so its update ID comes from the
		// finding itself, as the engine finds it (things.IDOf).
		id, ok := wasUpdate[k]
		if tid, _, _ := things.IDOf(wasFinding[k]); notChecked[id] || !ok && notChecked[tid] {
			ch.NotCheckedGone++
			continue
		}
		ch.FindingsLeft++
		switch {
		case !ok:
			ch.LeftOutsideUpdates++
		case nowIDs[id]:
			ch.LeftInOpenUpdates++
		}
	}
	for k := range nowKeys {
		if wasKeys[k] {
			continue
		}
		if wasMarked[k] {
			ch.Unmarked++
			continue
		}
		ch.FindingsCame++
		if _, ok := nowUpdate[k]; !ok {
			ch.CameOutsideUpdates++
		}
	}
	return ch, nil
}

// errOtherSchema says that the saved scan before has another schema, so no
// change is given.
var errOtherSchema = errors.New("the saved scan has another schema")

// keySet gives the keys of the findings.
func keySet(fs []finding.Finding) map[string]bool {
	out := make(map[string]bool, len(fs))
	for _, f := range fs {
		out[f.Key] = true
	}
	return out
}
