package engine

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// TestAStoredMatchRowKeepsTheFixTarget checks that a match that the next scan
// takes from its stored row still has the clean fix target, which only the
// match step can work out (agent dry run 3, P2, R614).
func TestAStoredMatchRowKeepsTheFixTarget(t *testing.T) {
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	lodash := func(id, from, to string) feed.Entry {
		r := feed.Record{ID: id, Kind: feed.KindVuln, Affected: []feed.Affected{{
			Ecosystem: "npm", Package: "lodash",
			Ranges: []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: from}, {Fixed: to}}}},
			Action: feed.Action{Type: feed.ActionBumpDependency, FixedVersions: []string{to}},
		}}}
		return feed.Entry{Op: feed.OpPut, ID: id, Vuln: &r}
	}
	entries := []feed.Entry{lodash("CVE-2026-0001", "0", "4.18.0"), lodash("CVE-2026-0002", "4.17.23", "4.18.1")}
	if _, err := db.ApplyShard("npm", true, 1, func(fn func(feed.Entry) error) error {
		for _, e := range entries {
			if err := fn(e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	comp := inventory.Component{Kind: inventory.KindPackage, Ecosystem: "npm", Name: "lodash", Version: "4.17.21", Location: inventory.Location{Path: "/code/package-lock.json"}}

	first, err := matchChanged(db, []inventory.Component{comp})
	if err != nil {
		t.Fatal(err)
	}
	if first.reused != 0 || len(first.matches) != 1 || first.matches[0].Target == nil || first.matches[0].Target.Version != "4.18.1" {
		t.Fatalf("first scan: reused %d, matches %+v, want one match with the target 4.18.1", first.reused, first.matches)
	}
	if err := db.SaveMatches(first.fresh, first.current, nil); err != nil {
		t.Fatal(err)
	}

	second, err := matchChanged(db, []inventory.Component{comp})
	if err != nil {
		t.Fatal(err)
	}
	if second.reused != 1 || len(second.matches) != 1 {
		t.Fatalf("second scan: reused %d, matches %d, want the stored row", second.reused, len(second.matches))
	}
	if !reflect.DeepEqual(second.matches[0].Target, first.matches[0].Target) {
		t.Errorf("the stored row gave target %+v, want %+v", second.matches[0].Target, first.matches[0].Target)
	}
}
