package edb

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

func partPut(cve string, s feed.Signal) feed.Entry {
	s.CVE = cve
	return feed.Entry{Op: feed.OpPut, ID: cve, Signal: &s}
}

func TestTheSignalPartsJoinIntoOneSignal(t *testing.T) {
	const cve = "CVE-2025-0001"
	kev := &feed.KEVInfo{DateAdded: "2025-01-01"}
	high := feed.Severity{Level: feed.SeverityHigh, Source: "nvd"}
	unknown := feed.Severity{Level: feed.SeverityUnknown}

	type step struct {
		shard string
		e     feed.Entry
	}
	cases := []struct {
		name  string
		steps []step
		want  feed.Signal
	}{
		{"kev only", []step{{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev})}},
			feed.Signal{CVE: cve, Severity: unknown, KEV: kev}},
		{"epss only", []step{{feed.ShardEPSS, partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9})}},
			feed.Signal{CVE: cve, Severity: unknown, EPSS: 0.5, Percentile: 0.9}},
		{"severity only", []step{{feed.ShardSeverity, partPut(cve, feed.Signal{Severity: high})}},
			feed.Signal{CVE: cve, Severity: high}},
		{"all three", []step{
			{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev, AppleExploited: true})},
			{feed.ShardEPSS, partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9})},
			{feed.ShardSeverity, partPut(cve, feed.Signal{Severity: high})},
		}, feed.Signal{CVE: cve, Severity: high, KEV: kev, AppleExploited: true, EPSS: 0.5, Percentile: 0.9}},
		{"a kev entry that also carries a severity drops the severity", []step{
			{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev, Severity: high, EPSS: 0.7})},
		}, feed.Signal{CVE: cve, Severity: unknown, KEV: kev}},
		{"a severity put with no level stores no part", []step{
			{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev})},
			{feed.ShardSeverity, partPut(cve, feed.Signal{})},
		}, feed.Signal{CVE: cve, Severity: unknown, KEV: kev}},
		{"a put that lost its data removes the old part", []step{
			{feed.ShardEPSS, partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9})},
			{feed.ShardEPSS, partPut(cve, feed.Signal{})},
			{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev})},
		}, feed.Signal{CVE: cve, Severity: unknown, KEV: kev}},
		{"a del of the epss part keeps the other parts", []step{
			{feed.ShardKEV, partPut(cve, feed.Signal{KEV: kev})},
			{feed.ShardEPSS, partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9})},
			{feed.ShardEPSS, del(cve)},
		}, feed.Signal{CVE: cve, Severity: unknown, KEV: kev}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := openTemp(t)
			for i, s := range c.steps {
				apply(t, d, s.shard, false, int64(i+1), s.e)
			}
			got, err := d.Signals([]string{cve})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got[cve], c.want) {
				t.Errorf("joined signal = %+v, want %+v", got[cve], c.want)
			}
		})
	}
}

func TestAPartDelReportsItsCVEAndLeavesNoSignal(t *testing.T) {
	d := openTemp(t)
	apply(t, d, feed.ShardEPSS, false, 1, partPut("CVE-1", feed.Signal{EPSS: 0.1}))
	ch := apply(t, d, feed.ShardEPSS, false, 2, del("CVE-1"))
	if !ch.CVEs["CVE-1"] {
		t.Errorf("a part del must report its CVE: %+v", ch)
	}
	if got, _ := d.Signals([]string{"CVE-1"}); len(got) != 0 {
		t.Errorf("a CVE with no part must have no signal: %+v", got)
	}
}

func TestASnapshotOfOneSignalShardKeepsTheOthers(t *testing.T) {
	d := openTemp(t)
	kev := &feed.KEVInfo{DateAdded: "2025-01-01"}
	apply(t, d, feed.ShardKEV, true, 1,
		partPut("CVE-1", feed.Signal{KEV: kev}), partPut("CVE-2", feed.Signal{KEV: kev}))
	apply(t, d, feed.ShardEPSS, true, 1, partPut("CVE-1", feed.Signal{EPSS: 0.5}))
	apply(t, d, feed.ShardSeverity, true, 1, partPut("CVE-2", feed.Signal{Severity: feed.Severity{Level: feed.SeverityHigh}}))

	// The new kev snapshot names CVE-3 only: CVE-1 and CVE-2 lose their kev
	// part and report as changed, and their epss and severity parts stay.
	ch := apply(t, d, feed.ShardKEV, true, 2, partPut("CVE-3", feed.Signal{KEV: kev}))
	for _, cve := range []string{"CVE-1", "CVE-2", "CVE-3"} {
		if !ch.CVEs[cve] {
			t.Errorf("%s must be in Changes.CVEs: %+v", cve, ch.CVEs)
		}
	}
	got, err := d.Signals([]string{"CVE-1", "CVE-2", "CVE-3"})
	if err != nil {
		t.Fatal(err)
	}
	if s := got["CVE-1"]; s.KEV != nil || s.EPSS != 0.5 {
		t.Errorf("CVE-1 = %+v, want its epss kept and no kev", s)
	}
	if s := got["CVE-2"]; s.KEV != nil || s.Severity.Level != feed.SeverityHigh {
		t.Errorf("CVE-2 = %+v, want its severity kept and no kev", s)
	}
	if s := got["CVE-3"]; s.KEV == nil {
		t.Errorf("CVE-3 = %+v, want its kev", s)
	}
}

