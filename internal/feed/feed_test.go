package feed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func TestShardID(t *testing.T) {
	cases := map[string]string{
		"npm":                  "npm",
		"PyPI":                 "pypi",
		"crates.io":            "crates.io",
		"Ubuntu:22.04:LTS":     "ubuntu-22.04-lts",
		"Debian:12":            "debian-12",
		"Alpine:v3.20":         "alpine-v3.20",
		"Flare:macapp":         "flare-macapp",
		"Ubuntu:Pro:22.04:LTS": "ubuntu-pro-22.04-lts",
	}
	for in, want := range cases {
		if got := ShardID(in); got != want {
			t.Errorf("ShardID(%q) = %q, want %q", in, got, want)
		}
	}
}

// The base of a shard decides which fields of a signal it holds, so a shard
// that is not a signal shard must give no base. The distro column is the
// distro that SignalShard joins to the base to name the shard again.
func TestSignalBaseNamesTheFieldsOfEachSignalShard(t *testing.T) {
	tests := []struct {
		shard, base, distro string
	}{
		{"kev", "kev", ""},
		{"epss", "epss", ""},
		{"severity", "severity", ""},
		{"epss-debian", "epss", "debian"},
		{"severity-debian", "severity", "debian"},
		{"epss-alpine", "epss", "alpine"},
		{"severity-alpine", "severity", "alpine"},
		{"signals", "", ""},
		{"npm", "", ""},
		{"debian-12", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.shard, func(t *testing.T) {
			if got := SignalBase(tt.shard); got != tt.base {
				t.Fatalf("SignalBase(%q) = %q, want %q", tt.shard, got, tt.base)
			}
			if tt.base == "" {
				return
			}
			if got := SignalShard(tt.base, tt.distro); got != tt.shard {
				t.Errorf("SignalShard(%q, %q) = %q, want %q", tt.base, tt.distro, got, tt.shard)
			}
		})
	}
	// kev is one shard for every reader, so a distro never splits it.
	if got := SignalShard(ShardKEV, DistroDebian); got != ShardKEV {
		t.Errorf("SignalShard(kev, debian) = %q, want kev", got)
	}
}

// A CVE goes where every engine that can match one of its records looks for
// it (R524): the general shards when any record shard has no distro, else
// the pair of each distro.
func TestSignalHomesPutsACVEWhereEveryReaderFindsIt(t *testing.T) {
	tests := []struct {
		name   string
		shards []string
		want   []string
	}{
		{"no record names it", nil, nil},
		{"a package shard", []string{"npm"}, []string{""}},
		{"two Debian releases", []string{"debian-12", "debian-13"}, []string{"debian"}},
		{"one Alpine release", []string{"alpine-v3.20"}, []string{"alpine"}},
		{"Debian and Alpine", []string{"debian-12", "alpine-v3.20"}, []string{"alpine", "debian"}},
		{"Debian and a package shard", []string{"debian-12", "npm"}, []string{""}},
		{"Ubuntu counts as no distro", []string{"ubuntu-24.04"}, []string{""}},
		{"Debian and Homebrew", []string{"debian-12", "homebrew"}, []string{""}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SignalHomes(tt.shards); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("SignalHomes(%v) = %q, want %q", tt.shards, got, tt.want)
			}
		})
	}
}

func TestSignalShardsForADistroEcosystem(t *testing.T) {
	tests := []struct {
		ecosystem string
		want      []string
	}{
		{"Debian:12", []string{"epss-debian", "severity-debian"}},
		{"Debian:13", []string{"epss-debian", "severity-debian"}},
		{"Alpine:v3.20", []string{"epss-alpine", "severity-alpine"}},
		{"Ubuntu:24.04", nil},
		{"npm", nil},
		{"Flare:macapp", nil},
	}
	for _, tt := range tests {
		t.Run(tt.ecosystem, func(t *testing.T) {
			if got := SignalShardsFor(tt.ecosystem); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("SignalShardsFor(%q) = %q, want %q", tt.ecosystem, got, tt.want)
			}
		})
	}
}

// TestEachDistroHasExactlyItsTwoSignalShards ties Distros, which
// DistroOfShard reads, to DistroSignalShards, which the signals source opens
// before it writes: a distro in one list and not the other would make the
// source write into a shard it never opened (a nil map) or keep a shard
// that no CVE can reach.
func TestEachDistroHasExactlyItsTwoSignalShards(t *testing.T) {
	var want []string
	for _, d := range Distros {
		if got := DistroOfShard(ShardID(d + ":1")); got != d {
			t.Errorf("DistroOfShard of a %s shard = %q, want %q", d, got, d)
		}
		want = append(want, SignalShard(ShardEPSS, d), SignalShard(ShardSeverity, d))
	}
	slices.Sort(want)
	got := slices.Sorted(slices.Values(DistroSignalShards))
	if !slices.Equal(got, want) {
		t.Errorf("DistroSignalShards = %q, want the epss and severity shard of each of %q: %q", got, Distros, want)
	}
}

