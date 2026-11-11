package finding

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Masterminds/semver/v3"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/version"
)

// This file decides whether the range that a parent package gives to a
// dependency stops the npm refresh command (ruling R179). Flare makes no
// registry request (inventory-stays-on-the-mac), so it cannot know which
// version of the parent brings the fix. It can know that the lock file says
// the parent asks for a range with no version at or above the fixed version,
// and then "npm update" cannot reach the fix.

// npmBound is one end of a version interval. A nil version is no bound.
type npmBound struct {
	v    *semver.Version
	incl bool
}

// npmAlt is the interval that one "||" alternative of a range allows.
type npmAlt struct{ lo, hi npmBound }

// raiseLo and lowerHi keep the stricter bound; at the same version the
// exclusive bound is stricter.
func (a *npmAlt) raiseLo(b npmBound) {
	if a.lo.v == nil || b.v.GreaterThan(a.lo.v) || b.v.Equal(a.lo.v) && !b.incl {
		a.lo = b
	}
}

func (a *npmAlt) lowerHi(b npmBound) {
	if a.hi.v == nil || b.v.LessThan(a.hi.v) || b.v.Equal(a.hi.v) && !b.incl {
		a.hi = b
	}
}

// reaches says whether the interval holds a version that is fix or higher.
func (a npmAlt) reaches(fix *semver.Version) bool {
	lo := a.lo
	// An exclusive bound at the fix stays exclusive: ">0.1.1 <=0.1.1" is empty.
	if lo.v == nil || fix.GreaterThan(lo.v) || fix.Equal(lo.v) && lo.incl {
		lo = npmBound{fix, true}
	}
	if a.hi.v == nil {
		return true
	}
	switch c := lo.v.Compare(a.hi.v); {
	case c < 0:
		return true
	case c == 0:
		return lo.incl && a.hi.incl
	}
	return false
}

// holds says whether the interval holds the version.
func (a npmAlt) holds(v *semver.Version) bool {
	if a.lo.v != nil && (v.LessThan(a.lo.v) || v.Equal(a.lo.v) && !a.lo.incl) {
		return false
	}
	return a.hi.v == nil || !(v.GreaterThan(a.hi.v) || v.Equal(a.hi.v) && !a.hi.incl)
}

