package feed_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/osvjson"
)

// This file is an external test package, because the round trip runs over
// the records of osvjson.ConvertFull, and osvjson imports feed.

// malRecord is a malicious record in the full form that the OSV converter
// writes for one npm package: the derived summary, severity, action and
// first ref, and one ref of the source.
func malRecord() feed.Record {
	return feed.Record{
		ID:       "MAL-2021-1",
		Modified: time.Date(2023, 9, 1, 20, 12, 58, 0, time.UTC),
		Kind:     feed.KindMalicious,
		Summary:  "Malicious code in cxp-jquery (npm)",
		Severity: feed.Severity{Level: feed.SeverityUnknown, Source: "osv"},
		Affected: []feed.Affected{{
			Ecosystem: "npm",
			Package:   "cxp-jquery",
			Ranges:    []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}}}},
			Action:    feed.Action{Type: feed.ActionRemovePackage},
		}},
		Refs: []string{feed.OSVLinkPrefix + "MAL-2021-1", "https://example.com/report"},
	}
}

// compactRows are the hand-made records of the round trip and of the rule
// that a field leaves only when it equals its derived value.
var compactRows = []struct {
	name    string
	rec     func() feed.Record
	compact bool // CompactRecord sets the flag
	// kept says which of the derived fields stay in the compact form.
	keepSummary, keepSeverity, keepAction bool
}{
	{"the derived form", malRecord, true, false, false, false},
	{"no ref other than the link", func() feed.Record {
		r := malRecord()
		r.Refs = r.Refs[:1]
		return r
	}, true, false, false, false},
	{"a PyPI package", func() feed.Record {
		r := malRecord()
		r.Summary = "Malicious code in evil (PyPI)"
		r.Affected[0].Ecosystem, r.Affected[0].Package = "PyPI", "evil"
		return r
	}, true, false, false, false},
	{"a summary in another form stays", func() feed.Record {
		r := malRecord()
		r.Summary = "Steals the npm token"
		return r
	}, true, true, false, false},
	{"a severity with a level stays", func() feed.Record {
		r := malRecord()
		r.Severity = feed.Severity{Level: feed.SeverityCritical, Source: "osv"}
		return r
	}, true, false, true, false},
	{"an action with a fixed version stays", func() feed.Record {
		r := malRecord()
		r.Affected[0].Action.FixedVersions = []string{"1.0.1"}
		return r
	}, true, false, false, true},
	{"an empty summary stays empty", func() feed.Record {
		r := malRecord()
		r.Summary = ""
		return r
	}, false, true, true, true},
	{"a zero severity stays zero", func() feed.Record {
		r := malRecord()
		r.Severity = feed.Severity{}
		return r
	}, false, true, true, true},
	{"a zero action stays zero", func() feed.Record {
		r := malRecord()
		r.Affected[0].Action = feed.Action{}
		return r
	}, false, true, true, true},
	{"kind vuln", func() feed.Record {
		r := malRecord()
		r.Kind = feed.KindVuln
		return r
	}, false, true, true, true},
	{"two entries", func() feed.Record {
		r := malRecord()
		second := r.Affected[0]
		second.Package = "cxp-jquery-two"
		r.Affected = append(r.Affected, second)
		return r
	}, false, true, true, true},
	{"no refs", func() feed.Record {
		r := malRecord()
		r.Refs = nil
		return r
	}, false, true, true, true},
	{"a first ref that is not the link", func() feed.Record {
		r := malRecord()
		r.Refs = []string{"https://example.com/report", feed.OSVLinkPrefix + r.ID}
		return r
	}, false, true, true, true},
}

// TestCompactLeavesARecordThatIsNotTheDerivedForm checks which records take
// the compact form, and that each field leaves only when it equals the value
// that ExpandRecord derives (R529): any other value is data, and an engine
// must see it.
func TestCompactLeavesARecordThatIsNotTheDerivedForm(t *testing.T) {
	for _, tc := range compactRows {
		t.Run(tc.name, func(t *testing.T) {
			full := tc.rec()
			got := feed.CompactRecord(full)
			if got.Compact != tc.compact {
				t.Fatalf("compact %v, want %v", got.Compact, tc.compact)
			}
			if !tc.compact {
				if !reflect.DeepEqual(got, full) {
					t.Fatalf("a record that is not compact changed:\n got %+v\nwant %+v", got, full)
				}
				return
			}
			if slices.Contains(got.Refs, feed.OSVLinkPrefix+full.ID) {
				t.Errorf("the link stays in %v", got.Refs)
			}
			if (got.Summary != "") != tc.keepSummary || (got.Summary != "" && got.Summary != full.Summary) {
				t.Errorf("summary %q, kept %v", got.Summary, tc.keepSummary)
			}
			if (got.Severity != feed.Severity{}) != tc.keepSeverity || (got.Severity != feed.Severity{} && got.Severity != full.Severity) {
				t.Errorf("severity %+v, kept %v", got.Severity, tc.keepSeverity)
			}
			a := got.Affected[0].Action
			if (a.Type != "") != tc.keepAction || (a.Type != "" && !reflect.DeepEqual(a, full.Affected[0].Action)) {
				t.Errorf("action %+v, kept %v", a, tc.keepAction)
			}
		})
	}
}

