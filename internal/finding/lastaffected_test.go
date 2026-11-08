package finding

import (
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/match"
)

// TestARangeClosedByLastAffectedLeavesTheFixUnknown checks ruling R483: a
// last_affected bound proves the flaw only up to that version, so "no fix"
// is not proven. An interval that never closes still proves it.
func TestARangeClosedByLastAffectedLeavesTheFixUnknown(t *testing.T) {
	cases := []struct {
		name       string
		installed  string
		events     []feed.Event
		notSure    bool
		wantNoFix  bool
		wantBound  string
		wantAction string
	}{
		{"last affected above the version", "3.3.1", []feed.Event{{Introduced: "0"}, {LastAffected: "3.4.6"}}, false, false, "3.4.6", ActionCheckAdvisory},
		{"last affected equal to the version", "4.3.1", []feed.Event{{Introduced: "0"}, {LastAffected: "4.3.1"}}, false, false, "4.3.1", ActionCheckAdvisory},
		{"an open range stays no fix", "3.3.1", []feed.Event{{Introduced: "0"}}, false, true, "", ActionRemoveOrMitigate},
		{"a not sure high finding stays top", "3.3.1", []feed.Event{{Introduced: "0"}, {LastAffected: "3.4.6"}}, true, false, "3.4.6", ActionCheckAdvisory},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := npmMatch(npmComp("dompurify", c.installed), "CVE-2026-9")
			m.Affected.Ranges = []feed.Range{{Type: "SEMVER", Events: c.events}}
			if c.notSure {
				m.Reasons, m.Confidence = []string{match.ReasonVendorBuild}, match.NotSure
			}
			f := Build([]match.Match{m}, nil, now)[0]
			if f.Fix.NoFix != c.wantNoFix || f.Fix.Unknown == c.wantNoFix || f.Fix.LastAffected != c.wantBound {
				t.Errorf("fix = %+v, want no_fix %v, last_affected %q", f.Fix, c.wantNoFix, c.wantBound)
			}
			if f.Action.Type != c.wantAction {
				t.Errorf("action %q, want %q", f.Action.Type, c.wantAction)
			}
			// A certain finding keeps the tier that it has with no fix.
			if c.notSure && f.Tier != Top {
				t.Errorf("tier = %q, want top", f.Tier)
			}
			if f.Facts.FixLastAffected != (c.wantBound != "") {
				t.Errorf("facts = %+v, want fix_last_affected %v", f.Facts, c.wantBound != "")
			}
		})
	}
}

// TestALastAffectedFixNamesTheBoundInItsSteps checks the text of the action
// of ruling R483: the person learns the last version with the flaw and is
// told to look for a newer release, not to remove the package.
func TestALastAffectedFixNamesTheBoundInItsSteps(t *testing.T) {
	m := npmMatch(npmComp("dompurify", "3.3.1"), "CVE-2026-9")
	m.Affected.Ranges = []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {LastAffected: "3.4.6"}}}}
	a := Build([]match.Match{m}, nil, now)[0].Action
	if a.Type != ActionCheckAdvisory || len(a.Steps) != 2 {
		t.Fatalf("action = %+v, want check_advisory with two steps", a)
	}
	if !strings.Contains(a.Title, "No fixed version of dompurify is known") {
		t.Errorf("title = %q", a.Title)
	}
	if !strings.Contains(a.Steps[0], "3.4.6") || !strings.Contains(a.Steps[1], "https://example.test/CVE-2026-9") {
		t.Errorf("steps = %q, want the bound and then the advisory", a.Steps)
	}
}

// TestALastAffectedFixOfANotSureHighFindingIsNotMovedToTheList checks the
// tier of ruling R483 against R452 on the facts alone.
func TestALastAffectedFixOfANotSureHighFindingIsNotMovedToTheList(t *testing.T) {
	base := Facts{Severity: feed.SeverityHigh, Confidence: "not_sure", Class: ClassCode, FixUnknown: true}
	if got := Tier(base); got != List {
		t.Errorf("tier of an unknown fix = %q, want list", got)
	}
	base.FixLastAffected = true
	if got := Tier(base); got != Top {
		t.Errorf("tier of a last_affected fix = %q, want top", got)
	}
}
