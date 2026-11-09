package appguide_test

import (
	"slices"
	"testing"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/mapping"
	mappingdata "github.com/deiu/flare/mapping"
)

// The apps file of the repo is checked by hand through this test (R513): it
// must pass the same rules as the pipeline applies, and every Mac app of the
// product mapping needs an entry.
func TestTheAppsFileOfTheRepoPassesTheChecks(t *testing.T) {
	g, err := appguide.Parse(mappingdata.Apps, "mapping/apps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := mapping.Parse(mappingdata.Products, "mapping/products.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if u := appguide.Uncovered(g, m.Products()); len(u) > 0 {
		t.Fatalf("macapp products with no apps entry: %v", u)
	}
	for _, p := range m.Products() {
		if p.Kind != "macapp" {
			continue
		}
		var casks []string
		for _, e := range g.Entries() {
			if slices.ContainsFunc(p.BundleIDs, func(b string) bool { return slices.Contains(e.BundleIDs, b) }) {
				casks = e.Casks
			}
		}
		for _, c := range p.Casks {
			if !slices.Contains(casks, c) {
				t.Errorf("product %s: cask %q is not in its apps entry", p.ID, c)
			}
		}
	}
}
