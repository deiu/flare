package release

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// ErrNoticeSyntax is a block of NOTICE.md that the sources page cannot show.
// The page reads only the few forms that the file uses today, so a later
// change of the file that adds a table fails here and not on the page.
var ErrNoticeSyntax = errors.New("NOTICE.md uses a form that the sources page cannot show")

// SiteTopBar is the top bar of every page of the site. site/index.html holds
// the same text, which a test compares.
const SiteTopBar = `<header class="bar">
<div class="bar-in">
<a class="brand" href="index.html"><img src="images/icon.png" alt="" width="28" height="28">Flare</a>
<nav>
<a href="index.html#features">Features</a>
<a href="index.html#faq">FAQ</a>
<div class="bar-actions">
<a class="star-link" href="https://github.com/deiu/flare" aria-label="Star on GitHub">
<svg class="star" width="17" height="17" viewBox="0 0 24 24" aria-hidden="true" focusable="false" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round">
<path d="M12 1.8 15.1 8.4 22.4 9.4 17.1 14.5 18.4 21.8 12 18.3 5.6 21.8 6.9 14.5 1.6 9.4 8.9 8.4Z"/>
<path class="sparks" stroke-linecap="round" d="M12 -2v-4 M25 2l3 -2 M26 17l3 1 M12 26v3 M-2 17l-3 1 M-1 2l-3 -2"/>
</svg>
<span><span>Star on </span>GitHub</span>
</a>
<a class="button small" href="index.html#download">Download</a>
</div>
</nav>
</div>
</header>`

// shareImageURL and shareImageAlt are the preview image of every page of the
// site. Open Graph needs an absolute address, so the address names the host.
// site/index.html holds the same two texts by hand; a test in
// scripts/site_test.go ties the two pages together.
const (
	shareImageURL = "https://flarescan.dev/images/share.png"
	shareImageAlt = "Flare, a menu bar app that shows which security flaws affect your Mac, with its list of urgent updates. A note says that it runs on your Mac and that your list stays on it."
)

// The sources page is served at /sources: Cloudflare Pages redirects
// /sources.html to it, so the canonical address has no ".html" (R753).
const (
	sourcesURL         = "https://flarescan.dev/sources"
	sourcesDescription = "The sources of Flare's vulnerability data, their licenses and the NVD notice."
)

var (
	numberedRe = regexp.MustCompile(`^\d+[.)]\s`)
	headingRe  = regexp.MustCompile(`^(#{1,3}) (\S.*)$`)
	ruleRe     = regexp.MustCompile(`^(-{3,}|\*{3,}|={3,}|_{3,})$`)
	urlRe      = regexp.MustCompile(`https://[^\s<>]+`)
	mdLinkRe   = regexp.MustCompile(`\[[^\]]*\]\([^)]*\)`)
)

type noticeItem struct {
	paras []string
}

