package finding

import "testing"

// TestAnNpmRangeReachesTheFixOnlyWhenFlareReadsItRight checks the decision
// behind the "held by its parent" note (ruling R179). A range is known to
// hold the package back only when Flare reads every alternative the way npm
// does; any form it is not sure of is unknown, and the refresh command then
// stays as it was (doubt-means-not-sure). "reaches" asks for any version at
// or above the fix, because npm update moves the package to the highest
// version that the range allows.
func TestAnNpmRangeReachesTheFixOnlyWhenFlareReadsItRight(t *testing.T) {
	tests := []struct {
		name, rng, fix string
		reaches, known bool
	}{
		{"an exact version below the fix", "0.0.8", "0.2.4", false, true},
		{"an exact version with a v and an equals sign", "=v0.0.8", "0.2.4", false, true},
		{"the exact version of the fix", "0.2.4", "0.2.4", true, true},
		{"a caret inside the major", "^1.0.0", "1.2.6", true, true},
		{"a caret below the fix in the same major", "^1.0.0", "2.0.0", false, true},
		{"npm reads a caret on 0.0.x as exactly that patch", "^0.0.8", "0.0.9", false, true},
		{"a caret on 0.x stays in the minor", "^0.2.1", "0.3.0", false, true},
		{"a caret on 0.x allows a later patch", "^0.2.1", "0.2.4", true, true},
		{"a caret with a wildcard patch on 0.0", "^0.0.x", "0.1.0", false, true},
		{"a tilde stays in the minor", "~1.2.3", "1.3.0", false, true},
		{"a tilde allows a later patch", "~1.2.3", "1.2.9", true, true},
		{"a partial version is a wildcard", "1.2", "1.3.0", false, true},
		{"an x range", "1.x", "1.9.0", true, true},
		{"a star", "*", "9.9.9", true, true},
		{"an empty range is a star", "", "9.9.9", true, true},
		{"a lower bound has no upper end", ">=0.0.8", "5.0.0", true, true},
		{"an upper bound below the fix", "<1.0.0", "1.0.0", false, true},
		{"an inclusive upper bound at the fix", "<=1.0.0", "1.0.0", true, true},
		{"a space after the operator", ">= 1.0.0 < 2.0.0", "1.5.0", true, true},
		{"two bounds", ">=1.0.0 <1.2.0", "1.2.0", false, true},
		{"a hyphen range with a partial end", "1.0.0 - 1.2", "1.2.9", true, true},
		{"a hyphen range below the fix", "1.0.0 - 1.2.3", "1.2.4", false, true},
		{"an alternative above the fix reaches it", "0.0.8 || ^2.0.0", "1.0.0", true, true},
		{"all alternatives below the fix", "0.0.8 || ^0.1.0", "1.0.0", false, true},
		{"one unknown alternative with none reaching the fix", "0.0.8 || latest", "1.0.0", false, false},
		{"a reading alternative that reaches the fix beats an unknown one", "latest || ^1.0.0", "1.2.0", true, true},
		{"a dist-tag", "latest", "1.0.0", false, false},
		{"an npm alias", "npm:other@^1.0.0", "1.2.0", false, false},
		{"a file path", "file:../x", "1.0.0", false, false},
		{"a git URL", "git+https://example.com/x.git#v1", "1.0.0", false, false},
		{"a prerelease in the range", "1.0.0-beta.1", "1.0.0", false, false},
		{"a prerelease fix", "^1.0.0", "1.2.0-rc.1", false, false},
		{"a fix that is not x.y.z", "^1.0.0", "1.2", false, false},
		{">1.2 starts at 1.3.0", ">1.2", "1.3.0", true, true},
		{">1.2 has nothing in 1.2.x", ">1.2 <1.3.0", "1.2.9", false, true},
		{">1 starts at 2.0.0", ">1 <2.5.0", "2.0.0", true, true},
		{">1 has nothing in 1.x", ">1 <2.0.0", "1.5.0", false, true},
		{"<1.2 stops before 1.2.0", "<1.2", "1.2.0", false, true},
		{"<=1.2 holds 1.2.x", "<=1.2", "1.2.9", true, true},
		{"<=1.2 stops before 1.3.0", "<=1.2", "1.3.0", false, true},
		{"<=1 holds 1.x", "<=1", "1.9.9", true, true},
		{"<=1 stops before 2.0.0", "<=1", "2.0.0", false, true},
		{"~1 holds the major", "~1", "1.9.0", true, true},
		{"~1 stops before the next major", "~1", "2.0.0", false, true},
		{"^0.0 is the 0.0.x line", "^0.0", "0.0.9", true, true},
		{"^0.0 stops before 0.1.0", "^0.0", "0.1.0", false, true},
		{"^0.x holds 0.x", "^0.x", "0.9.0", true, true},
		{"^0.x stops before 1.0.0", "^0.x", "1.0.0", false, true},
		{"an exclusive lower bound at the fix keeps an empty range empty", ">0.1.1 <=0.1.1", "0.1.1", false, true},
		{"a comma", ">=1.0.0, <2.0.0", "1.5.0", false, false},
		{"a number after a wildcard", "1.x.3", "1.5.0", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reaches, known := npmRangeReaches(tt.rng, tt.fix)
			if reaches != tt.reaches || known != tt.known {
				t.Errorf("npmRangeReaches(%q, %q) = reaches %v, known %v; want %v, %v", tt.rng, tt.fix, reaches, known, tt.reaches, tt.known)
			}
		})
	}
}
