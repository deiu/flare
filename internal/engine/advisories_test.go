package engine

import (
	"encoding/json"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/things"
)

func unverified(c inventory.Component, id string) finding.Finding {
	f := found(c, id, finding.List)
	f.Confidence = match.NotSure
	f.Reasons = []string{match.ReasonVersionNotComparable}
	f.Fix = match.Fix{Unknown: true}
	f.Action.Type = finding.ActionCheckAdvisory
	f.Proof = []string{"https://example.org/advisory"}
	return f
}

func TestACheckKeepsOtherAdvisoriesAndPromotesANewFix(t *testing.T) {
	code := unverified(lockPkg("/code/web/package-lock.json"), "CVE-1")
	image := unverified(usedImage("worker:latest"), "CVE-2")
	hidden := unverified(appComp("/Applications/Tool.app"), "CVE-3")
	hidden.Tier = finding.Hidden
	saved := scanOf{at: savedAt, active: []finding.Finding{image, hidden}}.output(t)
	check := scanOf{at: checkAt, active: []finding.Finding{code}}.output(t)
	out := merged(t, saved, check, AreaCode)
	if len(out.Findings) != 3 || len(flatThings(t, out)) != 0 || len(out.Actions) != 0 {
		t.Fatalf("got %d findings, %d updates, %d actions", len(out.Findings), len(flatThings(t, out)), len(out.Actions))
	}
	rows := advisoryRows(t, out)
	if len(rows) != 2 || rows[thingIDOf(code)].Key == "" || rows[thingIDOf(image)].Key == "" {
		t.Fatalf("advisory rows = %+v", rows)
	}
	codeRow, imageRow := rows[thingIDOf(code)], rows[thingIDOf(image)]
	if codeRow.ThingID != thingIDOf(code) || codeRow.Name != "web" || codeRow.Area != AreaCode ||
		len(codeRow.Flaws) != 1 || codeRow.Flaws[0].Flaw.URL != code.Proof[0] ||
		imageRow.Area != AreaDocker || imageRow.Location != image.Component.Location.ImageRef {
		t.Fatalf("advisory rows = %+v", rows)
	}
	failed := finding.NewOutput()
	failed.FailedAreas = []string{AreaCode}
	if kept := merged(t, out, failed, AreaCode); len(advisoryRows(t, kept)) != 2 {
		t.Fatal("a failed check dropped an advisory")
	}
	marked := scanOf{at: checkAt, marked: []finding.Finding{markedBy(code)}}.output(t)
	if ignored := merged(t, out, marked, AreaCode); len(advisoryRows(t, ignored)) != 1 || len(ignored.Marked) != 1 {
		t.Fatal("a marked finding stayed in Advisories")
	}
	code.Confidence = match.Certain
	code.Fix = match.Fix{Version: "1.0.1"}
	code.Action.Type = finding.ActionBumpDependency
	check = scanOf{at: checkAt, active: []finding.Finding{code}}.output(t)
	out = merged(t, out, check, AreaCode)
	if rows := advisoryRows(t, out); len(rows) != 1 || rows[thingIDOf(image)].Key == "" ||
		len(flatThings(t, out)) != 1 || len(out.Actions) != 1 {
		t.Fatalf("expected only the image advisory and one code update, got %+v, %s", rows, out.Things)
	}
	out = merged(t, out, scanOf{at: checkAt}.output(t), AreaDocker)
	if len(advisoryRows(t, out)) != 0 || len(flatThings(t, out)) != 1 {
		t.Fatal("a clean Docker check must clear the last advisory and keep the code update")
	}
}

// The Swift reader needs a complete row even when the update no longer exists.
type advisoryRow struct {
	Key      string            `json:"key"`
	ThingID  string            `json:"thing_id"`
	Area     string            `json:"area"`
	Context  string            `json:"context"`
	Location string            `json:"location"`
	Name     string            `json:"name"`
	Version  string            `json:"version"`
	Flaws    []advisoryFlawRow `json:"flaws"`
}

type advisoryFlawRow struct {
	Confirmed bool        `json:"confirmed"`
	Reason    string      `json:"reason"`
	Flaw      things.Flaw `json:"flaw"`
}

// advisoryRows gives the items of the output by their thing ID, and checks
// that each item is complete: a name, a version, and a reason for each flaw.
func advisoryRows(t *testing.T, out finding.Output) map[string]advisoryRow {
	t.Helper()
	var body struct {
		Advisories []advisoryRow `json:"advisories"`
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	rows := map[string]advisoryRow{}
	for _, r := range body.Advisories {
		if r.Name == "" || r.Version == "" || len(r.Flaws) == 0 || rows[r.Key].Key != "" {
			t.Fatalf("incomplete or duplicate advisory: %+v", r)
		}
		for _, fl := range r.Flaws {
			if fl.Reason == "" {
				t.Fatalf("advisory flaw without a reason: %+v", r)
			}
		}
		rows[r.Key] = r
	}
	return rows
}

func TestASavedAdvisoryDoesNotStartAReminder(t *testing.T) {
	dir := t.TempDir()
	f := unverified(appComp("/Applications/Tool.app"), "CVE-1")
	// An older saved output can still rank the finding near the top.
	f.Tier = finding.Top
	seedOutput(t, dir, savedAt, f)
	s, err := Summary(Options{DataDir: dir}, false, checkAt)
	if err != nil || s.Due || s.Open != 0 || len(s.New) != 0 {
		t.Fatalf("summary = %+v, err = %v", s, err)
	}
}

func TestAConfirmedFindingWithNoUpgradeTargetIsAnAdvisory(t *testing.T) {
	f := found(lockPkg("/code/web/package-lock.json"), "CVE-1", finding.List)
	f.Confidence = match.Certain
	f.Fix = match.Fix{Unknown: true, LastAffected: "1.2.3"}
	f.Action.Type = finding.ActionCheckAdvisory
	f.Proof = []string{"https://example.org/advisory"}
	out := scanOf{at: checkAt, active: []finding.Finding{f}}.output(t)
	rows := advisoryRows(t, out)
	row := rows[thingIDOf(f)]
	if len(rows) != 1 || len(row.Flaws) != 1 || !row.Flaws[0].Confirmed || len(flatThings(t, out)) != 0 {
		t.Fatalf("want one confirmed advisory and no update, got %+v, %s", rows, out.Things)
	}
	if got := row.Flaws[0].Reason; got != "This version is affected: versions up to 1.2.3 have this flaw. The data names no upgrade target yet." {
		t.Errorf("reason = %q", got)
	}
}
