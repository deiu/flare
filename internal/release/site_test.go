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
			name: "a missing mark",
			page: strings.Replace(sitePage, `data-release="notes"`, "", 1),
			err:  ErrSiteMarks,
		},
		{
			name: "a mark there twice",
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
