package release

import (
	"errors"
	"strings"
	"testing"
)

const sitePage = `<p>Version <span data-release="version">not released yet</span> today</p>
<a class="x" href="#download" data-release="notes">Release notes</a>
<p>other text with 1.2.3 in it</p>`

func TestSetSiteReleaseChangesOnlyTheMarks(t *testing.T) {
	for _, tc := range []struct {
		name string
		page string
		want string
		err  error
	}{
		{
			name: "both marks",
			page: sitePage,
			want: `<p>Version <span data-release="version">0.2.0</span> today</p>
<a class="x" href="https://downloads.flarescan.dev/notes/0.2.0.html" data-release="notes">Release notes</a>
<p>other text with 1.2.3 in it</p>`,
		},
		{
			name: "no version mark",
			page: `<p>macOS 15 or later</p>
<a class="x" href="#download" data-release="notes">Release notes</a>`,
			want: `<p>macOS 15 or later</p>
<a class="x" href="https://downloads.flarescan.dev/notes/0.2.0.html" data-release="notes">Release notes</a>`,
		},
		{
			name: "a version mark with markup inside",
			page: strings.Replace(sitePage, "not released yet", "<b>0.1.0</b>", 1),
			err:  ErrSiteMarks,
		},
		{
			name: "a version mark that closes itself",
			page: strings.Replace(sitePage, `<span data-release="version">not released yet</span>`, `<span data-release="version"/>`, 1),
			err:  ErrSiteMarks,
		},
		{
			name: "no notes mark",
			page: strings.Replace(sitePage, `data-release="notes"`, "", 1),
			err:  ErrSiteMarks,
		},
		{
			name: "two version marks",
			page: sitePage + `<b data-release="version">x</b>`,
			err:  ErrSiteMarks,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetSiteRelease([]byte(tc.page), "0.2.0")
			if !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if tc.err != nil {
				return
			}
			if string(got) != tc.want {
				t.Fatalf("page =\n%s\nwant\n%s", got, tc.want)
			}
			v, err := SiteRelease(got)
			if err != nil || v != "0.2.0" {
				t.Fatalf("SiteRelease = %q, %v", v, err)
			}
		})
	}
}

func TestSetSiteReleaseRefusesAVersionThatIsNotThreeNumbers(t *testing.T) {
	if _, err := SetSiteRelease([]byte(sitePage), `1.0</span><script>`); err == nil {
		t.Fatal("a version with markup was accepted")
	}
}

func TestSiteReleaseReadsTheReleaseThatThePageNames(t *testing.T) {
	const notes = `<a href="https://downloads.flarescan.dev/notes/0.2.0.html" data-release="notes">n</a>`
	for _, tc := range []struct {
		name string
		page string
		want string
		err  error
	}{
		{"a version mark before the first release", `<span data-release="version"></span><a href="#download" data-release="notes">n</a>`, SitePlaceholder, nil},
		{"no version mark and a notes link", notes, "0.2.0", nil},
		{"no version mark before the first release", `<a href="#download" data-release="notes">n</a>`, SitePlaceholder, nil},
		{"a version mark that the notes link contradicts", `<span data-release="version">0.1.0</span>` + notes, "", ErrSiteMarks},
		{"a version mark with markup inside", `<span data-release="version"><b>0.1.0</b></span>` + notes, "", ErrSiteMarks},
		{"two version marks", `<span data-release="version">0.2.0</span><b data-release="version">0.1.0</b>` + notes, "", ErrSiteMarks},
		{"a notes link with a broken version", `<a href="https://downloads.flarescan.dev/notes/0.2.html" data-release="notes">n</a>`, "", ErrSiteMarks},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SiteRelease([]byte(tc.page))
			if !errors.Is(err, tc.err) || got != tc.want {
				t.Fatalf("SiteRelease = %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}
