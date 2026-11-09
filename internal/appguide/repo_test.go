package appguide_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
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
		// A product can span more than one entry (IntelliJ IDEA Ultimate
		// and Community Edition), so its casks are checked against the casks
		// of every entry that names one of its bundle IDs.
		var casks []string
		for _, e := range g.Entries() {
			if slices.ContainsFunc(p.BundleIDs, func(b string) bool { return slices.Contains(e.BundleIDs, b) }) {
				casks = append(casks, e.Casks...)
			}
		}
		for _, c := range p.Casks {
			if !slices.Contains(casks, c) {
				t.Errorf("product %s: cask %q is in none of its apps entries", p.ID, c)
			}
		}
	}
}

// TestTheBuiltInDefaultsAreTheDefaultsOfTheAppsFile keeps the one copy of
// app guidance in the engine's code (spec 5.3) equal to the defaults of the
// apps file, so a scan with an older feed shows the same steps as one with
// the apps shard.
func TestTheBuiltInDefaultsAreTheDefaultsOfTheAppsFile(t *testing.T) {
	g, err := appguide.Parse(mappingdata.Apps, "mapping/apps.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var file []feed.AppGuide
	for _, e := range g.Entries() {
		if e.ID == feed.AppDefault || e.ID == feed.AppDefaultRelaunch {
			file = append(file, e)
		}
	}
	builtIn := finding.BuiltInAppDefaults()
	sortByID := func(a, b feed.AppGuide) int { return strings.Compare(a.ID, b.ID) }
	slices.SortFunc(file, sortByID)
	slices.SortFunc(builtIn, sortByID)
	if !reflect.DeepEqual(builtIn, file) {
		t.Errorf("built-in defaults = %+v\nwant the file's %+v", builtIn, file)
	}
}
