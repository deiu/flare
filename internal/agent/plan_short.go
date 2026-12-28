package agent

import (
	"encoding/json"
	"fmt"
	"slices"
)

// The two forms of flare_repo_plan (ruling R648). The full form is the plan
// as the scan wrote it. The short form leaves out what the agent needs only
// on request: the packages of a step that are below the urgent tiers, and the
// notes that were written only for those packages. A plan of a big repo gave
// 4 folders a page in the full form, because the same long notes of list
// packages came back in every folder.
const (
	detailShort = "short"
	detailFull  = "full"
)

// detailNote is the sentence that tells the agent how to get the rest.
const detailNote = `Short form: each step lists only its packages of tier notify and top (and all packages of an other step), and counts the others in list_packages. A note that was written only for a package that is not listed is left out (left_out_notes counts them), and in an update, refresh or major step a note that is already on this page, in an earlier step, is not given again (repeated_notes counts them). Send detail "full" for every package and note.`

// detailParam is the input parameter of flare_repo_plan that picks the form.
var detailParam = param{name: "detail", schema: map[string]any{"type": "string", "enum": []string{detailShort, detailFull},
	"description": "short (the default) lists only the urgent packages of each step and the notes that matter for them, and counts the rest. full gives every package and every note."}}

// detailOf checks the detail argument and returns the form to use. An empty
// argument is the short form.
func detailOf(a toolArgs) (string, error) {
	switch a.Detail {
	case "", detailShort:
		return detailShort, nil
	case detailFull:
		return detailFull, nil
	}
	return "", fail(codeBadRequest, "detail must be %q or %q", detailShort, detailFull)
}

// shortPlan gives the short form of the folders of one page. A step or
// package of a shape that this code does not know is kept as it is, so a
// plan of another build is never cut by mistake (doubt means keep).
func shortPlan(folders []json.RawMessage) ([]json.RawMessage, error) {
	given := map[string]bool{}
	out := make([]json.RawMessage, 0, len(folders))
	for _, raw := range folders {
		var folder map[string]any
		if err := json.Unmarshal(raw, &folder); err != nil {
			return nil, fmt.Errorf("read a plan folder: %w", err)
		}
		if steps, ok := folder["steps"].([]any); ok {
			for _, s := range steps {
				if step, ok := s.(map[string]any); ok {
					shortStep(step, given)
				}
			}
		}
		body, err := json.Marshal(folder)
		if err != nil {
			return nil, err
		}
		out = append(out, body)
	}
	return out, nil
}

// shortStep cuts one step in place. given holds the notes that earlier steps
// of the page already gave.
//
// A note is left out only when the step says whom it was written for
// (note_packages, which the scan sets from the packages that made the note,
// never from its words) and none of them is kept. A general note has no
// owner and stays, and so does every note of a step with no note_packages,
// as in a plan of an older scan.
//
// The repeat check is for the update, refresh and major steps only: the
// notes of another step (the Go version steps) are lines of an ordered
// list, and a line that is left out breaks it.
func shortStep(step map[string]any, given map[string]bool) {
	kind := fmt.Sprint(step["kind"])
	kept := map[string]bool{}
	if pkgs, ok := step["packages"].([]any); ok {
		keep := []any{}
		dropped := 0
		for _, p := range pkgs {
			pkg, ok := p.(map[string]any)
			name, _ := pkg["name"].(string)
			tier, _ := pkg["tier"].(string)
			// A package with no tier comes from a scan that did not set
			// it: it stays, because Flare cannot say that it is not urgent.
			// An other step (such as check_advisory) has no command to carry
			// its context, so its packages stay in the short form too.
			if !ok || kind == "other" || tier == "" || tier == "notify" || tier == "top" {
				keep = append(keep, p)
				kept[name] = true
				continue
			}
			dropped++
		}
		step["packages"] = keep
		if dropped > 0 {
			step["list_packages"] = dropped
		}
	}
	notes, ok := step["notes"].([]any)
	if !ok {
		return
	}
	owners, _ := step["note_packages"].([]any)
	// The owners are only for this cut; the short form does not give them,
	// because they would have to be cut with the notes.
	delete(step, "note_packages")
	repeatable := slices.Contains([]string{"update", "refresh", "major"}, kind)
	keepNotes := []any{}
	left, repeated := 0, 0
	for i, n := range notes {
		note, isText := n.(string)
		if isText && i < len(owners) && leftOut(owners[i], kept) {
			left++
			continue
		}
		if isText && repeatable {
			if given[note] {
				repeated++
				continue
			}
			given[note] = true
		}
		keepNotes = append(keepNotes, n)
	}
	step["notes"] = keepNotes
	if left > 0 {
		step["left_out_notes"] = left
	}
	if repeated > 0 {
		step["repeated_notes"] = repeated
	}
}

// leftOut says that a note was written for packages and that none of them is
// kept in this step. An owner list that is empty, or not a list of names,
// is a general note and is never left out.
func leftOut(owner any, kept map[string]bool) bool {
	names, ok := owner.([]any)
	if !ok || len(names) == 0 {
		return false
	}
	for _, n := range names {
		name, ok := n.(string)
		if !ok || kept[name] {
			return false
		}
	}
	return true
}
