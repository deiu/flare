package signals

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
)

func setup(t *testing.T) *source.Env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &source.Env{Store: st, Log: slog.New(slog.DiscardHandler)}
}

func run(t *testing.T, env *source.Env) source.Stats {
	t.Helper()
	seq, err := env.Store.BeginRun()
	if err != nil {
		t.Fatal(err)
	}
	env.Seq = seq
	stats, err := New().Sync(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

// addRecord makes a record that references cves, so CVEFacts lists them.
func addRecord(t *testing.T, env *source.Env, id string, cves ...string) {
	t.Helper()
	rec := feed.Record{ID: id, Aliases: cves, Kind: feed.KindVuln}
	if _, err := env.Store.Put("osv", "npm", feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, 1); err != nil {
		t.Fatal(err)
	}
}

func signalOf(t *testing.T, env *source.Env, cve string) *feed.Signal {
	t.Helper()
	var out *feed.Signal
	if err := env.Store.All(feed.ShardSignals, func(e feed.Entry) error {
		if e.ID == cve {
			out = e.Signal
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func lvl(l string) feed.Severity { return feed.Severity{Level: l, Source: "x"} }

func TestSignalsOnlyChangedAreLogged(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001", "CVE-2026-0002")
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: "CVE-2026-0001", EPSS: 0.123, Percentile: 0.5},
		{CVE: "CVE-2026-0002", EPSS: 0.2, Percentile: 0.6}}); err != nil {
		t.Fatal(err)
	}
	if s := run(t, env); s.Puts != 2 || s.Deletes != 0 {
		t.Fatalf("first run = %+v, want 2 puts", s)
	}
	if s := run(t, env); s.Puts != 0 || s.Deletes != 0 {
		t.Fatalf("second run = %+v, want no changes", s)
	}
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: "CVE-2026-0001", EPSS: 0.124, Percentile: 0.5},
		{CVE: "CVE-2026-0002", EPSS: 0.2, Percentile: 0.6}}); err != nil {
		t.Fatal(err)
	}
	if s := run(t, env); s.Puts != 1 || s.Deletes != 0 {
		t.Fatalf("third run = %+v, want exactly 1 put", s)
	}
	if got := signalOf(t, env, "CVE-2026-0001"); got == nil || got.EPSS != 0.124 {
		t.Fatalf("signal = %+v", got)
	}
}

func TestSignalsSeverityPreference(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001", "CVE-2026-0002")
	err := env.Store.SetCVESeverities([]store.CVESeverity{
		{CVE: "CVE-2026-0001", CNA: feed.Severity{Level: feed.SeverityUnknown}, ADP: lvl(feed.SeverityHigh)},
		{CVE: "CVE-2026-0002"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SetNVDSeverity("CVE-2026-0001", lvl(feed.SeverityCritical), time.Time{}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if got := signalOf(t, env, "CVE-2026-0001"); got == nil || got.Severity.Level != feed.SeverityHigh {
		t.Fatalf("severity = %+v, want high", got)
	}
	// Nothing known: unknown with empty source.
	if got := signalOf(t, env, "CVE-2026-0002"); got == nil || got.Severity != (feed.Severity{Level: feed.SeverityUnknown}) {
		t.Fatalf("severity = %+v, want unknown with no source", got)
	}
}

func TestSignalsDeleteUnlistedAndKEVAndApple(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001")
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2026-0009": {DateAdded: "2026-01-01", Ransomware: true}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.ReplaceAppleExploited([]string{"CVE-2026-0001"}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if s := signalOf(t, env, "CVE-2026-0009"); s == nil || s.KEV == nil || !s.KEV.Ransomware {
		t.Fatalf("KEV-only signal = %+v", s)
	}
	if s := signalOf(t, env, "CVE-2026-0001"); s == nil || !s.AppleExploited {
		t.Fatalf("apple signal = %+v", s)
	}
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{}); err != nil {
		t.Fatal(err)
	}
	if s := run(t, env); s.Deletes != 1 {
		t.Fatalf("stats = %+v, want 1 delete", s)
	}
	if signalOf(t, env, "CVE-2026-0009") != nil {
		t.Fatal("signal of delisted CVE kept")
	}
}

func TestTheSignalCarriesGoogleExploited(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001", "CVE-2026-0002")
	if err := env.Store.AddGoogleExploited([]string{"CVE-2026-0001"}); err != nil {
		t.Fatal(err)
	}
	// A CVE has a facts row, and so a signal, only once some source says
	// something about it.
	if err := env.Store.ReplaceAppleExploited([]string{"CVE-2026-0002"}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if s := signalOf(t, env, "CVE-2026-0001"); s == nil || !s.GoogleExploited {
		t.Fatalf("signal of the marked CVE = %+v, want google_exploited", s)
	}
	if s := signalOf(t, env, "CVE-2026-0002"); s == nil || s.GoogleExploited {
		t.Fatalf("signal of the other CVE = %+v, want no google_exploited", s)
	}
}
