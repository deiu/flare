package things

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
)

// TestAnNpmStepSaysThatTheCommandTakesTheNewestVersionAndNamesTheCooldown
// checks dry run 4, P2 (ruling R722): the commands took releases that were
// 1 to 6 days old, while the repo asked Dependabot for a cooldown of 14 days.
// Each npm and pnpm update and refresh step says that the command can take a
// newer version than the plan names, and names the cooldown of the repo in
// days when .github/dependabot.yml or .npmrc gives one. No command changes.
func TestAnNpmStepSaysThatTheCommandTakesTheNewestVersionAndNamesTheCooldown(t *testing.T) {
	const dependabot = "version: 2\nupdates:\n  - package-ecosystem: npm\n    directory: /\n    schedule:\n      interval: weekly\n    cooldown:\n      default-days: 14\n"
	tests := []struct {
		name   string
		lock   string
		files  map[string]string // relative to the repo
		newest bool              // the steps say that the command takes the newest version
		days   string            // the words of the cooldown, "" for none
	}{
		{"npm with no cooldown", "package-lock.json", nil, true, ""},
		{"pnpm with no cooldown", "pnpm-lock.yaml", nil, true, ""},
		{"a Dependabot cooldown", "package-lock.json", map[string]string{".github/dependabot.yml": dependabot}, true, "14 days"},
		{"a Dependabot cooldown in a .yaml file for pnpm", "pnpm-lock.yaml", map[string]string{".github/dependabot.yaml": dependabot}, true, "dependabot.yaml"},
		{"the highest semver days of an npm entry", "package-lock.json", map[string]string{".github/dependabot.yml": "updates:\n  - package-ecosystem: npm\n    cooldown:\n      semver-major-days: 30\n      semver-patch-days: 3\n"}, true, "30 days"},
		{"a cooldown of another ecosystem does not count", "package-lock.json", map[string]string{".github/dependabot.yml": "updates:\n  - package-ecosystem: pip\n    cooldown:\n      default-days: 14\n"}, true, ""},
		{"a Dependabot file that does not parse is no cooldown", "package-lock.json", map[string]string{".github/dependabot.yml": "updates: [\n"}, true, ""},
		{"a number of days out of bounds is no cooldown", "package-lock.json", map[string]string{".github/dependabot.yml": "updates:\n  - package-ecosystem: npm\n    cooldown:\n      default-days: 100000\n"}, true, ""},
		{"min-release-age of .npmrc", "package-lock.json", map[string]string{".npmrc": "# team rule\nmin-release-age=7\n"}, true, "7 days"},
		{"before of .npmrc", "package-lock.json", map[string]string{".npmrc": "before=2026-11-01\n"}, true, "before"},
		{"yarn gets no note", "yarn.lock", map[string]string{".github/dependabot.yml": dependabot}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			for name, body := range tt.files {
				path := filepath.Join(repo, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fs := []finding.Finding{
				fnd(dep(repo, tt.lock, "x", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
				fnd(dep(repo, tt.lock, "y", "2.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
			}
			for _, s := range planOf(t, fs...)[0].Steps {
				newest := slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "newest version") })
				if newest != tt.newest {
					t.Errorf("%s step notes = %q, want the newest version note %v", s.Kind, s.Notes, tt.newest)
				}
				cool := slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "cooldown") || strings.Contains(n, ".npmrc") })
				if cool != (tt.days != "") || tt.days != "" && !slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, tt.days) }) {
					t.Errorf("%s step notes = %q, want the cooldown %q", s.Kind, s.Notes, tt.days)
				}
				if slices.ContainsFunc(s.Commands, func(c string) bool { return strings.Contains(c, "--before") }) {
					t.Errorf("%s step commands = %q, want no command change", s.Kind, s.Commands)
				}
			}
		})
	}
	t.Run("a step with no command gets no note", func(t *testing.T) {
		// A name with a quote gets no command (UnsafeNote), so its refresh
		// step has none, and nothing that a command takes.
		f := fnd(dep(t.TempDir(), "package-lock.json", "bad'name", "1.0.0", indirect), "CVE-1", feed.SeverityHigh, bump("1.0.5"))
		s := stepOf(t, planOf(t, f)[0], StepRefresh)
		if len(s.Commands) != 0 || slices.ContainsFunc(s.Notes, func(n string) bool { return strings.Contains(n, "newest version") }) {
			t.Errorf("step = %+v, want no command and no note about the newest version", s)
		}
	})
}

