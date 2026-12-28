package agent

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/finding"
)

// bigPlanScan saves a repo with many folders. Each folder has an update step
// with urgent packages and list packages, a note for each list package (the
// same kind of long note in every folder, as in the dry run plan) and one
// general note. It returns the client of the server that reads it.
func bigPlanScan(t *testing.T, folders, urgent, listPackages int) *client {
	t.Helper()
	var plan []string
	for f := range folders {
		var pkgs, notes, owners []string
		for u := range urgent {
			pkgs = append(pkgs, fmt.Sprintf(`{"name":"urgent-pkg-%02d","from":"1.0.0","to":"1.0.1","tier":"top"}`, u))
		}
		notes, owners = append(notes, "Run your tests after this update, then scan again."), append(owners, `[]`)
		for p := range listPackages {
			name := fmt.Sprintf("list-pkg-%02d", p)
			pkgs = append(pkgs, fmt.Sprintf(`{"name":%q,"from":"1.0.0","to":"1.0.1","tier":"list"}`, name))
			notes = append(notes, fmt.Sprintf("Flare cannot see which %s version allows it, so open the package.json of the parent and read the range that allows %s before you change it.", name, name))
			owners = append(owners, fmt.Sprintf(`[%q]`, name))
		}
		nb, _ := json.Marshal(notes)
		plan = append(plan, fmt.Sprintf(`{"folder":"/r/app/f%02d","relative":"f%02d","tool":"npm","lock_file":"package-lock.json","closing":"",`+
			`"steps":[{"kind":"update","title":"Update packages","commands":["npm install urgent-pkg-00@1.0.1"],"checks":[],"tier":"top","notes":%s,"note_packages":[%s],"packages":[%s]}]}`,
			f, f, nb, strings.Join(owners, ","), strings.Join(pkgs, ",")))
	}
	saved := `[{"id":"repo|/r/app","kind":"repo","name":"app","location":"/r/app","plan":[` + strings.Join(plan, ",") + `]}]`
	o := testOptions(t)
	enable(t, o)
	out := finding.NewOutput()
	out.Generated = testNow
	out.Things = json.RawMessage(saved)
	saveOutput(t, o, out)
	return startServer(t, o)
}

// planPage gives the folders and the result of one call of flare_repo_plan
// on the repo of bigPlanScan.
func planPage(t *testing.T, c *client, args map[string]any) ([]map[string]any, toolResult) {
	t.Helper()
	args["update_id"] = "repo|/r/app"
	r := c.tool("flare_repo_plan", args)
	if r.isError {
		t.Fatalf("flare_repo_plan: %s", r.body["error"])
	}
	var folders []map[string]any
	if err := json.Unmarshal(r.body["plan"], &folders); err != nil {
		t.Fatal(err)
	}
	return folders, r
}

func firstStep(folder map[string]any) map[string]any {
	return folder["steps"].([]any)[0].(map[string]any)
}

