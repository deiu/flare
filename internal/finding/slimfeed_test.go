package finding

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/osvjson"
	"github.com/deiu/flare/internal/version"
)

// The inputs of the proof: the frozen test feed and the sample of real OSV
// records (R526).
const (
	proofGoldenDir = "../../testdata/golden/feed/seq1"
	proofSampleDir = "../../testdata/golden/pipeline/sample"
)

// proofSampleBases are the sample files, by ecosystem base.
var proofSampleBases = []string{"Debian", "Alpine", "npm", "PyPI", "Go"}

// proofRecord is one record of the proof with the shard it is stored in.
type proofRecord struct {
	shard string
	rec   feed.Record
}

// proofPart is one signal part with the base shard whose fields it holds.
type proofPart struct {
	base string
	part feed.Signal
}

// proofInputs are the records and signal parts that both forms are built
// from, and what the guards need to know about them.
type proofInputs struct {
	records []proofRecord
	parts   []proofPart
	// sampleIDs are the record IDs of each sample file.
	sampleIDs map[string]map[string]bool
	// variants are the components at another spelling of a listed version,
	// as "<ecosystem>|<name>|<version>".
	variants []string
}

// proofHandMade are the shapes that Slim changes and the sample lacks (B2
// and B3 of design 5, R528 and R529): a malicious record with two entries,
// which must not take the compact form; a listed version inside an
// inverted pair, which only the list proves today; a listed version that
// the compare of its ecosystem cannot read; and listed versions that an
// installed version spells otherwise, which must still match when a range
// covers them. Each is converted with ConvertFull, as the sample is.
var proofHandMade = []struct {
	base string
	vuln osvjson.Vuln
}{
	{"npm", osvjson.Vuln{ID: "MAL-2099-0001", Summary: "Malicious code in proof-mal-one (npm)", Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "npm", Name: "proof-mal-one"},
			Ranges: []osvjson.Range{{Type: "SEMVER", Events: []osvjson.Event{{Introduced: "0"}}}}, Versions: []string{"1.0.0", "1.0.1"}},
		{Package: osvjson.Package{Ecosystem: "npm", Name: "proof-mal-two"},
			Ranges: []osvjson.Range{{Type: "SEMVER", Events: []osvjson.Event{{Introduced: "0"}}}}, Versions: []string{"2.0.0"}},
	}}},
	{"npm", osvjson.Vuln{ID: "GHSA-proof-inve-rted", Aliases: []string{"CVE-2099-0101"}, Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "npm", Name: "proof-inverted"},
			Ranges:   []osvjson.Range{{Type: "SEMVER", Events: []osvjson.Event{{Introduced: "2.0.0"}, {Fixed: "1.0.0"}}}},
			Versions: []string{"1.5.0"}},
	}}},
	{"PyPI", osvjson.Vuln{ID: "PYSEC-2099-1", Aliases: []string{"CVE-2099-0102"}, Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "PyPI", Name: "proof-unreadable"},
			Ranges:   []osvjson.Range{{Type: "ECOSYSTEM", Events: []osvjson.Event{{Introduced: "0"}, {Fixed: "2.0"}}}},
			Versions: []string{"1.5", "1.5-not!"}},
	}}},
	{"PyPI", osvjson.Vuln{ID: "PYSEC-2099-2", Aliases: []string{"CVE-2099-0103"}, Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "PyPI", Name: "proof-variant"},
			Ranges:   []osvjson.Range{{Type: "ECOSYSTEM", Events: []osvjson.Event{{Introduced: "0"}, {Fixed: "2.0"}}}},
			Versions: []string{"1.0", "3.0"}},
	}}},
	{"npm", osvjson.Vuln{ID: "GHSA-proof-vari-ant1", Aliases: []string{"CVE-2099-0104"}, Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "npm", Name: "proof-variant"},
			Ranges:   []osvjson.Range{{Type: "SEMVER", Events: []osvjson.Event{{Introduced: "0"}, {Fixed: "2.0.0"}}}},
			Versions: []string{"1.2.3", "3.0.0"}},
	}}},
	{"Debian", osvjson.Vuln{ID: "DSA-9999-1", Aliases: []string{"CVE-2099-0105"}, Affected: []osvjson.Affected{
		{Package: osvjson.Package{Ecosystem: "Debian:12", Name: "proof-variant"},
			Ranges:   []osvjson.Range{{Type: "ECOSYSTEM", Events: []osvjson.Event{{Introduced: "0"}, {Fixed: "1.5-1"}}}},
			Versions: []string{"1.2-3", "2.0-1"}},
	}}},
}

