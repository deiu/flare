package engine

// This file holds the owner's ignore of a whole thing (popover redesign
// spec 4.2 and 4.4): the marks on the flaws that the thing has at the time
// of the ignore, and their expansion into key marks in a scan.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/things"
)

// IgnoreThing stores the owner's ignore of one thing of the last saved scan:
// one row for each flaw and place of the thing (R534, R535). A row holds the
// tier and facts of the most urgent finding of its flaw and place, so a later
// finding of that flaw that is more urgent comes back, and it holds no
// version, so the ignore stays when the version changes. A flaw that the
// thing gets later has no row and brings the thing back.
//
// It returns ErrBadOptions for an empty reason or an ID that is not a thing
// of the last saved scan, and ErrNoScan when no scan was saved. It never
// returns ErrWouldReplaceReview, because the rows sit in their own table
// and replace no review (R539). It takes engine.lock, as Mark does.
func IgnoreThing(o Options, thingID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: an ignore needs a reason", ErrBadOptions)
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	if err := needDatabase(o); err != nil {
		return err
	}
	return withDB(o, func(db *edb.DB) error {
		out, list, err := savedThings(db)
		if err != nil {
			return err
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
		fs, err := thingFindings(db, out.Findings, thing.FindingKeys)
		if err != nil {
			return err
		}
		// A key that has no finding gives no row: the thing then shows
		// again when that finding comes back, which is the safe side.
		top := map[edb.ThingFlaw]finding.Finding{}
		keys := map[edb.ThingFlaw][]string{}
		var order []edb.ThingFlaw
		for _, f := range fs {
			k := edb.ThingFlaw{ThingID: thingID, FlawID: f.VulnID, Place: finding.MarkPlace(f)}
			cur, seen := top[k]
			if !seen {
				order = append(order, k)
			}
			if !seen || things.MoreUrgent(f, cur) {
				top[k] = f
			}
			keys[k] = append(keys[k], f.Key)
		}
		at := now()
		rows := make([]edb.ThingMark, 0, len(order))
		for _, k := range order {
			f := top[k]
			// The facts of a real finding always marshal to an object, so a
			// row never holds "null", which would show the thing at once.
			facts, err := json.Marshal(f.Facts)
			if err != nil {
				return err
			}
			rows = append(rows, edb.ThingMark{
				ThingID: k.ThingID, FlawID: k.FlawID, Place: k.Place, Reason: reason,
				Date: at, Tier: f.Tier, Facts: facts, Keys: keys[k],
			})
		}
		return db.AddThingMarks(rows)
	})
}

// UnignoreThing removes the owner's ignore of one thing: its rows, and the
// owner's irrelevant key marks on the finding keys of the thing in the last
// saved scan, active or marked (R538), so that "Show again" shows every flaw
// again. With alsoAgent it removes the agent's key marks there too (R538
// changes engine design 12.5 for it). This function cannot tell who calls
// it: the CLI sets alsoAgent only for --app, after the R189 check (Task 5),
// so an agent or a script never removes the agent's marks this way. A thing
// with nothing to remove is no error, because the state is the one asked
// for. A data folder with no engine database gives ErrNoScan, as
// ClearTomorrow does.
func UnignoreThing(o Options, thingID string, alsoAgent bool) error {
	if err := needDatabase(o); err != nil {
		return err
	}
	return withDB(o, func(db *edb.DB) error {
		out, list, err := savedThings(db)
		// With no saved scan no key of the thing is known, and the rows
		// are still the state that the owner asked to clear.
		if err != nil && !errors.Is(err, ErrNoScan) {
			return err
		}
		var keys []string
		for _, th := range list {
			if th.ID == thingID {
				keys = append(keys, th.FindingKeys...)
			}
		}
		for _, f := range out.Marked {
			if id, _, _ := things.ID(f.Component); id == thingID {
				keys = append(keys, f.Key)
			}
		}
		who := []string{edb.WhoOwner}
		if alsoAgent {
			who = append(who, edb.WhoAgent)
		}
		for _, key := range keys {
			for _, w := range who {
				if err := db.DeleteMark(edb.ScopeKey, key, w, edb.VerdictIrrelevant); err != nil && !errors.Is(err, edb.ErrNoMark) {
					return err
				}
			}
		}
		_, err = db.DeleteThingMarks(thingID)
		return err
	})
}

// savedThings reads the last saved scan and its things. It returns ErrNoScan
// when no scan was saved.
func savedThings(db *edb.DB) (finding.Output, []things.Thing, error) {
	var out finding.Output
	body, ok, err := db.LastOutput()
	if err != nil {
		return out, nil, err
	}
	if !ok {
		return out, nil, ErrNoScan
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, nil, fmt.Errorf("engine: the saved scan cannot be read: %w", err)
	}
	var list []things.Thing
	if len(out.Things) > 0 {
		if err := json.Unmarshal(out.Things, &list); err != nil {
			return out, nil, fmt.Errorf("engine: the things of the saved scan cannot be read: %w", err)
		}
	}
	return out, list, nil
}

// expandThingMarks turns the thing marks into owner key marks on the
// findings of a scan, so that finding.ApplyMarks hides them by the rule of
// every mark: a finding hides while it is not more urgent than the row
// (R535). A finding matches a row by its thing, its flaw and its place
// (finding.MarkPlace: the package and the lock file or Dockerfile), whatever
// its version.
func expandThingMarks(marks []edb.ThingMark, fs []finding.Finding) []edb.MarkRecord {
	if len(marks) == 0 {
		return nil
	}
	rows := make(map[edb.ThingFlaw]edb.ThingMark, len(marks))
	for _, m := range marks {
		rows[edb.ThingFlaw{ThingID: m.ThingID, FlawID: m.FlawID, Place: m.Place}] = m
	}
	var out []edb.MarkRecord
	for _, f := range fs {
		id, _, _ := things.ID(f.Component)
		m, ok := rows[edb.ThingFlaw{ThingID: id, FlawID: f.VulnID, Place: finding.MarkPlace(f)}]
		if !ok {
			continue
		}
		out = append(out, edb.MarkRecord{
			Scope: edb.ScopeKey, Value: f.Key, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant,
			Reason: m.Reason, Date: m.Date, Tier: m.Tier, Facts: m.Facts,
		})
	}
	return out
}
