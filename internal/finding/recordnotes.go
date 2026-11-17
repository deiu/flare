package finding

import (
	"slices"
	"strings"
	"unicode"

	"github.com/deiu/flare/internal/inventory"
)

// BundledNote is the note of a finding whose record title names another npm
// package that the component holds in its own files (R726). The agent dry
// run of 2026-11-17 saw vite findings titled "launch-editor: ...", while the
// lock file had no launch-editor: vite bundles it, so the fix is still an
// update of vite.
func BundledNote(component, bundled string) string {
	return component + " holds " + bundled + " in its own files, so the lock file does not list it."
}

// OtherOSNote is the note of a finding whose record summary names only the
// given systems and no system of the macOS family (R727). It asks the person
// to check, because a summary is words that a person wrote, not evidence
// that the flaw is not where the component runs. code is true for a package
// of a lock file: that code may run on a server or on Windows, not on this
// Mac, so the note asks about the systems where the code runs. Every other
// component that gets the note (an app, a Homebrew package, a runtime, an
// extension) runs on this Mac, so the note asks about macOS.
func OtherOSNote(systems []string, code bool) string {
	where := "macOS"
	if code {
		where = "the systems where this code runs"
	}
	return "The advisory names only " + joinAnd(systems) + ". Check whether the flaw affects " + where + "."
}

// joinAnd joins names as a sentence does: "A", "A and B", "A, B and C".
func joinAnd(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// ApplyRecordNotes gives each finding the notes that its record title calls
// for (R726, R727). comps are the raw components of the scan and skipped the
// not checked inputs, which together say which names a lock file lists. It
// changes no title, key, confidence, tier or alert, so the stored matches
// keep their meaning and the cache version stays.
func ApplyRecordNotes(fs []Finding, comps []inventory.Component, skipped []inventory.NotChecked) {
	listed := lockNames(comps, skipped)
	for i := range fs {
		f := &fs[i]
		// An end-of-life finding has no advisory: its summary is Flare's own
		// sentence with a product name, such as "amazon-linux 2", which
		// says nothing about where a flaw runs.
		if f.Kind == KindEOL {
			continue
		}
		if name := bundledName(f.Component, f.Summary, listed); name != "" {
			f.Notes = addNote(f.Notes, BundledNote(f.Component.Name, name))
		}
		// An image package runs on Linux in its container, so a summary that
		// names Linux says nothing about the Mac there.
		if f.Component.Kind == inventory.KindImagePackage {
			continue
		}
		if systems := otherSystemsOnly(f.Summary); len(systems) > 0 {
			f.Notes = addNote(f.Notes, OtherOSNote(systems, f.Component.Kind == inventory.KindPackage))
		}
	}
}

func addNote(notes []string, note string) []string {
	if slices.Contains(notes, note) {
		return notes
	}
	return append(notes, note)
}

// lockNames maps the path of each npm lock file to the names it lists: the
// components that the scan read from it and the packages that it lists but
// Flare did not check (a git or folder dependency), so that a name in the
// file never reads as bundled.
func lockNames(comps []inventory.Component, skipped []inventory.NotChecked) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	add := func(path, name string) {
		if out[path] == nil {
			out[path] = map[string]bool{}
		}
		out[path][strings.ToLower(name)] = true
	}
	for _, c := range comps {
		if isNpmDep(c) {
			add(c.Location.Path, c.Name)
		}
	}
	for _, nc := range skipped {
		if nc.Kind == inventory.KindPackage && out[nc.Location] != nil {
			add(nc.Location, nc.Name)
		}
	}
	return out
}

func isNpmDep(c inventory.Component) bool {
	return c.Kind == inventory.KindPackage && c.Ecosystem == "npm" && c.Dep != nil
}

// bundledName returns the npm name that starts the title before ": ", when
// it names a package that the component holds in its own files, else "".
// Only npm: its records name a bundled package this way, and only its lock
// files say every package that the project installs. The name must be lower
// case, as npm requires of a new name, so that a word such as "XSS" or the
// component in capitals ("Vite") is not read as a package. The scope and the
// short name of a scoped component name the project itself ("vitest" for
// @vitest/mocker), not another package. A lock file whose names the scan did
// not read gives no note, because the note states a fact about it.
func bundledName(c inventory.Component, summary string, listed map[string]map[string]bool) string {
	if !isNpmDep(c) {
		return ""
	}
	name, _, ok := strings.Cut(strings.TrimSpace(summary), ": ")
	if !ok || name != strings.ToLower(name) || !npmNameRe.MatchString(name) {
		return ""
	}
	own := strings.ToLower(c.Name)
	if scope, short, ok := strings.Cut(strings.TrimPrefix(own, "@"), "/"); ok && strings.HasPrefix(own, "@") && (name == scope || name == short) {
		return ""
	}
	// The component itself is always in the list of its lock file when Run
	// calls the pass, so an empty list only guards a caller that passes the
	// components without the finding's own: the note then states nothing.
	names := listed[c.Location.Path]
	if names == nil || names[name] {
		return ""
	}
	return name
}

