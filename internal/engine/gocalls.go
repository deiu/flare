package engine

// This file holds the Go call check of a scan (engine design 5.3): for each
// Go module with matches against records that name vulnerable functions, it
// learns whether the module calls them, and sets DepInfo.GoCalled on those
// matches before the findings are built.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/gocall"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// goCallCheck and goLookPath are gocall.Check and exec.LookPath. Tests
// replace them, to count the checks and to run without a go command.
var (
	goCallCheck = gocall.Check
	goLookPath  = exec.LookPath
)

// applyGoCalls sets DepInfo.GoCalled on each match of ms that the Go call
// check has a result for, true or false by record ID. A match without a
// result keeps a nil GoCalled, and so its normal tier: missing data never
// lowers urgency (engine design 5.3, doubt-means-not-sure).
//
// The check needs the go command; without it there is no call data and no
// error, because a Mac without Go is normal. A module is checked again only
// when its fingerprint changed (goCallFingerprint); otherwise the stored
// result is used, a failed check too, so that a module that cannot be loaded
// does not cost a two minute child process in every scan. The modules are
// checked one after another, because each child process may use 256 MiB.
//
// A failed check adds no line to Output.Errors: the check only lowers
// urgency, so its failure leaves every finding complete at its normal tier,
// and an error line would make the scan exit as if an area had failed. Only
// a database error or a cancelled scan returns an error.
func applyGoCalls(ctx context.Context, o Options, db *edb.DB, ms []match.Match) error {
	if _, err := goLookPath("go"); err != nil {
		return nil
	}
	recs := map[string]map[string]feed.Record{}
	for _, m := range ms {
		if !goCallCheckable(m) {
			continue
		}
		mod := m.Component.Location.Path
		if recs[mod] == nil {
			recs[mod] = map[string]feed.Record{}
		}
		recs[mod][m.Record.ID] = m.Record
	}
	called := make(map[string]map[string]bool, len(recs))
	for _, mod := range slices.Sorted(maps.Keys(recs)) {
		byID := recs[mod]
		list := make([]feed.Record, 0, len(byID))
		for _, id := range slices.Sorted(maps.Keys(byID)) {
			list = append(list, byID[id])
		}
		res, err := goCallsOf(ctx, o, db, mod, list)
		if err != nil {
			return err
		}
		called[mod] = res
	}
	for i := range ms {
		if !goCallCheckable(ms[i]) {
			continue
		}
		v, ok := called[ms[i].Component.Location.Path][ms[i].Record.ID]
		if !ok {
			continue
		}
		// The DepInfo is shared with the other matches of the component and
		// with the stored input, so the match gets its own copy: the result
		// belongs to one record, and a stored component must not change.
		d := *ms[i].Component.Dep
		d.GoCalled = &v
		ms[i].Component.Dep = &d
	}
	return nil
}

// goCallCheckable says whether the Go call check applies to a match: a
// module dependency found in a go.mod, matched by an affected entry that
// names vulnerable import paths. The standard library and the toolchain are
// left out: govulncheck judges them by the version of the go command on the
// Mac, not by the go line of go.mod that made the match, so its answer could
// be about another version.
func goCallCheckable(m match.Match) bool {
	c := m.Component
	return c.Kind == inventory.KindPackage && c.Ecosystem == "Go" && c.Dep != nil &&
		c.Name != "stdlib" && c.Name != "toolchain" &&
		filepath.Base(c.Location.Path) == "go.mod" && len(m.Affected.Imports) > 0
}

// goCallsOf returns the call result of the module whose go.mod is at mod,
// from the store when its fingerprint is unchanged, else from a new check,
// which it stores. A failed check gives no result.
func goCallsOf(ctx context.Context, o Options, db *edb.DB, mod string, recs []feed.Record) (map[string]bool, error) {
	fp, err := goCallFingerprint(mod, recs)
	if err != nil {
		// A go.mod that cannot be read now cannot be checked either.
		return nil, nil
	}
	stored, ok, err := db.GoCalls(mod)
	if err != nil {
		return nil, err
	}
	if ok && stored.Fingerprint == fp {
		return stored.Called, nil
	}
	tmp := filepath.Join(o.DataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return nil, err
	}
	res, cerr := goCallCheck(ctx, filepath.Dir(mod), recs, tmp)
	// A cancelled scan stores nothing: its failure says nothing about the
	// module.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r := edb.GoCalls{Fingerprint: fp, Called: res}
	if cerr != nil {
		r = edb.GoCalls{Fingerprint: fp, Failed: true}
	}
	if err := db.SaveGoCalls(mod, r); err != nil {
		return nil, err
	}
	return r.Called, nil
}

// goCallFingerprint covers everything that the result of a check depends
// on, other than the module's own source files: go.mod, go.sum and
// vendor/modules.txt (a missing file counts as empty), and the ID and
// modified time of each record checked. The design runs the check again
// when go.mod or go.sum changes (engine design 5.3); the records are in the
// fingerprint too, so that a record added to the feed, or one whose symbols
// changed, gets a result. A change to the module's source alone does not
// run the check again, as the design says.
func goCallFingerprint(mod string, recs []feed.Record) (string, error) {
	h := sha256.New()
	dir := filepath.Dir(mod)
	for _, name := range []string{"go.mod", "go.sum", filepath.Join("vendor", "modules.txt")} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !(name != "go.mod" && errors.Is(err, fs.ErrNotExist)) {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(b))
		h.Write(b)
	}
	for _, r := range recs {
		fmt.Fprintf(h, "%s\x00%s\x00", r.ID, r.Modified.UTC().Format(time.RFC3339Nano))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
