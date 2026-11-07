package feedtrust

import (
	"crypto/ed25519"
	"encoding/base64"
	"net/url"
	"testing"
)

// setBuildURL sets the build URL for one test and restores it after, because
// the real value is a package variable that the linker sets.
func setBuildURL(t *testing.T, v string) {
	t.Helper()
	old := buildURL
	buildURL = v
	t.Cleanup(func() { buildURL = old })
}

// setTrustJSON replaces the embedded trust file for one test, so that no test
// here depends on the feed_url of the committed file.
func setTrustJSON(t *testing.T, raw string) {
	t.Helper()
	old := trustJSON
	trustJSON = []byte(raw)
	t.Cleanup(func() { trustJSON = old })
}

// setSeam sets the test seam for one test and restores it after.
func setSeam(t *testing.T, u string) {
	t.Helper()
	old := urlSeam
	SetURLForTests(u)
	t.Cleanup(func() { urlSeam = old })
}

func TestWhichURLWins(t *testing.T) {
	const trust = `{"feed_url": "https://trust.example/", "keys": []}`
	const noURL = `{"feed_url": "", "keys": []}`
	tests := []struct {
		name         string
		trust, build string
		seam         *string // nil: the seam is not set
		want         string
		wantFallback bool
	}{
		{name: "the build URL wins over trust.json", trust: trust, build: "https://feed.example/flare/", want: "https://feed.example/flare/"},
		{name: "trust.json is used with no build URL", trust: trust, want: "https://trust.example/"},
		{name: "the seam wins over both", trust: trust, build: "https://feed.example/flare/", seam: ptr("https://seam.example/"), want: "https://seam.example/"},
		{name: "an empty seam gives the fallback", trust: trust, build: "https://feed.example/flare/", seam: ptr(""), want: FallbackURL("/h"), wantFallback: true},
		{name: "no URL anywhere gives the fallback", trust: noURL, want: FallbackURL("/h"), wantFallback: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setTrustJSON(t, tc.trust)
			setBuildURL(t, tc.build)
			if tc.seam != nil {
				setSeam(t, *tc.seam)
			} else {
				old := urlSeam
				urlSeam = nil
				t.Cleanup(func() { urlSeam = old })
			}
			got, fallback := URL("/h")
			if got != tc.want || fallback != tc.wantFallback {
				t.Fatalf("URL = %q, fallback %v; want %q, fallback %v", got, fallback, tc.want, tc.wantFallback)
			}
		})
	}
}

func ptr(s string) *string { return &s }

func TestNoURLGivesTheFallbackFileURL(t *testing.T) {
	setTrustJSON(t, `{"feed_url": "", "keys": []}`)
	setBuildURL(t, "")
	old := urlSeam
	urlSeam = nil
	t.Cleanup(func() { urlSeam = old })
	home := "/Users/some one"
	got, fallback := URL(home)
	if !fallback {
		t.Fatalf("fallback = false, want true (url %q)", got)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("the fallback %q is not a URL: %v", got, err)
	}
	// url.Parse accepts a raw space, so the escaped form is checked as well.
	if esc := u.EscapedPath(); esc != "/Users/some%20one/Library/Application%20Support/flare-pipeline/feed" || got != "file:///Users/some%20one/Library/Application%20Support/flare-pipeline/feed" {
		t.Fatalf("the URL %q is not escaped (path %q)", got, esc)
	}
	want := home + "/Library/Application Support/flare-pipeline/feed"
	if u.Scheme != "file" || u.Path != want {
		t.Fatalf("scheme %q, path %q; want file and %q", u.Scheme, u.Path, want)
	}
}

func TestABadKeyInTrustIsAnError(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(make([]byte, ed25519.PublicKeySize))
	short := base64.StdEncoding.EncodeToString(make([]byte, 5))
	cases := map[string]string{
		"not base64":    `{"keys": ["!!!"]}`,
		"wrong length":  `{"keys": ["` + short + `"]}`,
		"good then bad": `{"keys": ["` + good + `", "` + short + `"]}`,
		"broken JSON":   `{"keys": `,
	}
	for name, raw := range cases {
		if _, _, err := parse([]byte(raw)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	keys, _, err := parse([]byte(`{"keys": ["` + good + `"]}`))
	if err != nil || len(keys) != 1 {
		t.Fatalf("a good key: keys %d, err %v", len(keys), err)
	}
}

// The committed trust.json must parse and name at least one key: a build
// with no trusted key could verify no feed, and URL falls back silently on a
// broken file, so this test is the guard that such a file never ships.
func TestTheCommittedTrustHasAKey(t *testing.T) {
	keys, err := Keys()
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) == 0 {
		t.Fatal("trust.json names no key")
	}
}
