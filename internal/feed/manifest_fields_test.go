package feed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "write the golden files of this package")

// withNewFields is a manifest that uses the three signed fields of the feed
// hosting design.
func withNewFields() Manifest {
	m := sampleManifest()
	m.Expires = time.Date(2026, 11, 10, 10, 0, 0, 0, time.UTC)
	m.NextKey = "su3+2N3j26hpHTEsStCn1RFqsS/0R16JMAbmlFdy/w8="
	m.MovedTo = "https://feed.example.com/v1"
	return m
}

// bodyOf returns the signed body and the signature of an envelope.
func bodyOf(t *testing.T, env []byte) ([]byte, string) {
	t.Helper()
	var e struct{ Body, Sig string }
	if err := json.Unmarshal(env, &e); err != nil {
		t.Fatal(err)
	}
	body, err := base64.StdEncoding.DecodeString(e.Body)
	if err != nil {
		t.Fatal(err)
	}
	return body, e.Sig
}

func TestNewManifestFieldsAreSigned(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	env, err := SignManifest(withNewFields(), priv)
	if err != nil {
		t.Fatal(err)
	}
	body, sig := bodyOf(t, env)
	for _, tc := range []struct{ name, from, to string }{
		{"expires", `"expires":"2026-11-10T10:00:00Z"`, `"expires":"2027-11-10T10:00:00Z"`},
		{"next key", `"next_key":"su3+2N3j26hpHTEsStCn1RFqsS/0R16JMAbmlFdy/w8="`, `"next_key":"b3RoZXI="`},
		{"moved to", `"moved_to":"https://feed.example.com/v1"`, `"moved_to":"https://evil.example.com/v1"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !bytes.Contains(body, []byte(tc.from)) {
				t.Fatalf("field is not in the signed body: %s", body)
			}
			changed := bytes.Replace(body, []byte(tc.from), []byte(tc.to), 1)
			tampered, _ := json.Marshal(map[string]string{
				"body": base64.StdEncoding.EncodeToString(changed), "sig": sig,
			})
			if _, err := VerifyManifest(tampered, pub); !errors.Is(err, ErrBadSignature) {
				t.Fatalf("got %v, want ErrBadSignature", err)
			}
		})
	}
}

func TestManifestWithoutNewFieldsVerifies(t *testing.T) {
	priv, err := LoadPrivateKey("../../testdata/golden/feed/test.key")
	if err != nil {
		t.Fatal(err)
	}
	pub, err := LoadPublicKey("../../testdata/golden/feed/test.key.pub")
	if err != nil {
		t.Fatal(err)
	}
	// A body as an older pipeline wrote it, with none of the new fields.
	old := []byte(`{"version":1,"generated":"2026-11-03T10:00:00Z","seq":3,"shards":{}}`)
	env, _ := json.Marshal(map[string]string{
		"body": base64.StdEncoding.EncodeToString(old),
		"sig":  base64.StdEncoding.EncodeToString(ed25519.Sign(priv, old)),
	})
	m, err := VerifyManifest(env, pub)
	if err != nil {
		t.Fatal(err)
	}
	if m.Seq != 3 || !m.Expires.IsZero() || m.NextKey != "" || m.MovedTo != "" || m.Filters != "" {
		t.Fatalf("old manifest read wrong: %+v", m)
	}
	// An unset field must not be written either, so an old engine and a new
	// one read the same bytes.
	out, err := SignManifest(sampleManifest(), priv)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := bodyOf(t, out)
	for _, name := range []string{"expires", "next_key", "moved_to", "filters"} {
		if bytes.Contains(body, []byte(name)) {
			t.Fatalf("unset field %s is in the body: %s", name, body)
		}
	}
}

// TestTheFilterSetIsSignedInTheManifest checks ruling R521: the filter set
// is in the signed body, so a host cannot change it to make an engine count
// findings as done. TestManifestWithoutNewFieldsVerifies checks that a
// manifest from before the field reads as no set.
func TestTheFilterSetIsSignedInTheManifest(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	m := sampleManifest()
	m.Filters = FilterSet
	env, err := SignManifest(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyManifest(env, pub)
	if err != nil {
		t.Fatal(err)
	}
	if got.Filters != FilterSet {
		t.Errorf("Filters = %q, want %q", got.Filters, FilterSet)
	}
	body, sig := bodyOf(t, env)
	from := []byte(`"filters":"` + FilterSet + `"`)
	if !bytes.Contains(body, from) {
		t.Fatalf("the filter set is not in the signed body: %s", body)
	}
	changed := bytes.Replace(body, from, []byte(`"filters":"0"`), 1)
	tampered, _ := json.Marshal(map[string]string{"body": base64.StdEncoding.EncodeToString(changed), "sig": sig})
	if _, err := VerifyManifest(tampered, pub); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("a changed filter set gave %v, want ErrBadSignature", err)
	}
}

func TestVerifyWithTellsWhichKeySigned(t *testing.T) {
	pub1, _, _ := ed25519.GenerateKey(rand.Reader)
	pub2, priv2, _ := ed25519.GenerateKey(rand.Reader)
	env, err := SignManifest(sampleManifest(), priv2)
	if err != nil {
		t.Fatal(err)
	}
	_, signer, err := VerifyManifestWith(env, []ed25519.PublicKey{pub1, pub2})
	if err != nil {
		t.Fatal(err)
	}
	if !signer.Equal(pub2) {
		t.Fatal("wrong signing key reported")
	}
	for name, keys := range map[string][]ed25519.PublicKey{
		"no key":    nil,
		"wrong key": {pub1},
	} {
		if _, _, err := VerifyManifestWith(env, keys); !errors.Is(err, ErrBadSignature) {
			t.Fatalf("%s: got %v, want ErrBadSignature", name, err)
		}
	}
}

// The golden file is the contract with the engine: the exact bytes of a
// signed manifest that uses the new fields. Ed25519 is deterministic, so the
// bytes are stable. Run with -update to write it.
func TestSignedManifestWithNewFieldsMatchesGoldenBytes(t *testing.T) {
	priv, err := LoadPrivateKey("../../testdata/golden/feed/test.key")
	if err != nil {
		t.Fatal(err)
	}
	env, err := SignManifest(withNewFields(), priv)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "manifest-fields.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(env, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(want), env) {
		t.Fatalf("signed bytes differ from %s", path)
	}
}
