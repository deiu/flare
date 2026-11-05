package osvjson

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
)

// update rewrites every want.json of the golden set from the converter's
// current output. Read each rewritten file against its why.txt before you
// commit it.
var update = flag.Bool("update", false, "rewrite the want.json files of the pipeline golden set")

const goldenDir = "../../testdata/golden/pipeline/osv"

// goldenWant is the shape of want.json: the records by shard and the warnings.
type goldenWant struct {
	Records  map[string]feed.Record
	Warnings []string
}

// TestOSVConversionMatchesTheGoldenSet converts each upstream record in
// testdata/golden/pipeline/osv and compares the result byte for byte with its
// want.json. The set freezes real upstream shapes, so a converter change that
// alters one of them shows as a diff to judge by hand, not as a silent drift
// in the published feed.
func TestOSVConversionMatchesTheGoldenSet(t *testing.T) {
	cases, err := os.ReadDir(goldenDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("the golden set has no case")
	}
	for _, c := range cases {
		if !c.IsDir() {
			continue
		}
		dir := filepath.Join(goldenDir, c.Name())
		t.Run(c.Name(), func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join(dir, "input.json"))
			if err != nil {
				t.Fatal(err)
			}
			v, err := Parse(input)
			if err != nil {
				t.Fatal(err)
			}
			// The pipeline converts a record once in the run of each
			// ecosystem it syncs, so the case does the same for each distinct
			// base among the affected packages and merges the shards.
			got := goldenWant{Records: map[string]feed.Record{}}
			for _, base := range ecosystemBases(v) {
				recs, warns := Convert(v, base)
				for shard, rec := range recs {
					got.Records[shard] = rec
				}
				got.Warnings = append(got.Warnings, warns...)
			}
			gotJSON, err := json.MarshalIndent(got, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			gotJSON = append(gotJSON, '\n')
			wantPath := filepath.Join(dir, "want.json")
			if *update {
				if err := os.WriteFile(wantPath, gotJSON, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			if skipKnownBug(t, dir) {
				return
			}
			want, err := os.ReadFile(wantPath)
			if err != nil {
				t.Fatalf("no want.json: run with -update and check the output by hand: %v", err)
			}
			if string(want) != string(gotJSON) {
				t.Errorf("output differs from want.json (why.txt: %s)\n%s", readWhy(dir), lineDiff(string(want), string(gotJSON)))
			}
		})
	}
}

// ecosystemBases returns the distinct ecosystem bases (the text before ":")
// of the affected packages, in order of first appearance.
func ecosystemBases(v Vuln) []string {
	var bases []string
	for _, a := range v.Affected {
		base, _, _ := strings.Cut(a.Package.Ecosystem, ":")
		if base != "" && !slices.Contains(bases, base) {
			bases = append(bases, base)
		}
	}
	return bases
}

// skipKnownBug skips the subtest when the case folder has a known-bug.txt, so
// a case that shows a converter bug stays in the set without failing the run
// until the bug is fixed.
func skipKnownBug(t *testing.T, dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "known-bug.txt"))
	if err != nil {
		return false
	}
	t.Skip("known bug: " + strings.TrimSpace(string(b)))
	return true
}

func readWhy(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "why.txt"))
	return strings.TrimSpace(string(b))
}

// lineDiff lists the lines that differ between want and got, with their line
// numbers, so a failure shows what changed without an external tool.
func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var out strings.Builder
	for i := 0; i < len(w) || i < len(g); i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			fmt.Fprintf(&out, "line %d\n  want: %s\n  got:  %s\n", i+1, wl, gl)
		}
	}
	return out.String()
}
