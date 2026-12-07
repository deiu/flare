// Package match resolves inventory components to feed products, decides
// whether an installed version is affected by an OSV record and with what
// confidence, and which fixed version to recommend. A wrong answer here is a
// false alarm or a hidden problem, so every version that cannot be ordered
// returns an error that wraps version.ErrNotComparable and the caller lowers
// the confidence (docs/conventions/doubt-means-not-sure.md).
package match

import (
	"errors"
	"fmt"
	"regexp"
	"sort"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/version"
)

// ErrRangeInverted means that a range of the entry is inverted, so the entry
// cannot rule the installed version out: a fixed, last_affected or limit
// event written right after an introduced event has a lower version than it,
// and nothing in the entry proves a hit (rulings R430 and R470). It does not
// wrap version.ErrNotComparable, because the caller gives it its own reason.
var ErrRangeInverted = errors.New("range closes below the version where it opens")

// Affects reports whether installed is affected by a, following the OSV
// evaluation algorithm (https://ossf.github.io/osv-schema/#evaluation). It
// is affected when it is in Versions or inside an open interval of any range.
// An entry with no ranges and no versions affects every version: the record
// has the hint no_version_range, and the caller reports it as not sure.
//
// Ranges of a type other than SEMVER and ECOSYSTEM cannot be evaluated and are
// ignored. When that leaves nothing to evaluate for an entry that had ranges,
// the result is an error, not "every version".
//
// A version that cannot be ordered, in the installed value or in a range of
// the record, is an error wrapping version.ErrNotComparable. A listed value
// that cannot be ordered is not: it is a hit only when it is the installed
// version as text, a leading "v" removed from both, and else it is skipped. A match found elsewhere in the
// entry still wins over such an error, because the match is proven.
//
// In an inverted range only the pairs that close above where they open are
// read, and each one can prove a hit. When nothing in the entry proves a hit,
// an inverted range makes the result ErrRangeInverted, also beside a range
// that cleanly misses, because the inverted pair may hide the real interval
// (rulings R430 and R470). A range that cannot be compared outranks it.
func Affects(ecosystem string, a feed.Affected, installed string) (bool, error) {
	if len(a.Ranges) == 0 && len(a.Versions) == 0 {
		return true, nil
	}
	// Compare only looks at an event version when it needs to. Checking
	// installed here keeps an unreadable installed version from slipping
	// through a range such as [introduced 0] that never compares anything.
	if _, err := version.Compare(ecosystem, installed, installed); err != nil {
		return false, err
	}

	var firstErr error
	note := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}

	for _, v := range a.Versions {
		if v == installed {
			return true, nil
		}
		c, err := version.Compare(ecosystem, installed, v)
		if err != nil {
			// A listed value that cannot be compared with installed, such
			// as the Git name "ciflow/slow/a837609" in a PyPI record of
			// torch, proves no hit and no doubt when it is clearly another
			// version: it has no version core, or a core other than the
			// one of installed. With the same core it may be installed
			// written another way ("7.1.9-88375" for "7.1.9 (88375)",
			// "V3.31.15"), so it keeps its doubt (design 2026-12-07,
			// goal 2, and its review).
			if trimV(v) == trimV(installed) {
				return true, nil
			}
			if core := versionCore(v); core != "" && core == versionCore(installed) {
				note(err)
			}
			continue
		}
		if c == 0 {
			return true, nil
		}
	}

	evaluated, inverted := 0, 0
	for _, r := range a.Ranges {
		if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
			continue
		}
		hit, err := inRange(ecosystem, r, installed)
		// An inverted range is counted apart from the noted errors, because
		// a range that cannot be compared outranks it (ruling R430).
		if errors.Is(err, ErrRangeInverted) {
			inverted++
			continue
		}
		evaluated++
		if err != nil {
			note(err)
			continue
		}
		if hit {
			return true, nil
		}
	}

	if firstErr != nil {
		return false, firstErr
	}
	if inverted > 0 {
		return false, ErrRangeInverted
	}
	if evaluated == 0 && len(a.Versions) == 0 {
		return false, fmt.Errorf("no range of type SEMVER or ECOSYSTEM to evaluate: %w", version.ErrNotComparable)
	}
	return false, nil
}

