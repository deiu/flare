package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// formulaFeed is the test feed plus a product of kind formula (foo-upstream,
// listed by the formula foo) with an upstream record, and, when withBrew is
// set, a Homebrew record for foo. The golden feed stays as it is.
func formulaFeed(t *testing.T, withBrew bool) string {
	t.Helper()
	extra := t.TempDir()
	files := map[string]string{
		"mapping.jsonl":      `{"op":"put","id":"foo-upstream","product":{"id":"foo-upstream","kind":"formula","name":"Foo","formulas":["foo"],"cve_products":[{"vendor":"Foo","product":"Foo"}],"version_scheme":"dotted","exact":true}}` + "\n",
		"flare-macapp.jsonl": `{"op":"put","id":"CVE-2026-1111","vuln":{"id":"CVE-2026-1111","modified":"2026-11-01T00:00:00Z","kind":"vuln","summary":"A flaw in Foo","severity":{"level":"high","source":"cve.org"},"affected":[{"ecosystem":"Flare:macapp","package":"foo-upstream","ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.0"}]}],"action":{"type":"update_app","fixed_versions":["2.0"]}}]}}` + "\n",
	}
	if withBrew {
		files["homebrew.jsonl"] = `{"op":"put","id":"BREW-foo-CVE-2026-1112","vuln":{"id":"BREW-foo-CVE-2026-1112","aliases":["CVE-2026-1112"],"modified":"2026-11-01T00:00:00Z","kind":"vuln","summary":"foo flaw","severity":{"level":"high","source":"homebrew"},"affected":[{"ecosystem":"Homebrew","package":"foo","ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.0"}]}],"action":{"type":"brew_upgrade","fixed_versions":["2.0"]}}]}}` + "\n"
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(extra, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return builtFeed(t, "seq1", extra)
}

func TestAFormulaIsCheckedUpstreamOnlyWhenHomebrewHasNoRecordForIt(t *testing.T) {
	for _, tt := range []struct {
		name      string
		withBrew  bool
		wantEco   string
		wantName  string
		wantAfter string
	}{
		{"no Homebrew record: upstream product", false, "Flare:macapp", "foo-upstream", "1.0"},
		{"a Homebrew record: Homebrew only", true, "Homebrew", "foo", "1.0_1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := codeOptions(t, formulaFeed(t, tt.withBrew))
			o.Areas = []string{AreaMac}
			if err := os.MkdirAll(filepath.Join(o.Root, "opt", "homebrew", "Cellar", "foo", "1.0_1"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, _, err := Run(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			var n int
			for _, f := range out.Findings {
				if f.Component.Kind != "formula" {
					continue
				}
				n++
				c := f.Component
				if c.Ecosystem != tt.wantEco || c.Name != tt.wantName || c.Version != tt.wantAfter {
					t.Errorf("finding of %s %s %s, want %s %s %s", c.Ecosystem, c.Name, c.Version, tt.wantEco, tt.wantName, tt.wantAfter)
				}
			}
			if n != 1 {
				t.Errorf("formula findings = %d, want 1 (keys %v)", n, keysOf(out.Findings))
			}
		})
	}
}
