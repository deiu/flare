package signals

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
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
	// The old shard stays on by default, as in the shipped config.
	return &source.Env{Store: st, Log: slog.New(slog.DiscardHandler), Cfg: config.Config{LegacySignals: true}}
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

// addRecord makes a record in the npm shard that references cves, so
// CVEFacts lists them.
func addRecord(t *testing.T, env *source.Env, id string, cves ...string) {
	t.Helper()
	addRecordIn(t, env, "npm", id, cves...)
}

// addRecordIn makes a record in shard that references cves.
func addRecordIn(t *testing.T, env *source.Env, shard, id string, cves ...string) {
	t.Helper()
	rec := feed.Record{ID: id, Aliases: cves, Kind: feed.KindVuln}
	if _, err := env.Store.Put("osv", shard, feed.Entry{Op: feed.OpPut, ID: id, Vuln: &rec}, 1); err != nil {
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
	if s := run(t, env); s.Puts != 4 || s.Deletes != 0 {
		t.Fatalf("first run = %+v, want 4 puts (epss and signals shards)", s)
	}
	if s := run(t, env); s.Puts != 0 || s.Deletes != 0 {
		t.Fatalf("second run = %+v, want no changes", s)
	}
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: "CVE-2026-0001", EPSS: 0.124, Percentile: 0.5},
		{CVE: "CVE-2026-0002", EPSS: 0.2, Percentile: 0.6}}); err != nil {
		t.Fatal(err)
	}
	if s := run(t, env); s.Puts != 2 || s.Deletes != 0 {
		t.Fatalf("third run = %+v, want exactly 1 put in each of two shards", s)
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
	if s := run(t, env); s.Deletes != 2 {
		t.Fatalf("stats = %+v, want 1 delete in each of the kev and signals shards", s)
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

// shardIDs lists the CVEs that a shard of the store holds, as a set.
func shardIDs(t *testing.T, env *source.Env, shard string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	if err := env.Store.All(shard, func(e feed.Entry) error {
		out[e.ID] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTheSignalsSourceWritesEachPartToItsShard(t *testing.T) {
	const cve = "CVE-2026-0001"
	rows := []struct {
		name  string
		setup func(t *testing.T, env *source.Env)
		want  map[string]bool // shard to whether it holds the CVE
	}{
		{"KEV only", func(t *testing.T, env *source.Env) {
			if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{cve: {DateAdded: "2026-01-01"}}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardKEV: true}},
		{"Apple only", func(t *testing.T, env *source.Env) {
			if err := env.Store.ReplaceAppleExploited([]string{cve}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardKEV: true}},
		{"Google only", func(t *testing.T, env *source.Env) {
			if err := env.Store.AddGoogleExploited([]string{cve}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardKEV: true}},
		{"EPSS only", func(t *testing.T, env *source.Env) {
			if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: cve, EPSS: 0.5, Percentile: 0.9}}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardEPSS: true}},
		{"known severity", func(t *testing.T, env *source.Env) {
			if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: cve, CNA: lvl(feed.SeverityHigh)}}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardSeverity: true}},
		{"unknown severity", func(t *testing.T, env *source.Env) {
			if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: cve, CNA: feed.Severity{Level: feed.SeverityUnknown}}}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{}},
		{"all of them", func(t *testing.T, env *source.Env) {
			if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{cve: {DateAdded: "2026-01-01"}}); err != nil {
				t.Fatal(err)
			}
			if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: cve, EPSS: 0.5, Percentile: 0.9}}); err != nil {
				t.Fatal(err)
			}
			if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: cve, CNA: lvl(feed.SeverityHigh)}}); err != nil {
				t.Fatal(err)
			}
		}, map[string]bool{feed.ShardKEV: true, feed.ShardEPSS: true, feed.ShardSeverity: true}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			env := setup(t)
			env.Cfg.LegacySignals = true
			addRecord(t, env, "GHSA-1", cve)
			r.setup(t, env)
			run(t, env)
			for _, shard := range feed.SignalShards {
				if got := shardIDs(t, env, shard)[cve]; got != r.want[shard] {
					t.Errorf("shard %s holds the CVE = %v, want %v", shard, got, r.want[shard])
				}
			}
			// The legacy shard keeps every CVE with facts, as before.
			if !shardIDs(t, env, feed.ShardSignals)[cve] {
				t.Error("legacy signals shard lost the CVE")
			}
		})
	}
}

func TestACVEThatLosesItsKEVLeavesTheKEVShard(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001")
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2026-0001": {DateAdded: "2026-01-01"}}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if !shardIDs(t, env, feed.ShardKEV)["CVE-2026-0001"] {
		t.Fatal("KEV shard does not hold the CVE")
	}
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if shardIDs(t, env, feed.ShardKEV)["CVE-2026-0001"] {
		t.Fatal("CVE stayed in the KEV shard after it left the list")
	}
}