// inRange walks the events of one range in version order. The walk is the OSV
// one: introduced opens the interval, fixed and limit close it at their version,
// and last_affected closes it after its version.
func inRange(ecosystem string, r feed.Range, installed string) (bool, error) {
	if len(r.Events) == 0 {
		return false, fmt.Errorf("range has no events: %w", version.ErrNotComparable)
	}
	// A date in any event of a Mac app's range says that the range counts
	// another version line of the product, such as a CLI build or a fix on
	// the maker's servers, when the installed version does not start with
	// a year (dateOfOtherLine says why only a Mac app). The range then
	// says nothing about installed, so it is a miss before any compare: read
	// as a version, the date would be far above installed and look like a
	// hit or a doubt (design 2026-12-07, goal 1).
	for _, e := range r.Events {
		for _, v := range []string{e.Introduced, e.Fixed, e.LastAffected, e.Limit} {
			if dateOfOtherLine(ecosystem, v, installed) {
				return false, nil
			}
		}
	}
	for _, e := range r.Events {
		if _, err := eventVersion(e); err != nil {
			return false, err
		}
	}
	// The check reads the written order, so it runs before the sort below,
	// which would put the low closer first and leave the range open from
	// the introduced version on: every newer version would be certain and
	// have no fix. The pairs that close above where they open still say
	// which versions the record names as affected (ruling R470).
	if isInverted(ecosystem, r) {
		for _, p := range orderedPairs(ecosystem, r) {
			if inPair(ecosystem, p, installed) {
				return true, nil
			}
		}
		return false, ErrRangeInverted
	}

	events := append([]feed.Event(nil), r.Events...)
	// A stable sort keeps the written order of events at the same version, so a
	// record that lists "fixed 2.0.0" before "introduced 2.0.0" reopens the range
	// at 2.0.0, and "introduced 1.0.0" before "fixed 1.0.0" stays empty.
	//
	// A range of exactly two events, an introduced and then a closer, keeps
	// its written order when the two cannot be ordered (ruling R65):
	// "introduced 1.1.1, fixed 1.1.1zg" has bounds that differ only in a
	// suffix. Read as an interval, it decides only a version that is clearly
	// on one side of both bounds, such as 3.6.4; the walk below still
	// compares the installed version with both, so one that cannot be placed
	// against a bound is an error. In any other range a pair that cannot be
	// ordered is an error: with three events the written order can close a
	// range that the real order leaves open, and hide a real problem.
	var sortErr error
	sort.SliceStable(events, func(i, j int) bool {
		c, err := compareEvents(ecosystem, events[i], events[j])
		if err != nil && sortErr == nil {
			sortErr = err
		}
		return err == nil && c < 0
	})
	if sortErr != nil && !introducedThenCloser(r.Events) {
		return false, sortErr
	}

	affected := false
	for _, e := range events {
		switch {
		case e.Introduced != "":
			if e.Introduced == "0" {
				affected = true
				continue
			}
			c, err := version.Compare(ecosystem, installed, eventValue(e.Introduced))
			if err != nil {
				return false, err
			}
			if c >= 0 {
				affected = true
			}
		case e.Fixed != "":
			c, err := version.Compare(ecosystem, installed, eventValue(e.Fixed))
			if err != nil {
				return false, err
			}
			if c >= 0 {
				affected = false
			}
		case e.LastAffected != "":
			c, err := version.Compare(ecosystem, installed, eventValue(e.LastAffected))
			if err != nil {
				return false, err
			}
			if c > 0 {
				affected = false
			}
		case e.Limit != "":
			c, err := version.Compare(ecosystem, installed, eventValue(e.Limit))
			if err != nil {
				return false, err
			}
			if c >= 0 {
				affected = false
			}
		}
	}
	return affected, nil
}

