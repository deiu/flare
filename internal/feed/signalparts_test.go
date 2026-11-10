package feed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func kevInfo() *KEVInfo {
	return &KEVInfo{DateAdded: "2025-01-02", RequiredAction: "Patch", Ransomware: true}
}

func fullSignal() Signal {
	return Signal{
		CVE:             "CVE-2025-0001",
		Severity:        Severity{Level: "high", Vector: "CVSS:3.1/AV:N", Source: "cna"},
		KEV:             kevInfo(),
		AppleExploited:  true,
		GoogleExploited: true,
		EPSS:            0.5,
		Percentile:      0.9,
	}
}

// partShards are the three base shards and one distro shard of each other
// base. A distro shard takes the fields of its base (R524), so partBase maps
// each to the shard whose fields it holds.
var (
	partShards = []string{ShardKEV, ShardEPSS, ShardSeverity, ShardEPSSDebian, ShardSeverityAlpine}
	partBase   = map[string]string{
		ShardKEV: ShardKEV, ShardEPSS: ShardEPSS, ShardSeverity: ShardSeverity,
		ShardEPSSDebian: ShardEPSS, ShardSeverityAlpine: ShardSeverity,
	}
)

func TestEachSignalShardTakesOnlyItsFields(t *testing.T) {
	const cve = "CVE-2025-0002"
	high := Severity{Level: "high", Source: "nvd"}
	tests := []struct {
		name string
		in   Signal
		want map[string]Signal
	}{
		{
			name: "a full signal goes into all three shards",
			in:   fullSignal(),
			want: map[string]Signal{
				ShardKEV:      {CVE: "CVE-2025-0001", KEV: kevInfo(), AppleExploited: true, GoogleExploited: true},
				ShardEPSS:     {CVE: "CVE-2025-0001", EPSS: 0.5, Percentile: 0.9},
				ShardSeverity: {CVE: "CVE-2025-0001", Severity: Severity{Level: "high", Vector: "CVSS:3.1/AV:N", Source: "cna"}},
			},
		},
		{
			name: "only KEV",
			in:   Signal{CVE: cve, KEV: kevInfo()},
			want: map[string]Signal{ShardKEV: {CVE: cve, KEV: kevInfo()}},
		},
		{
			name: "only an Apple note",
			in:   Signal{CVE: cve, AppleExploited: true},
			want: map[string]Signal{ShardKEV: {CVE: cve, AppleExploited: true}},
		},
		{
			name: "only a Google note",
			in:   Signal{CVE: cve, GoogleExploited: true},
			want: map[string]Signal{ShardKEV: {CVE: cve, GoogleExploited: true}},
		},
		{
			name: "only EPSS",
			in:   Signal{CVE: cve, EPSS: 0.1},
			want: map[string]Signal{ShardEPSS: {CVE: cve, EPSS: 0.1}},
		},
		{
			name: "only a percentile",
			in:   Signal{CVE: cve, Percentile: 0.2},
			want: map[string]Signal{ShardEPSS: {CVE: cve, Percentile: 0.2}},
		},
		{
			name: "only a known severity",
			in:   Signal{CVE: cve, Severity: high},
			want: map[string]Signal{ShardSeverity: {CVE: cve, Severity: high}},
		},
		{
			name: "an unknown severity is no data",
			in:   Signal{CVE: cve, Severity: Severity{Level: SeverityUnknown}},
			want: map[string]Signal{},
		},
		{
			name: "an empty level is no data",
			in:   Signal{CVE: cve},
			want: map[string]Signal{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, shard := range partShards {
				got, ok := SignalPart(shard, tt.in)
				want, wantOK := tt.want[partBase[shard]]
				if ok != wantOK {
					t.Fatalf("%s: ok = %v, want %v", shard, ok, wantOK)
				}
				if ok && !reflect.DeepEqual(got, want) {
					t.Errorf("%s: part = %+v, want %+v", shard, got, want)
				}
			}
		})
	}
}

func TestAnUnknownShardHasNoPartAndChangesNothing(t *testing.T) {
	s := fullSignal()
	if _, ok := SignalPart(ShardSignals, s); ok {
		t.Error("the legacy shard must not be a part shard")
	}
	if _, ok := SignalPart("nope", s); ok {
		t.Error("an unknown shard must have no part")
	}
	dst := Signal{CVE: "CVE-2025-0001"}
	MergeSignalPart(&dst, "nope", s)
	if !reflect.DeepEqual(dst, Signal{CVE: "CVE-2025-0001"}) {
		t.Errorf("an unknown shard changed the signal: %+v", dst)
	}
}

func TestMergeIgnoresFieldsOfAnotherShard(t *testing.T) {
	// A bad feed puts every field into each shard; only the fields of that
	// shard may reach the joined signal. The part of the base shard is the
	// want, so a distro shard must merge as its base does.
	for _, shard := range partShards {
		t.Run(shard, func(t *testing.T) {
			full := fullSignal()
			want, ok := SignalPart(partBase[shard], full)
			if !ok {
				t.Fatal("the full signal has no part")
			}
			dst := Signal{CVE: full.CVE}
			MergeSignalPart(&dst, shard, full)
			if !reflect.DeepEqual(dst, want) {
				t.Errorf("got %+v, want %+v", dst, want)
			}
		})
	}
}

func TestTheThreePartsMergeBackIntoTheSignal(t *testing.T) {
	s := fullSignal()
	got := Signal{CVE: s.CVE}
	for _, shard := range SignalShards {
		part, ok := SignalPart(shard, s)
		if !ok {
			t.Fatalf("%s: no part", shard)
		}
		MergeSignalPart(&got, shard, part)
	}
	if !reflect.DeepEqual(got, s) {
		t.Errorf("got %+v, want %+v", got, s)
	}
}

// The golden file is the contract with the engine: the exact JSON of each
// part of two fixed signals, each line prefixed with its shard and a tab.
// Run with -update to write it.
func TestSignalPartLinesMatchTheGoldenFile(t *testing.T) {
	signals := []Signal{
		fullSignal(),
		{CVE: "CVE-2025-0003", Severity: Severity{Level: "critical", Source: "nvd"}, EPSS: 0.02, GoogleExploited: true},
	}
	var b strings.Builder
	for _, s := range signals {
		for _, shard := range SignalShards {
			part, ok := SignalPart(shard, s)
			if !ok {
				continue
			}
			line, err := json.Marshal(Entry{Op: OpPut, ID: s.CVE, Signal: &part})
			if err != nil {
				t.Fatal(err)
			}
			b.WriteString(shard + "\t" + string(line) + "\n")
		}
	}
	path := filepath.Join("testdata", "signal-parts.jsonl")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("part lines differ from %s:\n%s", path, b.String())
	}
}

func TestALegacySignalKeepsItsBytes(t *testing.T) {
	b, err := json.Marshal(Signal{CVE: "CVE-2025-0004", Severity: Severity{Level: SeverityUnknown}})
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"cve":"CVE-2025-0004","severity":{"level":"unknown"}}`
	if string(b) != want {
		t.Errorf("got %s, want %s", b, want)
	}
}
