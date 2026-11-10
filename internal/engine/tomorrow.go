package engine

// This file holds the "Tomorrow" mark (things design, section 5): the
// owner's command that puts one thing aside until the next daily summary,
// and the rule that Run and Summary use to hide the thing or to end the mark.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/things"
)

// Tomorrow stores the owner's "Tomorrow" mark on one thing of the last saved
// scan, until the given time. The app gives the time, because only the app
// knows when the next daily summary comes. The mark keeps the tier and facts
// of each finding of the thing as the saved scan has them, so that a later
// scan can tell whether the thing got worse. A second mark on the same thing
// replaces the first; Flare does not count the presses.
//
// It returns ErrBadOptions when the ID is not a thing of the last saved scan
// or the time is not after now or is more than tomorrowMaxAhead after now,
// and ErrNoScan when no scan was saved. It takes engine.lock, as Mark does,
// because a scan reads and ends the marks.
func Tomorrow(o Options, thingID string, until time.Time) error {
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	at := now()
	if !until.After(at) {
		return fmt.Errorf("%w: the end time %s is not after now", ErrBadOptions, until.Format(time.RFC3339))
	}
	if until.After(at.Add(tomorrowMaxAhead)) {
		return fmt.Errorf("%w: the end time %s is more than %s after now", ErrBadOptions, until.Format(time.RFC3339), tomorrowMaxAhead)
	}
	if err := needDatabase(o); err != nil {
		return err
	}
	return withDB(o, func(db *edb.DB) error {
		body, ok, err := db.LastOutput()
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoScan
		}
		var out finding.Output
		if err := json.Unmarshal(body, &out); err != nil {
			return fmt.Errorf("engine: the saved scan cannot be read: %w", err)
		}
		var list []things.Thing
		if len(out.Things) > 0 {
			if err := json.Unmarshal(out.Things, &list); err != nil {
				return fmt.Errorf("engine: the things of the saved scan cannot be read: %w", err)
			}
		}
		var thing *things.Thing
		for i := range list {
			if list[i].ID == thingID {
				thing = &list[i]
				break
			}
		}
		if thing == nil {
			return fmt.Errorf("%w: %q is not a thing of the last saved scan", ErrBadOptions, thingID)
		}
		facts, err := thingFacts(db, out.Findings, thing.FindingKeys)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(facts)
		if err != nil {
			return err
		}
		return db.SetTomorrow(edb.TomorrowRow{ThingID: thingID, Until: until, Facts: raw, Created: at})
	})
}

// tomorrowMaxAhead is the latest end time of a "Tomorrow" mark, counted from
// the press. The mark lasts until the next daily summary, which is at most a
// day away, so 48 hours leaves room for a summary time that the person moved
// and still stops a wrong time (a year typed wrong) from hiding an alert for
// good (ruling R101).
const tomorrowMaxAhead = 48 * time.Hour

// needDatabase returns ErrNoScan when the data folder has no engine
// database. withDB would make an empty one, and a mark on a thing of no scan
// means nothing; a wrong --data must not leave an empty database behind.
func needDatabase(o Options) error {
	if o.DataDir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(o.DataDir, "engine.db")); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrNoScan, edb.ErrNoDatabase)
	}
	return nil
}

// ClearTomorrow ends the owner's "Tomorrow" mark on one thing now. A thing
// with no mark is not an error, because the state is the same. A data folder
// with no engine database gives ErrNoScan, as Tomorrow does.
func ClearTomorrow(o Options, thingID string) error {
	if err := needDatabase(o); err != nil {
		return err
	}
	return withDB(o, func(db *edb.DB) error {
		return db.DeleteTomorrow(thingID)
	})
}

// thingFacts gives the tier and facts of each finding key of a thing, which
// the saved output does not hold. Each entry has the notify ID of its
// finding as its VulnID, as a notified row has it, because the end rule
// compares by notify ID (finding.EndsTomorrow). A key that thingFindings
// cannot find is left out: the mark then knows less, and a finding with no
// stored entry can end it early, which is the safe side.
func thingFacts(db *edb.DB, saved []finding.Finding, keys []string) (map[string]finding.Sent, error) {
	fs, err := thingFindings(db, saved, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]finding.Sent, len(fs))
	for _, f := range fs {
		out[f.Key] = finding.Sent{VulnID: finding.NotifyID(f), Tier: f.Tier, Facts: f.Facts}
	}
	return out, nil
}

// thingFindings gives the findings of the finding keys of a thing, with
// their facts. A key comes from the saved findings; a thing that the saved
// scan could not check has keys whose findings only the store has, so the
// store is read for those. A key that neither has is left out.
func thingFindings(db *edb.DB, saved []finding.Finding, keys []string) ([]finding.Finding, error) {
	byKey := make(map[string]finding.Finding, len(saved))
	for _, f := range saved {
		byKey[f.Key] = f
	}
	out := make([]finding.Finding, 0, len(keys))
	for _, key := range keys {
		f, ok := byKey[key]
		if !ok {
			body, found, err := db.FindingJSON(key)
			if err != nil {
				return nil, err
			}
			if !found {
				continue
			}
			if err := json.Unmarshal(body, &f); err != nil {
				return nil, fmt.Errorf("engine: stored finding %q cannot be read: %w", key, err)
			}
		}
		// The saved and stored JSON have no facts; FactsOf gives the ones
		// Build gave.
		f.Facts = finding.FactsOf(f)
		out = append(out, f)
	}
	return out, nil
}

