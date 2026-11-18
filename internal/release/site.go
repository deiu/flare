package release

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// ErrSiteMarks is a homepage whose release marks the tool cannot set: the
// notes mark is missing or there twice, or the version mark is there twice.
// The version mark may be missing, because the homepage shows no version
// since 2026-11-18 (owner); the notes link still names the newest release.
var ErrSiteMarks = errors.New("the homepage must have the notes mark once and the version mark at most once, with only the version inside")

// SitePlaceholder is what SiteRelease gives for a page that names no release
// yet: an empty version mark, or no version mark and a notes link that is not
// the notes page of a release. It is empty, so a page with a version mark
// hides the version part until a release (owner, 2026-11-17).
const SitePlaceholder = ""

// notesBase is the start of the address of the notes page of a release; the
// version and ".html" follow it.
const notesBase = "https://downloads.flarescan.dev/notes/"

var (
	versionMarkRe = regexp.MustCompile(`(<[a-z][a-z0-9]*\b[^>]*\bdata-release="version"[^>]*>)([^<]*)(</)`)
	versionTagRe  = regexp.MustCompile(`<[a-z][a-z0-9]*\b[^>]*\bdata-release="version"[^>]*>`)
	notesTagRe    = regexp.MustCompile(`<[a-z][a-z0-9]*\b[^>]*\bdata-release="notes"[^>]*>`)
	hrefRe        = regexp.MustCompile(`(\bhref=")([^"]*)(")`)
)

// SetSiteRelease sets the notes link of the homepage, and the version text
// when the page has a version mark. It changes nothing else, so a release
// that sets the marks leaves the words of the page to its author. The
// version goes into HTML, so it must be three dotted numbers (R681).
func SetSiteRelease(page []byte, version string) ([]byte, error) {
	if _, err := parseVersion(version); err != nil {
		return nil, err
	}
	if _, err := versionMarks(page); err != nil {
		return nil, err
	}
	if len(notesTagRe.FindAll(page, -1)) != 1 {
		return nil, ErrSiteMarks
	}
	href := html.EscapeString(notesBase + version + ".html")
	out := versionMarkRe.ReplaceAll(page, []byte("${1}"+html.EscapeString(version)+"${3}"))
	var missing bool
	out = notesTagRe.ReplaceAllFunc(out, func(tag []byte) []byte {
		if !hrefRe.Match(tag) {
			missing = true
			return tag
		}
		return hrefRe.ReplaceAll(tag, []byte("${1}"+href+"${3}"))
	})
	if missing {
		return nil, fmt.Errorf("%w: the notes mark has no href", ErrSiteMarks)
	}
	return out, nil
}

// SiteRelease reads back the release that the homepage names. A page with a
// version mark names the text of that mark. A page with none names the
// version in its notes link, because that link is all that SetSiteRelease
// sets on such a page; a notes link that is not the notes page of a release
// names no release (SitePlaceholder). When both are there and the link is a
// notes page, they must agree, so that a page never names two releases.
func SiteRelease(page []byte) (string, error) {
	marks, err := versionMarks(page)
	if err != nil {
		return "", err
	}
	tags := notesTagRe.FindAll(page, -1)
	if len(tags) != 1 {
		return "", ErrSiteMarks
	}
	linked, err := notesVersion(tags[0])
	if err != nil {
		return "", err
	}
	if len(marks) == 0 {
		return linked, nil
	}
	shown := html.UnescapeString(string(marks[0][2]))
	if linked != "" && linked != shown {
		return "", fmt.Errorf("%w: the version mark names %q and the notes link names %q", ErrSiteMarks, shown, linked)
	}
	return shown, nil
}

// versionMarks gives the version mark of the page, or none. A version tag
// that versionMarkRe cannot read in full (markup inside it, or a tag that
// closes itself) is refused, not counted as no mark: else the tool would
// leave an old version on the page and read the new one from the link.
func versionMarks(page []byte) ([][][]byte, error) {
	marks := versionMarkRe.FindAllSubmatch(page, -1)
	tags := versionTagRe.FindAll(page, -1)
	if len(tags) > 1 || len(marks) != len(tags) {
		return nil, ErrSiteMarks
	}
	for _, m := range marks {
		if bytes.HasSuffix(m[1], []byte("/>")) {
			return nil, fmt.Errorf("%w: the version mark closes itself", ErrSiteMarks)
		}
	}
	return marks, nil
}

// notesVersion gives the version of a notes tag whose href is the notes page
// of a release, and SitePlaceholder for any other href. A notes address with
// a version that is not three numbers is an error, not a placeholder, so a
// broken link is never read as "no release yet".
func notesVersion(tag []byte) (string, error) {
	m := hrefRe.FindSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("%w: the notes mark has no href", ErrSiteMarks)
	}
	href := html.UnescapeString(string(m[2]))
	v, ok := strings.CutPrefix(href, notesBase)
	if !ok {
		return SitePlaceholder, nil
	}
	v, ok = strings.CutSuffix(v, ".html")
	if !ok {
		return "", fmt.Errorf("%w: the notes link %q is not a notes page", ErrSiteMarks, href)
	}
	if _, err := parseVersion(v); err != nil {
		return "", fmt.Errorf("%w: the notes link %q: %v", ErrSiteMarks, href, err)
	}
	return v, nil
}
