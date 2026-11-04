package harness

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/engine"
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

// TestHarnessIgnoresAgentMarks checks engine design 12.5: the agent's
// irrelevant mark hides a finding from the person but is no review, so it
// neither clears a difference nor takes a flare_wrong finding out of the
// error counts. Read as an owner record, it would win over the builder's
// verdict and hide an error.
func TestHarnessIgnoresAgentMarks(t *testing.T) {
	wrong := mkFinding("npm", "a", "1.0.0", "CVE-2020-1", nil, "notify", "certain")
	tool := ToolFinding{Tool: "osv-scanner", Ecosystem: "npm", Package: "b", Version: "1.0.0", IDs: []string{"CVE-2020-2"}}
	missed := Difference{Type: Missed, Key: toolKey(tool), Tools: []ToolFinding{tool}}
	certain := Difference{Type: FlareOnlyCertain, Key: wrong.Key, Flare: &wrong}
	marks := []edb.MarkRecord{
		mkMark(edb.ScopeVuln, "CVE-2020-2", edb.WhoAgent, edb.VerdictIrrelevant),
		mkMark(edb.ScopeKey, wrong.Key, edb.WhoBuilder, edb.VerdictFlareWrong),
		mkMark(edb.ScopeKey, wrong.Key, edb.WhoAgent, edb.VerdictIrrelevant),
	}
	r := BuildReport(3, reportDate, nil, []Difference{missed, certain}, marks, nil)
	unreviewed := map[string]bool{}
	for _, d := range r.Unreviewed {
		unreviewed[d.Key] = true
	}
	if !unreviewed[missed.Key] || !unreviewed[certain.Key] {
		t.Errorf("unreviewed = %v, want the missed and the certain difference, which only agent marks cover", unreviewed)
	}
	if r.Errors[E1] != 1 || len(r.OpenFlareWrong) != 1 {
		t.Errorf("errors = %v with %d open flare_wrong, want the builder's flare_wrong as one E1", r.Errors, len(r.OpenFlareWrong))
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

// TestLayer3ReviewKeepsTheOwnersMark checks that a layer 3 review never
// replaces the owner's irrelevant mark in the real engine store: the store
// keeps one record per scope, value and who, and a mark hides a finding
// while a review does not.
func TestLayer3ReviewKeepsTheOwnersMark(t *testing.T) {
	o := RunOptions{DataDir: t.TempDir()}
	key := "vuln|npm|lodash|/repo:package-lock.json|4.17.20|CVE-2021-23337"
	mark := mkMark(edb.ScopeKey, key, edb.WhoOwner, edb.VerdictIrrelevant)
	if err := withEngineDB(o.DataDir, func(db *edb.DB) error { return db.AddMark(mark) }); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		name    string
		review  edb.MarkRecord
		wantErr error
	}{
		{"an owner review on the owner's mark is refused",
			mkMark(edb.ScopeKey, key, edb.WhoOwner, edb.VerdictAccepted), ErrBadReview},
		{"a builder review on the same key is stored beside it",
			mkMark(edb.ScopeKey, key, edb.WhoBuilder, edb.VerdictToolWrong), nil},
		{"an owner review on a pattern is stored",
			mkMark(edb.ScopeVuln, "CVE-2021-23337", edb.WhoOwner, edb.VerdictAccepted), nil},
		{"a second owner review replaces the first",
			mkMark(edb.ScopeVuln, "CVE-2021-23337", edb.WhoOwner, edb.VerdictFlareWrong), nil},
	}
	for _, s := range steps {
		if err := AddReview(3, o, s.review); !errors.Is(err, s.wantErr) {
			t.Errorf("%s: error = %v, want %v", s.name, err, s.wantErr)
		}
	}
	marks, err := LoadReviews(3, o)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range marks {
		got[m.Scope+" "+m.Who] = m.Verdict
	}
	want := map[string]string{
		"key owner":   edb.VerdictIrrelevant,
		"key builder": edb.VerdictToolWrong,
		"vuln owner":  edb.VerdictFlareWrong,
	}
	if len(got) != len(want) {
		t.Errorf("records = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("record %s = %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
}

// TestLayer2ReviewRefusesTheHomeFolder checks that a review that names a
// local path outside the clone folder is refused: the file is in Git, and
// the path holds the owner's user name.
func TestLayer2ReviewRefusesTheHomeFolder(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "Users", "someone")
	reviews := filepath.Join(dir, "reviews.json")
	writeFile(t, reviews, "[]\n")
	o := RunOptions{
		Engine:   engine.Options{Home: home},
		CacheDir: filepath.Join(home, "Library", "Caches", "flare-harness", "layer2"),
		DataDir:  filepath.Join(dir, "engine"), ReviewsPath: reviews,
	}
	inCache := "vuln|npm|lodash|" + filepath.Join(o.CacheDir, "nodegoat") + ":package-lock.json|4.17.4|CVE-2021-23337"
	private := "vuln|npm|lodash|" + filepath.Join(home, "work", "app") + ":package-lock.json|4.17.4|CVE-2021-23337"
	withReason := func(m edb.MarkRecord, reason string) edb.MarkRecord { m.Reason = reason; return m }
	cases := []struct {
		name    string
		m       edb.MarkRecord
		wantErr error
	}{
		{"a key in the clone folder is stored", mkMark(edb.ScopeKey, inCache, edb.WhoBuilder, edb.VerdictAccepted), nil},
		{"a key in another home folder is refused", mkMark(edb.ScopeKey, private, edb.WhoBuilder, edb.VerdictAccepted), ErrBadReview},
		{"a reason with a home path is refused",
			withReason(mkMark(edb.ScopeVuln, "CVE-2021-23337", edb.WhoBuilder, edb.VerdictAccepted), "see "+home+"/notes.txt"), ErrBadReview},
	}
	for _, c := range cases {
		if err := AddReview(2, o, c.m); !errors.Is(err, c.wantErr) {
			t.Errorf("%s: error = %v, want %v", c.name, err, c.wantErr)
		}
	}
	body, err := os.ReadFile(reviews)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "someone") {
		t.Errorf("the review file holds a local path: %s", body)
	}
}

// TestReviewCoverCountsDifferencesOfTheLastReport checks the count that the
// review command prints, so that a pattern that covers more than meant is
// seen: one vuln review covers the missed differences of two packages.
func TestReviewCoverCountsDifferencesOfTheLastReport(t *testing.T) {
	runs := t.TempDir()
	a := ToolFinding{Tool: "osv-scanner", Ecosystem: "npm", Package: "qs", Version: "6.5.1", IDs: []string{"GHSA-hrpp-h998-j3pp", "CVE-2022-24999"}}
	b := ToolFinding{Tool: "osv-scanner", Ecosystem: "npm", Package: "express", Version: "4.17.1", IDs: []string{"CVE-2022-24999"}}
	c := ToolFinding{Tool: "osv-scanner", Ecosystem: "npm", Package: "ms", Version: "0.7.0", IDs: []string{"CVE-2017-20162"}}
	var diffs []Difference
	for _, t := range []ToolFinding{a, b, c} {
		diffs = append(diffs, Difference{Type: Missed, Key: toolKey(t), Tools: []ToolFinding{t}})
	}
	if _, err := BuildReport(2, reportDate, nil, diffs, nil, nil).write(runs); err != nil {
		t.Fatal(err)
	}
	o := RunOptions{RunsDir: runs}
	n, err := CoveredByLastReport(2, o, mkMark(edb.ScopeVuln, "cve-2022-24999", edb.WhoBuilder, edb.VerdictToolWrong))
	if err != nil || n != 2 {
		t.Errorf("covered = %d, err %v; want the two packages of the CVE", n, err)
	}
}
