package harness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
)

func mkMark(scope, value, who, verdict string) edb.MarkRecord {
	return edb.MarkRecord{Scope: scope, Value: value, Who: who, Verdict: verdict, Reason: "checked"}
}

func TestOwnerNeededForCertainOnly(t *testing.T) {
	certain := mkFinding("npm", "lodash", "4.17.20", "CVE-2021-23337", nil, "notify", "certain")
	notSure := mkFinding("npm", "minimist", "1.2.0", "CVE-2021-44906", nil, "list", "not_sure")
	certainDiff := Difference{Type: FlareOnlyCertain, Key: certain.Key, Flare: &certain}
	notSureDiff := Difference{Type: FlareOnlyNotSure, Key: notSure.Key, Flare: &notSure}
	tool := ToolFinding{Tool: "osv-scanner", Ecosystem: "PyPI", Package: "PyYAML", Version: "3.13",
		Location: "debian:11.0@sha256:abc", IDs: []string{"GHSA-rprw-h62v-c2w7", "CVE-2017-18342"}}
	missed := Difference{Type: Missed, Key: toolKey(tool), Tools: []ToolFinding{tool}}

	cases := []struct {
		name        string
		d           Difference
		marks       []edb.MarkRecord
		wantVerdict string
		wantOK      bool
	}{
		{"a builder review does not clear a certain difference", certainDiff,
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, edb.WhoBuilder, edb.VerdictAccepted)}, "", false},
		{"an owner review clears a certain difference", certainDiff,
			[]edb.MarkRecord{mkMark(edb.ScopeKey, certain.Key, edb.WhoOwner, edb.VerdictToolWrong)}, edb.VerdictToolWrong, true},
		{"an owner irrelevant mark is a reviewed answer", certainDiff,
			[]edb.MarkRecord{mkMark(edb.ScopeVuln, "CVE-2021-23337", edb.WhoOwner, edb.VerdictIrrelevant)}, edb.VerdictIrrelevant, true},
		{"a builder review clears a missed difference by any tool ID", missed,
			[]edb.MarkRecord{mkMark(edb.ScopeVuln, "cve-2017-18342", edb.WhoBuilder, edb.VerdictToolWrong)}, edb.VerdictToolWrong, true},
		{"a missed difference is covered by its component, in any name form", missed,
			[]edb.MarkRecord{mkMark(edb.ScopeComponent, "PyPI|pyyaml", edb.WhoBuilder, edb.VerdictAccepted)}, edb.VerdictAccepted, true},
		{"a missed difference is covered by its image digest", missed,
			[]edb.MarkRecord{mkMark(edb.ScopeImage, "sha256:abc", edb.WhoBuilder, edb.VerdictToolWrong)}, edb.VerdictToolWrong, true},
		{"a missed difference is covered by its key", missed,
			[]edb.MarkRecord{mkMark(edb.ScopeKey, missed.Key, edb.WhoBuilder, edb.VerdictFlareWrong)}, edb.VerdictFlareWrong, true},
		{"a builder review clears a not sure difference", notSureDiff,
			[]edb.MarkRecord{mkMark(edb.ScopeComponent, "npm|minimist", edb.WhoBuilder, edb.VerdictAccepted)}, edb.VerdictAccepted, true},
		{"a record for another vulnerability does not cover", notSureDiff,
			[]edb.MarkRecord{mkMark(edb.ScopeVuln, "CVE-2021-23337", edb.WhoOwner, edb.VerdictAccepted)}, "", false},
		{"an agent mark is not a review", missed,
			[]edb.MarkRecord{mkMark(edb.ScopeVuln, "CVE-2017-18342", "agent", edb.VerdictIrrelevant)}, "", false},
		{"the owner's verdict wins over the builder's", notSureDiff,
			[]edb.MarkRecord{
				mkMark(edb.ScopeKey, notSure.Key, edb.WhoBuilder, edb.VerdictFlareWrong),
				mkMark(edb.ScopeVuln, "CVE-2021-44906", edb.WhoOwner, edb.VerdictAccepted),
			}, edb.VerdictAccepted, true},
		{"the most specific scope wins for one person", notSureDiff,
			[]edb.MarkRecord{
				mkMark(edb.ScopeVuln, "CVE-2021-44906", edb.WhoBuilder, edb.VerdictAccepted),
				mkMark(edb.ScopeKey, notSure.Key, edb.WhoBuilder, edb.VerdictFlareWrong),
			}, edb.VerdictFlareWrong, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, ok := Reviewed(c.d, c.marks)
			if v != c.wantVerdict || ok != c.wantOK {
				t.Errorf("Reviewed = (%q, %v), want (%q, %v)", v, ok, c.wantVerdict, c.wantOK)
			}
		})
	}
}

// TestLayer2ReviewsKeepNoLocalPath checks the privacy rule of the layer 2
// review file: it is in Git, so a key that holds the clone folder (and so
// the owner's user name) is written with a token, and read back as the
// folder of this Mac.
func TestLayer2ReviewsKeepNoLocalPath(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "Users", "someone", "Library", "Caches", "flare-harness", "layer2")
	reviews := filepath.Join(dir, "reviews.json")
	if err := os.WriteFile(reviews, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := RunOptions{CacheDir: cache, ReviewsPath: reviews, DataDir: filepath.Join(dir, "engine")}
	key := "vuln|npm|lodash|" + filepath.Join(cache, "nodegoat") + ":package-lock.json|4.17.4|CVE-2021-23337"
	m := mkMark(edb.ScopeKey, key, edb.WhoBuilder, edb.VerdictAccepted)
	m.Date = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	if err := AddReview(2, o, m); err != nil {
		t.Fatal(err)
	}

	body, err := os.ReadFile(reviews)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "someone") {
		t.Errorf("the review file holds the local path: %s", body)
	}
	var stored []map[string]any
	if err := json.Unmarshal(body, &stored); err != nil || len(stored) != 1 {
		t.Fatalf("review file = %s, err %v", body, err)
	}

	got, err := LoadReviews(2, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Value != key || got[0].Who != edb.WhoBuilder || !got[0].Date.Equal(m.Date) {
		t.Errorf("LoadReviews = %+v, want the key %q back", got, key)
	}
}
