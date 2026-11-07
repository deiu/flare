package upload

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The values of the AWS Signature Version 4 test suite
// (testdata/aws-sigv4/SOURCE.md).
var suiteCreds = Credentials{
	AccessKeyID:     "AKIDEXAMPLE",
	SecretAccessKey: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY",
}

var suiteTime = time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)

func hexSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// parseReq reads a suite request file: the request line, "Name:value" header
// lines, then an optional blank line and the body. The host goes into the URL
// because the signer takes it from there.
func parseReq(t *testing.T, raw string) (method string, u *url.URL, h http.Header, body string) {
	t.Helper()
	head, body, _ := strings.Cut(raw, "\n\n")
	lines := strings.Split(head, "\n")
	first := strings.Fields(lines[0])
	if len(first) != 3 {
		t.Fatalf("bad request line %q", lines[0])
	}
	method = first[0]
	u = &url.URL{Scheme: "https", Path: first[1]}
	h = http.Header{}
	for _, l := range lines[1:] {
		name, value, ok := strings.Cut(l, ":")
		if !ok {
			t.Fatalf("bad header line %q", l)
		}
		if strings.EqualFold(name, "host") {
			u.Host = value
			continue
		}
		h.Add(name, value)
	}
	return method, u, h, body
}

func readVector(t *testing.T, name, ext string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "aws-sigv4", name, name+"."+ext))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheSignerMatchesTheAWSTestSuite(t *testing.T) {
	for _, name := range []string{"get-vanilla", "post-x-www-form-urlencoded", "get-header-value-trim"} {
		t.Run(name, func(t *testing.T) {
			method, u, h, body := parseReq(t, readVector(t, name, "req"))
			creq, sts, authz := authorization(method, u, h, hexSHA256([]byte(body)), suiteCreds, "us-east-1", "service", suiteTime)
			if want := readVector(t, name, "creq"); creq != want {
				t.Errorf("canonical request:\n%q\nwant:\n%q", creq, want)
			}
			if want := readVector(t, name, "sts"); sts != want {
				t.Errorf("string to sign:\n%q\nwant:\n%q", sts, want)
			}
			if want := readVector(t, name, "authz"); authz != want {
				t.Errorf("authorization:\n%q\nwant:\n%q", authz, want)
			}
		})
	}
}

func TestSignAddsTheS3Headers(t *testing.T) {
	u, err := url.Parse("https://acct.r2.cloudflarestorage.com/bucket/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	payload := hexSHA256([]byte("body"))
	// A time in another zone shows a lost conversion to UTC.
	sign(http.MethodPut, u, h, payload, suiteCreds, "auto", suiteTime.In(time.FixedZone("CET", 3600)))

	if got := h.Get("X-Amz-Date"); got != "20150830T123600Z" {
		t.Errorf("x-amz-date = %q", got)
	}
	if got := h.Get("X-Amz-Content-Sha256"); got != payload {
		t.Errorf("x-amz-content-sha256 = %q, want the body hash", got)
	}
	authz := h.Get("Authorization")
	if !strings.Contains(authz, "/20150830/auto/s3/aws4_request,") {
		t.Errorf("credential scope is wrong in %q", authz)
	}
	_, signed, _ := strings.Cut(authz, "SignedHeaders=")
	signed, _, _ = strings.Cut(signed, ",")
	list := strings.Split(signed, ";")
	for _, want := range []string{"host", "x-amz-content-sha256", "x-amz-date"} {
		found := false
		for _, s := range list {
			found = found || s == want
		}
		if !found {
			t.Errorf("SignedHeaders %q lacks %s", signed, want)
		}
	}
}

func TestSigningTheSameHeadersTwiceGivesTheSameAuthorization(t *testing.T) {
	u, err := url.Parse("https://acct.r2.cloudflarestorage.com/bucket/a")
	if err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	payload := hexSHA256(nil)
	sign(http.MethodGet, u, h, payload, suiteCreds, "auto", suiteTime)
	first := h.Get("Authorization")
	// A retry signs the same map again; the old Authorization must not be signed.
	sign(http.MethodGet, u, h, payload, suiteCreds, "auto", suiteTime)
	if got := h.Get("Authorization"); got != first {
		t.Errorf("second Authorization %q differs from the first %q", got, first)
	}
}

func TestHeaderKeysThatDifferOnlyInCaseAreJoined(t *testing.T) {
	u := &url.URL{Scheme: "https", Host: "example.com", Path: "/"}
	// Set directly on the map, so that both keys exist.
	h := http.Header{"X-A": {"1"}, "x-a": {"2"}, "X-Amz-Date": {"20150830T123600Z"}}
	creq, _, _ := authorization("GET", u, h, hexSHA256(nil), suiteCreds, "auto", "s3", suiteTime)
	if !strings.Contains(creq, "x-a:1,2\n") && !strings.Contains(creq, "x-a:2,1\n") {
		t.Errorf("canonical request lacks both values: %q", creq)
	}
}

func TestTheCanonicalQuerySortsAndEncodes(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"empty", "", ""},
		{"sorted by name then value", "b=2&a=1&a=0", "a=0&a=1&b=2"},
		{"a bare name gets an equals sign", "uploads", "uploads="},
		{"a value is decoded and encoded again", "k=a%20b+c", "k=a%20b%20c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalQuery(tc.in); got != tc.want {
				t.Errorf("canonicalQuery(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTheCanonicalPathEncodesEachSegment(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"space", "/a b", "/a%20b"},
		{"dollar", "/a$b", "/a%24b"},
		{"plain shard path", "/shards/npm/snapshot-1.jsonl.zst", "/shards/npm/snapshot-1.jsonl.zst"},
		{"unreserved marks stay", "/~a/b-c_d.e", "/~a/b-c_d.e"},
		{"percent is encoded once", "/a%b", "/a%25b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canonicalPath(tc.in); got != tc.want {
				t.Errorf("canonicalPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