// decideTomorrows decides each "Tomorrow" mark at now against the findings
// of a scan (things design, section 5). A mark is decided only when the
// findings have its thing: a thing that this scan did not see, or did not
// check, gives no facts to compare, so its mark neither holds nor ends here.
//
// A mark ends when now is at or after its end time, or when the thing got
// worse since the mark (tomorrowWorse). Else it holds. held and ended name
// the things of each kind. Hidden findings are left out, as Build leaves
// them out of a thing.
func decideTomorrows(marks map[string]edb.TomorrowRow, fs []finding.Finding, now time.Time) (held, ended map[string]bool) {
	byThing := map[string][]finding.Finding{}
	for _, f := range fs {
		if f.Tier == finding.Hidden {
			continue
		}
		id, _, _ := things.ID(f.Component)
		if _, ok := marks[id]; ok {
			byThing[id] = append(byThing[id], f)
		}
	}
	held, ended = map[string]bool{}, map[string]bool{}
	for id, tfs := range byThing {
		m := marks[id]
		if !now.Before(m.Until) || tomorrowWorse(m.Facts, tfs) {
			ended[id] = true
			continue
		}
		held[id] = true
	}
	return held, ended
}

// tomorrowWorse reports whether a thing got worse since its "Tomorrow" mark,
// which ends the mark at once (finding.EndsTomorrow). Facts that cannot be
// read end the mark, as a damaged irrelevant mark shows its finding
// (finding.ApplyMarks): a mark must not hide a thing without proof.
func tomorrowWorse(stored []byte, fs []finding.Finding) bool {
	var old map[string]finding.Sent
	if json.Unmarshal(stored, &old) != nil {
		return true
	}
	return slices.ContainsFunc(fs, func(f finding.Finding) bool { return finding.EndsTomorrow(old, f) })
}

// withoutHeld returns the findings whose thing has no "Tomorrow" mark that
// holds. The filter is by thing, so a mark on one repo leaves the same CVE
// in another repo in place, and that repo still gets its alert (Review
// Focus 4 of the things plan, ruling R28).
func withoutHeld(fs []finding.Finding, held map[string]bool) []finding.Finding {
	if len(held) == 0 {
		return fs
	}
	out := make([]finding.Finding, 0, len(fs))
	for _, f := range fs {
		if id, _, _ := things.ID(f.Component); !held[id] {
			out = append(out, f)
		}
	}
	return out
}

// tomorrowStep applies the "Tomorrow" marks to one scan, after the things
// step and before the notifications (things design, section 5). A thing
// whose mark holds gets TomorrowUntil, which keeps it out of the Today
// progress, and its findings are left out of forNotify, so that they make no
// alert, no reminder and no notified row: the next summary after the mark
// still has them. A thing that the scan did not check keeps the mark as it
// is and shows TomorrowUntil while the end time has not come, because the
// scan has no facts to end the mark with.
//
// returning is the keys of the findings of each thing whose mark ended, so
// that an alert put aside comes again (finding.Notifications). ended names
// those things; the caller deletes their marks only when the scan records,
// after the notifications are recorded, so that a dry scan after the end
// leaves the mark and the next recording scan still sends the alert (Review
// Focus 5 of the things plan, rulings R39 and R70).
//
// carry is the marks that thingStep moves from an old thing ID to a new one
// (ruling R474). A recording scan stored them already; a dry scan stores
// nothing, so they are applied here too, and a new ID that has a mark of
// its own keeps it, as in edb.SaveThings.
func tomorrowStep(db *edb.DB, list []things.Thing, active []finding.Finding, now time.Time, carry map[string]string) (forNotify []finding.Finding, returning map[string]bool, ended []string, err error) {
	marks, err := db.Tomorrows()
	if err != nil {
		return nil, nil, nil, err
	}
	for to, from := range carry {
		m, ok := marks[from]
		if _, own := marks[to]; ok && !own {
			m.ThingID = to
			marks[to] = m
		}
	}
	if len(marks) == 0 {
		return active, nil, nil, nil
	}
	held, endedSet := decideTomorrows(marks, active, now)
	for i := range list {
		// A mark that holds has an end time after now, and so has the mark
		// of a thing that this scan did not check while it lasts.
		m, ok := marks[list[i].ID]
		if ok && !endedSet[list[i].ID] && now.Before(m.Until) {
			until := m.Until
			list[i].TomorrowUntil = &until
		}
	}
	returning = map[string]bool{}
	for _, f := range active {
		if id, _, _ := things.ID(f.Component); endedSet[id] {
			returning[f.Key] = true
		}
	}
	return withoutHeld(active, held), returning, slices.Sorted(maps.Keys(endedSet)), nil
}
