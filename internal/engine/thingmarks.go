package engine

// This file holds the owner's ignore of a whole thing (popover redesign
// spec 4.2 and 4.4): the marks on the flaws that the thing has at the time
// of the ignore, and their expansion into key marks in a scan.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/things"
)

// ErrThingChanged means that the thing in the last saved scan holds a
// finding key that the person did not see: another scan, such as the
// agent's flare_scan or a terminal scan, saved the thing after the person
// looked. An ignore then would hide a flaw that the person never saw, so
// nothing is written (R538, narrowed by the final review of the popover
// redesign).
var ErrThingChanged = errors.New("engine: the thing changed since it was seen")

// IgnoreThing stores the owner's ignore of one thing of the last saved scan:
// one row for each flaw and place of the thing (R534, R535). A row holds the
// tier and facts of the most urgent finding of its flaw and place, so a later
// finding of that flaw that is more urgent comes back, and it holds no
// version, so the ignore stays when the version changes. A flaw that the
// thing gets later has no row and brings the thing back.
//
// With check, seen is the finding keys that the person saw, and IgnoreThing
// returns ErrThingChanged when the saved thing holds a key that is not among
// them (R538). A seen key that the saved thing no longer holds is fine: that
// flaw was fixed, and the ignore hides less than the person asked. The app
// always checks, also with no seen key, so a press with no keys is refused;
// a terminal checks only when the person gives the keys.
//
// It returns ErrBadOptions for an empty reason, for the ID of the Docker
// group, and for an ID that is not a thing of the last saved scan, and
// ErrNoScan when no scan was saved. Ignore acts on one entry of the group,
// never on the group, so that an ignore hides only the flaws that the
// person saw under that entry (rulings R568 and R577). It never
// returns ErrWouldReplaceReview, because the rows sit in their own table
// and replace no review (R539). It takes engine.lock, as Mark does, so no
// scan can save a new thing between the check and the write.
func IgnoreThing(o Options, thingID, reason string, seen []string, check bool) error {
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("%w: an ignore needs a reason", ErrBadOptions)
	}
	if err := notTheGroup(thingID); err != nil {
		return err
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
		if check {
			saw := make(map[string]bool, len(seen))
			for _, k := range seen {
				saw[k] = true
			}
			for _, k := range thing.FindingKeys {
				if !saw[k] {
					return fmt.Errorf("%w: %q now holds the finding %q", ErrThingChanged, thingID, k)
				}
			}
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
// it: the CLI sets alsoAgent only for --app, after the R189 check (R538),
// so an agent or a script never removes the agent's marks this way. A thing
// with nothing to remove is no error, because the state is the one asked
// for. A data folder with no engine database gives ErrNoScan, as
// ClearTomorrow does. The ID of the Docker group is ErrBadOptions: the group
// has no ignore of its own, and its entries are shown again one by one.
//
// It also removes the rows of every old thing ID that a scan would follow to
// this thing (R537, followedFrom). A dry scan follows the rows in memory
// only, so after an ID change the rows stay under the old ID while the
// output names the new one, and the app's Show again sends the new ID.
// Without this the next dry scan would follow the old rows again and hide
// the thing again: an agent that calls flare_scan after each change runs only
// dry scans, so the thing would not come back until the next scan of the app
// stores the follow.
func UnignoreThing(o Options, thingID string, alsoAgent bool) error {
	if err := notTheGroup(thingID); err != nil {
		return err
	}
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
			if id, _, _ := things.IDOf(f); id == thingID {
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
		// A row that cannot be read hides nothing, so it needs no follow.
		rows, _, err := db.ThingMarks()
		if err != nil {
			return err
		}
		for _, old := range followedFrom(thingID, rows, slices.Concat(out.Findings, out.Marked)) {
			if _, err := db.DeleteThingMarks(old); err != nil {
				return err
			}
		}
		_, err = db.DeleteThingMarks(thingID)
		return err
	})
}

// followedFrom gives each old thing ID whose rows a scan of the findings fs
// would follow to thingID by the rule of followThingMarks (R537): an orphan,
// with rows and no finding in fs, whose keys hold every finding key of the
// thing. It differs from followRows in two ways, both for Show again: it
// leaves out the rows of thingID itself, because Show again deletes them and
// the next scan then finds the thing with no rows; and it gives every such
// orphan, not only the first, because the next scan would else follow the
// next one.
func followedFrom(thingID string, rows []edb.ThingMark, fs []finding.Finding) []string {
	byThing := map[string][]string{}
	for _, f := range fs {
		// The same grouping as followRows, so both agree on the keys.
		if f.Tier == finding.Hidden {
			continue
		}
		id, _, _ := things.IDOf(f)
		byThing[id] = append(byThing[id], f.Key)
	}
	found := map[string][]string{thingID: byThing[thingID]}
	orphans := map[string][]string{}
	for _, m := range rows {
		if _, ok := byThing[m.ThingID]; ok || m.ThingID == thingID {
			continue
		}
		orphans[m.ThingID] = append(orphans[m.ThingID], m.Keys...)
	}
	var olds []string
	for _, old := range slices.Sorted(maps.Keys(orphans)) {
		if followThingMarks(map[string][]string{old: orphans[old]}, found)[thingID] == old {
			olds = append(olds, old)
		}
	}
	return olds
}

// notTheGroup refuses the ID of the Docker group, before any lookup: the
// group holds every key of its entries, so an ignore or a "Tomorrow" mark of
// it would act on flaws that the person saw under no entry (ruling R577).
func notTheGroup(thingID string) error {
	if thingID == things.GroupID {
		return fmt.Errorf("%w: %q is the Docker group; give the ID of one of its entries", ErrBadOptions, thingID)
	}
	return nil
}

// savedThings reads the last saved scan and its things, with the Docker
// group replaced by its entries (things.Flatten), so that every lookup by
// ID finds an entry as it finds any other thing (ruling R570). It returns
// ErrNoScan when no scan was saved.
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
	return out, things.Flatten(list), nil
}