// NoticePage makes the page "Data sources and licenses" from the Markdown of
// NOTICE.md: `#` to `###` headings, paragraphs, `- ` lists whose items go on
// with indented lines (a blank line and an indented line is a second
// paragraph of the item), inline code and bare https:// addresses as links.
func NoticePage(md []byte) ([]byte, error) {
	var body strings.Builder
	var para []string
	var items []*noticeItem
	var cur []string // lines of the open paragraph of the last item

	closeItemPara := func() {
		if len(cur) > 0 && len(items) > 0 {
			last := items[len(items)-1]
			last.paras = append(last.paras, strings.Join(cur, " "))
		}
		cur = nil
	}
	flushPara := func() error {
		if len(para) == 0 {
			return nil
		}
		s, err := inline(strings.Join(para, " "))
		para = nil
		if err != nil {
			return err
		}
		body.WriteString("<p>" + s + "</p>\n")
		return nil
	}
	flushList := func() error {
		closeItemPara()
		if len(items) == 0 {
			return nil
		}
		body.WriteString("<ul>\n")
		for _, it := range items {
			var parts []string
			for _, p := range it.paras {
				s, err := inline(p)
				if err != nil {
					return err
				}
				parts = append(parts, s)
			}
			if len(parts) == 1 {
				body.WriteString("<li>" + parts[0] + "</li>\n")
			} else {
				body.WriteString("<li>")
				for _, s := range parts {
					body.WriteString("<p>" + s + "</p>")
				}
				body.WriteString("</li>\n")
			}
		}
		body.WriteString("</ul>\n")
		items = nil
		return nil
	}

	for n, line := range strings.Split(string(md), "\n") {
		line = strings.TrimRight(line, " \r")
		bad := func(why string) error {
			return fmt.Errorf("%w: line %d is %s", ErrNoticeSyntax, n+1, why)
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
			if len(items) > 0 {
				closeItemPara()
			} else if err := flushPara(); err != nil {
				return nil, err
			}
			continue
		case strings.HasPrefix(trimmed, "|"):
			return nil, bad("a table")
		case strings.HasPrefix(trimmed, "```"), strings.HasPrefix(trimmed, "~~~"):
			return nil, bad("a code fence")
		case numberedRe.MatchString(trimmed):
			return nil, bad("a numbered list")
		case strings.HasPrefix(trimmed, ">"):
			return nil, bad("a quote")
		case strings.HasPrefix(trimmed, "* "), strings.HasPrefix(trimmed, "+ "):
			return nil, bad("a list with another mark")
		case strings.HasPrefix(trimmed, "####"):
			return nil, bad("a heading below the third level")
		case ruleRe.MatchString(trimmed):
			return nil, bad("a rule")
		case strings.HasPrefix(line, "   "), strings.HasPrefix(line, "\t"):
			return nil, bad("indented by more than two spaces")
		}
		if m := headingRe.FindStringSubmatch(line); m != nil {
			if err := flushPara(); err != nil {
				return nil, err
			}
			if err := flushList(); err != nil {
				return nil, err
			}
			s, err := inline(m[2])
			if err != nil {
				return nil, err
			}
			tag := fmt.Sprintf("h%d", len(m[1]))
			body.WriteString("<" + tag + ">" + s + "</" + tag + ">\n")
			continue
		}
		switch {
		case strings.HasPrefix(line, "- "):
			if err := flushPara(); err != nil {
				return nil, err
			}
			closeItemPara()
			items = append(items, &noticeItem{})
			cur = []string{strings.TrimSpace(line[2:])}
		case strings.HasPrefix(line, "  "):
			if len(items) == 0 {
				return nil, bad("indented outside a list")
			}
			// A blank line before the indented line starts a new paragraph
			// of the item; closeItemPara ran at the blank line already.
			cur = append(cur, trimmed)
		default:
			if len(items) > 0 {
				if err := flushList(); err != nil {
					return nil, err
				}
			}
			para = append(para, trimmed)
		}
	}
	if err := flushPara(); err != nil {
		return nil, err
	}
	if err := flushList(); err != nil {
		return nil, err
	}

	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Data sources and licenses · Flare</title>
<meta name="description" content="` + sourcesDescription + `">
<link rel="canonical" href="` + sourcesURL + `">
<link rel="icon" href="images/icon.png">
<link rel="apple-touch-icon" href="images/apple-touch-icon.png">
<meta property="og:type" content="website">
<meta property="og:site_name" content="Flare">
<meta property="og:title" content="Data sources and licenses · Flare">
<meta property="og:description" content="` + sourcesDescription + `">
<meta property="og:url" content="` + sourcesURL + `">
<meta property="og:image" content="` + shareImageURL + `">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="` + shareImageAlt + `">
<meta property="og:locale" content="en_US">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="Data sources and licenses · Flare">
<meta name="twitter:description" content="` + sourcesDescription + `">
<meta name="twitter:image" content="` + shareImageURL + `">
<meta name="twitter:image:alt" content="` + shareImageAlt + `">
<link rel="stylesheet" href="style.css">
</head>
<body>
` + SiteTopBar + `
<main class="doc">
` + body.String() + `</main>
<footer class="foot"><div class="foot-in"><a href="index.html">Back to the homepage</a></div></footer>
</body>
</html>
`), nil
}

// inline escapes a text and shows `code` and bare https:// addresses.
func inline(s string) (string, error) {
	parts := strings.Split(s, "`")
	if len(parts)%2 == 0 {
		return "", fmt.Errorf("%w: a backtick that is not closed", ErrNoticeSyntax)
	}
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 {
			b.WriteString("<code>" + html.EscapeString(p) + "</code>")
			continue
		}
		if mdLinkRe.MatchString(p) || strings.Contains(p, "**") {
			return "", fmt.Errorf("%w: a Markdown link or bold text", ErrNoticeSyntax)
		}
		esc := html.EscapeString(p)
		b.WriteString(urlRe.ReplaceAllStringFunc(esc, func(u string) string {
			tail := ""
			for len(u) > 0 && strings.ContainsRune(".,;:)", rune(u[len(u)-1])) {
				tail = string(u[len(u)-1]) + tail
				u = u[:len(u)-1]
			}
			return `<a href="` + u + `">` + u + `</a>` + tail
		}))
	}
	return b.String(), nil
}
