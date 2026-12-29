package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

func TestCheckAdvisoryFindingsLeaveTheUpdateList(t *testing.T) {
	c := pkg("/code/web", "router")
	buildStage := used("golang:1.25", "openssl", inventory.DockerUse{Use: inventory.UseBuildStage})
	unusedImg := used("alpine:3.25", "openssl", inventory.DockerUse{Use: inventory.UseUnused})
	nodeImg := used("node:16", "openssl", inventory.DockerUse{Use: inventory.UseUsed})
	outOfSupport := func(to string) func(*finding.Finding) {
		return func(f *finding.Finding) {
			f.Pull = &finding.PullAdvice{Rule: finding.PullOutOfSupport, Tag: "node:16", MoveTo: to}
		}
	}
	for _, tt := range []struct {
		name string
		f    finding.Finding
		want int
	}{
		{"unverified", fnd(c, "CVE-1", feed.SeverityCritical, notSure, unknownFix), 0},
		{"certain unknown fix", fnd(c, "CVE-1", feed.SeverityCritical, unknownFix), 0},
		{"affected range", fnd(c, "CVE-1", feed.SeverityCritical, notSure, unknownFix, func(f *finding.Finding) {
			f.Fix.LastAffected = c.Version
		}), 0},
		{"certain last affected", fnd(c, "CVE-1", feed.SeverityCritical, unknownFix, func(f *finding.Finding) {
			f.Fix.LastAffected = c.Version
		}), 0},
		{"build stage image unknown fix", fnd(buildStage, "CVE-1", feed.SeverityHigh, unknownFix), 0},
		{"unused image unknown fix", fnd(unusedImg, "CVE-1", feed.SeverityHigh, unknownFix), 1},
		{"unverified unused image unknown fix", fnd(unusedImg, "CVE-1", feed.SeverityHigh, notSure, unknownFix), 0},
		{"out of support image with a target, unknown fix", fnd(nodeImg, "CVE-1", feed.SeverityHigh, unknownFix, outOfSupport("node:22")), 1},
		{"out of support image with no target, unknown fix", fnd(nodeImg, "CVE-1", feed.SeverityHigh, unknownFix, outOfSupport("")), 1},
		{"unverified out of support image, unknown fix", fnd(nodeImg, "CVE-1", feed.SeverityHigh, notSure, unknownFix, outOfSupport("node:22")), 0},
		{"no fix yet", fnd(c, "CVE-1", feed.SeverityCritical, notSure, noFixYet), 1},
		{"known fix", fnd(c, "CVE-1", feed.SeverityCritical, notSure, fix("1.0.1")), 1},
		{"remove package", fnd(c, "MAL-1", feed.SeverityCritical, notSure, unknownFix, malicious), 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := len(Build([]finding.Finding{tt.f})); got != tt.want {
				t.Errorf("got %d updates, want %d", got, tt.want)
			}
		})
	}
}

func TestAnAdvisoryCannotLeadAMixedUpdate(t *testing.T) {
	unverified := fnd(pkg("/code/web", "router"), "CVE-1", feed.SeverityCritical, notSure, unknownFix)
	update := fnd(pkg("/code/web", "parser"), "CVE-2", feed.SeverityMedium, action(finding.ActionBumpDependency), fix("1.0.1"))
	list := Build([]finding.Finding{unverified, update})
	if len(list) != 1 || !slices.Equal(list[0].FindingKeys, []string{update.Key}) ||
		list[0].Action.Type != finding.ActionBumpDependency || list[0].Flaws != 1 {
		t.Fatalf("expected only the parser update, got %+v", list)
	}
	rows := Advisories([]finding.Finding{unverified, update})
	if len(rows) != 1 || rows[0].ThingID != list[0].ID || len(rows[0].Flaws) != 1 || rows[0].Flaws[0].Flaw.ID != unverified.VulnID {
		t.Fatalf("advisory = %+v, want the router linked to the repo update", rows)
	}
}

func TestAdvisoryReasonNamesConfirmedAndUnverifiedCases(t *testing.T) {
	c := pkg("/code/web", "router")
	for _, tt := range []struct {
		name string
		f    finding.Finding
		want string
	}{
		{"certain with bound", fnd(c, "CVE-1", feed.SeverityMedium, unknownFix, func(f *finding.Finding) {
			f.Fix.LastAffected = c.Version
		}), "This version is affected: versions up to 1.0.0 have this flaw. The data names no upgrade target yet."},
		{"certain without bound", fnd(c, "CVE-1", feed.SeverityMedium, unknownFix),
			"This copy is affected. The data names no upgrade target yet."},
		{"unverified", fnd(c, "CVE-1", feed.SeverityHigh, notSure, unknownFix, func(f *finding.Finding) {
			f.Reasons = []string{match.ReasonVersionNotComparable}
		}), "Flare can’t compare this version with the versions in the advisory."},
		{"empty confidence falls back to doubt", fnd(c, "CVE-1", feed.SeverityHigh, unknownFix, func(f *finding.Finding) {
			f.Confidence = ""
		}), "The available version information doesn’t show whether this copy is affected."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rows := Advisories([]finding.Finding{tt.f})
			if len(rows) != 1 || len(rows[0].Flaws) != 1 || rows[0].Flaws[0].Reason != tt.want {
				t.Fatalf("advisory = %+v, want reason %q", rows, tt.want)
			}
			fl := rows[0].Flaws[0]
			wantConfirmed := tt.f.Confidence == match.Certain
			if fl.Confirmed != wantConfirmed {
				t.Errorf("confirmed = %v, want %v", fl.Confirmed, wantConfirmed)
			}
			if fl.Flaw.NotSure != !wantConfirmed {
				t.Errorf("flaw.not_sure = %v, want %v", fl.Flaw.NotSure, !wantConfirmed)
			}
		})
	}
}

// TestTheAdvisoriesOfOneAppOrFormulaAreOneItem checks that the flaws of one
// app are one item, and that each Homebrew formula is its own item even
// though all formulas share the Homebrew thing ID.
func TestTheAdvisoriesOfOneAppOrFormulaAreOneItem(t *testing.T) {
	zoom := app("/Applications/zoom.us.app", "6.0")
	tool := app("/Applications/Tool.app", "1.0")
	fs := []finding.Finding{
		fnd(zoom, "CVE-1", feed.SeverityHigh, notSure, unknownFix),
		fnd(zoom, "CVE-2", feed.SeverityHigh, unknownFix),
		fnd(tool, "CVE-3", feed.SeverityHigh, unknownFix),
		fnd(brew(inventory.KindFormula, "sqlite"), "CVE-4", feed.SeverityHigh, unknownFix),
		fnd(brew(inventory.KindFormula, "zlib"), "CVE-5", feed.SeverityHigh, unknownFix),
	}
	rows := Advisories(fs)
	want := map[string]int{"zoom.us": 2, "Tool": 1, "sqlite": 1, "zlib": 1}
	if len(rows) != len(want) {
		t.Fatalf("items = %d, want %d: %+v", len(rows), len(want), rows)
	}
	keys := map[string]bool{}
	for _, r := range rows {
		if len(r.Flaws) != want[r.Name] {
			t.Errorf("%s has %d flaws, want %d", r.Name, len(r.Flaws), want[r.Name])
		}
		if keys[r.Key] {
			t.Errorf("key %q is used by two items", r.Key)
		}
		keys[r.Key] = true
	}
	for _, r := range rows {
		if (r.Name == "sqlite" || r.Name == "zlib") && r.ThingID != "homebrew" {
			t.Errorf("%s thing ID = %q, want homebrew", r.Name, r.ThingID)
		}
	}
}
