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

func TestTheBuildURLWinsOverTrustJSON(t *testing.T) {
	setBuildURL(t, "https://feed.example/flare/")
	got, fallback := URL("/Users/someone")
	if got != "https://feed.example/flare/" || fallback {
		t.Fatalf("URL = %q, fallback %v; want the build URL and no fallback", got, fallback)
	}
}

func TestNoURLGivesTheFallbackFileURL(t *testing.T) {
	setBuildURL(t, "")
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
