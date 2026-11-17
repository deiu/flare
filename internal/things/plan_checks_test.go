package things

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

// TestAnNpmPlanChecksWithTheScriptsOfItsPackageJSON checks dry run 4, P7
// (ruling R721): every step had no check while package.json had test and
// build scripts. The last step of an npm or pnpm folder gets npm test (or
// pnpm test) when scripts.test is there and is not the default script of
// npm init, and npm run build (or pnpm run build) when scripts.build is
// there. Only the keys come from the file; the command text is fixed.
func TestAnNpmPlanChecksWithTheScriptsOfItsPackageJSON(t *testing.T) {
	const defaultTest = `echo \"Error: no test specified\" && exit 1`
	tests := []struct {
		name     string
		lock     string
		manifest string // "" writes no file
		want     []string
	}{
		{"npm with test and build", "package-lock.json", `{"scripts": {"test": "vitest run", "build": "vite build"}}`, []string{"npm test", "npm run build"}},
		{"pnpm with test and build", "pnpm-lock.yaml", `{"scripts": {"build": "tsc", "test": "jest"}}`, []string{"pnpm test", "pnpm run build"}},
		{"the default test script of npm init is no test", "package-lock.json", `{"scripts": {"test": "` + defaultTest + `"}}`, []string{}},
		{"a script name with another case is not the script", "package-lock.json", `{"scripts": {"Test": "jest", "build:prod": "vite build"}}`, []string{}},
		{"a script that is not a string is not there", "package-lock.json", `{"scripts": {"test": 1, "build": ""}}`, []string{}},
		{"no scripts", "package-lock.json", `{"dependencies": {"x": "^1.0.0"}}`, []string{}},
		{"a package.json that does not parse", "package-lock.json", `{"scripts": {"test": "jest"`, []string{}},
		{"no package.json", "package-lock.json", "", []string{}},
		{"yarn gets none", "yarn.lock", `{"scripts": {"test": "jest"}}`, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			if tt.manifest != "" {
				if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(tt.manifest), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fs := []finding.Finding{
				fnd(dep(repo, tt.lock, "x", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
				fnd(dep(repo, tt.lock, "y", "2.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
			}
			steps := planOf(t, fs...)[0].Steps
			for i, s := range steps {
				want := []string{}
				if i == len(steps)-1 {
					want = tt.want
				}
				if !slices.Equal(s.Checks, want) {
					t.Errorf("checks of step %d (%s) = %q, want %q", i+1, s.Kind, s.Checks, want)
				}
			}
		})
	}
}
