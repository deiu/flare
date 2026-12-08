package version

import (
	"errors"
	"testing"
)

func TestCompare(t *testing.T) {
	tests := []struct {
		name      string
		eco, a, b string
		want      int
		notComp   bool
	}{
		{"Debian epoch and security suffix is newer", "Debian:12", "1:2.30-1+deb11u1", "1:2.30-1", 1, false},
		{"Alpine revision compares as a number", "Alpine:v3.20", "1.2.3-r1", "1.2.3-r10", -1, false},
		{"Ubuntu uses Debian rules", "Ubuntu:22.04:LTS", "3.0.2-0ubuntu1.10", "3.0.2-0ubuntu1.9", 1, false},
		{"PyPI release candidate is older than the release", "PyPI", "1.0rc1", "1.0", -1, false},
		{"PyPI epoch beats a higher release", "PyPI", "1!1.0", "2.0", 1, false},
		{"PyPI post release is newer", "PyPI", "2.31.0.post1", "2.31.0", 1, false},
		{"PyPI dev release is older", "PyPI", "1.0.dev3", "1.0", -1, false},
		{"npm prerelease is older than the release", "npm", "1.2.3-beta.1", "1.2.3", -1, false},
		{"VSCode compares as semver", "VSCode", "2026.1.0", "2025.12.9", 1, false},
		{"Go stdlib compares like Go", "Go:stdlib", "go1.22.3", "1.22.2", 1, false},
		{"Go newer minor wins", "Go", "1.22.0", "1.21.9", 1, false},
		{"Go toolchain prefix is ignored", "Go", "go1.22.1", "1.22.1", 0, false},
		{"Go v prefix is ignored", "Go", "v1.22.1", "1.22.1", 0, false},
		{"Homebrew revision is newer than no revision", "Homebrew", "2.9.3_1", "2.9.3", 1, false},
		{"Homebrew revision compares as a number", "Homebrew", "2.9.3_10", "2.9.3_9", 1, false},
		{"Homebrew new version beats an old revision", "Homebrew", "3.0", "2.9.3_9", 1, false},
		{"Homebrew equal versions are equal", "Homebrew", "2.9.3_0", "2.9.3", 0, false},
		{"dotted parts compare as numbers", "Flare:macapp", "131.0.6778.86", "131.0.6778.9", 1, false},
		{"dotted missing parts count as zero", "Flare:runtime", "3.12", "3.12.0", 0, false},
		{"dotted leading v is ignored", "Flare:apple-os", "v15.5", "15.4.1", 1, false},
		{"dotted browser extension", "Flare:browser-extension", "1.2.3", "1.10.0", -1, false},
		{"dotted letter suffix: the numeric part decides when it differs", "Flare:macapp", "3.6.4", "1.1.1zg", 1, false},
		{"dotted letter suffix on both sides", "Flare:macapp", "1.14.11b", "1.19.9b", -1, false},
		{"dotted prerelease suffix below a higher release", "Flare:macapp", "3.0.0-beta1", "3.0.1", -1, false},
		{"dotted equal versions with one suffix are equal", "Flare:macapp", "1.19.9b", "1.19.9b", 0, false},
		{"dotted suffix with an equal numeric part is not comparable", "Flare:macapp", "1.1.1za", "1.1.1zg", 0, true},
		{"dotted suffix against the bare release is not comparable", "Flare:macapp", "1.1.1", "1.1.1zg", 0, true},
		{"dotted release is above its pre-release word", "Flare:macapp", "3.7.7", "3.7.7beta2", 1, false},
		{"dotted pre-release word with a hyphen is below its release", "Flare:macapp", "3.0.0-beta1", "3.0.0", -1, false},
		{"dotted beta is below rc", "Flare:macapp", "2.0-beta3", "2.0rc1", -1, false},
		{"dotted alpha is below beta", "Flare:macapp", "2.0alpha", "2.0-beta", -1, false},
		{"dotted pre-release number orders the same word", "Flare:macapp", "2.0beta1", "2.0beta2", -1, false},
		{"dotted pre-release word with no number is the first", "Flare:macapp", "2.0beta", "2.0beta2", -1, false},
		{"dotted pre-release hyphen and case do not count", "Flare:macapp", "2.0-RC1", "2.0rc1", 0, false},
		{"dotted preview orders only against itself", "Flare:macapp", "2.0-preview1", "2.0-preview2", -1, false},
		{"dotted preview against beta is not comparable", "Flare:macapp", "2.0-preview1", "2.0-beta1", 0, true},
		{"dotted preview is below its release", "Flare:macapp", "2.0-pre", "2.0", -1, false},
		{"dotted single letter against the release is not comparable", "Flare:macapp", "1.19.9b", "1.19.9", 0, true},
		{"dotted pre-release word against a single letter is not comparable", "Flare:macapp", "2.0beta1", "2.0b", 0, true},
		{"dotted pre-release word against a letter release is not comparable", "Flare:macapp", "1.1.1zg", "1.1.1beta1", 0, true},
		{"dotted other word against the release is not comparable", "Flare:macapp", "2.0-final", "2.0", 0, true},
		{"Homebrew release is above its pre-release word", "Homebrew", "2.0rc1_1", "2.0", -1, false},
		// Zoom writes its build number after the version (ruling R432).
		{"dotted build number in parentheses is ignored", "Flare:macapp", "7.1.9 (88375)", "5.2.0", 1, false},
		{"dotted build number does not change an equal version", "Flare:macapp", "7.1.9 (88375)", "7.1.9", 0, false},
		{"dotted build numbers alone do not order two versions", "Flare:macapp", "7.1.9 (88375)", "7.1.9 (90000)", 0, false},
		{"dotted build number with a leading v", "Flare:macapp", "v7.1.9 (88375)", "7.2", -1, false},
		{"dotted letters in the parentheses are not comparable", "Flare:macapp", "1.0 (12a)", "1.0", 0, true},
		{"dotted text after the build number is not comparable", "Flare:macapp", "7.1.9 (88375) beta", "7.1.9", 0, true},
		{"dotted empty parentheses are not comparable", "Flare:macapp", "7.1.9 ()", "7.1.9", 0, true},
		{"dotted wildcard is not comparable", "Flare:macapp", "1.x", "2.0", 0, true},
		{"dotted text in a part is not comparable", "Flare:macapp", "1.0 (beta)", "1.0", 0, true},
		{"dotted text after a space is not comparable", "Flare:macapp", "1.0 (beta)", "2.0", 0, true},
		{"dotted text in the other version is not comparable", "Flare:macapp", "1.0", "1.0 (beta)", 0, true},
		{"dotted empty version is not comparable", "Flare:macapp", "", "1.0", 0, true},
		{"Homebrew text in a part is not comparable", "Homebrew", "1.1.1w", "1.1.1", 0, true},
		{"npm file path is not comparable", "npm", "file:../x", "1.0.0", 0, true},
		{"npm git URL is not comparable", "npm", "github:user/repo#abc123", "1.0.0", 0, true},
		{"npm dist tag is not comparable", "npm", "latest", "0.0.1", 0, true},
		{"npm four numbers are not comparable", "npm", "1.2.3.4", "1.2.3", 0, true},
		{"VSCode four numbers are not comparable", "VSCode", "1.2.3.4", "1.2.3", 0, true},
		{"VSCode text is not comparable", "VSCode", "latest", "1.2.3", 0, true},
		{"Go branch name is not comparable", "Go", "master", "1.0.0", 0, true},
		{"Go pseudo text after the go prefix is not comparable", "Go:toolchain", "gonext", "1.22.0", 0, true},
		{"PyPI text is not comparable", "PyPI", "not a version", "1.0", 0, true},
		{"Debian text is not comparable", "Debian:12", "latest", "1.0-1", 0, true},
		{"Ubuntu text with a space is not comparable", "Ubuntu:22.04:LTS", "1.0 beta", "1.0-1", 0, true},
		{"Alpine text is not comparable", "Alpine:v3.20", "latest", "1.0-r0", 0, true},
		{"unknown ecosystem is not comparable", "Nowhere", "1.0", "1.0", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Compare(tt.eco, tt.a, tt.b)
			if tt.notComp {
				if !errors.Is(err, ErrNotComparable) {
					t.Fatalf("Compare(%q, %q, %q) error = %v, want ErrNotComparable", tt.eco, tt.a, tt.b, err)
				}
				// The bad text must be refused in either argument position.
				if _, err := Compare(tt.eco, tt.b, tt.a); !errors.Is(err, ErrNotComparable) {
					t.Fatalf("Compare(%q, %q, %q) error = %v, want ErrNotComparable", tt.eco, tt.b, tt.a, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Compare(%q, %q, %q) error = %v", tt.eco, tt.a, tt.b, err)
			}
			if got != tt.want {
				t.Errorf("Compare(%q, %q, %q) = %d, want %d", tt.eco, tt.a, tt.b, got, tt.want)
			}
			back, err := Compare(tt.eco, tt.b, tt.a)
			if err != nil || back != -tt.want {
				t.Errorf("Compare(%q, %q, %q) = %d, %v, want %d", tt.eco, tt.b, tt.a, back, err, -tt.want)
			}
		})
	}
}

func TestMajor(t *testing.T) {
	tests := []struct {
		name         string
		eco, v, want string
		notComp      bool
	}{
		{"npm major is the first number", "npm", "6.2.1", "6", false},
		{"npm 0.x major keeps the minor", "npm", "0.4.2", "0.4", false},
		{"npm prerelease keeps the first number", "npm", "7.0.0-beta.1", "7", false},
		{"PyPI major is the first number", "PyPI", "2.31.0", "2", false},
		{"VSCode major is the first number", "VSCode", "2026.1.0", "2026", false},
		{"Go module major is the first number", "Go", "v1.9.1", "1", false},
		{"Go module v0 minors are one line", "Go", "0.61.0", "0", false},
		{"Go module incompatible major is the first number", "Go", "28.2.2+incompatible", "28", false},
		{"Go stdlib major line is two numbers", "Go:stdlib", "1.22.3", "1.22", false},
		{"Go stdlib accepts the go prefix", "Go:stdlib", "go1.22.3", "1.22", false},
		{"Go toolchain major line is two numbers", "Go:toolchain", "1.23.0", "1.23", false},
		{"runtime major line is two numbers", "Flare:runtime", "3.12.1", "3.12", false},
		// Major reads only the leading digits of each part, so a build number
		// never changes the line (ruling R432).
		{"a build number does not change the line", "Flare:runtime", "3.12 (5)", "3.12", false},
		{"apple os major is the first number", "Flare:apple-os", "15.5", "15", false},
		{"Homebrew major ignores the revision", "Homebrew", "2.9.3_1", "2", false},
		{"Mac app has no major rule", "Flare:macapp", "131.0.6778.86", "", false},
		{"browser extension major is the first number", "Flare:browser-extension", "1.2.3", "1", false},
		{"npm four numbers are not comparable", "npm", "1.2.3.4", "", true},
		{"Debian has no major rule", "Debian:12", "1.2-3", "", false},
		{"Alpine has no major rule", "Alpine:v3.20", "1.2.3-r1", "", false},
		{"Ubuntu has no major rule", "Ubuntu:22.04:LTS", "3.0.2-0ubuntu1", "", false},
		{"runtime with one number is not comparable", "Flare:runtime", "3", "", true},
		{"dotted text is not comparable", "Flare:macapp", "beta", "", true},
		{"npm text is not comparable", "npm", "latest", "", true},
		{"unknown ecosystem is not comparable", "Nowhere", "1.0", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Major(tt.eco, tt.v)
			if tt.notComp {
				if !errors.Is(err, ErrNotComparable) {
					t.Fatalf("Major(%q, %q) error = %v, want ErrNotComparable", tt.eco, tt.v, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Major(%q, %q) error = %v", tt.eco, tt.v, err)
			}
			if got != tt.want {
				t.Errorf("Major(%q, %q) = %q, want %q", tt.eco, tt.v, got, tt.want)
			}
		})
	}
}