func TestTheSignalsSourceRecordsTheCVEsThatEnterTheKEVShard(t *testing.T) {
	env := setup(t)
	addRecord(t, env, "GHSA-1", "CVE-2026-0001", "CVE-2026-0002")
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2026-0001": {DateAdded: "2026-01-01"}}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	first := env.Seq
	// A changed entry (a new ransomware flag) is not new; CVE-2026-0002 is.
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{
		"CVE-2026-0001": {DateAdded: "2026-01-01", Ransomware: true},
		"CVE-2026-0002": {DateAdded: "2026-02-01"},
	}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	second := env.Seq
	run(t, env)

	got := func(after, upTo int64) []string {
		t.Helper()
		ids, err := env.Store.KEVEntered(after, upTo)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if ids := got(0, first); len(ids) != 1 || ids[0] != "CVE-2026-0001" {
		t.Fatalf("entered at seq %d = %v, want CVE-2026-0001", first, ids)
	}
	if ids := got(first, second); len(ids) != 1 || ids[0] != "CVE-2026-0002" {
		t.Fatalf("entered at seq %d = %v, want only CVE-2026-0002", second, ids)
	}
	if ids := got(second, env.Seq); len(ids) != 0 {
		t.Fatalf("a run with no new KEV entry recorded %v", ids)
	}
}

func TestLegacySignalsDecidesTheOldShard(t *testing.T) {
	const cve = "CVE-2026-0001"
	prepare := func(t *testing.T) *source.Env {
		env := setup(t)
		addRecord(t, env, "GHSA-1", cve)
		if err := env.Store.ReplaceAppleExploited([]string{cve}); err != nil {
			t.Fatal(err)
		}
		return env
	}
	t.Run("true writes the old shard", func(t *testing.T) {
		env := prepare(t)
		env.Cfg.LegacySignals = true
		run(t, env)
		if !shardIDs(t, env, feed.ShardSignals)[cve] {
			t.Error("old shard does not hold the CVE")
		}
		if !shardIDs(t, env, feed.ShardKEV)[cve] {
			t.Error("kev shard does not hold the CVE")
		}
	})
	t.Run("false leaves the old shard alone, with no deletes", func(t *testing.T) {
		env := prepare(t)
		env.Cfg.LegacySignals = true
		run(t, env)
		// The pipeline retires the shard; the source must not empty it, or
		// publish would log a delete for every CVE (R383).
		env.Cfg.LegacySignals = false
		stats := run(t, env)
		if !shardIDs(t, env, feed.ShardSignals)[cve] {
			t.Error("the source emptied the old shard")
		}
		if stats.Deletes != 0 {
			t.Errorf("deletes = %d, want 0", stats.Deletes)
		}
	})
}

func TestAKEVCVEThatNoRecordNamesGetsOnlyItsKEVRow(t *testing.T) {
	env := setup(t)
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{"CVE-2026-0009": {DateAdded: "2026-01-01"}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: "CVE-2026-0009", EPSS: 0.3, Percentile: 0.7}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: "CVE-2026-0009", CNA: lvl("high")}}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if !shardIDs(t, env, feed.ShardKEV)["CVE-2026-0009"] {
		t.Fatal("the kev shard lost the KEV-only CVE")
	}
	for _, sh := range []string{feed.ShardEPSS, feed.ShardSeverity} {
		if shardIDs(t, env, sh)["CVE-2026-0009"] {
			t.Fatalf("shard %s holds a CVE that no record names", sh)
		}
	}
	// A record names the CVE: it gets its rows. The record then leaves: the
	// rows go and the kev row stays.
	addRecord(t, env, "GHSA-1", "CVE-2026-0009")
	run(t, env)
	for _, sh := range []string{feed.ShardKEV, feed.ShardEPSS, feed.ShardSeverity} {
		if !shardIDs(t, env, sh)["CVE-2026-0009"] {
			t.Fatalf("shard %s lacks the CVE that a record names", sh)
		}
	}
	if _, err := env.Store.Delete("osv", "npm", "GHSA-1", 2); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if !shardIDs(t, env, feed.ShardKEV)["CVE-2026-0009"] {
		t.Fatal("the kev row left with the record")
	}
	for _, sh := range []string{feed.ShardEPSS, feed.ShardSeverity} {
		if shardIDs(t, env, sh)["CVE-2026-0009"] {
			t.Fatalf("shard %s kept the row after the last record left", sh)
		}
	}
}

