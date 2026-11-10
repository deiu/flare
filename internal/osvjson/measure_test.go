package osvjson

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

// sampleDir holds the records of the sample: real OSV records picked by
// shape from the pipeline's OSV cache (why.txt there says how). One file for
// each ecosystem base, one upstream record on each line.
const sampleDir = "../../testdata/golden/pipeline/sample"

// sampleBases is the order of the sample files, which the measurement and the
// proof of the feed filters both walk.
var sampleBases = []string{"Debian", "Alpine", "npm", "PyPI", "Go"}

// readSample parses every record of the sample, by ecosystem base, in file
// order. Later tests of this package reuse it.
func readSample(t testing.TB) map[string][]Vuln {
	t.Helper()
	out := map[string][]Vuln{}
	for _, base := range sampleBases {
		f, err := os.Open(filepath.Join(sampleDir, base+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
		for sc.Scan() {
			v, err := Parse(sc.Bytes())
			if err != nil {
				f.Close()
				t.Fatalf("%s: %v", base, err)
			}
			out[base] = append(out[base], v)
		}
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	return out
}

// entryInfo is one affected entry with the facts the shapes ask about.
type entryInfo struct {
	rec     Vuln
	a       Affected
	name    string
	urgency string // "" when the entry has none
	fixes   []string
	kinds   map[string]bool // event kinds over all ranges
}

func entriesOf(vs []Vuln) []entryInfo {
	var out []entryInfo
	for _, v := range vs {
		for _, a := range v.Affected {
			e := entryInfo{rec: v, a: a, name: a.Package.Name, kinds: map[string]bool{}}
			var es struct {
				Urgency string `json:"urgency"`
			}
			_ = json.Unmarshal(a.EcosystemSpecific, &es)
			e.urgency = es.Urgency
			for _, r := range a.Ranges {
				for _, ev := range r.Events {
					switch {
					case ev.Introduced != "":
						e.kinds["introduced"] = true
					case ev.Fixed != "":
						e.kinds["fixed"] = true
						e.fixes = append(e.fixes, ev.Fixed)
					case ev.LastAffected != "":
						e.kinds["last_affected"] = true
					case ev.Limit != "":
						e.kinds["limit"] = true
					}
				}
			}
			out = append(out, e)
		}
	}
	return out
}

// zeroFixOnly is the Alpine entry that R520 leaves out: no versions list, one
// fixed event, that event 0-r0, and no last_affected or limit event.
func (e entryInfo) zeroFixOnly() bool {
	return len(e.a.Versions) == 0 && len(e.fixes) == 1 && e.fixes[0] == "0-r0" &&
		!e.kinds["last_affected"] && !e.kinds["limit"]
}

// TestTheSampleHoldsEveryShapeTheProofNeeds fails when a sample file loses a
// shape that the proof of the feed filters needs, so that the proof cannot
// pass on records that never reach a filter.
func TestTheSampleHoldsEveryShapeTheProofNeeds(t *testing.T) {
	s := readSample(t)
	debian, alpine, npm, pypi, goRecs := entriesOf(s["Debian"]), entriesOf(s["Alpine"]), entriesOf(s["npm"]), entriesOf(s["PyPI"]), entriesOf(s["Go"])

	named := func(es []entryInfo, names ...string) func() int {
		return func() int {
			n := 0
			for _, e := range es {
				for _, w := range names {
					if e.name == w {
						n++
					}
				}
			}
			return n
		}
	}
	count := func(es []entryInfo, pred func(entryInfo) bool) func() int {
		return func() int {
			n := 0
			for _, e := range es {
				if pred(e) {
					n++
				}
			}
			return n
		}
	}
	recs := func(vs []Vuln, pred func(Vuln) bool) func() int {
		return func() int {
			n := 0
			for _, v := range vs {
				if pred(v) {
					n++
				}
			}
			return n
		}
	}
	urgency := func(u string) func() int { return count(debian, func(e entryInfo) bool { return e.urgency == u }) }
	prefix := func(p string) func(Vuln) bool { return func(v Vuln) bool { return strings.HasPrefix(v.ID, p) } }
	mal := func(pred func(entryInfo) bool) func() int {
		return count(npm, func(e entryInfo) bool { return strings.HasPrefix(e.rec.ID, "MAL-") && pred(e) })
	}
	onlyKinds := func(e entryInfo, ks ...string) bool {
		if len(e.kinds) != len(ks) {
			return false
		}
		for _, k := range ks {
			if !e.kinds[k] {
				return false
			}
		}
		return true
	}
	malRecs := func(pred func(Vuln) bool) func() int {
		return recs(s["npm"], func(v Vuln) bool { return strings.HasPrefix(v.ID, "MAL-") && pred(v) })
	}
	kernelBesideReal := recs(s["Debian"], func(v Vuln) bool {
		kernel, real := map[string]bool{}, map[string]bool{}
		for _, a := range v.Affected {
			if a.Package.Name == "linux" {
				kernel[a.Package.Ecosystem] = true
			} else {
				real[a.Package.Ecosystem] = true
			}
		}
		for eco := range kernel {
			if real[eco] {
				return true
			}
		}
		return false
	})
	unimportantBesideOther := recs(s["Debian"], func(v Vuln) bool {
		us := map[string]bool{}
		for _, e := range entriesOf([]Vuln{v}) {
			us[e.urgency] = true
		}
		return us["unimportant"] && len(us) > 1
	})
	bothReleases := func(name string) func() int {
		return recs(s["Debian"], func(v Vuln) bool {
			ecos := map[string]bool{}
			for _, a := range v.Affected {
				if a.Package.Name == name {
					ecos[a.Package.Ecosystem] = true
				}
			}
			return ecos["Debian:12"] && ecos["Debian:13"]
		})
	}
	pre := regexp.MustCompile(`(a|b|rc)[0-9]+$`)
	listed := func(e entryInfo, pred func(string) bool) bool {
		for _, v := range e.a.Versions {
			if pred(v) {
				return true
			}
		}
		return false
	}
	gitOnly := func(e entryInfo) bool {
		if len(e.a.Ranges) == 0 {
			return false
		}
		for _, r := range e.a.Ranges {
			if r.Type != "GIT" {
				return false
			}
		}
		return true
	}

	shapes := []struct {
		name string
		n    func() int
	}{
		{"Debian entry linux", named(debian, "linux")},
		{"Debian entry linux-6.12", named(debian, "linux-6.12")},
		{"Debian entry of each left-out firmware source", func() int {
			n := 1 << 30
			for _, w := range []string{"intel-microcode", "amd64-microcode", "firmware-nonfree", "shim", "zfs-linux", "nvidia-open-gpu-kernel-modules"} {
				n = min(n, named(debian, w)())
			}
			return n
		}},
		{"Debian entry qemu", named(debian, "qemu")},
		{"Debian entry xen", named(debian, "xen")},
		{"Debian entry grub2", named(debian, "grub2")},
		{"Debian entry edk2", named(debian, "edk2")},
		{"Debian entry nvidia-graphics-drivers", named(debian, "nvidia-graphics-drivers")},
		{"Debian entry linuxptp", named(debian, "linuxptp")},
		{"Debian entry linux-atm", named(debian, "linux-atm")},
		{"Debian entry linux-ftpd", named(debian, "linux-ftpd")},
		{"Debian record with a kernel entry beside a real package", kernelBesideReal},
		{"Debian entry unimportant", urgency("unimportant")},
		{"Debian record with unimportant beside another urgency", unimportantBesideOther},
		{"Debian entry end-of-life", urgency("end-of-life")},
		{"Debian entry not yet assigned", urgency("not yet assigned")},
		{"Debian entry with no urgency", urgency("")},
		{"Debian entry with a versions list", count(debian, func(e entryInfo) bool { return len(e.a.Versions) > 0 })},
		{"Debian glibc over 12 and 13", bothReleases("glibc")},
		{"Debian openssl over 12 and 13", bothReleases("openssl")},
		{"Debian DSA record", recs(s["Debian"], prefix("DSA-"))},
		{"Debian DLA record", recs(s["Debian"], prefix("DLA-"))},

		{"Alpine entry whose only fix is 0-r0", count(alpine, entryInfo.zeroFixOnly)},
		{"Alpine entry linux-lts", named(alpine, "linux-lts")},
		{"Alpine entry linux-grsec", named(alpine, "linux-grsec")},
		{"Alpine entry linux-pam", named(alpine, "linux-pam")},
		{"Alpine entry with a versions list", count(alpine, func(e entryInfo) bool { return len(e.a.Versions) > 0 })},
		{"Alpine entry with a real fix", count(alpine, func(e entryInfo) bool {
			return len(e.fixes) > 0 && !e.zeroFixOnly()
		})},

		{"npm MAL entry, introduced only, no versions", mal(func(e entryInfo) bool { return onlyKinds(e, "introduced") && len(e.a.Versions) == 0 })},
		{"npm MAL entry, versions only", mal(func(e entryInfo) bool { return len(e.a.Ranges) == 0 && len(e.a.Versions) > 0 })},
		{"npm MAL entry, introduced with versions", mal(func(e entryInfo) bool { return onlyKinds(e, "introduced") && len(e.a.Versions) > 0 })},
		{"npm MAL entry with two ranges", mal(func(e entryInfo) bool { return len(e.a.Ranges) >= 2 })},
		{"npm MAL entry, last_affected with versions", mal(func(e entryInfo) bool { return e.kinds["last_affected"] && len(e.a.Versions) > 0 })},
		{"npm MAL entry, introduced and fixed", mal(func(e entryInfo) bool { return e.kinds["introduced"] && e.kinds["fixed"] })},
		{"npm MAL record with no references", malRecs(func(v Vuln) bool { return len(v.References) == 0 })},
		{"npm MAL record with one reference", malRecs(func(v Vuln) bool { return len(v.References) == 1 })},
		{"npm MAL record with four or more references", malRecs(func(v Vuln) bool { return len(v.References) >= 4 })},
		{"npm MAL record with aliases", malRecs(func(v Vuln) bool { return len(v.Aliases) > 0 })},
		{"npm GHSA entry with a versions list (ten)", func() int {
			return min(10, count(npm, func(e entryInfo) bool {
				return strings.HasPrefix(e.rec.ID, "GHSA-") && len(e.a.Versions) > 0
			})())
		}},

		{"PyPI entry with ranges and more than 20 versions", count(pypi, func(e entryInfo) bool { return len(e.a.Ranges) > 0 && len(e.a.Versions) > 20 })},
		{"PyPI entry with a pre-release version", count(pypi, func(e entryInfo) bool { return listed(e, pre.MatchString) })},
		{"PyPI entry with a post version", count(pypi, func(e entryInfo) bool { return listed(e, func(v string) bool { return strings.Contains(v, ".post") }) })},
		{"PyPI entry with only a GIT range and a versions list", count(pypi, func(e entryInfo) bool { return gitOnly(e) && len(e.a.Versions) > 0 })},
		{"PyPI MAL record", recs(s["PyPI"], prefix("MAL-"))},

		{"Go stdlib entry", named(goRecs, "stdlib")},
		{"Go module entry", count(goRecs, func(e entryInfo) bool { return e.name != "stdlib" && e.name != "toolchain" })},
	}
	for _, sh := range shapes {
		if sh.n() < 1 {
			t.Errorf("the sample has no %s", sh.name)
		}
	}
	// The right-hand numbers of the brief that are real counts, not shapes.
	if n := len(s["npm"]); n < 30 {
		t.Errorf("npm sample has %d records, want at least 30", n)
	}
}

// shardStats is what TestMeasureConvertedShards counts for one shard.
type shardStats struct {
	records, entries, versions int
	jsonBytes                  int
	recs                       []feed.Record
}

// add counts one converted record.
func (s *shardStats) add(rec feed.Record) {
	s.records++
	s.entries += len(rec.Affected)
	for _, a := range rec.Affected {
		s.versions += len(a.Versions)
	}
	b, _ := json.Marshal(rec)
	s.jsonBytes += len(b)
	s.recs = append(s.recs, rec)
}

// zstdBytes is the size of the put entries of the shard, sorted by ID, in the
// snapshot format.
func (s *shardStats) zstdBytes() (int, error) {
	sort.Slice(s.recs, func(i, j int) bool { return s.recs[i].ID < s.recs[j].ID })
	var buf bytes.Buffer
	w, err := feed.NewWriter(&buf)
	if err != nil {
		return 0, err
	}
	for i := range s.recs {
		if err := w.Write(feed.Entry{Op: feed.OpPut, ID: s.recs[i].ID, Vuln: &s.recs[i]}); err != nil {
			return 0, err
		}
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

// measure converts the records of one base, logs one line for each shard and
// adds the CVEs of the records to homes.
func measure(t *testing.T, source, base string, homes cveShards, each func(func(Vuln))) {
	t.Helper()
	shards := map[string]*shardStats{}
	each(func(v Vuln) {
		recs, _ := Convert(v, base)
		for id, rec := range recs {
			if shards[id] == nil {
				shards[id] = &shardStats{}
			}
			shards[id].add(rec)
			homes.add(id, rec)
		}
	})
	ids := make([]string, 0, len(shards))
	for id := range shards {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		s := shards[id]
		z, err := s.zstdBytes()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%-6s %-22s records=%d entries=%d versions=%d json=%d zstd=%d", source, id, s.records, s.entries, s.versions, s.jsonBytes, z)
	}
}

// cveShards maps each CVE to the record shards whose records name it, as
// store.CVEFacts gives them to the signals source.
type cveShards map[string][]string

// add notes the CVEs that rec names, by its ID and aliases as the store does.
func (c cveShards) add(shard string, rec feed.Record) {
	for _, id := range append([]string{rec.ID}, rec.Aliases...) {
		if strings.HasPrefix(id, "CVE-") && !slices.Contains(c[id], shard) {
			c[id] = append(c[id], shard)
		}
	}
}

// homeName is the log name of the homes that feed.SignalHomes gives.
func homeName(homes []string) string {
	switch {
	case len(homes) == 0:
		return "none"
	case homes[0] == "":
		return "general"
	}
	return strings.Join(homes, "+")
}

// logHomes logs the count of CVEs for each home (R524).
func (c cveShards) logHomes(t *testing.T, source string) {
	t.Helper()
	n := map[string]int{}
	for _, shards := range c {
		n[homeName(feed.SignalHomes(shards))]++
	}
	// Every CVE here comes from a record, so none is 0: only a CVE that KEV
	// alone names has no home. The tool sees only OSV records, so a CVE that
	// a CVE List or Homebrew record also names would be general in the
	// feed: the distro counts are an upper bound.
	t.Logf("%-6s cve homes (OSV records only, so the distro counts are an upper bound): none=%d general=%d debian=%d alpine=%d debian+alpine=%d",
		source, n["none"], n["general"], n["debian"], n["alpine"], n["alpine+debian"])
}

// goldenFeedDir is the first publish of the frozen test feed.
const goldenFeedDir = "../../testdata/golden/feed/seq1"

// zstdOf is the size of entries, sorted by ID, in the snapshot format.
func zstdOf(entries []feed.Entry) (int, error) {
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	var buf bytes.Buffer
	w, err := feed.NewWriter(&buf)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		if err := w.Write(e); err != nil {
			return 0, err
		}
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return buf.Len(), nil
}

// measureGoldenSplit logs the zstd bytes of the golden epss and severity rows
// in one general file each, and after a split by feed.SignalHomes of the
// golden records.
func measureGoldenSplit(t *testing.T) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(goldenFeedDir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	homes := cveShards{}
	rows := map[string][]feed.Entry{} // base to its rows over every split
	for _, path := range files {
		shard := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
			var e feed.Entry
			if err := json.Unmarshal(line, &e); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			switch base := feed.SignalBase(shard); {
			case e.Vuln != nil:
				homes.add(shard, *e.Vuln)
			case base == feed.ShardEPSS || base == feed.ShardSeverity:
				rows[base] = append(rows[base], e)
			}
		}
	}
	for _, base := range []string{feed.ShardEPSS, feed.ShardSeverity} {
		before, err := zstdOf(slices.Clone(rows[base]))
		if err != nil {
			t.Fatal(err)
		}
		split := map[string][]feed.Entry{}
		for _, e := range rows[base] {
			for _, home := range feed.SignalHomes(homes[e.ID]) {
				sh := feed.SignalShard(base, home)
				split[sh] = append(split[sh], e)
			}
		}
		line := fmt.Sprintf("golden %-8s one file: rows=%d zstd=%d; split:", base, len(rows[base]), before)
		total := 0
		for _, sh := range slices.Sorted(maps.Keys(split)) {
			z, err := zstdOf(split[sh])
			if err != nil {
				t.Fatal(err)
			}
			total += z
			line += fmt.Sprintf(" %s rows=%d zstd=%d", sh, len(split[sh]), z)
		}
		t.Logf("%s total zstd=%d", line, total)
	}
}

// readZip calls fn for each record of an OSV all.zip that is not withdrawn,
// as the source does.
func readZip(t *testing.T, path string, fn func(Vuln)) {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, ".json") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		v, err := Parse(b)
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if v.Withdrawn != nil {
			continue
		}
		fn(v)
	}
}

// TestMeasureConvertedShards is the measurement tool of the feed noise
// filters (R526). It runs only with FLARE_MEASURE=1, converts the sample and,
// when FLARE_MEASURE_OSV names a folder with <Ecosystem>/all.zip, the whole
// cache, and logs the size of each converted shard and the count of CVEs of
// each signal home. It also logs the bytes of the golden epss and severity
// rows before and after the split of R524. It writes no file.
func TestMeasureConvertedShards(t *testing.T) {
	if os.Getenv("FLARE_MEASURE") != "1" {
		t.Skip("set FLARE_MEASURE=1 to measure the converted shards")
	}
	measureGoldenSplit(t)
	sample := readSample(t)
	homes := cveShards{}
	for _, base := range sampleBases {
		measure(t, "sample", base, homes, func(fn func(Vuln)) {
			for _, v := range sample[base] {
				fn(v)
			}
		})
	}
	homes.logHomes(t, "sample")
	dir := os.Getenv("FLARE_MEASURE_OSV")
	if dir == "" {
		return
	}
	homes = cveShards{}
	for _, base := range sampleBases {
		path := filepath.Join(dir, base, "all.zip")
		if _, err := os.Stat(path); err != nil {
			t.Logf("cache %s: %v", base, err)
			continue
		}
		measure(t, "cache", base, homes, func(fn func(Vuln)) { readZip(t, path, fn) })
	}
	homes.logHomes(t, "cache")
}