func sampleEntries() []Entry {
	mod := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	return []Entry{
		{Op: OpPut, ID: "CVE-2026-0001", Vuln: &Record{
			ID: "CVE-2026-0001", Aliases: []string{"GHSA-xxxx"}, Modified: mod, Kind: KindVuln,
			Summary:  "bad",
			Severity: Severity{Level: SeverityHigh, Vector: "CVSS:3.1/AV:N", Source: "cna"},
			Affected: []Affected{{
				Ecosystem: EcoMacApp, Package: "com.example.app",
				Ranges: []Range{{Type: "SEMVER", Events: []Event{{Introduced: "0"}, {Fixed: "1.2.3"}}}},
				Action: Action{Type: ActionUpdateApp, FixedVersions: []string{"1.2.3"}},
			}},
			ConfidenceHints: []string{"exact"}, Refs: []string{"https://example.com"},
		}},
		{Op: OpPut, ID: "CVE-2026-0002", Signal: &Signal{
			CVE: "CVE-2026-0002", Severity: Severity{Level: SeverityCritical},
			KEV:            &KEVInfo{DateAdded: "2026-11-01", RequiredAction: "patch", Ransomware: true},
			AppleExploited: true, EPSS: 0.5, Percentile: 0.9,
		}},
		{Op: OpDel, ID: "CVE-2026-0003"},
		{Op: OpPut, ID: "chrome", App: &AppGuide{
			ID: "chrome", Name: "Google Chrome", BundleIDs: []string{"com.google.Chrome"},
			UpdateSteps: []string{"Open {name}."}, Casks: []string{"google-chrome"},
		}},
	}
}

func TestCodecRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	in := sampleEntries()
	for _, e := range in {
		if err := w.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte{0x28, 0xb5, 0x2f, 0xfd}) {
		t.Fatalf("missing zstd magic: % x", buf.Bytes()[:4])
	}
	var out []Entry
	err = ReadEntries(&buf, func(e Entry) error { out = append(out, e); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch:\n in=%+v\nout=%+v", in, out)
	}
}

func TestJSONFieldNames(t *testing.T) {
	b, err := json.Marshal(sampleEntries()[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{`"confidence_hints"`, `"fixed_versions"`, `"vuln"`} {
		if !bytes.Contains(b, []byte(k)) {
			t.Errorf("missing %s in %s", k, b)
		}
	}
	b, _ = json.Marshal(sampleEntries()[1])
	for _, k := range []string{`"apple_exploited"`, `"date_added"`, `"required_action"`} {
		if !bytes.Contains(b, []byte(k)) {
			t.Errorf("missing %s in %s", k, b)
		}
	}
}

func sampleManifest() Manifest {
	t0 := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	return Manifest{Version: 1, Generated: t0, Seq: 7, Shards: map[string]ShardInfo{
		"npm": {Seq: 7,
			Snapshot: FileRef{Path: "npm/snap.zst", SHA256: "ab", Size: 10, Seq: 5},
			Deltas:   []DeltaRef{{From: 5, To: 7, Path: "npm/d.zst", SHA256: "cd", Size: 3, Created: t0}}},
	}}
}

func TestManifestSignVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	m := sampleManifest()
	env, err := SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyManifest(env, pub)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(m, got) {
		t.Fatalf("mismatch: %+v vs %+v", m, got)
	}
}

func TestManifestTamper(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	env, err := SignManifest(sampleManifest(), priv)
	if err != nil {
		t.Fatal(err)
	}
	var e struct{ Body, Sig string }
	if err := json.Unmarshal(env, &struct {
		Body *string `json:"body"`
		Sig  *string `json:"sig"`
	}{&e.Body, &e.Sig}); err != nil {
		t.Fatal(err)
	}
	body, err := base64.StdEncoding.DecodeString(e.Body)
	if err != nil {
		t.Fatal(err)
	}
	body[len(body)/2] ^= 0x01
	tampered, _ := json.Marshal(map[string]string{
		"body": base64.StdEncoding.EncodeToString(body), "sig": e.Sig,
	})
	if _, err := VerifyManifest(tampered, pub); err != ErrBadSignature {
		t.Fatalf("tamper: got %v, want ErrBadSignature", err)
	}
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := VerifyManifest(env, other); err != ErrBadSignature {
		t.Fatalf("wrong key: got %v, want ErrBadSignature", err)
	}
}

func TestGenerateKeyFilesRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	priv, pub := filepath.Join(dir, "k.priv"), filepath.Join(dir, "k.pub")
	if err := GenerateKeyFiles(priv, pub); err != nil {
		t.Fatal(err)
	}
	if err := GenerateKeyFiles(priv, pub); err == nil {
		t.Fatal("expected error on second call")
	}
	st, err := os.Stat(priv)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", st.Mode().Perm())
	}
	lp, err := LoadPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	lpub, err := LoadPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if !lp.Public().(ed25519.PublicKey).Equal(lpub) {
		t.Fatal("loaded keys do not match")
	}
	env, _ := SignManifest(sampleManifest(), lp)
	if _, err := VerifyManifest(env, lpub); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyManifestRejects(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	env, err := SignManifest(sampleManifest(), priv)
	if err != nil {
		t.Fatal(err)
	}
	var e struct {
		Body string `json:"body"`
		Sig  string `json:"sig"`
	}
	if err := json.Unmarshal(env, &e); err != nil {
		t.Fatal(err)
	}
	mk := func(body, sig string) []byte {
		b, _ := json.Marshal(map[string]string{"body": body, "sig": sig})
		return b
	}
	sig, _ := base64.StdEncoding.DecodeString(e.Sig)
	flipped := append([]byte(nil), sig...)
	flipped[0] ^= 0x01
	cases := []struct {
		name string
		env  []byte
		pub  ed25519.PublicKey
	}{
		{"tampered sig", mk(e.Body, base64.StdEncoding.EncodeToString(flipped)), pub},
		{"malformed json", []byte(`{"body":`), pub},
		{"not json", []byte(`garbage`), pub},
		{"invalid base64 body", mk("!!!not-base64!!!", e.Sig), pub},
		{"invalid base64 sig", mk(e.Body, "!!!not-base64!!!"), pub},
		{"empty sig", mk(e.Body, ""), pub},
		{"truncated sig", mk(e.Body, base64.StdEncoding.EncodeToString(sig[:32])), pub},
		{"missing keys", []byte(`{}`), pub},
		{"missing sig", []byte(`{"body":"` + e.Body + `"}`), pub},
		{"missing body", []byte(`{"sig":"` + e.Sig + `"}`), pub},
		{"nil public key", env, nil},
		{"short public key", env, pub[:16]},
		{"long public key", env, append(append(ed25519.PublicKey(nil), pub...), 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := VerifyManifest(tc.env, tc.pub); !errors.Is(err, ErrBadSignature) {
				t.Fatalf("got %v, want ErrBadSignature", err)
			}
		})
	}
}