// isInverted reports whether a fixed, last_affected or limit event written
// right after an introduced event has a lower version than that event
// (ruling R430). Only the written order counts: a record that lists "fixed
// 2.0.0" before "introduced 1.0.0" is out of order, not inverted, and the
// sort puts it right. A pair that cannot be ordered is not called inverted;
// the sort has its own rule for it (ruling R65). An equal pair is an empty
// interval, which OSV allows. The version "0" is the lowest of every
// ecosystem, so it never opens an inverted pair.
func isInverted(ecosystem string, r feed.Range) bool {
	for i := 0; i+1 < len(r.Events); i++ {
		open, closer := r.Events[i], r.Events[i+1]
		if open.Introduced == "" || open.Introduced == "0" || closer.Introduced != "" {
			continue
		}
		cv, err := eventVersion(closer)
		if err != nil {
			continue
		}
		if c, err := version.Compare(ecosystem, cv, eventValue(open.Introduced)); err == nil && c < 0 {
			return true
		}
	}
	return false
}

// orderedPairs returns the pairs of r, an introduced event and the closer
// written right after it, whose closer is above the introduced version, in
// written order (ruling R470). A pair that is inverted, empty or cannot be
// ordered (ruling R65) is left out, and so is an introduced event with no
// closer after it: in a range that is known to hold a data error, an
// interval that never closes is not proof.
func orderedPairs(ecosystem string, r feed.Range) [][2]feed.Event {
	var out [][2]feed.Event
	for i := 0; i+1 < len(r.Events); i++ {
		open, closer := r.Events[i], r.Events[i+1]
		if open.Introduced == "" || closer.Introduced != "" {
			continue
		}
		if _, err := eventVersion(closer); err != nil {
			continue
		}
		if c, err := compareEvents(ecosystem, open, closer); err == nil && c < 0 {
			out = append(out, [2]feed.Event{open, closer})
		}
	}
	return out
}

// inPair reports whether installed is inside the interval of one ordered
// pair, with the bound rules of the walk in inRange: a fixed or limit
// version is not affected, a last_affected version is. A bound that cannot
// be compared with installed proves no hit.
func inPair(ecosystem string, p [2]feed.Event, installed string) bool {
	if p[0].Introduced != "0" {
		c, err := version.Compare(ecosystem, installed, eventValue(p[0].Introduced))
		if err != nil || c < 0 {
			return false
		}
	}
	cv, _ := eventVersion(p[1])
	c, err := version.Compare(ecosystem, installed, cv)
	if err != nil {
		return false
	}
	if p[1].LastAffected != "" {
		return c <= 0
	}
	return c < 0
}

// What closes the interval that holds a version (IntervalCloser).
const (
	CloserNone         = ""
	CloserOpen         = "open"
	CloserFixed        = "fixed"
	CloserLastAffected = "last_affected"
	CloserLimit        = "limit"
)

// IntervalCloser says which event closes the interval of r that holds
// installed, and its version. It gives CloserNone when installed is in no
// interval of r or cannot be placed, and CloserOpen when the interval never
// closes (only introduced, as the Homebrew records of azure-cli). Whether
// installed is inside is decided by inRange, so the bound rules are the
// same: a fixed or limit version is outside, a last_affected version is
// inside. The closer is the lowest one above installed, because the
// intervals of a range do not overlap; of two at one version, fixed wins,
// since a fix then exists. In an inverted range only the closer of the
// ordered pair that holds installed counts (ruling R470). A closer that
// cannot be compared gives CloserNone, so the caller makes no claim.
func IntervalCloser(ecosystem string, r feed.Range, installed string) (kind, bound string) {
	if hit, err := inRange(ecosystem, r, installed); err != nil || !hit {
		return CloserNone, ""
	}
	if isInverted(ecosystem, r) {
		for _, p := range orderedPairs(ecosystem, r) {
			if inPair(ecosystem, p, installed) {
				return closerOf(p[1]), closerVersion(p[1])
			}
		}
		return CloserNone, ""
	}
	best, found := feed.Event{}, false
	for _, e := range r.Events {
		if e.Introduced != "" {
			continue
		}
		cv, err := eventVersion(e)
		if err != nil {
			return CloserNone, ""
		}
		c, err := version.Compare(ecosystem, installed, cv)
		if err != nil {
			return CloserNone, ""
		}
		// Above installed: a last_affected version at installed still holds it.
		if c < 0 || (c == 0 && e.LastAffected != "") {
			if !found {
				best, found = e, true
				continue
			}
			bv := closerVersion(best)
			bc, err := version.Compare(ecosystem, cv, bv)
			if err != nil {
				return CloserNone, ""
			}
			if bc < 0 || (bc == 0 && e.Fixed != "") {
				best = e
			}
		}
	}
	if !found {
		return CloserOpen, ""
	}
	return closerOf(best), closerVersion(best)
}