// The file is a copy of the golden signals shard as it was before the split,
// because the golden file goes away when the engine stops asking for it.
func TestAJoinedSignalEqualsTheLegacySignal(t *testing.T) {
	f, err := os.Open("testdata/legacy-signals.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var legacy []feed.Signal
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e feed.Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		legacy = append(legacy, *e.Signal)
	}
	if err := sc.Err(); err != nil || len(legacy) == 0 {
		t.Fatalf("legacy lines: %d, %v", len(legacy), err)
	}

	d := openTemp(t)
	for _, shard := range feed.SignalShards {
		var es []feed.Entry
		for _, s := range legacy {
			if part, ok := feed.SignalPart(shard, s); ok {
				es = append(es, partPut(s.CVE, part))
			}
		}
		apply(t, d, shard, true, 1, es...)
	}
	var cves []string
	for _, s := range legacy {
		cves = append(cves, s.CVE)
	}
	got, err := d.Signals(cves)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range legacy {
		if !reflect.DeepEqual(got[want.CVE], want) {
			t.Errorf("%s: joined = %+v, legacy = %+v", want.CVE, got[want.CVE], want)
		}
	}
}

// A distro signal shard holds the fields of its base (R524), so its part
// joins with the parts of the other shards as the base part would, and a
// field of another shard in it is dropped as it is in the base.
func TestADistroSignalShardJoinsLikeItsBase(t *testing.T) {
	const cve = "CVE-2025-0001"
	kev := &feed.KEVInfo{DateAdded: "2025-01-01"}
	high := feed.Severity{Level: feed.SeverityHigh, Source: "nvd"}
	d := openTemp(t)
	apply(t, d, feed.ShardKEV, false, 1, partPut(cve, feed.Signal{KEV: kev}))
	ch := apply(t, d, feed.ShardEPSSDebian, false, 1, partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9, Severity: high}))
	if !ch.CVEs[cve] {
		t.Errorf("a put in a distro signal shard must report its CVE: %+v", ch)
	}
	apply(t, d, feed.ShardSeverityAlpine, false, 1, partPut(cve, feed.Signal{Severity: high, KEV: &feed.KEVInfo{DateAdded: "1999-01-01"}}))
	got, err := d.Signals([]string{cve})
	if err != nil {
		t.Fatal(err)
	}
	want := feed.Signal{CVE: cve, Severity: high, KEV: kev, EPSS: 0.5, Percentile: 0.9}
	if !reflect.DeepEqual(got[cve], want) {
		t.Errorf("joined signal = %+v, want %+v", got[cve], want)
	}
}

// On the first split publish one sync deletes a CVE from epss and puts it in
// epss-debian, and the two shards may be applied in either order (review
// focus 2). Each step reports the CVE, so its matches are built again, and
// the score is there after both.
func TestACVEThatMovesFromEPSSToEPSSDebianKeepsItsScore(t *testing.T) {
	const cve = "CVE-2025-0001"
	moved := partPut(cve, feed.Signal{EPSS: 0.5, Percentile: 0.9})
	type step struct {
		shard string
		e     feed.Entry
	}
	orders := map[string][]step{
		"the del first": {{feed.ShardEPSS, del(cve)}, {feed.ShardEPSSDebian, moved}},
		"the put first": {{feed.ShardEPSSDebian, moved}, {feed.ShardEPSS, del(cve)}},
	}
	for name, steps := range orders {
		t.Run(name, func(t *testing.T) {
			d := openTemp(t)
			apply(t, d, feed.ShardEPSS, true, 1, moved)
			for _, s := range steps {
				if ch := apply(t, d, s.shard, false, 2, s.e); !ch.CVEs[cve] {
					t.Errorf("%s %s must report its CVE: %+v", s.shard, s.e.Op, ch)
				}
			}
			got, err := d.Signals([]string{cve})
			if err != nil {
				t.Fatal(err)
			}
			if s := got[cve]; s.EPSS != 0.5 || s.Percentile != 0.9 {
				t.Errorf("joined signal = %+v, want EPSS 0.5 and percentile 0.9", s)
			}
		})
	}
}

