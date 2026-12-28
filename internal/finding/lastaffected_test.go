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
			// Ruling R485: a not sure high finding keeps the tier top.
			if c.notSure && f.Tier != Top {
				t.Errorf("tier = %q, want top", f.Tier)
			}
			if f.Facts.FixLastAffected != (c.wantBound != "") {
				t.Errorf("facts = %+v, want fix_last_affected %v", f.Facts, c.wantBound != "")
			}
		})
	}
}

// TestALastAffectedFixNamesTheBoundInItsSteps checks the action of ruling
// R483 and R450: the person learns the last version with the flaw and is sent
// to the advisory without claiming that no fixed version exists anywhere.
func TestALastAffectedFixNamesTheBoundInItsSteps(t *testing.T) {
	m := npmMatch(npmComp("dompurify", "3.3.1"), "CVE-2026-9")
	m.Affected.Ranges = []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {LastAffected: "3.4.6"}}}}
	a := Build([]match.Match{m}, nil, now)[0].Action
	if a.Type != ActionCheckAdvisory {
		t.Fatalf("action type = %q, want check_advisory", a.Type)
	}
	if strings.Contains(strings.ToLower(a.Title), "no fixed version") || strings.Contains(strings.ToLower(a.Title), "no fix") {
		t.Errorf("title = %q, must not claim no fix exists (R450)", a.Title)
	}
	if !strings.Contains(a.Title, "No upgrade target for dompurify in the data") {
		t.Errorf("title = %q, want unknown upgrade target wording", a.Title)
	}
	steps := strings.Join(a.Steps, "\n")
	if !strings.Contains(steps, "3.4.6") || !strings.Contains(steps, "https://example.test/CVE-2026-9") {
		t.Errorf("steps = %q, want the bound and the advisory link", a.Steps)
	}
	if strings.Contains(strings.ToLower(steps), "no fixed version") || strings.Contains(strings.ToLower(steps), "no version that fixes it") {
		t.Errorf("steps = %q, must not imply no fix exists anywhere (R450)", a.Steps)
	}
}

// TestGroupKeepsEachLastAffectedBoundInItsOwnAction checks the group key of
// ruling R489: the action names the last affected version, and the finding
// has no fix version to tell two bounds apart, so two bounds in one group
// would give both flaws the action of the first one. A person who then
// updates to a version between the bounds would think that both are gone.
func TestGroupKeepsEachLastAffectedBoundInItsOwnAction(t *testing.T) {
	cases := []struct {
		name       string
		bounds     []string
		wantGroups int
	}{
		{"two bounds are two actions", []string{"3.3.1", "3.4.6"}, 2},
		{"one bound is one action", []string{"3.4.6", "3.4.6"}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var fs []Finding
			for i, bound := range c.bounds {
				m := npmMatch(npmComp("dompurify", "3.3.1"), "CVE-2026-"+string(rune('A'+i)))
				m.Affected.Ranges = []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {LastAffected: bound}}}}
				fs = append(fs, Build([]match.Match{m}, nil, now)[0])
			}
			groups := Group(fs)
			if len(groups) != c.wantGroups {
				t.Fatalf("groups = %d, want %d: %+v", len(groups), c.wantGroups, groups)
			}
			for _, g := range groups {
				for _, k := range g.FindingKeys {
					for _, f := range fs {
						if f.Key == k && !strings.Contains(strings.Join(g.Action.Steps, "\n"), f.Fix.LastAffected) {
							t.Errorf("the action of %s does not name its bound %s: %q", k, f.Fix.LastAffected, g.Action.Steps)
						}
					}
				}
			}
		})
	}
}
