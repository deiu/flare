package scripts

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/release"
)

// The homepage may load a resource only from its own folder, the homepage
// host or the downloads host (R681). These tests read the committed files of
// site/, so a later edit that adds a font, a script or an image of another
// host fails here before it reaches a browser.

const siteDir = "../site"

var allowedHosts = []string{"https://flarescan.dev/", "https://downloads.flarescan.dev/"}

var (
	tagRe        = regexp.MustCompile(`(?is)<([a-z][a-z0-9]*)\b([^>]*)>`)
	loadAttrRe   = regexp.MustCompile(`(?is)\b(src|srcset|poster|data|action|formaction|href)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	styleBlockRe = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	styleAttrRe  = regexp.MustCompile(`(?is)\bstyle\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	cssURLRe     = regexp.MustCompile(`(?is)url\(\s*(?:"([^"]*)"|'([^']*)'|([^)\s]*))\s*\)`)
	cssImportRe  = regexp.MustCompile(`(?is)@import\s+(?:url\(\s*)?["']?([^"');\s]*)`)
)

// loadProblems lists what a file of the site loads from a place that it may
// not. root is the folder of the site, for the check that a relative target
// exists.
func loadProblems(name string, content []byte, root string) []string {
	var problems []string
	text := string(content)
	if strings.Contains(text, "http://") {
		problems = append(problems, name+": holds http://")
	}
	check := func(what, value string, link bool) {
		value = strings.TrimSpace(value)
		switch {
		case value == "", strings.HasPrefix(value, "#"):
			return
		case strings.HasPrefix(value, "//"):
			problems = append(problems, fmt.Sprintf("%s: %s %q names another host", name, what, value))
		case link && (strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "mailto:")):
			return
		case isAllowedHost(value):
			return
		case strings.Contains(value, ":"):
			problems = append(problems, fmt.Sprintf("%s: %s %q is not relative and not of an allowed host", name, what, value))
		default:
			target := strings.TrimLeft(value, "/")
			if i := strings.IndexAny(target, "?#"); i >= 0 {
				target = target[:i]
			}
			if target == "" {
				target = "index.html"
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(target))); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %s %q does not exist in site/", name, what, value))
			}
		}
	}
	if strings.HasSuffix(name, ".css") {
		for _, m := range cssURLRe.FindAllStringSubmatch(text, -1) {
			check("url()", m[1]+m[2]+m[3], false)
		}
		for _, m := range cssImportRe.FindAllStringSubmatch(text, -1) {
			check("@import", m[1], false)
		}
		return problems
	}
	for _, m := range styleBlockRe.FindAllStringSubmatch(text, -1) {
		problems = append(problems, loadProblems(name+"#style.css", []byte(m[1]), root)...)
	}
	for _, m := range styleAttrRe.FindAllStringSubmatch(text, -1) {
		problems = append(problems, loadProblems(name+"#attr.css", []byte(m[1]+m[2]+m[3]), root)...)
	}
	for _, tag := range tagRe.FindAllStringSubmatch(text, -1) {
		el := strings.ToLower(tag[1])
		for _, a := range loadAttrRe.FindAllStringSubmatch(tag[2], -1) {
			attr := strings.ToLower(a[1])
			value := a[2] + a[3] + a[4]
			switch {
			case attr == "href" && el == "a":
				check("a href", value, true)
			case attr == "srcset":
				for _, part := range strings.Split(value, ",") {
					if f := strings.Fields(part); len(f) > 0 {
						check("srcset", f[0], false)
					}
				}
			default:
				check(el+" "+attr, value, false)
			}
		}
	}
	return problems
}

func isAllowedHost(v string) bool {
	for _, h := range allowedHosts {
		if strings.HasPrefix(v, h) {
			return true
		}
	}
	return false
}