// readGoldenRecords reads every vuln entry of the frozen test feed.
func readGoldenRecords(t *testing.T) []feed.Record {
	t.Helper()
	files, err := filepath.Glob("../../testdata/golden/feed/seq*/*.jsonl")
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden feed files: %v", err)
	}
	var out []feed.Record
	for _, path := range files {
		eachLine(t, path, func(line []byte) {
			var e feed.Entry
			if err := json.Unmarshal(line, &e); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			if e.Vuln != nil {
				out = append(out, *e.Vuln)
			}
		})
	}
	return out
}

// readSampleRecords converts every record of the real-shaped sample (R526)
// with ConvertFull, the form before Slim.
func readSampleRecords(t *testing.T) []feed.Record {
	t.Helper()
	var out []feed.Record
	for _, base := range []string{"Debian", "Alpine", "npm", "PyPI", "Go"} {
		eachLine(t, filepath.Join("../../testdata/golden/pipeline/sample", base+".jsonl"), func(line []byte) {
			v, err := osvjson.Parse(line)
			if err != nil {
				t.Fatalf("sample %s: %v", base, err)
			}
			recs, _ := osvjson.ConvertFull(v, base)
			for _, r := range recs {
				out = append(out, r)
			}
		})
	}
	return out
}

// eachLine calls fn with each line of a JSON lines file.
func eachLine(t *testing.T, path string, fn func([]byte)) {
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

// TestCompactThenExpandGivesBackTheRecord checks that an engine reads back
// exactly the record that the pipeline compacted, for the golden feed, the
// sample and the hand-made rows, and that CompactRecord never writes into
// the record it was given, which the pipeline keeps beside the slim form.
func TestCompactThenExpandGivesBackTheRecord(t *testing.T) {
	var recs []feed.Record
	recs = append(recs, readGoldenRecords(t)...)
	recs = append(recs, readSampleRecords(t)...)
	for _, tc := range compactRows {
		recs = append(recs, tc.rec())
	}
	compacted := 0
	for _, r := range recs {
		before, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		c := feed.CompactRecord(r)
		if c.Compact {
			compacted++
		}
		after, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("%s: CompactRecord changed its input:\n got %s\nwant %s", r.ID, after, before)
		}
		if got := feed.ExpandRecord(c); !reflect.DeepEqual(got, r) {
			t.Errorf("%s: the round trip gives another record:\n got %+v\nwant %+v", r.ID, got, r)
		}
	}
	// With no compact record the round trip compares a record with itself.
	if compacted < 20 {
		t.Fatalf("only %d of %d records took the compact form", compacted, len(recs))
	}
}

// TestExpandLeavesAFullRecordAlone checks that a record without the flag
// comes back as it is, also when it has the empty fields that a compact
// record would fill: a record of another source may have them.
func TestExpandLeavesAFullRecordAlone(t *testing.T) {
	r := malRecord()
	r.Summary, r.Severity, r.Refs = "", feed.Severity{}, nil
	r.Affected[0].Action = feed.Action{}
	if got := feed.ExpandRecord(r); !reflect.DeepEqual(got, r) {
		t.Fatalf("a full record changed:\n got %+v\nwant %+v", got, r)
	}
}

// TestExpandNeverFailsOnACompactRecordWithAnotherShape checks that a compact
// flag on a record with no entry or two entries fills only the link and
// the severity: decodeRecord runs on every stored record, and the summary
// and action derive from the one entry.
func TestExpandNeverFailsOnACompactRecordWithAnotherShape(t *testing.T) {
	for _, n := range []int{0, 2} {
		r := malRecord()
		r.Compact, r.Summary, r.Severity, r.Refs = true, "", feed.Severity{}, nil
		r.Affected[0].Action = feed.Action{}
		if n == 0 {
			r.Affected = nil
		} else {
			r.Affected = append(r.Affected, r.Affected[0])
		}
		got := feed.ExpandRecord(r)
		if got.Compact || got.Summary != "" || got.Severity.Level != feed.SeverityUnknown ||
			len(got.Refs) != 1 || got.Refs[0] != feed.OSVLinkPrefix+r.ID {
			t.Errorf("%d entries: %+v", n, got)
		}
		for _, a := range got.Affected {
			if a.Action.Type != "" {
				t.Errorf("%d entries: action %+v", n, a.Action)
			}
		}
	}
}

// TestACompactEntryHasTheBytesOfTheContract freezes the bytes of a compact
// put entry, which an engine of another build reads: the flag, and no
// summary, severity, action or link.
func TestACompactEntryHasTheBytesOfTheContract(t *testing.T) {
	r := feed.CompactRecord(malRecord())
	got, err := json.Marshal(feed.Entry{Op: feed.OpPut, ID: r.ID, Vuln: &r})
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/compact-entry.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.TrimSuffix(string(want), "\n") {
		t.Fatalf("compact entry bytes changed:\n got=%s\nwant=%s", got, want)
	}
}
