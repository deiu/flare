// Package feedtrust holds what a build of Flare trusts about the feed: the
// public keys that may sign it and the address that serves it. Both come from
// the build, never from files of the pipeline on the Mac at run time
// (feed hosting design 5.1).
package feedtrust

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
)

// trustJSON is a committed file and not a setting so that each change of a
// trusted key shows in a commit and in review, and so that every build (the
// app, the engine, the tests) gets the same keys. Public keys are not secret.
// Its shape is {"feed_url": "", "keys": []}; keys are base64 Ed25519 public
// keys, as in feed.key.pub.
//
//go:embed trust.json
var trustJSON []byte

// buildURL is set by scripts/build-app.sh with
// -ldflags "-X github.com/deiu/flare/internal/feedtrust.buildURL=<url>". It
// lets the owner point one build at a host without a commit.
var buildURL string

type trustFile struct {
	FeedURL string   `json:"feed_url"`
	Keys    []string `json:"keys"`
}

// parse reads the bytes of a trust file. A key that is not a base64 Ed25519
// public key is an error, so a bad commit fails every test and not only a
// live sync.
func parse(raw []byte) ([]ed25519.PublicKey, string, error) {
	var f trustFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, "", fmt.Errorf("feedtrust: trust.json: %w", err)
	}
	keys := make([]ed25519.PublicKey, 0, len(f.Keys))
	for i, s := range f.Keys {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, "", fmt.Errorf("feedtrust: key %d is not base64: %w", i, err)
		}
		if len(b) != ed25519.PublicKeySize {
			return nil, "", fmt.Errorf("feedtrust: key %d has %d bytes, want %d", i, len(b), ed25519.PublicKeySize)
		}
		keys = append(keys, ed25519.PublicKey(b))
	}
	return keys, f.FeedURL, nil
}

// Keys returns the trusted public keys of the build. The list may be empty;
// the caller then refuses to sync without an explicit key.
func Keys() ([]ed25519.PublicKey, error) {
	keys, _, err := parse(trustJSON)
	return keys, err
}

// URL returns the feed URL of the build: buildURL, else feed_url of
// trust.json, else FallbackURL(home). fallback is true only in the last case.
// A parse error of trust.json is not reported here: URL falls back silently.
// Keys reports it, and TestTheCommittedTrustHasAKey makes a broken trust.json
// fail the tests. SetURLForTests replaces all of this in tests.
func URL(home string) (u string, fallback bool) {
	if urlSeam != nil {
		if *urlSeam != "" {
			return *urlSeam, false
		}
		return FallbackURL(home), true
	}
	if buildURL != "" {
		return buildURL, false
	}
	if _, feedURL, err := parse(trustJSON); err == nil && feedURL != "" {
		return feedURL, false
	}
	return FallbackURL(home), true
}

// urlSeam, when not nil, replaces the whole answer of URL. See SetURLForTests.
var urlSeam *string

// SetURLForTests makes URL ignore buildURL and trust.json and answer with u
// (empty means the development fallback). It exists because the committed
// trust.json will hold the feed URL of the real host, and a test of the
// engine must never read that host or change when the file does. Call it from
// TestMain of a test binary, before any test runs. A test of this package may
// also set it and restore it with t.Cleanup. It is not safe to call while
// tests run in parallel. Production code never calls it.
func SetURLForTests(u string) {
	urlSeam = &u
}

// FallbackURL is the development fallback: the local feed folder of the
// pipeline as a file URL. It exists so that the owner's own build works with
// no step before a host exists; scripts/build-app.sh --notarize refuses a
// build without an https URL, so a build for other people never has it.
func FallbackURL(home string) string {
	u := url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(filepath.Join(home, "Library", "Application Support", "flare-pipeline", "feed")),
	}
	return u.String()
}
