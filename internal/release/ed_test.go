package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

func TestVerifyEdRefusesAChangedFile(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	otherPub, _, _ := ed25519.GenerateKey(nil)
	file := []byte("the whole dmg")
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, file))
	b64 := base64.StdEncoding.EncodeToString
	changed := append([]byte{}, file...)
	changed[0] ^= 1
	rows := []struct {
		name    string
		pub     string
		sig     string
		file    []byte
		wantErr bool
	}{
		{"a good signature", b64(pub), sig, file, false},
		{"one changed byte of the file", b64(pub), sig, changed, true},
		{"a signature of another key", b64(otherPub), sig, file, true},
		{"a key of 31 bytes", b64(pub[:31]), sig, file, true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			err := VerifyEd(r.pub, r.sig, r.file)
			if r.wantErr != errors.Is(err, ErrSignature) || (!r.wantErr && err != nil) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// This ties our encoding to Sparkle's own tool. It skips where the tool is not built.
// Sparkle's package also holds an old DSA sign_update in bin/old_dsa_scripts/,
// which the walk reaches first; only the one directly in a bin/ folder makes
// EdDSA signatures, the same rule as scripts/release-build.sh.
func TestSignUpdateSignaturesVerify(t *testing.T) {
	var tool string
	_ = filepath.WalkDir("../../app/.build/artifacts", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "sign_update" && filepath.Base(filepath.Dir(p)) == "bin" && tool == "" {
			tool = p
		}
		return nil
	})
	if tool == "" {
		t.Skip("sign_update is not under app/.build/artifacts")
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, []byte(base64.StdEncoding.EncodeToString(priv.Seed())), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "f.bin")
	data := []byte("some bytes to sign")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(tool, "--ed-key-file", keyFile, file).CombinedOutput()
	if err != nil {
		t.Fatalf("sign_update: %v\n%s", err, out)
	}
	m := regexp.MustCompile(`sparkle:edSignature="([^"]+)"`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no signature in %s", out)
	}
	if err := VerifyEd(base64.StdEncoding.EncodeToString(pub), string(m[1]), data); err != nil {
		t.Fatal(err)
	}
}