// zstdFrameWithWindow returns an empty zstd frame whose header declares a
// window of 1<<log bytes. The encoder cannot write a window above 512 MiB, so
// the header is built by hand: magic, a frame descriptor with no flags, the
// window descriptor (exponent log-10, mantissa 0), then one last empty raw
// block.
func zstdFrameWithWindow(log int) []byte {
	return []byte{0x28, 0xb5, 0x2f, 0xfd, 0x00, byte(log-10) << 3, 0x01, 0x00, 0x00}
}

// TestReadEntriesRefusesHugeWindow guards the decoder memory limit (pipeline
// ruling 8): a hostile feed must not make the engine allocate a huge window.
func TestReadEntriesRefusesHugeWindow(t *testing.T) {
	cases := []struct {
		name    string
		log     int
		refused bool
	}{
		// Above the 512 MiB ceiling that the library enforces without our option.
		{"1 GiB window", 30, true},
		// Below that ceiling, so only our 64 MiB limit can refuse it.
		{"256 MiB window", 28, true},
		{"32 MiB window", 25, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ReadEntries(bytes.NewReader(zstdFrameWithWindow(c.log)), func(Entry) error { return nil })
			if c.refused && !errors.Is(err, zstd.ErrWindowSizeExceeded) {
				t.Fatalf("err = %v, want zstd.ErrWindowSizeExceeded", err)
			}
			if !c.refused && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
}

func TestAnAppEntryHasTheBytesOfTheContract(t *testing.T) {
	e := Entry{Op: OpPut, ID: "chrome", App: &AppGuide{
		ID: "chrome", Name: "Google Chrome", BundleIDs: []string{"com.google.Chrome"},
		Description:     "A web browser from Google.",
		Updates:         UpdatesSelf,
		UpdateSteps:     []string{"Open {name}.", "Choose {name}, then Check for Updates."},
		RelaunchSteps:   []string{"Quit {name} and open it again."},
		Casks:           []string{"google-chrome"},
		ReleaseNotesURL: "https://chromereleases.googleblog.com/",
		HomepageURL:     "https://www.google.com/chrome/",
	}}
	got, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/app-entry.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != strings.TrimSuffix(string(want), "\n") {
		t.Fatalf("app entry bytes changed:\n got=%s\nwant=%s", got, want)
	}
}

func TestValidCaskTokenAcceptsOnlyTheHomebrewPattern(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"google-chrome", true}, {"firefox@esr", true}, {"intellij-idea-ce", true},
		{"font-fira-code+x", true}, {"a.b_c", true},
		{"", false}, {"-x", false}, {"@x", false}, {"Google-Chrome", false},
		{"a b", false}, {"a;rm -rf ~", false}, {"a/b", false}, {"a$(id)", false},
		{"a\n", false},
	} {
		if got := ValidCaskToken(c.in); got != c.want {
			t.Errorf("ValidCaskToken(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}