var (
	// npmComparatorRe reads one comparator at the start of an alternative: an
	// optional operator, then a version made of digits, x, X, * and dots. A
	// prerelease, build metadata, a URL or a tag does not match, so the range
	// is unknown.
	npmComparatorRe = regexp.MustCompile(`^\s*(\^|~|>=|<=|>|<|=)?\s*(v?[0-9xX*][0-9xX*.]*)(?:\s+|$)`)
	npmHyphenRe     = regexp.MustCompile(`^\s*(v?[0-9xX*][0-9xX*.]*)\s+-\s+(v?[0-9xX*][0-9xX*.]*)\s*$`)
	npmNumberRe     = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})$`)
)

// npmPartial is a version that may stop early or have wildcards:
// "1", "1.2", "1.2.x", "1.2.3". A part that is absent or a wildcard is -1.
type npmPartial [3]int

// n is the number of parts that are numbers.
func (p npmPartial) n() int {
	for i, x := range p {
		if x < 0 {
			return i
		}
	}
	return 3
}

// parseNpmPartial reads a version token. It returns false for any form that
// is not clearly a number, a wildcard or a mix where the wildcards come last.
func parseNpmPartial(tok string) (npmPartial, bool) {
	tok = strings.TrimPrefix(tok, "v")
	parts := strings.Split(tok, ".")
	if len(parts) > 3 {
		return npmPartial{}, false
	}
	p := npmPartial{-1, -1, -1}
	wild := false
	for i, s := range parts {
		switch {
		case s == "x" || s == "X" || s == "*":
			wild = true
		case wild || !npmNumberRe.MatchString(s):
			// A number after a wildcard ("1.x.3") has no clear meaning.
			return npmPartial{}, false
		default:
			n, err := strconv.Atoi(s)
			if err != nil {
				return npmPartial{}, false
			}
			p[i] = n
		}
	}
	return p, true
}

func nver(maj, min, pat int) *semver.Version {
	return semver.New(uint64(maj), uint64(min), uint64(pat), "", "")
}

// apply narrows the interval by one comparator, with the npm rules for the
// operators and for partial versions (node-semver, "Advanced Range Syntax").
// It returns false when the comparator has a form that Flare does not read.
func (a *npmAlt) apply(op string, p npmPartial) bool {
	n := p.n()
	M, m, pt := max(p[0], 0), max(p[1], 0), max(p[2], 0)
	lo := func(v *semver.Version) { a.raiseLo(npmBound{v, true}) }
	below := func(v *semver.Version) { a.lowerHi(npmBound{v, false}) }
	switch op {
	case "", "=":
		switch n {
		case 3:
			lo(nver(M, m, pt))
			a.lowerHi(npmBound{nver(M, m, pt), true})
		case 2:
			lo(nver(M, m, 0))
			below(nver(M, m+1, 0))
		case 1:
			lo(nver(M, 0, 0))
			below(nver(M+1, 0, 0))
		}
	case "^":
		switch {
		case n == 0:
		case n == 1 || M > 0:
			lo(nver(M, m, pt))
			below(nver(M+1, 0, 0))
		case n == 2 || m > 0:
			// A caret keeps the leftmost number that is not zero, so ^0.2.3
			// stops before 0.3.0, and ^0.0 is the whole 0.0.x line.
			lo(nver(0, m, pt))
			below(nver(0, m+1, 0))
		default:
			// ^0.0.3 is exactly 0.0.3: Masterminds reads it the same, but
			// the rule is spelled out here because npm decides it.
			lo(nver(0, 0, pt))
			below(nver(0, 0, pt+1))
		}
	case "~":
		switch n {
		case 1:
			lo(nver(M, 0, 0))
			below(nver(M+1, 0, 0))
		case 2, 3:
			lo(nver(M, m, pt))
			below(nver(M, m+1, 0))
		}
	case ">":
		switch n {
		case 3:
			a.raiseLo(npmBound{nver(M, m, pt), false})
		case 2:
			lo(nver(M, m+1, 0))
		case 1:
			lo(nver(M+1, 0, 0))
		default:
			return false
		}
	case ">=":
		lo(nver(M, m, pt))
	case "<":
		if n == 0 {
			return false
		}
		below(nver(M, m, pt))
	case "<=":
		switch n {
		case 3:
			a.lowerHi(npmBound{nver(M, m, pt), true})
		case 2:
			below(nver(M, m+1, 0))
		case 1:
			below(nver(M+1, 0, 0))
		}
	default:
		return false
	}
	return true
}

// parseNpmAlt reads one alternative of a range: a hyphen range, or comparators
// joined by spaces.
func parseNpmAlt(s string) (npmAlt, bool) {
	var a npmAlt
	if m := npmHyphenRe.FindStringSubmatch(s); m != nil {
		from, ok1 := parseNpmPartial(m[1])
		to, ok2 := parseNpmPartial(m[2])
		if !ok1 || !ok2 || from.n() == 0 || to.n() == 0 {
			return a, false
		}
		return a, a.apply(">=", from) && a.apply("<=", to)
	}
	rest := s
	for strings.TrimSpace(rest) != "" {
		m := npmComparatorRe.FindStringSubmatch(rest)
		if m == nil {
			return a, false
		}
		p, ok := parseNpmPartial(m[2])
		if !ok || !a.apply(m[1], p) {
			return a, false
		}
		rest = rest[len(m[0]):]
	}
	return a, true
}

// npmRangeReaches says whether some version that is fix or higher satisfies
// the npm range. It is known only when Flare reads every alternative of the
// range, or finds one alternative that reaches the fix: then "||" cannot hide
// a form that matters. A range that is not a version range ("npm:", "file:",
// a URL, a tag such as "latest"), a prerelease, and a fix that is not a plain
// x.y.z version are unknown. The empty range and "*" allow every version, as
// they do in npm.
func npmRangeReaches(rng, fix string) (reaches, known bool) {
	fv, err := semver.StrictNewVersion(fix)
	if err != nil || fv.Prerelease() != "" || fv.Metadata() != "" {
		return false, false
	}
	unknown := false
	for _, alt := range strings.Split(rng, "||") {
		a, ok := parseNpmAlt(alt)
		if !ok {
			unknown = true
			continue
		}
		if a.reaches(fv) {
			return true, true
		}
	}
	return false, !unknown
}

// npmRangeHolds says whether the npm range holds the version. As for
// npmRangeReaches it is known only when Flare reads every alternative of the
// range or finds one that holds the version, and a version that is not a
// plain x.y.z is unknown.
func npmRangeHolds(rng, version string) (holds, known bool) {
	v, err := semver.StrictNewVersion(version)
	if err != nil || v.Prerelease() != "" || v.Metadata() != "" {
		return false, false
	}
	unknown := false
	for _, alt := range strings.Split(rng, "||") {
		a, ok := parseNpmAlt(alt)
		if !ok {
			unknown = true
			continue
		}
		if a.holds(v) {
			return true, true
		}
	}
	return false, !unknown
}

// pinnedBy returns the requirers of an npm or pnpm package whose range has no
// version at or above fix, the root first and then by name. An npm lock file
// always has the range, and an empty one means "*". A pnpm lock file has
// none, so there an empty range is "not known" and holds nothing.
func pinnedBy(tool string, d inventory.DepInfo, fix string) []inventory.Requirer {
	var out []inventory.Requirer
	for _, r := range d.Requirers {
		if tool == ToolPnpm && r.Range == "" {
			continue
		}
		if reaches, known := npmRangeReaches(r.Range, fix); known && !reaches && printable(r.Name) {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b inventory.Requirer) int {
		if a.Root != b.Root {
			if a.Root {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Version, b.Version))
	})
	return out
}

// printable is true for a name that is safe to write in a sentence: the lock
// file is data that Flare does not control.
func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// afterParentNote is the note of a held npm or pnpm package whose one parent
// an earlier step of the plan updates (FixAfterParent). It states what the
// lock file says, that the earlier step moves the parent, and that the
// override is only for a lock file that still has the old version after that
// step. A version that is not a plain version (the lock file and the feed are
// data that Flare does not control) is not written into the sentence.
func afterParentNote(tool string, workspace bool, holder inventory.Requirer, pkg, from, fix, lock, parentTo string) string {
	who := holder.Name
	if holder.Version != "" && versionRe.MatchString(holder.Version) {
		who += " " + holder.Version
	}
	moves := "moves " + holder.Name + " to a newer version"
	if versionRe.MatchString(parentTo) {
		moves = "moves " + holder.Name + " to " + parentTo
	}
	old := "an older " + pkg
	if versionRe.MatchString(from) {
		old = pkg + " " + from
	}
	return who + " requires " + pkg + " " + holder.Range + " (" + lock + "). An earlier step of this plan " + moves +
		", which can allow a newer " + pkg + ", so run this refresh after that step. Only if " + lock + " still has " +
		old + " after it, set " + pkg + " to " + fix + " or later in " + OverrideKey(tool, workspace) + " and run " + tool + " install."
}

// pinNote is the note of an npm or pnpm package that its parent holds at an
// old version, or "" when no parent does. It states what the lock file says
// and what Flare cannot see: the parent version that allows the fix (R179).
// When the one holder is a direct dependency of the root, the note starts
// with a thing to try, never a proven fix: a newer holder inside the range of
// package.json can allow the fix (agent dry run 3, P6; this changes the note
// of R179 for that case). A pnpm lock file has no ranges, so a range is known
// there only when the engine read it from the parent's package.json.
func pinNote(tool string, d inventory.DepInfo, pkg, installed, fix, lock string) string {
	pins := pinnedBy(tool, d, fix)
	if len(pins) == 0 {
		return ""
	}
	override := OverrideKey(tool, d.Workspace)
	first := pins[0]
	more := ""
	switch n := len(pins) - 1; n {
	case 0:
	case 1:
		more = " and so does 1 more package"
	default:
		more = " and so do " + strconv.Itoa(n) + " more packages"
	}
	cannot := ", so " + tool + " update cannot move " + pkg + " to " + fix + ". "
	if first.Root {
		note := "package.json requires " + pkg + " " + first.Range + " (as " + lock + " records it)" + more + cannot +
			"Change the range of " + pkg + " in package.json to allow " + fix + " or later and run " + tool + " install."
		if more != "" {
			// A change of package.json alone does not move the other holders.
			note += " Other packages hold it too, so also set " + pkg + " to " + fix + " or later in " + override + "."
		}
		return note
	}
	who := first.Name
	if first.Version != "" && versionRe.MatchString(first.Version) {
		who += " " + first.Version
	}
	subject := first.Name
	if more != "" {
		subject += " and the other packages"
	}
	head := who + " requires " + pkg + " " + first.Range + " (" + lock + ")" + more + cannot
	if !npmNameRe.MatchString(first.Name) {
		// The command goes in single quotes only for a name that npm
		// accepts, so there is no command to point to here.
		return head + "Update " + subject + " to a newer version that allows " + pkg + " " + fix + " or later (Flare cannot see which " +
			first.Name + " version allows it), or set " + pkg + " to " + fix + " or later in " + override + " and run " + tool + " install."
	}
	// package.json holds the range only of a direct dependency; a parent
	// deeper in the tree has its range in the package that brings it in.
	where := "the range that allows " + first.Name
	if len(d.Chain) > 0 && d.Chain[0] == first.Name {
		where = "the range of package.json"
	}
	old := "an older " + pkg
	if versionRe.MatchString(installed) {
		old = pkg + " " + installed
	}
	// The plan gives the same refresh as a command of its step (R646), so the
	// note says to run it first and keeps the override for what is left.
	return lockstepLead(d, first, pkg, installed, fix, more) + head +
		"Run " + refreshCommand(tool, d, first.Name) + " first. It stays inside " + where + ", and a newer " + first.Name +
		" inside that range may allow " + pkg + " " + fix + " or no longer need " + pkg + ". Only if " + lock + " still has " + old +
		" after it, update " + subject + " to a newer version that allows " + pkg + " " + fix + " or later, or set " + pkg + " to " +
		fix + " or later in " + override + " and run " + tool + " install."
}

// isLockstep says that the holder of a package is a direct dependency that
// asks for exactly its own version of it, as the packages of a monorepo that
// is released together do (vitest and @vitest/mocker). The chain of a direct
// holder starts with the holder itself, which is the same test that says the
// range of package.json is the holder's range. The name goes in the single
// quotes of a command, so only a name that npm accepts counts, and only plain
// versions are compared.
func isLockstep(d inventory.DepInfo, holder inventory.Requirer, installed, fix string) bool {
	return len(d.Chain) > 0 && d.Chain[0] == holder.Name && npmNameRe.MatchString(holder.Name) &&
		versionRe.MatchString(installed) && versionRe.MatchString(fix) &&
		holder.Version == installed && holder.Range == installed
}

// lockstepLead is the start of the note of a held package whose only holder
// asks for exactly its own version of it, or "" for any other holder. A
// refresh inside the range does not move such a holder to a version that
// brings the fix, so the note says that its next release is the thing to
// look for. The plan goes further when its own steps move the holder
// (LockstepNote).
func lockstepLead(d inventory.DepInfo, holder inventory.Requirer, pkg, installed, fix, more string) string {
	if more != "" || !isLockstep(d, holder, installed, fix) {
		return ""
	}
	return holder.Name + " asks for exactly " + pkg + " " + installed + ", the same version as itself; a release of " +
		holder.Name + " at " + fix + " may bring " + pkg + " " + fix + ". "
}

// LockstepNote is the sentence of a plan step that moves a holder to a
// version that fixes the packages that it pins to its own version (R645).
// final is that version, the highest fix of the packages. Flare reads no
// registry, so it cannot know that the holder has a release at final. A wrong
// version fails in npm and pnpm and changes nothing, so the sentence gives
// the fallback: the target that the holder had before (old, left out when it
// is not a plain version), and the override of the step for the packages,
// because an urgent flaw must not wait for a release. key is the place of the
// override.
func LockstepNote(holder string, pkgs []string, final, old, key string) string {
	names := strings.Join(pkgs, ", ")
	if n := len(pkgs); n > 1 {
		names = strings.Join(pkgs[:n-1], ", ") + " and " + pkgs[n-1]
	}
	s := holder + " asks for exactly its own version of " + names + ", so Flare moves " + holder + " to " + final +
		", a version that fixes " + names + ". Flare did not check " + holder + " " + final + " for flaws of its own. If " + holder + " " + final + " does not exist, "
	if versionRe.MatchString(old) {
		s += "use " + holder + " " + old + " and "
	}
	return s + "set each of them to its fixed version or later in " + key + " (the snippet of this step)."
}

// pnpmMajorNote is the note of an indirect pnpm package whose fix is in
// another major than the installed version, when no parent range is known to
// stop it, and "" otherwise. A refresh stays inside the ranges of the
// parents, so it reaches the other major only when every parent allows it;
// the lock file has no ranges, and the engine reads one only from the
// package.json of a parent on disk. With any parent that is not known to
// allow the major, the command would do nothing, and it would be the same
// command as the one of the action for the lower major of the same package
// (agent dry run 3, P12; this changes R148 for pnpm).
func pnpmMajorNote(d inventory.DepInfo, pkg, installed, fix string) string {
	if !otherMajor(installed, fix) || everyParentAllows(d, fix) {
		return ""
	}
	parent := "the package that brings it in"
	if len(d.Chain) > 0 {
		parent = d.Chain[0]
	}
	return fix + " is in another major version than " + installed + ", and a refresh stays inside the ranges of the parents, " +
		"which Flare cannot all see. Update " + parent + " to a newer version that allows " + pkg + " " + fix + " or later, or set " +
		pkg + " to " + fix + " or later in " + OverrideKey(ToolPnpm, d.Workspace) + " and run pnpm install."
}

// otherMajor says that fix is in another major line than installed. A
// version that cannot be compared gives false, so the old command stays
// (doubt-means-not-sure).
func otherMajor(installed, fix string) bool {
	a, err1 := version.Major("npm", installed)
	b, err2 := version.Major("npm", fix)
	return err1 == nil && err2 == nil && a != b
}

// everyParentAllows says that Flare knows the range of every parent and that
// each has a version at or above fix. With no parent known it is false.
func everyParentAllows(d inventory.DepInfo, fix string) bool {
	if len(d.Requirers) == 0 {
		return false
	}
	for _, r := range d.Requirers {
		if r.Range == "" {
			return false
		}
		if reaches, known := npmRangeReaches(r.Range, fix); !known || !reaches {
			return false
		}
	}
	return true
}
