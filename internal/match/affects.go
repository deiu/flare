// Package match resolves inventory components to feed products, decides
// whether an installed version is affected by an OSV record and with what
// confidence, and which fixed version to recommend. A wrong answer here is a
// false alarm or a hidden problem, so every version that cannot be ordered
// returns an error that wraps version.ErrNotComparable and the caller lowers
// the confidence (docs/conventions/doubt-means-not-sure.md).
package match

import (
	"fmt"
	"sort"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/version"
)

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
// A version that cannot be ordered, in the installed value or in the record,
// is an error wrapping version.ErrNotComparable. A match found elsewhere in the
// entry still wins over such an error, because the match is proven.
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
			note(err)
			continue
		}
		if c == 0 {
			return true, nil
		}
	}

	evaluated := 0
	for _, r := range a.Ranges {
		if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
			continue
		}
		evaluated++
		hit, err := inRange(ecosystem, r, installed)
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
	for _, e := range r.Events {
		if _, err := eventVersion(e); err != nil {
			return false, err
		}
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
			c, err := version.Compare(ecosystem, installed, e.Introduced)
			if err != nil {
				return false, err
			}
			if c >= 0 {
				affected = true
			}
		case e.Fixed != "":
			c, err := version.Compare(ecosystem, installed, e.Fixed)
			if err != nil {
				return false, err
			}
			if c >= 0 {
				affected = false
			}
		case e.LastAffected != "":
			c, err := version.Compare(ecosystem, installed, e.LastAffected)
			if err != nil {
				return false, err
			}
			if c > 0 {
				affected = false
			}
		case e.Limit != "":
			c, err := version.Compare(ecosystem, installed, e.Limit)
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
	return set[0], nil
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
