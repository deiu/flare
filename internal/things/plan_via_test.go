package things

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// TestAPackageNamesEveryParentThatTheLockFileGives checks dry run 4, P6
// (ruling R720): via gave the top of one chain only (qs via express), while
// the lock file shows more parents (body-parser asks for qs too). via stays
// as the app reads it, and via_all gives the parents that ask for the
// package, the ones on the chain first, at most 3, with the rest counted.
func TestAPackageNamesEveryParentThatTheLockFileGives(t *testing.T) {
	const repo = "/r/app"
	req := func(names ...string) []inventory.Requirer {
		var out []inventory.Requirer
		for _, n := range names {
			out = append(out, inventory.Requirer{Name: n, Version: "1.0.0", Range: "^1.0.0"})
		}
		return out
	}
	tests := []struct {
		name      string
		chain     []string
		requirers []inventory.Requirer
		wantVia   string
		wantAll   []string
		wantMore  int
	}{
		{"a second parent is named", []string{"express", "qs"}, req("body-parser", "express"), "express", []string{"express", "body-parser"}, 0},
		{"the parent on the chain comes first", []string{"@types/supertest", "@types/superagent", "form-data"},
			req("superagent", "@types/superagent"), "@types/supertest", []string{"@types/superagent", "superagent"}, 0},
		{"more than three parents are counted", []string{"a", "qs"}, req("a", "b", "c", "d", "e"), "a", []string{"a", "b", "c"}, 2},
		{"the root and a repeated name are not parents", []string{"express", "qs"},
			append([]inventory.Requirer{{Root: true, Range: "^6.0.0"}}, req("body-parser", "body-parser")...), "express", []string{"body-parser"}, 0},
		{"one parent that via names already gives nothing more", []string{"express", "qs"}, req("express"), "express", nil, 0},
		{"no parents known gives nothing more", []string{"express", "qs"}, nil, "express", nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := via(tt.chain...)
			d.Requirers = tt.requirers
			name := tt.chain[len(tt.chain)-1]
			f := fnd(dep(repo, "package-lock.json", name, "6.0.0", d), "CVE-1", feed.SeverityHigh, bump("6.0.1"))
			p := stepOf(t, planOf(t, f)[0], StepRefresh).Packages[0]
			if p.Via != tt.wantVia || !slices.Equal(p.ViaAll, tt.wantAll) || p.ViaMore != tt.wantMore {
				t.Errorf("via = %q, via_all = %q, via_more = %d, want %q, %q, %d", p.Via, p.ViaAll, p.ViaMore, tt.wantVia, tt.wantAll, tt.wantMore)
			}
		})
	}
}
