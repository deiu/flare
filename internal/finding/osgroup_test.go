package finding

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func osFinding(name, release, fix, tier string, kev bool) Finding {
	f := Finding{
		Key: "os_release|Flare:apple-os|" + name + "|/sys|15.5|" + release,
		Component: inventory.Component{
			Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: name, Version: "15.5",
			Location: inventory.Location{Path: "/sys"},
		},
		Severity: feed.Severity{Level: feed.SeverityHigh},
		Action:   Action{Type: ActionUpdateOS, Title: "Update " + name + " to " + fix},
		Fix:      match.Fix{Version: fix},
		Tier:     tier,
	}
	if kev {
		f.KEV = &feed.KEVInfo{DateAdded: "2026-11-01"}
	}
	return f
}

func TestGroupPutsTheReleasesOfOneOSComponentInOneGroupWithTheHighestFix(t *testing.T) {
	// The highest fix is neither first nor last, and 15.10 is above 15.8 only
	// by number, so a string compare or a first or last pick fails.
	fs := []Finding{
		osFinding("macOS", "SOFA-macOS-15.7", "15.7", List, false),
		osFinding("macOS", "SOFA-macOS-15.6", "15.6", Notify, true),
		osFinding("macOS", "SOFA-macOS-15.10", "15.10", List, false),
		osFinding("macOS", "SOFA-macOS-15.8", "15.8", List, false),
		osFinding("Safari", "SOFA-Safari-18.6", "18.6", List, false),
	}
	got := Group(fs)
	if len(got) != 2 {
		t.Fatalf("want one group for macOS and one for Safari, got %+v", got)
	}
	var mac ActionGroup
	for _, g := range got {
		if g.Action.Title == "Update macOS to 15.10" {
			mac = g
		}
	}
	if len(mac.FindingKeys) != 4 || mac.Tier != Notify {
		t.Errorf("macOS group wrong (want 4 findings, notify, fix 15.10): %+v", got)
	}
}

func TestPrimaryIDOfAnOSReleaseIsTheRecordID(t *testing.T) {
	rec := feed.Record{ID: "SOFA-macOS-15.6", Kind: feed.KindOSRelease, Aliases: []string{"CVE-2025-1", "CVE-2025-2"}}
	if got := PrimaryID(rec); got != "SOFA-macOS-15.6" {
		t.Errorf("got %q", got)
	}
	rec.Kind = feed.KindVuln
	if got := PrimaryID(rec); got != "CVE-2025-1" {
		t.Errorf("a vulnerability keeps its CVE as the ID, got %q", got)
	}
}

func TestOSReleaseFindingTakesKEVAndAppleExploitedFromAnyAlias(t *testing.T) {
	c := inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: "macOS", Version: "15.5"}
	m := match.Match{
		Component: c,
		Record: feed.Record{
			ID: "SOFA-macOS-15.6", Kind: feed.KindOSRelease, Aliases: []string{"CVE-2025-1", "CVE-2025-2"},
			Severity: feed.Severity{Level: feed.SeverityUnknown},
		},
		Affected: feed.Affected{Action: feed.Action{Type: ActionUpdateOS, FixedVersions: []string{"15.6"}}},
		Version:  "15.5", Confidence: match.Certain,
	}
	sig := map[string]feed.Signal{
		"CVE-2025-1": {Severity: feed.Severity{Level: feed.SeverityMedium}},
		"CVE-2025-2": {Severity: feed.Severity{Level: feed.SeverityCritical}, KEV: &feed.KEVInfo{DateAdded: "2025-08-01"}, AppleExploited: true},
	}
	got := Build([]match.Match{m}, sig, now)
	if len(got) != 1 {
		t.Fatalf("want one finding for the release, got %d", len(got))
	}
	f := got[0]
	if f.KEV == nil || !f.AppleExploited || f.Severity.Level != feed.SeverityCritical || f.Tier != Notify {
		t.Errorf("KEV, Apple exploited and the highest severity must come from the aliases: %+v", f)
	}
}