// TestAnNpmStepGetsACommandThatKeepsTheCooldown checks ruling R728 (owner,
// 2026-11-17): an npm update or refresh step with commands, in a repo whose
// Dependabot file asks for a cooldown that the .npmrc does not set already,
// gets each of its commands again with --before set to the date of the scan
// minus the cooldown days, in a field of its own. The commands do not change.
func TestAnNpmStepGetsACommandThatKeepsTheCooldown(t *testing.T) {
	const dependabot = "updates:\n  - package-ecosystem: npm\n    cooldown:\n      default-days: 14\n"
	// 01:00 in Paris is still the day before in UTC, so the date is a UTC one.
	now := time.Date(2026, 11, 17, 0, 30, 0, 0, time.FixedZone("CET", 3600))
	tests := []struct {
		name  string
		lock  string
		files map[string]string
		now   time.Time
		want  bool
	}{
		{"npm with a Dependabot cooldown", "package-lock.json", map[string]string{".github/dependabot.yml": dependabot}, now, true},
		{"the .npmrc sets min-release-age", "package-lock.json", map[string]string{".github/dependabot.yml": dependabot, ".npmrc": "min-release-age=7\n"}, now, false},
		{"the .npmrc sets before", "package-lock.json", map[string]string{".github/dependabot.yml": dependabot, ".npmrc": "before=2026-11-01\n"}, now, false},
		{"pnpm", "pnpm-lock.yaml", map[string]string{".github/dependabot.yml": dependabot}, now, false},
		{"no cooldown", "package-lock.json", nil, now, false},
		{"no scan time", "package-lock.json", map[string]string{".github/dependabot.yml": dependabot}, time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			for name, body := range tt.files {
				path := filepath.Join(repo, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			fs := []finding.Finding{
				fnd(dep(repo, tt.lock, "x", "1.0.0", direct), "CVE-1", feed.SeverityHigh, bump("1.0.5")),
				fnd(dep(repo, tt.lock, "y", "2.0.0", indirect), "CVE-2", feed.SeverityHigh, bump("2.0.1")),
				fnd(dep(repo, tt.lock, "bad'name", "3.0.0", indirect), "CVE-3", feed.SeverityHigh, bump("3.0.1")),
			}
			got := BuildAt(fs, tt.now)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			for _, s := range got[0].Plan[0].Steps {
				var want []string
				if tt.want && len(s.Commands) > 0 {
					for _, c := range s.Commands {
						want = append(want, c+" --before=2026-11-02")
					}
				}
				if !slices.Equal(s.CooldownCommands, want) || (len(want) > 0) != (s.CooldownDays == 14) {
					t.Errorf("%s step: cooldown commands %q (%d days), want %q", s.Kind, s.CooldownCommands, s.CooldownDays, want)
				}
				if slices.ContainsFunc(s.Commands, func(c string) bool { return strings.Contains(c, "--before") }) {
					t.Errorf("%s step commands = %q, want them as they were", s.Kind, s.Commands)
				}
			}
		})
	}
	t.Run("a step with no command", func(t *testing.T) {
		repo := t.TempDir()
		if err := os.MkdirAll(filepath.Join(repo, ".github"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".github", "dependabot.yml"), []byte(dependabot), 0o600); err != nil {
			t.Fatal(err)
		}
		f := fnd(dep(repo, "package-lock.json", "bad'name", "3.0.0", indirect), "CVE-3", feed.SeverityHigh, bump("3.0.1"))
		s := stepOf(t, BuildAt([]finding.Finding{f}, now)[0].Plan[0], StepRefresh)
		if len(s.CooldownCommands) > 0 || s.CooldownDays != 0 {
			t.Errorf("step = %+v, want no cooldown form for a step with no command", s)
		}
	})
}

// TestAWorktreeWithAnotherCooldownIsNotFolded checks that sameSteps compares
// the cooldown commands (R611, R728): a linked worktree whose Dependabot file
// asks for a cooldown that the main tree does not ask for needs other
// commands, so it keeps a folder of its own; with the same file it folds.
func TestAWorktreeWithAnotherCooldownIsNotFolded(t *testing.T) {
	const dependabot = "updates:\n  - package-ecosystem: npm\n    cooldown:\n      default-days: 14\n"
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name      string
		mainFile  bool
		wantFolds bool
	}{
		{"the same cooldown folds", true, true},
		{"a cooldown in the worktree only does not fold", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			main, tree := t.TempDir(), t.TempDir()
			dirs := []string{tree}
			if c.mainFile {
				dirs = append(dirs, main)
			}
			for _, d := range dirs {
				if err := os.MkdirAll(filepath.Join(d, ".github"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, ".github", "dependabot.yml"), []byte(dependabot), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			mc := dep(main, "package-lock.json", "left-pad", "1.0.0", direct)
			mc.Location.Group = main
			tc := dep(tree, "package-lock.json", "left-pad", "1.0.0", direct)
			tc.Location.Group = main
			got := BuildAt([]finding.Finding{
				fnd(mc, "CVE-1", feed.SeverityHigh, bump("1.0.1")),
				fnd(tc, "CVE-1", feed.SeverityHigh, bump("1.0.1")),
			}, now)
			if len(got) != 1 {
				t.Fatalf("things = %q, want one", ids(got))
			}
			if folds := len(got[0].Plan) == 1; folds != c.wantFolds {
				t.Errorf("%d plan folders, want the worktree folded %v", len(got[0].Plan), c.wantFolds)
			}
		})
	}
}
