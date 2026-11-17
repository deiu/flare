package release

import (
	"errors"
	"fmt"
	"html"
	"regexp"
)

// ErrSiteMarks is a homepage that lacks one of the two release marks or has
// one of them twice.
var ErrSiteMarks = errors.New("the homepage must have each release mark exactly once")

// SitePlaceholder is the text of the version mark before the first release.
// It is empty, so the homepage hides the version part until a release
// (owner, 2026-11-17).
const SitePlaceholder = ""

var (
	versionMarkRe = regexp.MustCompile(`(<[a-z][a-z0-9]*\b[^>]*\bdata-release="version"[^>]*>)([^<]*)(</)`)
	notesTagRe    = regexp.MustCompile(`<[a-z][a-z0-9]*\b[^>]*\bdata-release="notes"[^>]*>`)
	hrefRe        = regexp.MustCompile(`(\bhref=")[^"]*(")`)
)

// SetSiteRelease sets the version text and the notes link of the homepage.
// It changes nothing else, so a release that sets the marks leaves the words
// of the page to its author. The version goes into HTML, so it must be three
// dotted numbers (R681).
func SetSiteRelease(page []byte, version string) ([]byte, error) {
	if _, err := parseVersion(version); err != nil {
		return nil, err
	}
	if len(versionMarkRe.FindAll(page, -1)) != 1 || len(notesTagRe.FindAll(page, -1)) != 1 {
		return nil, ErrSiteMarks
	}
	href := html.EscapeString("https://downloads.flarescan.dev/notes/" + version + ".html")
	out := versionMarkRe.ReplaceAll(page, []byte("${1}"+html.EscapeString(version)+"${3}"))
	var missing bool
	out = notesTagRe.ReplaceAllFunc(out, func(tag []byte) []byte {
		if !hrefRe.Match(tag) {
			missing = true
			return tag
		}
		return hrefRe.ReplaceAll(tag, []byte("${1}"+href+"${2}"))
	})
	if missing {
		return nil, fmt.Errorf("%w: the notes mark has no href", ErrSiteMarks)
	}
	return out, nil
}

// SiteRelease reads the text of the version mark back.
func SiteRelease(page []byte) (string, error) {
	m := versionMarkRe.FindAllSubmatch(page, -1)
	if len(m) != 1 {
		return "", ErrSiteMarks
	}
	return html.UnescapeString(string(m[0][2])), nil
}