// systemOrder is the order in which the note names the systems.
var systemOrder = []string{"Windows", "Linux", "Android", "iOS", "iPadOS", "ChromeOS", "Fuchsia"}

// otherSystemsOnly returns the systems other than macOS that the summary
// names, in systemOrder, or none when it names none, or also names a system
// of the macOS family. The words are those of the not-Mac filter of the
// cvelist converter (otherOS and macPlatform in
// internal/source/cvelist/convert.go), so that one list says what another
// system is. The converter already drops the entries of a CVE record that it
// reads as not on a Mac; this note reaches the records that it does not
// read (OSV, the Node.js releases) and the phrasings that it does not catch.
//
// It reads whole words only, so "Winston" and "linuxbrew" name nothing. A
// word joined to another by "-", "/", "@" or "_" is a name, not a system
// ("util-linux", "@esbuild/linux-x64", "Windows-1252"), except before
// "-only", "-specific" or "-based" ("Windows-only"). So "non-Windows" never
// counts, and neither does a word after "non" ("non Windows"). A word of the
// macOS family counts anywhere, also inside a joined name such as
// "x86_64-apple-darwin", on the side of fewer notes. The converter reads
// "Chrome OS" and "ChromeOS" and so does this rule; it differs from the
// converter in the joined words, which the converter's \b splits, because a
// package summary names packages and code pages ("util-linux",
// "Windows-1252") more often than a CVE description does. "Windows" and "Fuchsia"
// count with a capital (or all in capitals), so that "opens new windows" and
// a color do not; "win32" and "win64" are Node's and the compilers' names of
// Windows. The summary of a record is cut at 200 runes (feed.CutSummary), so
// this reads the cut text.
func otherSystemsOnly(summary string) []string {
	words := strings.FieldsFunc(summary, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !isJoiner(r)
	})
	found := map[string]bool{}
	for i, w := range words {
		parts := strings.FieldsFunc(w, isJoiner)
		if len(parts) == 0 {
			continue
		}
		// "non Windows" is a system that the flaw is not on; "non-Windows"
		// is a joined word, which never counts.
		if i > 0 && strings.EqualFold(words[i-1], "non") {
			continue
		}
		next := ""
		if i+1 < len(words) {
			next = words[i+1]
		}
		for _, p := range parts {
			if isMacWord(p) {
				return nil
			}
		}
		word, ok := standalone(w, parts)
		if !ok {
			continue
		}
		switch {
		case strings.EqualFold(word, "os") && strings.EqualFold(next, "x"):
			return nil
		case strings.EqualFold(word, "chrome") && strings.EqualFold(next, "os"):
			found["ChromeOS"] = true
		default:
			if sys := systemOf(word); sys != "" {
				found[sys] = true
			}
		}
	}
	var out []string
	for _, sys := range systemOrder {
		if found[sys] {
			out = append(out, sys)
		}
	}
	return out
}

func isJoiner(r rune) bool {
	return r == '-' || r == '/' || r == '@' || r == '_'
}

// standalone returns the word that a joined word stands for when it is one
// word, or one word before "-only", "-specific" or "-based".
func standalone(w string, parts []string) (string, bool) {
	if len(parts) == 1 && w == parts[0] {
		return w, true
	}
	if len(parts) == 2 && w == parts[0]+"-"+parts[1] {
		switch strings.ToLower(parts[1]) {
		case "only", "specific", "based":
			return parts[0], true
		}
	}
	return "", false
}

// isMacWord says whether a word names macOS or a system of its family. Unix
// and POSIX count, because macOS is both, and Apple counts, as in the
// converter's macPlatform.
func isMacWord(w string) bool {
	switch strings.ToLower(w) {
	case "macos", "mac", "osx", "darwin", "unix", "posix", "apple":
		return true
	}
	return false
}

// systemOf returns the name of the other system that a word names, or "".
func systemOf(w string) string {
	switch low := strings.ToLower(w); {
	case w == "Windows" || w == "WINDOWS" || low == "win32" || low == "win64":
		return "Windows"
	case low == "linux":
		return "Linux"
	case low == "android":
		return "Android"
	case low == "ios":
		return "iOS"
	case low == "ipados":
		return "iPadOS"
	case low == "chromeos":
		return "ChromeOS"
	case w == "Fuchsia" || w == "FUCHSIA":
		return "Fuchsia"
	}
	return ""
}