// expandThingMarks turns the thing marks into owner key marks on the
// findings of a scan, so that finding.ApplyMarks hides them by the rule of
// every mark: a finding hides while it is not more urgent than the row
// (R535). A finding matches a row by its thing, its flaw and its place
// (finding.MarkPlace: the package and the lock file or Dockerfile, or the
// image name for an image package), whatever its version.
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
		m, ok := rows[thingFlawOf(f)]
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

// thingFlawOf gives the row of the thing marks that covers a finding. The
// expand and the refresh of the keys both call it, so that a row hides the
// same findings whose keys it then stores.
func thingFlawOf(f finding.Finding) edb.ThingFlaw {
	id, _, _ := things.IDOf(f)
	return edb.ThingFlaw{ThingID: id, FlawID: f.VulnID, Place: finding.MarkPlace(f)}
}

// thingMarkState is what a recording scan or a KeepState scan stores of the
// thing marks (R537): carry is new thing ID to old thing ID, and keys is,
// for each row under its new ID, the finding keys that the row hid in this
// scan.
type thingMarkState struct {
	carry map[string]string
	keys  map[edb.ThingFlaw][]string
	// unread is one error for each row that could not be read. Such a row
	// hides nothing, and the scan says so in one error line.
	unread []error
}

// followRows applies the follow of R537 to the rows in memory: each new
// thing ID of followThingMarks gets a copy of every row of its old ID, and
// the old rows that gave a copy go, as UpdateThingMarks does in the
// database, so that a dry scan hides what the recording scan hides. Hidden
// findings are left out of the grouping, because they make no thing: an old
// ID whose findings are all hidden has no thing and is an orphan, and the
// keys of a new thing are those of the findings that make it, which are the
// keys that the ignore stored. A row's keys can also hold hidden keys after
// a recording scan (hiddenKeys keeps every finding that the row hid); they
// change nothing, because a follow only asks that the new thing's keys are
// among them.
func followRows(rows []edb.ThingMark, fs []finding.Finding) ([]edb.ThingMark, map[string]string) {
	if len(rows) == 0 {
		return rows, nil
	}
	byThing := map[string][]string{}
	for _, f := range fs {
		if f.Tier == finding.Hidden {
			continue
		}
		id, _, _ := things.IDOf(f)
		byThing[id] = append(byThing[id], f.Key)
	}
	orphans := map[string][]string{}
	hasRows := map[string]bool{}
	for _, m := range rows {
		hasRows[m.ThingID] = true
		if _, ok := byThing[m.ThingID]; !ok {
			orphans[m.ThingID] = append(orphans[m.ThingID], m.Keys...)
		}
	}
	if len(orphans) == 0 {
		return rows, nil
	}
	found := map[string][]string{}
	for id, keys := range byThing {
		if !hasRows[id] {
			found[id] = keys
		}
	}
	carry := followThingMarks(orphans, found)
	if len(carry) == 0 {
		return rows, nil
	}
	gave := map[string]bool{}
	for _, old := range carry {
		gave[old] = true
	}
	out := make([]edb.ThingMark, 0, len(rows))
	for _, m := range rows {
		if !gave[m.ThingID] {
			out = append(out, m)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(carry)) {
		for _, m := range rows {
			if m.ThingID == carry[n] {
				m.ThingID = n
				out = append(out, m)
			}
		}
	}
	return out, carry
}

// followThingMarks gives, for each thing ID of found whose finding keys
// are all among the keys of one orphan, that orphan's ID (R537, by the rule
// of R474 and carryMark). orphans is an old thing ID with rows and no
// finding in this scan, with the keys that its rows hid; found is a thing
// ID with findings and no rows, with its finding keys. A thing that holds a
// key that no orphan hid takes nothing, because the rows would then hide a
// finding that the owner never ignored. When two orphans hold the keys, the
// smaller old ID wins, so that two scans agree.
func followThingMarks(orphans map[string][]string, found map[string][]string) map[string]string {
	olds := slices.Sorted(maps.Keys(orphans))
	held := make(map[string]map[string]bool, len(orphans))
	for id, keys := range orphans {
		set := make(map[string]bool, len(keys))
		for _, k := range keys {
			set[k] = true
		}
		held[id] = set
	}
	carry := map[string]string{}
	for id, keys := range found {
		if len(keys) == 0 {
			continue
		}
		for _, old := range olds {
			if !slices.ContainsFunc(keys, func(k string) bool { return !held[old][k] }) {
				carry[id] = old
				break
			}
		}
	}
	return carry
}

// hiddenKeys gives, for each row, the keys of the findings that the row
// itself hides, by the rule of finding.ApplyMarks. A finding that is more
// urgent than its row is not hidden by it, and a row that hid nothing is
// left out, so that its keys stay those of the last scan that it hid in.
func hiddenKeys(fs []finding.Finding, byRows []edb.MarkRecord) map[edb.ThingFlaw][]string {
	if len(byRows) == 0 {
		return nil
	}
	_, hid := finding.ApplyMarks(fs, byRows)
	keys := map[edb.ThingFlaw][]string{}
	for _, f := range hid {
		k := thingFlawOf(f)
		keys[k] = append(keys[k], f.Key)
	}
	return keys
}