// A snapshot clears only the rows of its own shard: the epss rows of other
// CVEs, and of the same CVE, stay.
func TestASnapshotOfEPSSDebianLeavesTheEPSSRows(t *testing.T) {
	d := openTemp(t)
	apply(t, d, feed.ShardEPSS, true, 1,
		partPut("CVE-1", feed.Signal{EPSS: 0.1}), partPut("CVE-2", feed.Signal{EPSS: 0.2}))
	apply(t, d, feed.ShardEPSSDebian, true, 1,
		partPut("CVE-2", feed.Signal{EPSS: 0.2}), partPut("CVE-3", feed.Signal{EPSS: 0.3}))

	// The new epss-debian snapshot names CVE-4 only.
	ch := apply(t, d, feed.ShardEPSSDebian, true, 2, partPut("CVE-4", feed.Signal{EPSS: 0.4}))
	for _, cve := range []string{"CVE-2", "CVE-3", "CVE-4"} {
		if !ch.CVEs[cve] {
			t.Errorf("%s must be in Changes.CVEs: %+v", cve, ch.CVEs)
		}
	}
	got, err := d.Signals([]string{"CVE-1", "CVE-2", "CVE-3", "CVE-4"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"CVE-1": 0.1, "CVE-2": 0.2, "CVE-4": 0.4}
	for cve, epss := range want {
		if got[cve].EPSS != epss {
			t.Errorf("%s EPSS = %v, want %v", cve, got[cve].EPSS, epss)
		}
	}
	if s, ok := got["CVE-3"]; ok {
		t.Errorf("CVE-3 = %+v, want no signal after the snapshot left it out", s)
	}
}

// A distro signal shard stops syncing when the Mac has no image of that
// distro any more, and its rows stay until a prune that saw every image. So
// when a general shard and a distro shard both hold a part of one CVE, the
// general part, which every sync keeps current, wins.
func TestAGeneralSignalPartWinsOverAFrozenDistroPart(t *testing.T) {
	const cve = "CVE-2025-0001"
	high := feed.Severity{Level: feed.SeverityHigh, Source: "nvd"}
	low := feed.Severity{Level: feed.SeverityLow, Source: "nvd"}
	d := openTemp(t)
	apply(t, d, feed.ShardEPSS, true, 1, partPut(cve, feed.Signal{EPSS: 0.7, Percentile: 0.95}))
	apply(t, d, feed.ShardEPSSDebian, true, 1, partPut(cve, feed.Signal{EPSS: 0.2, Percentile: 0.5}))
	apply(t, d, feed.ShardSeverity, true, 1, partPut(cve, feed.Signal{Severity: high}))
	apply(t, d, feed.ShardSeverityAlpine, true, 1, partPut(cve, feed.Signal{Severity: low}))
	got, err := d.Signals([]string{cve})
	if err != nil {
		t.Fatal(err)
	}
	want := feed.Signal{CVE: cve, Severity: high, EPSS: 0.7, Percentile: 0.95}
	if !reflect.DeepEqual(got[cve], want) {
		t.Errorf("joined signal = %+v, want %+v", got[cve], want)
	}
}

// A distro shard that no longer syncs keeps its rows for up to 30 days. When
// two distro shards hold a part of one CVE, the one whose shard changed last is
// current, whatever the order of the shard names.
func TestTheNewerDistroSignalPartWinsOverTheOlderOne(t *testing.T) {
	const cve = "CVE-2025-0001"
	high := feed.Severity{Level: feed.SeverityHigh, Source: "nvd"}
	low := feed.Severity{Level: feed.SeverityLow, Source: "nvd"}
	cases := []struct {
		name              string
		debianSeq, alpSeq int64
		wantEPSS          float64
		wantSeverity      feed.Severity
	}{
		{"alpine is newer", 1, 2, 0.2, low},
		{"debian is newer", 2, 1, 0.7, high},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := openTemp(t)
			apply(t, d, feed.ShardEPSSDebian, true, c.debianSeq, partPut(cve, feed.Signal{EPSS: 0.7, Percentile: 0.95}))
			apply(t, d, feed.ShardSeverityDebian, true, c.debianSeq, partPut(cve, feed.Signal{Severity: high}))
			apply(t, d, feed.ShardEPSSAlpine, true, c.alpSeq, partPut(cve, feed.Signal{EPSS: 0.2, Percentile: 0.5}))
			apply(t, d, feed.ShardSeverityAlpine, true, c.alpSeq, partPut(cve, feed.Signal{Severity: low}))
			got, err := d.Signals([]string{cve})
			if err != nil {
				t.Fatal(err)
			}
			if got[cve].EPSS != c.wantEPSS || got[cve].Severity != c.wantSeverity {
				t.Errorf("joined signal = %+v, want EPSS %v and severity %+v", got[cve], c.wantEPSS, c.wantSeverity)
			}
		})
	}
}
