package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

func TestOnlyUnverifiedAdvisoriesLeaveTheUpdateList(t *testing.T) {
	c := pkg("/code/web", "router")
	for _, tt := range []struct {
		name string
		f    finding.Finding
		want int
	}{
		{"unverified", fnd(c, "CVE-1", feed.SeverityCritical, notSure, unknownFix), 0},
		{"certain", fnd(c, "CVE-1", feed.SeverityCritical, unknownFix), 1},
		{"affected range", fnd(c, "CVE-1", feed.SeverityCritical, notSure, unknownFix, func(f *finding.Finding) {
			f.Fix.LastAffected = c.Version
		}), 1},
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
}