// proofVariant returns another spelling of a listed version that the
// compare of the ecosystem reads as equal, or "" for an ecosystem with none
// here: PyPI 1.0 is 1.0.0, npm 1.2.3 is v1.2.3, and Debian 1.2-3 is 0:1.2-3.
func proofVariant(ecosystem, v string) string {
	switch b, _, _ := strings.Cut(ecosystem, ":"); b {
	case "PyPI":
		return v + ".0"
	case "npm":
		return "v" + v
	case "Debian":
		return "0:" + v
	}
	return ""
}

// readJSONLines calls fn with each line of a JSON lines file.
func readJSONLines(t *testing.T, path string, fn func([]byte)) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	// A sample record with a long versions list is one long line.
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if line := bytes.TrimSpace(sc.Bytes()); len(line) > 0 {
			fn(line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
}

// readProofInputs reads every vuln and signal entry of the golden feed and
// converts every sample record with ConvertFull, the form before Slim.
func readProofInputs(t *testing.T) proofInputs {
	t.Helper()
	in := proofInputs{sampleIDs: map[string]map[string]bool{}}
	files, err := filepath.Glob(filepath.Join(proofGoldenDir, "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden feed files in %s: %v", proofGoldenDir, err)
	}
	for _, path := range files {
		shard := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		readJSONLines(t, path, func(line []byte) {
			var e feed.Entry
			if err := json.Unmarshal(line, &e); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			switch {
			case e.Vuln != nil:
				in.records = append(in.records, proofRecord{shard, *e.Vuln})
			case e.Signal != nil && feed.SignalBase(shard) != "":
				in.parts = append(in.parts, proofPart{feed.SignalBase(shard), *e.Signal})
			}
		})
	}
	for _, base := range proofSampleBases {
		in.sampleIDs[base] = map[string]bool{}
		readJSONLines(t, filepath.Join(proofSampleDir, base+".jsonl"), func(line []byte) {
			v, err := osvjson.Parse(line)
			if err != nil {
				t.Fatalf("sample %s: %v", base, err)
			}
			recs, _ := osvjson.ConvertFull(v, base)
			for _, shard := range slices.Sorted(maps.Keys(recs)) {
				in.records = append(in.records, proofRecord{shard, recs[shard]})
				in.sampleIDs[base][v.ID] = true
			}
		})
	}
	for _, h := range proofHandMade {
		h.vuln.Modified = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
		recs, _ := osvjson.ConvertFull(h.vuln, h.base)
		for _, shard := range slices.Sorted(maps.Keys(recs)) {
			in.records = append(in.records, proofRecord{shard, recs[shard]})
		}
		for _, a := range h.vuln.Affected {
			if !strings.HasPrefix(a.Package.Name, "proof-variant") {
				continue
			}
			for _, v := range a.Versions {
				if w := proofVariant(a.Package.Ecosystem, v); w != "" {
					in.variants = append(in.variants, a.Package.Ecosystem+"|"+a.Package.Name+"|"+w)
				}
			}
		}
	}
	return in
}

// proofCVEs returns the CVEs of a record as the pipeline counts them
// (store.cveIDs): the record ID and the aliases that are CVE IDs.
func proofCVEs(rec feed.Record) []string {
	var out []string
	for _, id := range append([]string{rec.ID}, rec.Aliases...) {
		if strings.HasPrefix(id, "CVE-") {
			out = append(out, id)
		}
	}
	return out
}

// fakeParts makes an EPSS and a severity part for each CVE that a record
// names and the golden signal files hold no part of that base for. The
// values come from a hash of the CVE, so they differ between CVEs: a part
// that the slim form loses or puts in the wrong shard changes the EPSS, the
// severity and often the tier of a finding.
func fakeParts(in proofInputs) []proofPart {
	have := map[string]bool{}
	for _, p := range in.parts {
		have[p.base+"|"+p.part.CVE] = true
	}
	levels := []string{feed.SeverityLow, feed.SeverityMedium, feed.SeverityHigh, feed.SeverityCritical}
	cves := map[string]bool{}
	for _, r := range in.records {
		for _, c := range proofCVEs(r.rec) {
			cves[c] = true
		}
	}
	var out []proofPart
	for _, cve := range slices.Sorted(maps.Keys(cves)) {
		h := sha256.Sum256([]byte(cve))
		if !have[feed.ShardEPSS+"|"+cve] {
			out = append(out, proofPart{feed.ShardEPSS, feed.Signal{
				CVE:        cve,
				EPSS:       float64(int(h[0])+1) / 257,
				Percentile: float64(int(h[1])+1) / 257,
			}})
		}
		if !have[feed.ShardSeverity+"|"+cve] {
			out = append(out, proofPart{feed.ShardSeverity, feed.Signal{
				CVE:      cve,
				Severity: feed.Severity{Level: levels[int(h[2])%len(levels)], Source: "proof"},
			}})
		}
	}
	return out
}

// proofShards are the entries of each shard of one form of the feed.
type proofShards map[string][]feed.Entry

// put adds one put entry and fails on a second entry with the same ID in a
// shard, because a snapshot keeps only one of them and the proof would
// compare less than it reads.
func (s proofShards) put(t *testing.T, shard string, e feed.Entry) {
	t.Helper()
	for _, old := range s[shard] {
		if old.ID == e.ID {
			t.Fatalf("shard %s gets %s twice", shard, e.ID)
		}
	}
	s[shard] = append(s[shard], e)
}

// buildForms makes the full form and the slim form of the feed. The full
// form keeps each record as it is and puts each signal part into its base
// shard. The slim form passes each record through osvjson.Slim, keeps kev,
// and puts each epss and severity part into the shards of its homes
// (feed.SignalHomes of the shards whose records name the CVE, R524); a CVE
// that no record names gets no epss or severity part.
func buildForms(t *testing.T, in proofInputs) (full, slim proofShards) {
	t.Helper()
	full, slim = proofShards{}, proofShards{}
	cveShards := map[string][]string{}
	for _, r := range in.records {
		full.put(t, r.shard, feed.Entry{Op: feed.OpPut, ID: r.rec.ID, Vuln: &r.rec})
		s := osvjson.Slim(r.rec)
		slim.put(t, r.shard, feed.Entry{Op: feed.OpPut, ID: s.ID, Vuln: &s})
		for _, c := range proofCVEs(s) {
			if !slices.Contains(cveShards[c], r.shard) {
				cveShards[c] = append(cveShards[c], r.shard)
			}
		}
	}
	for _, p := range append(slices.Clone(in.parts), fakeParts(in)...) {
		part := p.part
		full.put(t, p.base, feed.Entry{Op: feed.OpPut, ID: part.CVE, Signal: &part})
		if p.base == feed.ShardKEV {
			slim.put(t, feed.ShardKEV, feed.Entry{Op: feed.OpPut, ID: part.CVE, Signal: &part})
			continue
		}
		for _, home := range feed.SignalHomes(cveShards[part.CVE]) {
			slim.put(t, feed.SignalShard(p.base, home), feed.Entry{Op: feed.OpPut, ID: part.CVE, Signal: &part})
		}
	}
	return full, slim
}

// openProofDB applies each shard that keep allows as one snapshot at seq 1.
func openProofDB(t *testing.T, name string, shards proofShards, keep func(string) bool) *edb.DB {
	t.Helper()
	db, err := edb.Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, shard := range slices.Sorted(maps.Keys(shards)) {
		if !keep(shard) {
			continue
		}
		_, err := db.ApplyShard(shard, true, 1, func(fn func(feed.Entry) error) error {
			for _, e := range shards[shard] {
				if err := fn(e); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("apply %s to %s: %v", shard, name, err)
		}
	}
	return db
}

// proofComponents returns one component for each version that an entry of a
// full record names: each version of its versions list and each event
// version other than 0, and one for each variant spelling of the hand-made
// records. A Debian or Alpine package sits in an image, every
// other one in a lock file. versionsOnly holds the "<ecosystem>|<name>|<version>"
// of the components whose version no event of any entry of that package
// names, only a versions list.
func proofComponents(in proofInputs) (comps []inventory.Component, versionsOnly map[string]bool) {
	listed, evented := map[string]bool{}, map[string]bool{}
	for _, r := range in.records {
		for _, a := range r.rec.Affected {
			key := a.Ecosystem + "|" + a.Package + "|"
			for _, v := range a.Versions {
				listed[key+v] = true
			}
			for _, rg := range a.Ranges {
				for _, e := range rg.Events {
					for _, v := range []string{e.Introduced, e.Fixed, e.LastAffected, e.Limit} {
						if v != "" && v != "0" {
							evented[key+v] = true
						}
					}
				}
			}
		}
	}
	versionsOnly = map[string]bool{}
	all := maps.Clone(listed)
	maps.Copy(all, evented)
	for _, key := range in.variants {
		all[key] = true
	}
	for _, key := range slices.Sorted(maps.Keys(all)) {
		if listed[key] && !evented[key] {
			versionsOnly[key] = true
		}
		eco, rest, _ := strings.Cut(key, "|")
		name, version, _ := strings.Cut(rest, "|")
		c := inventory.Component{Ecosystem: eco, Name: name, Version: version}
		if feed.DistroOfShard(feed.ShardID(eco)) != "" {
			c.Kind = inventory.KindImagePackage
			c.Location = inventory.Location{
				ImageRef:    "proof/" + feed.ShardID(eco) + ":1",
				ImageDigest: "sha256:" + fmt.Sprintf("%x", sha256.Sum256([]byte(eco))),
			}
		} else {
			lock := "/proof/" + feed.ShardID(eco) + "/lockfile"
			c.Kind = inventory.KindPackage
			c.Location = inventory.Location{Path: lock, Repo: "/proof/" + feed.ShardID(eco)}
			c.Dep = &inventory.DepInfo{LockFile: lock}
		}
		comps = append(comps, c)
	}
	return comps, versionsOnly
}

// proofStoredMatch is the row of the engine's match cache, with the same
// fields and JSON names as storedMatch in internal/engine (engine.go), which
// this package cannot import: the engine imports finding.
type proofStoredMatch struct {
	Record     feed.Record   `json:"record"`
	Affected   feed.Affected `json:"affected"`
	Version    string        `json:"version"`
	Confidence string        `json:"confidence"`
	Reasons    []string      `json:"reasons"`
}

// throughMatchCache sends each match through JSON as the engine's match
// cache stores it, and puts the component back as the engine does on load.
// A scan builds most findings from cached matches, so a record that Slim
// shrinks must still give the same finding after this round trip.
func throughMatchCache(t *testing.T, ms []match.Match) []match.Match {
	t.Helper()
	out := make([]match.Match, 0, len(ms))
	for _, m := range ms {
		body, err := json.Marshal(proofStoredMatch{
			Record: m.Record, Affected: m.Affected, Version: m.Version, Confidence: m.Confidence, Reasons: m.Reasons,
		})
		if err != nil {
			t.Fatal(err)
		}
		var s proofStoredMatch
		if err := json.Unmarshal(body, &s); err != nil {
			t.Fatal(err)
		}
		out = append(out, match.Match{
			Component: m.Component, Record: s.Record, Affected: s.Affected,
			Version: s.Version, Confidence: s.Confidence, Reasons: s.Reasons,
		})
	}
	return out
}

// proofFindings runs what a scan runs after the inventory: the match
// (through the match cache), the signals of the matched records (as the
// engine's signalIDs asks for them) and the findings.
func proofFindings(t *testing.T, db *edb.DB, comps []inventory.Component, now time.Time) []Finding {
	t.Helper()
	ms, err := match.MatchAll(db, comps)
	if err != nil {
		t.Fatal(err)
	}
	ms = throughMatchCache(t, ms)
	ids := map[string]bool{}
	for _, m := range ms {
		ids[m.Record.ID] = true
		for _, a := range m.Record.Aliases {
			ids[a] = true
		}
	}
	sig, err := db.Signals(slices.Sorted(maps.Keys(ids)))
	if err != nil {
		t.Fatal(err)
	}
	return Build(ms, sig, now)
}

// proofShapes finds the shapes of proofHandMade in the inputs, wherever they
// come from, so that a guard fails when one leaves. invertedListed holds the
// components at a listed version inside an inverted pair.
type proofShapes struct {
	maliciousTwoEntries bool
	invertedListed      []string
	unreadableListed    bool
	// variantBases are the ecosystem bases that have a component at another
	// spelling of a listed version of its package that Slim drops (B2), so
	// only the range can find it in the slim form.
	variantBases map[string]bool
}

func findProofShapes(in proofInputs) proofShapes {
	sh := proofShapes{variantBases: map[string]bool{}}
	listed, slimListed := map[string][]string{}, map[string][]string{}
	for _, r := range in.records {
		// The expanded form, as the engine reads it: the compact form
		// (R529) keeps every entry, but its one entry has no action.
		for _, a := range feed.ExpandRecord(osvjson.Slim(r.rec)).Affected {
			slimListed[a.Ecosystem+"|"+a.Package] = append(slimListed[a.Ecosystem+"|"+a.Package], a.Versions...)
		}
		if r.rec.Kind == feed.KindMalicious && r.shard == "npm" && len(r.rec.Affected) >= 2 {
			sh.maliciousTwoEntries = true
		}
		for _, a := range r.rec.Affected {
			pkg := a.Ecosystem + "|" + a.Package
			listed[pkg] = append(listed[pkg], a.Versions...)
			for _, v := range a.Versions {
				if _, err := version.Compare(a.Ecosystem, v, v); err != nil {
					sh.unreadableListed = true
				}
			}
			for _, rg := range a.Ranges {
				for i := 0; i+1 < len(rg.Events); i++ {
					open, closer := rg.Events[i].Introduced, rg.Events[i+1]
					cv := closer.Fixed + closer.LastAffected + closer.Limit
					if open == "" || open == "0" || cv == "" {
						continue
					}
					if c, err := version.Compare(a.Ecosystem, cv, open); err != nil || c >= 0 {
						continue
					}
					for _, v := range a.Versions {
						lo, err1 := version.Compare(a.Ecosystem, v, cv)
						hi, err2 := version.Compare(a.Ecosystem, v, open)
						if err1 == nil && err2 == nil && lo >= 0 && hi < 0 {
							sh.invertedListed = append(sh.invertedListed, pkg+"|"+v)
						}
					}
				}
			}
		}
	}
	for _, key := range in.variants {
		eco, rest, _ := strings.Cut(key, "|")
		name, v, _ := strings.Cut(rest, "|")
		for _, l := range listed[eco+"|"+name] {
			if c, err := version.Compare(eco, v, l); err == nil && c == 0 && v != l && !slices.Contains(listed[eco+"|"+name], v) &&
				!slices.Contains(slimListed[eco+"|"+name], l) {
				b, _, _ := strings.Cut(eco, ":")
				sh.variantBases[b] = true
			}
		}
	}
	return sh
}

// requireSameFindings compares the whole finding JSON of both forms and, on
// a difference, names each finding that differs with its action, confidence
// and tier on each side.
func requireSameFindings(t *testing.T, full, slim []Finding) {
	t.Helper()
	a, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(slim)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		return
	}
	byKey := func(fs []Finding) map[string]Finding {
		m := map[string]Finding{}
		for _, f := range fs {
			m[f.Key] = f
		}
		return m
	}
	fm, sm := byKey(full), byKey(slim)
	keys := maps.Clone(fm)
	maps.Copy(keys, sm)
	brief := func(f Finding) string {
		return fmt.Sprintf("action=%s confidence=%s reasons=%v tier=%s severity=%s epss=%v",
			f.Action.Type, f.Confidence, f.Reasons, f.Tier, f.Severity.Level, f.EPSS)
	}
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		f, inFull := fm[k]
		s, inSlim := sm[k]
		switch {
		case !inSlim:
			lines = append(lines, fmt.Sprintf("only in the full form: %s (%s)", k, brief(f)))
		case !inFull:
			lines = append(lines, fmt.Sprintf("only in the slim form: %s (%s)", k, brief(s)))
		default:
			fj, _ := json.Marshal(f)
			sj, _ := json.Marshal(s)
			if !bytes.Equal(fj, sj) {
				lines = append(lines, fmt.Sprintf("differs: %s\n  full: %s\n  slim: %s\n  full JSON: %s\n  slim JSON: %s",
					k, brief(f), brief(s), fj, sj))
			}
		}
	}
	if len(lines) > 20 {
		lines = append(lines[:20], fmt.Sprintf("and %d more", len(lines)-20))
	}
	t.Fatalf("the slim feed gives other findings than the full feed (%d full, %d slim):\n%s",
		len(full), len(slim), strings.Join(lines, "\n"))
}

// TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed is the proof of B (design
// 5, R527): the golden feed and the sample give the same findings, keys,
// confidence, reasons, tiers and actions in the full form and in the form
// that osvjson.Slim and the split signal shards ship, on a Mac with Debian
// and Alpine images and on a Mac with none.
func TestTheSlimFeedGivesTheSameFindingsAsTheFullFeed(t *testing.T) {
	in := readProofInputs(t)
	full, slim := buildForms(t, in)
	comps, versionsOnly := proofComponents(in)
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	all := func(string) bool { return true }
	fullDB := openProofDB(t, "full.db", full, all)

	t.Run("a Mac with Debian and Alpine images", func(t *testing.T) {
		slimDB := openProofDB(t, "slim.db", slim, all)
		fullFs := proofFindings(t, fullDB, comps, now)
		requireSameFindings(t, fullFs, proofFindings(t, slimDB, comps, now))

		// Guards against an empty proof: the sample of each ecosystem
		// gives findings, and so do a malicious record and a version that
		// only a versions list names.
		perBase := map[string]int{}
		malicious, listedOnly := 0, 0
		for _, f := range fullFs {
			for base, ids := range in.sampleIDs {
				if ids[f.RecordID] {
					perBase[base]++
				}
			}
			if f.Kind == feed.KindMalicious {
				malicious++
			}
			if versionsOnly[f.Component.Ecosystem+"|"+f.Component.Name+"|"+f.Component.Version] {
				listedOnly++
			}
		}
		for _, base := range proofSampleBases {
			if perBase[base] == 0 {
				t.Errorf("the %s sample gives no finding, so the proof does not cover it", base)
			}
		}
		if malicious == 0 {
			t.Error("no malicious finding, so the proof does not cover malicious records")
		}
		if listedOnly == 0 {
			t.Error("no finding at a version that only a versions list names")
		}
		shapes := findProofShapes(in)
		if !shapes.maliciousTwoEntries {
			t.Error("no npm malicious record with two entries, so the proof does not cover a record that must stay in the full form")
		}
		if !shapes.unreadableListed {
			t.Error("no listed version that its ecosystem cannot compare")
		}
		for _, b := range []string{"PyPI", "npm", "Debian"} {
			if !shapes.variantBases[b] {
				t.Errorf("no %s component at another spelling of a listed version that the slim form drops", b)
			}
		}
		// A variant with no finding would pass the comparison in both
		// forms and prove nothing: each one must be found, the one whose
		// listed spelling B2 drops by its range, the other by the list.
		found := map[string]bool{}
		for _, f := range fullFs {
			found[f.Component.Ecosystem+"|"+f.Component.Name+"|"+f.Component.Version] = true
		}
		for _, key := range in.variants {
			if !found[key] {
				t.Errorf("no finding from the variant component %s", key)
			}
		}
		invertedHit := false
		for _, f := range fullFs {
			if slices.Contains(shapes.invertedListed, f.Component.Ecosystem+"|"+f.Component.Name+"|"+f.Component.Version) {
				invertedHit = true
			}
		}
		if !invertedHit {
			t.Errorf("no finding at a listed version inside an inverted pair (inputs %v)", shapes.invertedListed)
		}
		for _, shard := range feed.DistroSignalShards {
			if len(slim[shard]) == 0 {
				t.Errorf("the slim form puts no part into %s, so the proof does not cover the split", shard)
			}
		}
		t.Logf("%d components, %d findings (%v by sample file, %d malicious, %d at a listed-only version)",
			len(comps), len(fullFs), perBase, malicious, listedOnly)
	})

	t.Run("a Mac with no image", func(t *testing.T) {
		var plain []inventory.Component
		ecos := map[string]bool{}
		for _, c := range comps {
			if feed.DistroOfShard(feed.ShardID(c.Ecosystem)) == "" {
				plain = append(plain, c)
				ecos[c.Ecosystem] = true
			}
		}
		needed := feedsync.NeededShards(slices.Sorted(maps.Keys(ecos)))
		slimDB := openProofDB(t, "slim-no-image.db", slim, func(shard string) bool {
			return slices.Contains(needed, shard)
		})
		fullFs := proofFindings(t, fullDB, plain, now)
		if len(fullFs) == 0 {
			t.Fatal("no finding outside the distros, so the proof compares nothing")
		}
		requireSameFindings(t, fullFs, proofFindings(t, slimDB, plain, now))
	})
}
