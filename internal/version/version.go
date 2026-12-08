// Package version compares versions the way each OSV ecosystem does, and
// names the major line of a version. The matcher uses it to decide whether an
// installed version is affected and which fixed version is in the same major.
package version

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/osv-scalibr/semantic"
)

// ErrNotComparable means a version, or its ecosystem, has no ordering rule.
// Callers lower the confidence to not_sure instead of guessing.
var ErrNotComparable = errors.New("version not comparable")

// Compare returns -1, 0 or 1 when a is older than, equal to or newer than b
// under the rules of ecosystem. Any failure wraps ErrNotComparable.
//
// Debian, Alpine and Ubuntu ecosystems carry a release suffix ("Debian:12");
// the suffix does not change the rule. "Go:stdlib" and "Go:toolchain" are this
// package's names for the Go standard library and toolchain lines; callers pass
// them for the packages "stdlib" and "toolchain". Both compare like "Go".
//
// The osv-scalibr parsers accept any text and still return an ordering, so
// every version is checked against the shape of its ecosystem first. Without
// that, a npm "file:../x" or "latest" would compare as older than every
// release, and the matcher would report a certain finding for a non-version.
func Compare(ecosystem, a, b string) (int, error) {
	base := baseEcosystem(ecosystem)
	if base == "Go" {
		a, b = trimGoPrefix(a), trimGoPrefix(b)
	}
	if err := validate(base, a); err != nil {
		return 0, err
	}
	if err := validate(base, b); err != nil {
		return 0, err
	}
	switch base {
	case "npm", "PyPI", "Debian", "Alpine", "Ubuntu":
		return compareSemantic(ecosystem, a, b)
	case "Go":
		return compareSemantic("Go", a, b)
	case "VSCode":
		// osv-scalibr has no VSCode ecosystem; extensions use semver.
		return compareSemver(a, b)
	case "Homebrew":
		return compareHomebrew(a, b)
	case "Flare:macapp", "Flare:runtime", "Flare:apple-os", "Flare:browser-extension":
		return compareDotted(a, b)
	}
	return 0, fmt.Errorf("compare %q and %q: unknown ecosystem %q: %w", a, b, ecosystem, ErrNotComparable)
}

// Major returns the part of v that names its major line, or "" when the
// ecosystem has no major rule. Debian, Alpine and Ubuntu fixes always stay in
// the same release, so they have none. A Mac app updates itself to the newest
// release, so it has none either (ruling R26): the fix is the lowest fixed
// version above the installed one.
//
// Go standard library and toolchain versions are lines of two numbers ("1.22"),
// while Go modules use the first number, also before 1.0 (0.61 and 0.62 are
// one line). "Go:stdlib" and "Go:toolchain" are this
// package's names for those two lines; callers pass them for the packages
// "stdlib" and "toolchain". Plain "Go" is a module. In the same way,
// "Flare:runtime:node" is the Node.js line; other runtimes, such as Python
// ("3.12"), are lines of two numbers.
func Major(ecosystem, v string) (string, error) {
	base := baseEcosystem(ecosystem)
	if base == "Go" {
		v = trimGoPrefix(v)
	}
	if err := validate(base, v); err != nil {
		return "", err
	}
	switch ecosystem {
	case "Go:stdlib", "Go:toolchain":
		return firstNumbers(v, 2)
	case "Flare:runtime:node":
		// Node.js release lines are majors ("26"), and before 1.0 they were
		// minors ("0.12"), as semver reads them.
		return semverMajor(v)
	case "Flare:runtime":
		return firstNumbers(v, 2)
	case "Flare:macapp":
		// The number is still read, so that a version that is not dotted is
		// not comparable here, as it is in Compare.
		if _, err := firstNumbers(v, 1); err != nil {
			return "", err
		}
		return "", nil
	case "Flare:apple-os", "Flare:browser-extension":
		return firstNumbers(v, 1)
	case "Homebrew":
		rest, _ := splitRevision(v)
		return firstNumbers(rest, 1)
	case "Go":
		// A Go module major above 1 changes the module path, so every v0
		// minor is one path and one line for the go command (ruling R174).
		// npm and PyPI differ: their caret ranges treat a 0.x minor as
		// breaking, so their update tools cannot cross it. A move from v0 to
		// v1 is still a new major although the path is the same: v1 is the
		// first version with Go's compatibility promise, so it can break
		// code like a major.
		return firstNumbers(v, 1)
	case "npm", "PyPI", "VSCode":
		return semverMajor(v)
	}
	switch baseEcosystem(ecosystem) {
	case "Debian", "Alpine", "Ubuntu":
		return "", nil
	}
	return "", fmt.Errorf("major of %q: unknown ecosystem %q: %w", v, ecosystem, ErrNotComparable)
}

