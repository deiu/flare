package engine

import (
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

// applyLockstep gives the action of each holder that a repo plan moves to the
// fix of the packages that it pins to its own version the version of the plan
// (R645, R718), and checks that version against the records of the holder
// first (R719). The plan decides the move, from the findings that the things
// read, so the pass runs on the active findings after the marks, just before
// the things are built: a hidden or marked package is in no plan, and a move
// that it would cause must not reach the action either.
//
// It runs on every scan, outside the scan and match caches, as
// applyGoRequires does: the move depends on the other findings of the folder,
// and no stored match or thing holds it, so cacheVersion does not change. A
// holder whose records cannot be read, or give none, is still moved, with the
// words of R645 that say that Flare did not check the version, and so is one
// whose version a record may affect without proof; one whose version has a
// record that affects it with proof is not moved.
func applyLockstep(recs recordSource, fs []finding.Finding) {
	lifts := things.LockstepLifts(fs)
	for i := range lifts {
		c := lifts[i].Holder
		// A holder row comes from a record of the holder, so an empty list
		// means that the lookup missed: that is no check either.
		r, err := recs.RecordsFor(c.Ecosystem, c.Name)
		if err != nil || len(r) == 0 {
			continue
		}
		// A record that may affect the version without proof neither stops
		// the move nor lets the note say that the feed has no flaw there, so
		// the move keeps the words that Flare did not check it.
		has, _ := match.ProvenAt(c, r, lifts[i].To)
		lifts[i].Has = has
		lifts[i].Checked = len(has) > 0 || !match.DoubtAt(c, r, lifts[i].To)
	}
	finding.ApplyLockstep(fs, lifts)
}