// TestTheShortPlanCutsAStepByTheOwnersOfItsNotes checks the drop rule of
// R648 on one step: a note goes only when its owners are all left out. The
// pip row is the case that a match of words got wrong: the general note
// says "pip" and a list package is named "pip".
func TestTheShortPlanCutsAStepByTheOwnersOfItsNotes(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		packages string
		notes    string
		owners   string // "" leaves note_packages out, as an older scan does
		want     []string
		left     float64
		repeated float64
		listed   float64
	}{
		{"a general note whose word is a dropped package", "update",
			`[{"name":"django","tier":"top"},{"name":"pip","tier":"list"}]`,
			`["Run the check in the virtual environment: pip changes this Python.","Pin pip to 1.0.1."]`, `[[],["pip"]]`,
			[]string{"Run the check in the virtual environment: pip changes this Python."}, 1, 0, 1},
		{"a note of a notify package", "update",
			`[{"name":"a","tier":"notify"},{"name":"b","tier":"list"}]`,
			`["Note of a."]`, `[["a"]]`, []string{"Note of a."}, 0, 0, 1},
		{"a package with no tier stays, with its note", "update",
			`[{"name":"a"}]`, `["Note of a."]`, `[["a"]]`, []string{"Note of a."}, 0, 0, 0},
		{"a note of a kept and a dropped package", "update",
			`[{"name":"a","tier":"top"},{"name":"b","tier":"list"}]`,
			`["a and b: pin both."]`, `[["a","b"]]`, []string{"a and b: pin both."}, 0, 0, 1},
		{"an older step with no owners keeps every note", "update",
			`[{"name":"a","tier":"top"},{"name":"b","tier":"list"}]`,
			`["Note of a.","Note of b."]`, "", []string{"Note of a.", "Note of b."}, 0, 0, 1},
		{"an other step keeps a repeated note", "other",
			`[{"name":"go","tier":"top"}]`, `["Repeat me.","Repeat me."]`, "",
			[]string{"Repeat me.", "Repeat me."}, 0, 0, 0},
		{"an other step keeps list-tier advisory packages", "other",
			`[{"name":"github.com/docker/distribution","from":"2.8.3+incompatible","fix_unknown":true,"last_affected":"2.8.3+incompatible","tier":"list"}]`,
			`["Versions up to 2.8.3+incompatible have this flaw."]`, "",
			[]string{"Versions up to 2.8.3+incompatible have this flaw."}, 0, 0, 0},
		{"an update step gives a repeated note once", "update",
			`[{"name":"a","tier":"top"}]`, `["Repeat me.","Repeat me."]`, `[[],[]]`,
			[]string{"Repeat me."}, 0, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"kind":%q,"packages":%s,"notes":%s`, tt.kind, tt.packages, tt.notes)
			if tt.owners != "" {
				raw += `,"note_packages":` + tt.owners
			}
			var step map[string]any
			if err := json.Unmarshal([]byte(raw+`}`), &step); err != nil {
				t.Fatal(err)
			}
			shortStep(step, map[string]bool{})
			var got []string
			for _, n := range step["notes"].([]any) {
				got = append(got, n.(string))
			}
			// shortStep sets counts as int; a decoded step has float64.
			count := func(k string) float64 {
				if v, ok := step[k].(int); ok {
					return float64(v)
				}
				return 0
			}
			if !reflect.DeepEqual(got, tt.want) || count("left_out_notes") != tt.left || count("repeated_notes") != tt.repeated || count("list_packages") != tt.listed {
				t.Errorf("notes %q, left %v, repeated %v, listed %v; want %q, %v, %v, %v",
					got, count("left_out_notes"), count("repeated_notes"), count("list_packages"), tt.want, tt.left, tt.repeated, tt.listed)
			}
		})
	}
}

// TestTheShortPlanGivesTheUrgentPackagesAndNotesOnAPage checks R648 through
// the tool: the urgent packages and the general note stay, a note that an
// earlier folder of the page gave comes once, and detail full is the plan.
func TestTheShortPlanGivesTheUrgentPackagesAndNotesOnAPage(t *testing.T) {
	c := bigPlanScan(t, 3, 1, 4)
	folders, r := planPage(t, c, map[string]any{"limit": 3})
	first, second := firstStep(folders[0]), firstStep(folders[1])
	if len(first["packages"].([]any)) != 1 || first["list_packages"] != float64(4) || len(first["notes"].([]any)) != 1 {
		t.Errorf("first step = %v, want the urgent package, 4 counted and the general note", first)
	}
	if len(second["notes"].([]any)) != 0 || second["repeated_notes"] != float64(1) {
		t.Errorf("second step = %v, want the general note counted as repeated", second)
	}
	if _, ok := first["note_packages"]; ok {
		t.Error("the short form gives note_packages, which no longer matches its notes")
	}
	if len(r.body["detail_note"]) == 0 {
		t.Error("the short form has no detail_note")
	}
	full, _ := planPage(t, c, map[string]any{"detail": "full", "limit": 3})
	for _, f := range full {
		s := firstStep(f)
		if len(s["packages"].([]any)) != 5 || len(s["notes"].([]any)) != 5 || len(s["note_packages"].([]any)) != 5 || s["list_packages"] != nil {
			t.Errorf("full step = %v, want every package, note and owner", s)
		}
	}
}

// TestACursorOfOnePlanFormIsBadRequestInTheOther checks R467 for detail.
func TestACursorOfOnePlanFormIsBadRequestInTheOther(t *testing.T) {
	c := bigPlanScan(t, 3, 1, 1)
	tests := []struct {
		name, from, to string
		ok             bool
	}{
		{"short cursor sent for full", "short", "full", false},
		{"default cursor sent for full", "", "full", false},
		{"full cursor sent for short", "full", "short", false},
		{"full cursor sent for the default", "full", "", false},
		{"default cursor sent for short", "", "short", true},
		{"full cursor sent for full", "full", "full", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := map[string]any{"limit": 1}
			if tt.from != "" {
				args["detail"] = tt.from
			}
			_, r := planPage(t, c, args)
			var next string
			_ = json.Unmarshal(r.body["next_cursor"], &next)
			args = map[string]any{"limit": 1, "cursor": next, "update_id": "repo|/r/app"}
			if tt.to != "" {
				args["detail"] = tt.to
			}
			r = c.tool("flare_repo_plan", args)
			if tt.ok == r.isError || (!tt.ok && r.code() != codeBadRequest) {
				t.Errorf("error %v, code %q, want ok %v", r.isError, r.code(), tt.ok)
			}
		})
	}
	if r := c.tool("flare_repo_plan", map[string]any{"update_id": "repo|/r/app", "detail": "tiny"}); !r.isError || r.code() != codeBadRequest {
		t.Errorf("detail tiny: %s, want bad_request", r.body)
	}
}

// TestTheShortPlanFitsMoreFoldersAPage measures R648 on a plan of 20
// folders, each with 22 list packages and their notes.
func TestTheShortPlanFitsMoreFoldersAPage(t *testing.T) {
	c := bigPlanScan(t, 20, 1, 22)
	counts := map[string]int{}
	for _, d := range []string{"short", "full"} {
		folders, r := planPage(t, c, map[string]any{"detail": d, "limit": 20})
		body, _ := json.Marshal(r.body)
		counts[d] = len(folders)
		t.Logf("%s: %d folders, %d bytes", d, len(folders), len(body))
	}
	if counts["short"] != 20 || counts["full"] >= counts["short"] {
		t.Errorf("folders per page: short %d, full %d", counts["short"], counts["full"])
	}
}

// TestAShortPlanPageOverTheBudgetIsCutAndValid checks that the budget cut of
// R479 works on the short form: folders with 120 urgent packages are over
// the budget in the short form too, the page is cut, and the pages walked
// with next_cursor give every folder once.
func TestAShortPlanPageOverTheBudgetIsCutAndValid(t *testing.T) {
	const folders = 12
	c := bigPlanScan(t, folders, 120, 3)
	args := map[string]any{"limit": 20}
	seen, pages, cut := map[string]bool{}, 0, false
	for {
		got, r := planPage(t, c, args)
		body, _ := json.Marshal(r.body)
		if len(body) > answerBudget {
			t.Fatalf("page %d is %d bytes, over the budget %d", pages, len(body), answerBudget)
		}
		var note string
		_ = json.Unmarshal(r.body["page_note"], &note)
		cut = cut || note != ""
		for _, f := range got {
			if seen[f["folder"].(string)] {
				t.Fatalf("folder %v came twice", f["folder"])
			}
			seen[f["folder"].(string)] = true
		}
		pages++
		var next *string
		_ = json.Unmarshal(r.body["next_cursor"], &next)
		if next == nil {
			break
		}
		args["cursor"] = *next
	}
	if !cut || len(seen) != folders {
		t.Errorf("cut %v and %d of %d folders in %d pages", cut, len(seen), folders, pages)
	}
}