// baseEcosystem drops the release suffix: "Debian:12" is "Debian". The Flare
// ecosystems keep their name because the part after the colon is the ecosystem
// itself, except a runtime line name: "Flare:runtime:node" is "Flare:runtime".
func baseEcosystem(ecosystem string) string {
	if strings.HasPrefix(ecosystem, "Flare:runtime:") {
		return "Flare:runtime"
	}
	if strings.HasPrefix(ecosystem, "Flare:") {
		return ecosystem
	}
	base, _, _ := strings.Cut(ecosystem, ":")
	return base
}

// trimGoPrefix removes the "go" of toolchain names ("go1.22.1") and the "v" of
// module versions ("v1.22.1").
func trimGoPrefix(v string) string {
	if rest, ok := strings.CutPrefix(v, "go"); ok {
		return rest
	}
	return strings.TrimPrefix(v, "v")
}

var (
	// semverShape allows at most three numbers: the osv-scalibr semver parser
	// folds a fourth number into build metadata and so orders 1.2.3.4 before
	// 1.2.3.
	semverShape = regexp.MustCompile(`^v?\d+(\.\d+){0,2}(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	// pep440Shape is the canonical public version regex of PEP 440, Appendix B,
	// without the legacy fallback of older tools.
	pep440Shape = regexp.MustCompile(`(?i)^v?(?:(?:[0-9]+!)?[0-9]+(?:\.[0-9]+)*` +
		`(?:[-_.]?(?:a|b|c|rc|alpha|beta|pre|preview)[-_.]?[0-9]*)?` +
		`(?:(?:-[0-9]+)|(?:[-_.]?(?:post|rev|r)[-_.]?[0-9]*))?` +
		`(?:[-_.]?dev[-_.]?[0-9]*)?)(?:\+[a-z0-9]+(?:[-_.][a-z0-9]+)*)?$`)
	debianShape = regexp.MustCompile(`^([0-9]+:)?[0-9]\S*$`)
	alpineShape = regexp.MustCompile(`^[0-9]\S*$`)
)

// validate rejects text that is not a version of the ecosystem. Homebrew and
// the Flare ecosystems are checked by their own number parsing.
func validate(base, v string) error {
	var shape *regexp.Regexp
	switch base {
	case "npm", "Go", "VSCode":
		shape = semverShape
	case "PyPI":
		shape = pep440Shape
	case "Debian", "Ubuntu":
		shape = debianShape
	case "Alpine":
		shape = alpineShape
	default:
		return nil
	}
	if !shape.MatchString(v) {
		return fmt.Errorf("%q is not a %s version: %w", v, base, ErrNotComparable)
	}
	return nil
}

func compareSemantic(ecosystem, a, b string) (int, error) {
	va, err := semantic.Parse(a, ecosystem)
	if err != nil {
		return 0, fmt.Errorf("parse %q for %s: %v: %w", a, ecosystem, err, ErrNotComparable)
	}
	// Parse the second version too: CompareStr would not report a bad string
	// for every ecosystem the same way.
	vb, err := semantic.Parse(b, ecosystem)
	if err != nil {
		return 0, fmt.Errorf("parse %q for %s: %v: %w", b, ecosystem, err, ErrNotComparable)
	}
	c, err := va.Compare(vb)
	if err != nil {
		return 0, fmt.Errorf("compare %q and %q for %s: %v: %w", a, b, ecosystem, err, ErrNotComparable)
	}
	return sign(c), nil
}

func compareSemver(a, b string) (int, error) {
	c, err := semantic.ParseSemverVersion(a).Compare(semantic.ParseSemverVersion(b))
	if err != nil {
		return 0, fmt.Errorf("compare %q and %q: %v: %w", a, b, err, ErrNotComparable)
	}
	return sign(c), nil
}

// compareHomebrew compares the dotted version first, then the "_N" revision
// that Homebrew adds when it rebuilds a formula without a new upstream version.
func compareHomebrew(a, b string) (int, error) {
	restA, revA := splitRevision(a)
	restB, revB := splitRevision(b)
	if c, err := compareDotted(restA, restB); err != nil || c != 0 {
		return c, err
	}
	switch {
	case revA < revB:
		return -1, nil
	case revA > revB:
		return 1, nil
	}
	return 0, nil
}

// TrimHomebrewRevision returns the upstream version of a Homebrew version: the
// trailing "_N" revision is dropped ("3.6.4_1" is "3.6.4"). Upstream records
// know no revision.
func TrimHomebrewRevision(v string) string {
	rest, _ := splitRevision(v)
	return rest
}

// splitRevision splits a trailing "_N" revision. A version without one has
// revision 0, so "2.9.3" and "2.9.3_0" are equal.
func splitRevision(v string) (string, uint64) {
	i := strings.LastIndex(v, "_")
	if i < 0 {
		return v, 0
	}
	n, err := strconv.ParseUint(v[i+1:], 10, 64)
	if err != nil {
		// Leave the text in place; the dotted parse rejects it.
		return v, 0
	}
	return v[:i], n
}

// compareDotted compares versions made of numbers and dots. A missing part
// counts as zero, so "3.12" equals "3.12.0".
//
// The last part may carry a short suffix after its number: letters ("1.1.1zg",
// "1.19.9b"), a pre-release word ("3.7.7beta2"), or a hyphen and a word
// ("3.0.0-beta1"), as OpenSSL letter releases, Zen builds and prereleases
// write it (rulings R65 and R841). The numbers decide when they differ,
// whatever the suffixes: 3.6.4 is above 1.1.1zg. When the numbers are equal, a version
// with no suffix is above one with a pre-release suffix (3.7.7 is above
// 3.7.7beta2), and two pre-release suffixes order as compareSuffixes says.
// Any other pair of different suffixes ("1.1.1za" and "1.1.1zg", "1.1.1" and
// "1.1.1zg", "1.19.9b" and "1.19.9", "beta1" and "b") is not comparable,
// because the schemes order a single letter in different ways: an OpenSSL
// letter release comes after the release, while a Zen "b" or a short "a" or
// "b" may mean alpha or beta. A whole pre-release word can only mean a
// version before the release, so it alone is ordered.
func compareDotted(a, b string) (int, error) {
	pa, sa, err := dottedParts(a)
	if err != nil {
		return 0, err
	}
	pb, sb, err := dottedParts(b)
	if err != nil {
		return 0, err
	}
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y uint64
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		switch {
		case x < y:
			return -1, nil
		case x > y:
			return 1, nil
		}
	}
	if sa == sb {
		return 0, nil
	}
	if c, ok := compareSuffixes(sa, sb); ok {
		return c, nil
	}
	return 0, fmt.Errorf("versions %q and %q differ only in a suffix: %w", a, b, ErrNotComparable)
}

// preRelease is a pre-release suffix of a last part: an optional hyphen, a
// pre-release word and optional digits, in any case ("beta2", "-RC3",
// "alpha").
var preRelease = regexp.MustCompile(`(?i)^-?(alpha|beta|rc|preview|pre)([0-9]*)$`)

// preReleaseRank orders the words that every scheme orders the same way.
// "pre" and "preview" have no place in it: they mean a version before the
// release, but not where they stand against an alpha, a beta or an rc, so
// they order only against the same word.
var preReleaseRank = map[string]int{"alpha": 0, "beta": 1, "rc": 2}

// compareSuffixes orders two different suffixes of versions whose numbers are
// equal. ok is false when the pair has no order.
func compareSuffixes(sa, sb string) (c int, ok bool) {
	wa, na, preA := splitPreRelease(sa)
	wb, nb, preB := splitPreRelease(sb)
	switch {
	case sa == "" && preB:
		return 1, true
	case preA && sb == "":
		return -1, true
	case !preA || !preB:
		return 0, false
	}
	if wa != wb {
		ra, okA := preReleaseRank[wa]
		rb, okB := preReleaseRank[wb]
		if !okA || !okB {
			return 0, false
		}
		return sign(ra - rb), true
	}
	switch {
	case na < nb:
		return -1, true
	case na > nb:
		return 1, true
	}
	return 0, true
}

// splitPreRelease returns the word in lower case and the number of a
// pre-release suffix, with no number counting as 0, so "beta" is below
// "beta2" and "-beta1" equals "beta1". ok is false for any other suffix.
func splitPreRelease(s string) (word string, n uint64, ok bool) {
	m := preRelease.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	if m[2] != "" {
		var err error
		if n, err = strconv.ParseUint(m[2], 10, 64); err != nil {
			return "", 0, false
		}
	}
	return strings.ToLower(m[1]), n, true
}

// lastPart is the last part of a dotted version: a number and an optional
// suffix of letters and digits that starts with a letter, or with a hyphen
// and a letter. compareDotted orders a suffix only when it is a pre-release
// word ("beta2", "-rc1") against no suffix or another such word.
var lastPart = regexp.MustCompile(`^([0-9]+)((?:-?[A-Za-z])[A-Za-z0-9]*)?$`)

// buildNumber is a build number in parentheses at the end of a version, after
// a space. Some apps write their CFBundleShortVersionString this way: Zoom has
// "7.1.9 (88375)" (ruling R432). Only digits count, so "1.0 (beta)" keeps its
// text and stays not comparable.
var buildNumber = regexp.MustCompile(` +\([0-9]+\)$`)

// dottedParts returns the numbers of v and the suffix of its last part, or
// "" when it has none. A trailing build number is dropped first: it orders
// builds of one version, and no record names a build, so the version before
// it is what a record compares with. Text anywhere else (a space, a wildcard
// such as "1.x", a suffix on a part that is not the last) is not comparable.
// Homebrew versions reach this function too, and they never hold a space.
func dottedParts(v string) ([]uint64, string, error) {
	s := buildNumber.ReplaceAllString(strings.TrimPrefix(v, "v"), "")
	if s == "" {
		return nil, "", fmt.Errorf("empty version %q: %w", v, ErrNotComparable)
	}
	fields := strings.Split(s, ".")
	parts := make([]uint64, len(fields))
	var suffix string
	for i, f := range fields {
		if i == len(fields)-1 {
			if m := lastPart.FindStringSubmatch(f); m != nil {
				f, suffix = m[1], m[2]
			}
		}
		n, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			return nil, "", fmt.Errorf("version %q has a part %q that is not a number: %w", v, f, ErrNotComparable)
		}
		parts[i] = n
	}
	return parts, suffix, nil
}

// firstNumbers returns the first n numeric parts of v joined by dots.
func firstNumbers(v string, n int) (string, error) {
	fields := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if len(fields) < n {
		return "", fmt.Errorf("version %q has fewer than %d parts: %w", v, n, ErrNotComparable)
	}
	for i := range n {
		digits := leadingDigits(fields[i])
		if digits == "" {
			return "", fmt.Errorf("version %q has a part %q that is not a number: %w", v, fields[i], ErrNotComparable)
		}
		fields[i] = digits
	}
	return strings.Join(fields[:n], "."), nil
}

// semverMajor names the major line of a semver-like version: the first number,
// except for 0.x versions, where each minor is a breaking change and the line
// is "0.x".
func semverMajor(v string) (string, error) {
	first, err := firstNumbers(v, 1)
	if err != nil {
		return "", err
	}
	if first != "0" {
		return first, nil
	}
	if two, err := firstNumbers(v, 2); err == nil {
		return two, nil
	}
	return first, nil
}

// leadingDigits keeps the digits at the start of s, so a prerelease such as
// "6-beta" still has major 6.
func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

func sign(c int) int {
	switch {
	case c < 0:
		return -1
	case c > 0:
		return 1
	}
	return 0
}