// allSignalShards are the shards that a part of a CVE can be in, the legacy
// shard left out.
func allSignalShards() []string {
	return append(slices.Clone(feed.SignalShards), feed.DistroSignalShards...)
}

// setAllFacts gives cve a KEV entry, an EPSS score and a known severity.
func setAllFacts(t *testing.T, env *source.Env, cve string) {
	t.Helper()
	if err := env.Store.ReplaceKEV(map[string]feed.KEVInfo{cve: {DateAdded: "2026-01-01"}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: cve, EPSS: 0.5, Percentile: 0.9}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SetCVESeverities([]store.CVESeverity{{CVE: cve, CNA: lvl(feed.SeverityHigh)}}); err != nil {
		t.Fatal(err)
	}
}

func TestSignalsWritesEachCVEToTheShardsOfItsHomes(t *testing.T) {
	const cve = "CVE-2026-0001"
	general := []string{feed.ShardKEV, feed.ShardEPSS, feed.ShardSeverity}
	debian := []string{feed.ShardKEV, feed.ShardEPSSDebian, feed.ShardSeverityDebian}
	alpine := []string{feed.ShardKEV, feed.ShardEPSSAlpine, feed.ShardSeverityAlpine}
	rows := []struct {
		name   string
		shards []string // the record shards that name the CVE, one record each
		want   []string // the signal shards that hold the CVE
	}{
		{"npm only", []string{"npm"}, general},
		{"Debian only", []string{"debian-12"}, debian},
		{"Alpine only", []string{"alpine-v3.20"}, alpine},
		{"Debian and Alpine", []string{"debian-12", "alpine-v3.20"},
			[]string{feed.ShardKEV, feed.ShardEPSSDebian, feed.ShardSeverityDebian, feed.ShardEPSSAlpine, feed.ShardSeverityAlpine}},
		{"Debian and npm", []string{"debian-12", "npm"}, general},
		{"Ubuntu counts as no distro", []string{"ubuntu-24.04-lts"}, general},
		{"no record, KEV", nil, []string{feed.ShardKEV}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			env := setup(t)
			for i, sh := range r.shards {
				addRecordIn(t, env, sh, fmt.Sprintf("REC-%d", i), cve)
			}
			setAllFacts(t, env, cve)
			run(t, env)
			for _, sh := range allSignalShards() {
				want := slices.Contains(r.want, sh)
				if got := shardIDs(t, env, sh)[cve]; got != want {
					t.Errorf("shard %s holds the CVE = %v, want %v", sh, got, want)
				}
			}
			// The legacy shard keeps one whole row per CVE, as before.
			if s := signalOf(t, env, cve); s == nil || s.KEV == nil || s.EPSS != 0.5 || s.Severity.Level != feed.SeverityHigh {
				t.Errorf("legacy signal = %+v, want the whole signal", s)
			}
		})
	}
}

func TestACVEThatGainsANonDistroRecordMovesToTheGeneralShards(t *testing.T) {
	const cve = "CVE-2026-0001"
	env := setup(t)
	addRecordIn(t, env, "debian-12", "DSA-1", cve)
	// EPSS only, so each run changes one pair of shards and nothing else.
	if err := env.Store.ReplaceEPSS([]store.EPSSRow{{CVE: cve, EPSS: 0.5, Percentile: 0.9}}); err != nil {
		t.Fatal(err)
	}
	run(t, env)
	if !shardIDs(t, env, feed.ShardEPSSDebian)[cve] || shardIDs(t, env, feed.ShardEPSS)[cve] {
		t.Fatal("a CVE that only a Debian record names is not in epss-debian alone")
	}
	addRecordIn(t, env, "npm", "GHSA-1", cve)
	stats := run(t, env)
	if stats.Puts != 1 || stats.Deletes != 1 {
		t.Fatalf("stats = %+v, want one put in epss and one delete in epss-debian", stats)
	}
	if !shardIDs(t, env, feed.ShardEPSS)[cve] {
		t.Error("epss lacks the CVE that an npm record now names")
	}
	if shardIDs(t, env, feed.ShardEPSSDebian)[cve] {
		t.Error("epss-debian kept the CVE that an npm record now names")
	}
	// The change log of the second run holds the put and the delete, so the
	// engine sees the move.
	changes := map[string]string{}
	for _, sh := range []string{feed.ShardEPSS, feed.ShardEPSSDebian} {
		if err := env.Store.Changes(sh, env.Seq-1, env.Seq, func(e feed.Entry) error {
			changes[sh] = e.Op
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if changes[feed.ShardEPSS] != feed.OpPut || changes[feed.ShardEPSSDebian] != feed.OpDel {
		t.Errorf("changes of the second run = %v, want a put in epss and a del in epss-debian", changes)
	}
}