func closerOf(e feed.Event) string {
	switch {
	case e.Fixed != "":
		return CloserFixed
	case e.LastAffected != "":
		return CloserLastAffected
	}
	return CloserLimit
}

func closerVersion(e feed.Event) string {
	v, _ := eventVersion(e)
	return v
}

// LastAffectedBound reports whether the data of a leaves the fix open for
// installed only because of last_affected: an interval that holds installed
// closes with a last_affected event, and no interval that holds it is open.
// It gives the highest such bound X. An interval that holds installed and
// closes with a fixed or limit event does not change the answer: a fixed
// version is not looked for here (the caller calls this function only when
// ChooseFix found no fix), and a limit keeps "no fix" because no Flare converter
// writes it. OSV reads the versions above X as not affected, which does not
// prove that no later version fixes the flaw, so "no fix" is wrong there
// (ruling R483). An open interval that holds installed proves that every later
// version has the flaw, so it wins and the answer is false. The versions list never
// decides: it names exact versions and says nothing about the ones above.
func LastAffectedBound(a feed.Affected, installed string) (string, bool) {
	eco := compareEcosystem(a)
	bound, found := "", false
	for _, r := range a.Ranges {
		if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
			continue
		}
		switch kind, v := IntervalCloser(eco, r, installed); kind {
		case CloserOpen:
			return "", false
		case CloserLastAffected:
			if c, err := version.Compare(eco, v, bound); !found || (err == nil && c > 0) {
				bound, found = v, true
			}
		}
	}
	return bound, found
}

// introducedThenCloser reports whether events are an introduced event and
// then a fixed, last_affected or limit event, in that written order.
func introducedThenCloser(events []feed.Event) bool {
	return len(events) == 2 && events[0].Introduced != "" && events[1].Introduced == ""
}

// eventVersion returns the one version an event carries. OSV allows exactly one
// field per event; anything else cannot be read with certainty.
func eventVersion(e feed.Event) (string, error) {
	var set []string
	for _, v := range []string{e.Introduced, e.Fixed, e.LastAffected, e.Limit} {
		if v != "" {
			set = append(set, v)
		}
	}
	if len(set) != 1 {
		return "", fmt.Errorf("range event has %d version fields, want 1: %w", len(set), version.ErrNotComparable)
	}
	return eventValue(set[0]), nil
}

// eventValue reads a version of a range event. A Firefox advisory gives a
// second range with fixed values such as "ESR68.6" (Extended Support
// Release); the value is the version 68.6 with a label in front. Only the
// upper-case prefix that the feed carries counts, and only with a digit
// after it, so "ESR", "esr68.6" and "ESRx" stay as they are and cannot be
// compared.
func eventValue(v string) string {
	if len(v) > 3 && v[:3] == "ESR" && v[3] >= '0' && v[3] <= '9' {
		return v[3:]
	}
	return v
}

// compareEvents orders two events by version. The version "0" of an introduced
// event is the lowest version of every ecosystem, so it is never compared.
func compareEvents(ecosystem string, a, b feed.Event) (int, error) {
	aZero, bZero := a.Introduced == "0", b.Introduced == "0"
	switch {
	case aZero && bZero:
		return 0, nil
	case aZero:
		return -1, nil
	case bZero:
		return 1, nil
	}
	va, err := eventVersion(a)
	if err != nil {
		return 0, err
	}
	vb, err := eventVersion(b)
	if err != nil {
		return 0, err
	}
	return version.Compare(ecosystem, va, vb)
}

// versionCore returns the leading dotted number of v after a "v" or "V"
// ("7.1.9" of "7.1.9-88375"), or "" when v does not start with one.
func versionCore(v string) string {
	return coreText.FindString(trimV(v))
}

var coreText = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*`)

// trimV removes one leading "v" or "V".
func trimV(v string) string {
	if v != "" && (v[0] == 'v' || v[0] == 'V') {
		return v[1:]
	}
	return v
}
