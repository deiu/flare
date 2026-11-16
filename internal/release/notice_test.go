package release

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestTheSourcesPageIsMadeFromTheNotice(t *testing.T) {
	md, err := os.ReadFile("../publish/NOTICE.md")
	if err != nil {
		t.Fatal(err)
	}
	want, err := NoticePage(md)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../site/sources.html")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("site/sources.html is not the page of internal/publish/NOTICE.md; run bin/flare-release sources")
	}
}

func TestNoticePageRefusesWhatItCannotShow(t *testing.T) {
	for name, md := range map[string]string{
		"a table":         "# T\n\n| a | b |\n|---|---|\n| 1 | 2 |\n",
		"a numbered list": "# T\n\n1. one\n2. two\n",
		"a code fence":    "# T\n\n```\ncode\n```\n",
		"a link":          "# T\n\nSee [the site](https://example.org/).\n",
		"bold text":       "# T\n\nA **bold** word.\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NoticePage([]byte(md)); !errors.Is(err, ErrNoticeSyntax) {
				t.Fatalf("error = %v, want ErrNoticeSyntax", err)
			}
		})
	}
}

func TestNoticePageShowsTheMarkdownItReads(t *testing.T) {
	md := "# Title\n\nA line with `code` and https://example.org/a.\n\n## Part\n\n- one <b>\n  more of one (https://x.org/y/)\n- two\n"
	page, err := NoticePage([]byte(md))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<h1>Title</h1>",
		"<code>code</code>",
		`<a href="https://example.org/a">https://example.org/a</a>.`,
		"<h2>Part</h2>",
		"one &lt;b&gt; more of one",
		`<a href="https://x.org/y/">https://x.org/y/</a>)`,
		"<li>two</li>",
	} {
		if !strings.Contains(string(page), want) {
			t.Errorf("page lacks %q", want)
		}
	}
}
