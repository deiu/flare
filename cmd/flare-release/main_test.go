package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"howett.net/plist"

	"github.com/deiu/flare/internal/release"
)

const goodTeam = "9NH9RD9DM5"

// bucketStandIn answers for the release bucket (path style, under
// /flare-downloads/) and for the public address of the downloads (the same
// objects, under /). The fake S3 server of internal/upload is in a test file
// of that package, so it cannot be imported here.
type bucketStandIn struct {
	srv *httptest.Server
	mu  sync.Mutex
	obj map[string][]byte
	log []string               // "METHOD key" or "METHOD public:key"
	ua  []string               // the User-Agent of each request
	hdr map[string]http.Header // the headers of each PUT
}

func newStandIn(t *testing.T) *bucketStandIn {
	t.Helper()
	b := &bucketStandIn{obj: map[string][]byte{}, hdr: map[string]http.Header{}}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		key, label := strings.TrimPrefix(r.URL.Path, "/"), ""
		if rest, ok := strings.CutPrefix(key, "flare-downloads/"); ok {
			key, label = rest, rest
		} else {
			label = "public:" + key
		}
		b.log = append(b.log, r.Method+" "+label)
		b.ua = append(b.ua, r.UserAgent())
		switch r.Method {
		case http.MethodPut:
			body := new(bytes.Buffer)
			_, _ = body.ReadFrom(r.Body)
			b.obj[key] = body.Bytes()
			b.hdr[key] = r.Header.Clone()
		case http.MethodHead, http.MethodGet:
			o, ok := b.obj[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(o)))
			if h, ok := b.hdr[key]; ok {
				w.Header().Set("X-Amz-Meta-Sha256", h.Get("X-Amz-Meta-Sha256"))
			}
			if r.Method == http.MethodGet {
				_, _ = w.Write(o)
			}
		}
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *bucketStandIn) requests() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string{}, b.log...)
}

func (b *bucketStandIn) puts() []string {
	var keys []string
	for _, l := range b.requests() {
		if k, ok := strings.CutPrefix(l, "PUT "); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// env is one release in a temp folder. Every command runs in it, because the
// tool writes build/release/<version> under the working folder.
type env struct {
	t        *testing.T
	dir      string
	edPub    string
	edPriv   ed25519.PrivateKey
	config   string
	record   string
	creds    string
	version  string
	appPath  string
	dmgPath  string
	dmg      []byte
	certPath string
	notes    string
	standIn  *bucketStandIn
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	e := &env{t: t, dir: dir, edPub: b64(pub), edPriv: priv, version: "0.2.0", standIn: newStandIn(t)}
	e.config = e.writeConfig(e.edPub)
	e.record = filepath.Join(dir, "releases.json")
	e.write(e.record, "[]\n", 0o644)
	e.creds = filepath.Join(dir, "r2.credentials")
	e.write(e.creds, "access_key_id=AKID\nsecret_access_key=secret\n", 0o600)
	e.dmg = []byte("the whole dmg")
	e.dmgPath = e.write(filepath.Join(dir, "Flare.dmg"), string(e.dmg), 0o644)
	e.certPath = e.writeCert(goodTeam)
	e.notes = e.write(filepath.Join(dir, "notes.txt"), "Shows the update line.\nBug fixes\n", 0o644)
	e.appPath = e.writeApp(e.version, "42", "abc123", e.edPub)
	return e
}

func (e *env) write(path, content string, mode os.FileMode) string {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		e.t.Fatal(err)
	}
	return path
}

func (e *env) writeConfig(key string) string {
	c := map[string]string{"feed_url": "https://downloads.example/appcast.xml", "public_url": "https://downloads.example/",
		"bucket": "flare-downloads", "account_id": "acct", "team_id": goodTeam, "minimum_system_version": "15.0",
		"ed_account": "ed25519", "ed_public_key": key}
	b, _ := json.Marshal(c)
	return e.write(filepath.Join(e.dir, "config.json"), string(b), 0o644)
}

func (e *env) writeCert(team string) string {
	e.t.Helper()
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1),
		Subject:   pkix.Name{CommonName: "Developer ID Application: Test (" + team + ")", OrganizationalUnit: []string{team}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, k.Public(), k)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.write(filepath.Join(e.dir, "cert-"+team+".der"), string(der), 0o644)
}

func (e *env) writeApp(version, build, commit, key string) string {
	e.t.Helper()
	b, err := plist.Marshal(map[string]string{"CFBundleShortVersionString": version, "CFBundleVersion": build,
		"FlareCommit": commit, "SUPublicEDKey": key}, plist.XMLFormat)
	if err != nil {
		e.t.Fatal(err)
	}
	e.write(filepath.Join(e.dir, "Flare.app", "Contents", "Info.plist"), string(b), 0o644)
	return filepath.Join(e.dir, "Flare.app")
}

func (e *env) sign(priv ed25519.PrivateKey) string { return b64(ed25519.Sign(priv, e.dmg)) }

func (e *env) prepare(signature string) (int, string) {
	return e.prepareWith(signature, e.appPath, e.certPath)
}

