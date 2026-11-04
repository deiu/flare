package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory/ports"
)

type fixedPorts struct {
	ls  []ports.Listener
	err error
}

func (f fixedPorts) Listening(context.Context) ([]ports.Listener, error) { return f.ls, f.err }

// redisOptions is a Mac with one Homebrew redis that has a critical record,
// and a process 1 that runs from its Cellar folder.
func redisOptions(t *testing.T) (Options, string) {
	t.Helper()
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	cellar := filepath.Join(o.Root, "opt", "homebrew", "Cellar", "redis", "7.2.0")
	if err := os.MkdirAll(cellar, 0o755); err != nil {
		t.Fatal(err)
	}
	o.ExecPath = func(int) (string, error) { return filepath.Join(cellar, "bin", "redis-server"), nil }
	return o, cellar
}

func redisFinding(t *testing.T, out finding.Output) finding.Finding {
	t.Helper()
	for _, f := range out.Findings {
		if strings.Contains(f.Key, "|redis|") {
			return f
		}
	}
	t.Fatalf("no redis finding in %d findings", len(out.Findings))
	return finding.Finding{}
}

// TestExposureAloneChangesTheTierOnTheNextScan covers the cache: the redis
// match is stored and reused in the second scan, and only the open port
// differs, so the tier must follow the port and not the stored match.
func TestExposureAloneChangesTheTierOnTheNextScan(t *testing.T) {
	o, _ := redisOptions(t)
	steps := []struct {
		addr string
		tier string
	}{{"127.0.0.1", finding.Top}, {"*", finding.Notify}, {"127.0.0.1", finding.Top}}
	for i, s := range steps {
		o.Ports = fixedPorts{ls: []ports.Listener{{PID: 1, Addr: s.addr, Port: 6379}}}
		out, stats, err := Run(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		if got := redisFinding(t, out).Tier; got != s.tier {
			t.Errorf("scan %d with %s: tier = %s, want %s", i, s.addr, got, s.tier)
		}
		if i > 0 && stats.Matched != 0 {
			t.Errorf("scan %d matched %d components again for a change of exposure alone", i, stats.Matched)
		}
	}
}

// TestFailedLsofAddsAnErrorAndRaisesNothing: with no proof of a port, a
// critical finding stays at top and the error line says why.
func TestFailedLsofAddsAnErrorAndRaisesNothing(t *testing.T) {
	o, _ := redisOptions(t)
	o.Ports = fixedPorts{err: errors.New("lsof timed out")}
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if got := redisFinding(t, out).Tier; got != finding.Top {
		t.Errorf("tier = %s, want top", got)
	}
	if len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "lsof timed out") {
		t.Errorf("errors = %q, want one line that carries the cause", out.Errors)
	}
}

// TestFailedLsofKeepsTheMacAreaClean: the inventory is complete without ports,
// so the stored finding of a formula that is gone is deleted even though the
// lsof call failed (an area that failed keeps its stored findings).
func TestFailedLsofKeepsTheMacAreaClean(t *testing.T) {
	o, cellar := redisOptions(t)
	first, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	key := redisFinding(t, first).Key
	if err := os.RemoveAll(cellar); err != nil {
		t.Fatal(err)
	}
	o.Ports = fixedPorts{err: errors.New("lsof timed out")}
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Errors) != 1 {
		t.Errorf("errors = %q, want only the lsof line", out.Errors)
	}
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, ok, err := db.FindingJSON(key); err != nil || ok {
		t.Errorf("stored finding still there = %v (err %v), want deleted", ok, err)
	}
}
