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
// version other than 0. A Debian or Alpine package sits in an image, every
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

// proofFindings runs what a scan runs after the inventory: the match, the
// signals of the matched records (as the engine's signalIDs asks for them)
// and the findings.
func proofFindings(t *testing.T, db *edb.DB, comps []inventory.Component, now time.Time) []Finding {
	t.Helper()
	ms, err := match.MatchAll(db, comps)
	if err != nil {
		t.Fatal(err)
	}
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