func (e *env) prepareWith(signature, app, cert string) (int, string) {
	var out, errb bytes.Buffer
	code := run([]string{"prepare", "--config", e.config, "--record", e.record, "--version", e.version,
		"--app", app, "--dmg", e.dmgPath, "--signature", signature, "--cert", cert, "--notes", e.notes}, &out, &errb)
	return code, errb.String()
}

func (e *env) upload() (int, string, string) {
	var out, errb bytes.Buffer
	endpointForTests, publicURLForTests = e.standIn.srv.URL, e.standIn.srv.URL
	defer func() { endpointForTests, publicURLForTests = "", "" }()
	code := run([]string{"upload", "--config", e.config, "--credentials", e.creds, "--version", e.version}, &out, &errb)
	return code, out.String(), errb.String()
}

func (e *env) read(path string) []byte {
	e.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func TestPrepareWritesTheRecordAndTheAppcast(t *testing.T) {
	e := newEnv(t)
	before := e.read(e.record)
	if code, msg := e.prepare(e.sign(e.edPriv)); code != 0 {
		t.Fatalf("exit %d: %s", code, msg)
	}
	dir := filepath.Join("build", "release", e.version)
	var rec []release.Release
	if err := json.Unmarshal(e.read(filepath.Join(dir, "releases.json")), &rec); err != nil || len(rec) != 1 {
		t.Fatalf("record = %v, %v", rec, err)
	}
	if rec[0].Build != 42 || rec[0].Commit != "abc123" || rec[0].TeamID != goodTeam || rec[0].Length != int64(len(e.dmg)) {
		t.Errorf("entry = %+v", rec[0])
	}
	if !bytes.Equal(before, e.read(e.record)) {
		t.Error("prepare changed the committed record")
	}
	var feed struct {
		Items []struct {
			Build string `xml:"version"`
			Short string `xml:"shortVersionString"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(e.read(filepath.Join(dir, "appcast.xml")), &feed); err != nil {
		t.Fatal(err)
	}
	if len(feed.Items) != 1 || feed.Items[0].Short != e.version || feed.Items[0].Build != "42" {
		t.Errorf("appcast items = %+v", feed.Items)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.html")); err != nil {
		t.Error("no notes page")
	}
}

func TestPrepareRefuses(t *testing.T) {
	other, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	rows := []struct {
		name string
		want int
		set  func(e *env) (signature, app, cert string)
	}{
		{"a signature of another key", 2, func(e *env) (string, string, string) {
			return e.sign(otherPriv), e.appPath, e.certPath
		}},
		{"an app with another public key", 2, func(e *env) (string, string, string) {
			return e.sign(e.edPriv), e.writeApp(e.version, "42", "abc123", b64(other)), e.certPath
		}},
		{"an app with another version", 1, func(e *env) (string, string, string) {
			return e.sign(e.edPriv), e.writeApp("0.3.0", "42", "abc123", e.edPub), e.certPath
		}},
		{"a certificate of another team", 2, func(e *env) (string, string, string) {
			return e.sign(e.edPriv), e.appPath, e.writeCert("X836BQV3KR")
		}},
		{"both the key and the certificate changed", 2, func(e *env) (string, string, string) {
			// The last release was made with another key and another certificate.
			last := release.Release{Version: "0.1.0", Build: 1, SHA256: "a", EdSignature: "b", EdPublicKey: b64(other),
				CertSHA256: "c0ffee", TeamID: goodTeam, Date: time.Now()}
			if err := release.WriteRecord(e.record, []release.Release{last}); err != nil {
				e.t.Fatal(err)
			}
			return e.sign(e.edPriv), e.appPath, e.certPath
		}},
		{"a dirty commit", 1, func(e *env) (string, string, string) {
			return e.sign(e.edPriv), e.writeApp(e.version, "42", "abc123-dirty", e.edPub), e.certPath
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			e := newEnv(t)
			sig, app, cert := r.set(e)
			before := e.read(e.record)
			code, msg := e.prepareWith(sig, app, cert)
			if code != r.want {
				t.Fatalf("exit %d, want %d: %s", code, r.want, msg)
			}
			if !bytes.Equal(before, e.read(e.record)) {
				t.Error("the record changed")
			}
			if _, err := os.Stat("build"); err == nil {
				t.Error("a refusal wrote files under build/")
			}
		})
	}
}

func prepared(t *testing.T) *env {
	t.Helper()
	e := newEnv(t)
	if code, msg := e.prepare(e.sign(e.edPriv)); code != 0 {
		t.Fatalf("prepare exit %d: %s", code, msg)
	}
	// The release build script puts the .dmg in the same folder.
	e.write(filepath.Join("build", "release", e.version, "Flare-"+e.version+".dmg"), string(e.dmg), 0o644)
	return e
}

func TestUploadRefusesABucketWithANewerRelease(t *testing.T) {
	e := prepared(t)
	e.standIn.obj["appcast.xml"] = []byte(`<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel><item><sparkle:version>999</sparkle:version></item></channel></rss>`)
	code, _, msg := e.upload()
	if code != 2 {
		t.Fatalf("exit %d: %s", code, msg)
	}
	if puts := e.standIn.puts(); len(puts) != 0 {
		t.Errorf("PUTs after a refusal: %v", puts)
	}
}

func TestUploadSendsTheReleaseAndChecksEachAddress(t *testing.T) {
	e := prepared(t)
	code, out, msg := e.upload()
	if code != 0 {
		t.Fatalf("exit %d: %s", code, msg)
	}
	v := e.version
	want := []string{"Flare-" + v + ".dmg", "notes/" + v + ".html", "Flare.dmg", "appcast.xml"}
	got := e.standIn.puts()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("PUT order = %v, want %v", got, want)
	}
	log := strings.Join(e.standIn.requests(), "\n")
	for _, k := range want {
		if !strings.Contains(log, "HEAD public:"+k) {
			t.Errorf("no public HEAD of %s", k)
		}
		if !strings.Contains(out, k) {
			t.Errorf("the output does not name %s", k)
		}
	}
	for i, ua := range e.standIn.ua {
		if ua != "flare-release" {
			t.Errorf("request %d (%s) carried User-Agent %q", i, e.standIn.log[i], ua)
		}
	}
	if cc := e.standIn.hdr["Flare-"+v+".dmg"].Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Errorf("dmg Cache-Control = %q", cc)
	}
	if cc := e.standIn.hdr["appcast.xml"].Get("Cache-Control"); cc != "public, max-age=300" {
		t.Errorf("appcast Cache-Control = %q", cc)
	}
}

func TestUploadAgainSkipsWhatIsThere(t *testing.T) {
	e := prepared(t)
	if code, _, msg := e.upload(); code != 0 {
		t.Fatalf("exit %d: %s", code, msg)
	}
	first := len(e.standIn.puts())
	if code, out, msg := e.upload(); code != 0 || !strings.Contains(out, "skipped") {
		t.Fatalf("exit %d: %s %s", code, out, msg)
	}
	// Only the two files that are not versioned go again.
	if n := len(e.standIn.puts()) - first; n != 2 {
		t.Errorf("a rerun sent %d files, want 2", n)
	}
}

func TestCheckNamesEachMissingThing(t *testing.T) {
	rows := []struct {
		name string
		set  func(e *env) // makes one thing wrong
	}{
		{"no key file", func(e *env) { os.Remove(e.creds) }},
		{"a key file with mode 0644", func(e *env) { os.Chmod(e.creds, 0o644) }},
		{"an empty ed_public_key", func(e *env) { e.config = e.writeConfig("") }},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			e := newEnv(t)
			r.set(e)
			var out, errb bytes.Buffer
			code := run([]string{"check", "--config", e.config, "--record", e.record, "--credentials", e.creds}, &out, &errb)
			// One line for each missing thing, and only that one.
			if lines := strings.Count(strings.TrimSpace(errb.String()), "\n") + 1; code != 1 || lines != 1 {
				t.Fatalf("exit %d with %d lines: %s", code, lines, errb.String())
			}
			if reqs := e.standIn.requests(); len(reqs) != 0 {
				t.Errorf("check sent requests: %v", reqs)
			}
		})
	}
}

func TestCheckPassesWhenEverythingIsThere(t *testing.T) {
	e := newEnv(t)
	var out, errb bytes.Buffer
	if code := run([]string{"check", "--config", e.config, "--record", e.record, "--credentials", e.creds}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
}

func TestSiteSetsTheNotesLinkOfTheHomepage(t *testing.T) {
	e := newEnv(t)
	e.write("site/index.html", `<p>macOS 15 or later</p><a data-release="notes" href="https://downloads.flarescan.dev/notes/0.1.0.html">Release notes</a>`, 0o644)
	var out, errb bytes.Buffer
	if code := run([]string{"site", "--version", "0.2.0"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	got, err := release.SiteRelease(e.read("site/index.html"))
	if err != nil || got != "0.2.0" {
		t.Fatalf("version = %q, %v", got, err)
	}
}

func TestUploadCannotBeAimedAtAnotherHost(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"upload", "-h"}, &out, &errb); code != exitUsage {
		t.Fatalf("exit %d", code)
	}
	help := errb.String() + out.String()
	for _, f := range []string{"-endpoint", "-public-url", "-record"} {
		if strings.Contains(help, f) {
			t.Errorf("upload -h lists %s", f)
		}
	}
	cfg := release.Config{AccountID: "acct", PublicURL: "https://downloads.example"}
	if got := endpointOf(cfg); got != "https://acct.r2.cloudflarestorage.com" {
		t.Errorf("endpoint = %s", got)
	}
	if got := publicBaseOf(cfg); got != "https://downloads.example/" {
		t.Errorf("public base = %s", got)
	}
}

func TestSiteAndPrepareNeedTheirFlags(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"site"}, &out, &errb); code != exitUsage {
		t.Errorf("site with no version: exit %d", code)
	}
	if code := run([]string{"prepare", "--version", "0.2.0"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "--app") {
		t.Errorf("prepare with no app: exit %d: %s", code, errb.String())
	}
}