func siteFiles(t *testing.T, ext string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	entries, err := os.ReadDir(siteDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ext {
			continue
		}
		b, err := os.ReadFile(filepath.Join(siteDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = b
	}
	return out
}

func TestTheSiteLoadsNothingFromAnotherHost(t *testing.T) {
	bad := map[string]string{
		"a font from Google":  `<link rel="stylesheet" href="https://fonts.googleapis.com/css?family=Inter">`,
		"a script by //host":  `<script src="//cdn.example/x.js"></script>`,
		"a plain http image":  `<img src="http://flarescan.dev/a.png">`,
		"a missing image":     `<img src="images/missing.png">`,
		"a srcset of a host":  `<img srcset="https://example.com/a.png 2x">`,
		"a form to a host":    `<form action="https://example.com/post"></form>`,
		"a css url of a host": `@font-face { src: url(https://example.com/a.png); }`,
		"a css import":        `@import "https://example.com/a.css";`,
		"an unquoted value":   `<img src=//cdn.example/a.png>`,
		"an unquoted host":    `<script src=https://cdn.example/x.js></script>`,
		"a style block":       `<style>body { background: url(https://example.com/a.png) }</style>`,
		"a style attribute":   `<div style="background:url(https://example.com/a.png)"></div>`,
	}
	for name, content := range bad {
		file := "bad.html"
		if strings.HasPrefix(content, "@") || strings.Contains(content, "url(") {
			file = "bad.css"
		}
		if len(loadProblems(file, []byte(content), siteDir)) == 0 {
			t.Errorf("%s: not refused", name)
		}
	}
	good := `<a href="https://osv.dev/">OSV</a> <a href="mailto:a@b.c">m</a>
<link rel="stylesheet" href="style.css"><script src="motion.js"></script>
<a href="https://downloads.flarescan.dev/Flare.dmg">d</a>`
	if p := loadProblems("good.html", []byte(good), siteDir); len(p) != 0 {
		t.Errorf("good input refused: %v", p)
	}
	if p := loadProblems("good.html", []byte(`<link href="https://osv.dev/">`), siteDir); len(p) == 0 {
		t.Error("a link element to another host was accepted")
	}

	for _, ext := range []string{".html", ".css"} {
		files := siteFiles(t, ext)
		if len(files) == 0 {
			t.Fatalf("site/ has no %s file", ext)
		}
		for name, b := range files {
			for _, p := range loadProblems(name, b, siteDir) {
				t.Error(p)
			}
		}
	}
}

var (
	scriptRe  = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	onAttrRe  = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	jsBannedS = []string{"fetch(", "XMLHttpRequest", "sendBeacon", "WebSocket", "import("}
)

// isJSONLD says whether the attributes of a script tag are exactly the type of
// a JSON-LD block, which is data and not code.
func isJSONLD(attrs string) bool {
	return strings.TrimSpace(attrs) == `type="application/ld+json"`
}

func TestTheSiteRunsOnlyItsOwnScript(t *testing.T) {
	pages := siteFiles(t, ".html")
	if _, ok := pages["index.html"]; !ok {
		t.Fatal("site/index.html is missing")
	}
	for name, b := range pages {
		text := string(b)
		if n := strings.Count(strings.ToLower(text), "<script"); n != len(scriptRe.FindAllString(text, -1)) {
			t.Errorf("%s: a script tag is not closed", name)
		}
		blocks := 0
		for _, m := range scriptRe.FindAllStringSubmatch(text, -1) {
			if isJSONLD(m[1]) {
				// A JSON-LD block is data that no browser runs, so the CSP
				// does not block it (R753); it must still be plain JSON.
				if blocks++; blocks > 1 {
					t.Errorf("%s: more than one JSON-LD block", name)
				}
				if !json.Valid([]byte(m[2])) {
					t.Errorf("%s: a JSON-LD block that is not valid JSON", name)
				}
				continue
			}
			if !regexp.MustCompile(`^\s*src="motion\.js(\?v=[0-9]+)?"\s*$`).MatchString(m[1]) || strings.TrimSpace(m[2]) != "" {
				t.Errorf("%s: a script that is not src=motion.js with no inline code", name)
			}
		}
		if onAttrRe.MatchString(text) {
			t.Errorf("%s: an on... attribute", name)
		}
	}
	runs := 0
	for _, m := range scriptRe.FindAllStringSubmatch(string(pages["index.html"]), -1) {
		if !isJSONLD(m[1]) {
			runs++
		}
	}
	if runs != 1 {
		t.Error("index.html must have exactly one script")
	}
	js, err := os.ReadFile(filepath.Join(siteDir, "motion.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range jsBannedS {
		if strings.Contains(string(js), banned) {
			t.Errorf("motion.js holds %q", banned)
		}
	}
}

// revealProblems lists each rule that moves or hides a `.reveal` part
// outside the allowed form: a selector that starts with `.js`, inside the
// media query for people who accept motion.
func revealProblems(css string) []string {
	css = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	var problems []string
	var stack []string
	start := 0
	for i := 0; i < len(css); i++ {
		switch css[i] {
		case '{':
			prelude := strings.TrimSpace(css[start:i])
			if strings.HasPrefix(prelude, "@") {
				stack = append(stack, strings.Join(strings.Fields(prelude), " "))
				start = i + 1
				continue
			}
			end := strings.IndexByte(css[i:], '}')
			if end < 0 {
				return append(problems, "unclosed block")
			}
			body := css[i+1 : i+end]
			i += end
			start = i + 1
			moves := regexp.MustCompile(`(?i)(^|;)\s*(opacity\s*:\s*0\s*(;|$)|transform\s*:)`).MatchString(body)
			if !moves {
				continue
			}
			inMedia := false
			for _, s := range stack {
				if s == "@media (prefers-reduced-motion: no-preference)" {
					inMedia = true
				}
			}
			for _, sel := range strings.Split(prelude, ",") {
				sel = strings.TrimSpace(sel)
				if !strings.Contains(sel, ".reveal") {
					continue
				}
				if !strings.HasPrefix(sel, ".js ") || !inMedia {
					problems = append(problems, sel)
				}
			}
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			start = i + 1
		case ';':
			start = i + 1
		}
	}
	return problems
}

func TestTheSiteMovesOnlyWithScriptAndWithoutReducedMotion(t *testing.T) {
	const good = `@media (prefers-reduced-motion: no-preference) {
  .js .reveal { opacity: 0; transform: translateY(40px); }
  .js .reveal.shown { opacity: 1; transform: none; }
}`
	for name, css := range map[string]string{
		"a part hidden for everyone":      `.reveal { opacity: 0; }`,
		"a move for everyone":             `.js .reveal { transform: translateY(40px); }`,
		"a hidden part outside the media": `.js .reveal { opacity: 0; }`,
		"a hidden part without script":    "@media (prefers-reduced-motion: no-preference) {\n .reveal { opacity: 0; }\n}",
		"a media query for reduce":        "@media (prefers-reduced-motion: reduce) {\n .js .reveal { opacity: 0; }\n}",
	} {
		if len(revealProblems(css)) == 0 {
			t.Errorf("%s: not refused", name)
		}
	}
	if p := revealProblems(good); len(p) != 0 {
		t.Errorf("the good form was refused: %v", p)
	}
	b, err := os.ReadFile(filepath.Join(siteDir, "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), ".reveal") {
		t.Fatal("style.css has no .reveal rule")
	}
	for _, p := range revealProblems(string(b)) {
		t.Errorf("style.css: %q moves or hides a part outside the allowed form", p)
	}
}

func TestTheSiteHeadersForbidOtherHosts(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(siteDir, "_headers"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	if strings.TrimSpace(lines[0]) != "/*" {
		t.Fatalf("the first line is %q, want /*", lines[0])
	}
	got := map[string]string{}
	for _, l := range lines[1:] {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), ":"); ok && strings.HasPrefix(l, " ") {
			got[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self'; script-src 'self'; style-src 'self'; connect-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'",
		"Referrer-Policy":         "no-referrer",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

// pageMatchesRecord is the rule that the page names the newest release of the
// record, or the placeholder while the record is empty. A page with a version
// always has its file, because only the release tool writes a version.
func pageMatchesRecord(page, record []byte) error {
	var entries []struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(record, &entries); err != nil {
		return err
	}
	got, err := release.SiteRelease(page)
	if err != nil {
		return err
	}
	want := release.SitePlaceholder
	if len(entries) > 0 {
		want = entries[len(entries)-1].Version
	}
	if got != want {
		return fmt.Errorf("the page names %q, the record names %q", got, want)
	}
	return nil
}

func TestTheSiteNamesTheNewestRelease(t *testing.T) {
	// The page names a release only through its notes link, as the real
	// homepage does since 2026-11-18 (owner).
	page := func(v string) []byte {
		href := "#download"
		if v != release.SitePlaceholder {
			href = "https://downloads.flarescan.dev/notes/" + v + ".html"
		}
		return []byte(`<a href="` + href + `" data-release="notes">n</a>`)
	}
	for _, tc := range []struct {
		name   string
		page   []byte
		record string
		fails  bool
	}{
		{"no release yet", page(release.SitePlaceholder), `[]`, false},
		{"a release", page("0.2.0"), `[{"version":"0.1.0"},{"version":"0.2.0"}]`, false},
		{"a page behind its record", page("0.1.0"), `[{"version":"0.1.0"},{"version":"0.2.0"}]`, true},
		{"a page ahead of an empty record", page("0.1.0"), `[]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := pageMatchesRecord(tc.page, []byte(tc.record))
			if (err != nil) != tc.fails {
				t.Fatalf("error = %v, want failure %v", err, tc.fails)
			}
		})
	}
	index, err := os.ReadFile(filepath.Join(siteDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	record, err := os.ReadFile("../release/releases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := pageMatchesRecord(index, record); err != nil {
		t.Fatal(err)
	}
}

// The two pages show one top bar, so a page of the site never lacks a way
// to the other.
func TestTheSitePagesShareOneTopBar(t *testing.T) {
	for name, b := range siteFiles(t, ".html") {
		text := string(b)
		if name == notFoundPage {
			// Pages serves the 404 page at any depth, so its links start with
			// "/". Map them to the form of the other pages, then compare.
			text = rootedToRelative.Replace(text)
		}
		if !strings.Contains(text, release.SiteTopBar) {
			t.Errorf("%s does not hold release.SiteTopBar", name)
		}
	}
}

const notFoundPage = "404.html"

var rootedToRelative = strings.NewReplacer(
	`href="/#`, `href="index.html#`,
	`href="/"`, `href="index.html"`,
	`src="/images/`, `src="images/`,
)

var urlAttrRe = regexp.MustCompile(`(?i)\s(?:href|src)\s*=\s*"([^"]*)"`)

// notFoundProblems lists what would break the 404 page at a depth such as
// /a/b/c: a relative address, and a missing noindex, which would let a search
// engine list the page.
func notFoundProblems(page []byte) []string {
	var problems []string
	for _, m := range urlAttrRe.FindAllStringSubmatch(string(page), -1) {
		v := m[1]
		if !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "https://") && !strings.HasPrefix(v, "#") {
			problems = append(problems, fmt.Sprintf("%q is a relative address", v))
		}
	}
	if !strings.Contains(string(page), `<meta name="robots" content="noindex">`) {
		problems = append(problems, "no noindex")
	}
	return problems
}

func TestTheNotFoundPageWorksAtAnyDepth(t *testing.T) {
	page, err := os.ReadFile(filepath.Join(siteDir, notFoundPage))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range notFoundProblems(page) {
		t.Error(notFoundPage + ": " + p)
	}
	if n := strings.Count(strings.ToLower(string(page)), "<script"); n != 0 {
		t.Errorf("%s has %d script tags, want none", notFoundPage, n)
	}
	if p := notFoundProblems([]byte(`<link href="style.css">`)); len(p) == 0 {
		t.Error("a relative address was accepted")
	}
}

// sitemapPages are the pages that search engines and link previews see: the
// pages of sitemap.xml. The 404 page is not one of them.
func sitemapPages(t *testing.T) map[string][]byte {
	t.Helper()
	pages := siteFiles(t, ".html")
	out := map[string][]byte{}
	for _, loc := range sitemapLocs(t) {
		name := pageFile(loc)
		if b, ok := pages[name]; ok {
			out[name] = b
		}
	}
	for name := range pages {
		if _, ok := out[name]; !ok && name != notFoundPage {
			t.Errorf("%s is a page of the site and is not in sitemap.xml", name)
		}
	}
	return out
}

func TestTheSiteHasNoFileThatPagesShouldNotServe(t *testing.T) {
	allowed := map[string]bool{".html": true, ".css": true, ".js": true, ".png": true, ".svg": true, ".ico": true}
	err := filepath.WalkDir(siteDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(siteDir, p)
		// Only the edited demo is public. A raw recording can show private paths.
		if rel == "_headers" || rel == "robots.txt" || rel == "sitemap.xml" ||
			filepath.ToSlash(rel) == "video/flare-claude-code.mp4" || allowed[path.Ext(rel)] {
			return nil
		}
		return errors.New("site/" + rel + " would be published")
	})
	if err != nil {
		t.Error(err)
	}
}

var (
	metaContentRe = regexp.MustCompile(`<meta (?:property|name)="([^"]+)" content="([^"]*)">`)
	canonicalRe   = regexp.MustCompile(`<link rel="canonical" href="([^"]+)">`)
	jsonLDBlockRe = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
	locRe         = regexp.MustCompile(`<loc>([^<]+)</loc>`)
)

const siteOrigin = "https://flarescan.dev/"

// pageFile maps an address of the site to its file name: the home address is
// index.html and /sources is sources.html, as Cloudflare Pages serves them.
func pageFile(addr string) string {
	switch rest := strings.TrimPrefix(addr, siteOrigin); rest {
	case "":
		return "index.html"
	case "sources":
		return "sources.html"
	default:
		return rest
	}
}

func metaOf(page []byte, key string) string {
	for _, m := range metaContentRe.FindAllStringSubmatch(string(page), -1) {
		if m[1] == key {
			return m[2]
		}
	}
	return ""
}

func sitemapLocs(t *testing.T) []string {
	b, err := os.ReadFile(filepath.Join(siteDir, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	var locs []string
	for _, m := range locRe.FindAllStringSubmatch(string(b), -1) {
		locs = append(locs, m[1])
	}
	if len(locs) == 0 {
		t.Fatal("sitemap.xml names no page")
	}
	return locs
}

// A rename of the share image, or of a page, would leave a link preview empty
// or send a search engine to a 404, and no other check reads these addresses.
func TestThePreviewImagesAndTheSitemapNameFilesThatExist(t *testing.T) {
	inSitemap := map[string]bool{}
	for _, loc := range sitemapLocs(t) {
		inSitemap[loc] = true
		if !strings.HasPrefix(loc, siteOrigin) {
			t.Errorf("sitemap.xml: %s is not an address of the site", loc)
			continue
		}
		if _, err := os.Stat(filepath.Join(siteDir, pageFile(loc))); err != nil {
			t.Errorf("sitemap.xml: %s names no file of site/: %v", loc, err)
		}
	}
	for name, b := range sitemapPages(t) {
		for _, key := range []string{"og:image", "twitter:image"} {
			v := metaOf(b, key)
			if !strings.HasPrefix(v, siteOrigin) {
				t.Errorf("%s: %s %q must start with %s", name, key, v, siteOrigin)
				continue
			}
			if _, err := os.Stat(filepath.Join(siteDir, filepath.FromSlash(strings.TrimPrefix(v, siteOrigin)))); err != nil {
				t.Errorf("%s: %s names no file of site/: %v", name, key, err)
			}
		}
		c := canonicalRe.FindStringSubmatch(string(b))
		if c == nil {
			t.Errorf("%s has no canonical link", name)
			continue
		}
		if pageFile(c[1]) != name {
			t.Errorf("%s: the canonical link %s names another page", name, c[1])
		}
		if !inSitemap[c[1]] {
			t.Errorf("%s: the canonical link %s is not in sitemap.xml", name, c[1])
		}
	}
}

// The two pages show one preview, so a change of the image on one page
// cannot leave the other behind.
func TestThePagesShareOnePreviewImage(t *testing.T) {
	pages := sitemapPages(t)
	for _, key := range []string{"og:image", "og:image:alt"} {
		want := metaOf(pages["index.html"], key)
		if want == "" {
			t.Fatalf("index.html has no %s", key)
		}
		for name, b := range pages {
			if got := metaOf(b, key); got != want {
				t.Errorf("%s: %s is %q, index.html has %q", name, key, got, want)
			}
		}
	}
}

// The home page says what Flare does in four places: the search description,
// the two preview descriptions and the JSON-LD block. They are edited by hand
// and drift, which would show a different text in a search result than in a
// chat preview.
func TestTheHomePageDescriptionIsTheSameInFourPlaces(t *testing.T) {
	page := siteFiles(t, ".html")["index.html"]
	want := metaOf(page, "description")
	if want == "" {
		t.Fatal("index.html has no meta description")
	}
	for _, key := range []string{"og:description", "twitter:description"} {
		if got := metaOf(page, key); got != want {
			t.Errorf("%s is %q, the meta description is %q", key, got, want)
		}
	}
	m := jsonLDBlockRe.FindStringSubmatch(string(page))
	if m == nil {
		t.Fatal("index.html has no JSON-LD block")
	}
	var ld struct {
		Description string `json:"description"`
	}
	if err := json.Unmarshal([]byte(m[1]), &ld); err != nil {
		t.Fatal(err)
	}
	if ld.Description != want {
		t.Errorf("the JSON-LD description is %q, the meta description is %q", ld.Description, want)
	}
}
