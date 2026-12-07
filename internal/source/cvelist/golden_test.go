package cvelist

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/mapping"
	mappingdata "github.com/deiu/flare/mapping"
)

// update rewrites every want.json of the golden set from the converter's
// current output. Read each rewritten file against its why.txt before you
// commit it.
var update = flag.Bool("update", false, "rewrite the want.json files of the pipeline golden set")

const goldenDir = "../../../testdata/golden/pipeline/cvelist"

// TestCVEListConversionMatchesTheGoldenSet converts each upstream CVE record
// in testdata/golden/pipeline/cvelist with the mapping built into the binary,
// as the pipeline does, with the release dates of its releases.json when it
// has one, and compares the Result byte for byte with its
// want.json. A conversion error is written as {"error": true}.
func TestCVEListConversionMatchesTheGoldenSet(t *testing.T) {
	m, err := mapping.Parse(mappingdata.Products, "embedded products.yaml")
	if err != nil {
		t.Fatal(err)
	}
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
			// A case may give the release dates of the products with a date
			// rule; without the file, the conversion has none, as on a
			// first run whose release fetch failed.
			var dates ReleaseDates
			if b, err := os.ReadFile(filepath.Join(dir, "releases.json")); err == nil {
				if err := json.Unmarshal(b, &dates); err != nil {
					t.Fatalf("releases.json: %v", err)
				}
			}
			var gotJSON []byte
			res, convErr := Convert(input, m, dates)
			if convErr != nil {
				gotJSON, err = json.MarshalIndent(map[string]bool{"error": true}, "", "  ")
			} else {
				gotJSON, err = json.MarshalIndent(res, "", "  ")
			}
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
