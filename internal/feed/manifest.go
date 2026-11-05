package feed

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// ErrBadSignature means the manifest signature or envelope is not valid.
var ErrBadSignature = errors.New("feed: bad manifest signature")

// Manifest lists the shards of one published feed.
type Manifest struct {
	Version   int                  `json:"version"`
	Generated time.Time            `json:"generated"`
	Seq       int64                `json:"seq"`
	Shards    map[string]ShardInfo `json:"shards"`
}

// ShardInfo describes one shard.
type ShardInfo struct {
	Seq      int64      `json:"seq"`
	Snapshot FileRef    `json:"snapshot"`
	Deltas   []DeltaRef `json:"deltas,omitempty"`
	// Records is the number of records the shard held at this publish. The
	// next publish compares with it to refuse a large loss (ruling R68). It
	// has no omitempty, and a manifest from before the field reads as 0,
	// which means the count is not known.
	Records int64 `json:"records"`
}

// FileRef points to a published file.
type FileRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Seq    int64  `json:"seq"`
}

// DeltaRef points to a published delta file.
type DeltaRef struct {
	From    int64     `json:"from"`
	To      int64     `json:"to"`
	Path    string    `json:"path"`
	SHA256  string    `json:"sha256"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

type envelope struct {
	Body string `json:"body"`
	Sig  string `json:"sig"`
}

// SignManifest returns the signed envelope for m.
func SignManifest(m Manifest, key ed25519.PrivateKey) ([]byte, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("feed: invalid private key")
	}
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{
		Body: base64.StdEncoding.EncodeToString(body),
		Sig:  base64.StdEncoding.EncodeToString(ed25519.Sign(key, body)),
	})
}

// VerifyManifest checks the envelope signature and returns the manifest.
func VerifyManifest(env []byte, pub ed25519.PublicKey) (Manifest, error) {
	var e envelope
	if err := json.Unmarshal(env, &e); err != nil {
		return Manifest{}, ErrBadSignature
	}
	body, err := base64.StdEncoding.DecodeString(e.Body)
	if err != nil {
		return Manifest{}, ErrBadSignature
	}
	sig, err := base64.StdEncoding.DecodeString(e.Sig)
	if err != nil || len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, body, sig) {
		return Manifest{}, ErrBadSignature
	}
	var m Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return Manifest{}, fmt.Errorf("feed: decode manifest: %w", err)
	}
	return m, nil
}

// GenerateKeyFiles writes a new Ed25519 key pair as base64 text. The private
// file holds the seed with mode 0600. It refuses to overwrite either file.
func GenerateKeyFiles(privPath, pubPath string) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	privFile, err := os.OpenFile(privPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := writeAndClose(privFile, base64.StdEncoding.EncodeToString(priv.Seed())+"\n"); err != nil {
		os.Remove(privPath)
		return err
	}
	pubFile, err := os.OpenFile(pubPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		os.Remove(privPath)
		return err
	}
	if err := writeAndClose(pubFile, base64.StdEncoding.EncodeToString(pub)+"\n"); err != nil {
		os.Remove(privPath)
		os.Remove(pubPath)
		return err
	}
	return nil
}

func writeAndClose(f *os.File, s string) error {
	_, err := f.WriteString(s)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func readKey(path string, size int) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, fmt.Errorf("feed: decode key %s: %w", path, err)
	}
	if len(b) != size {
		return nil, fmt.Errorf("feed: key %s has %d bytes, want %d", path, len(b), size)
	}
	return b, nil
}

// LoadPrivateKey reads a base64 seed file written by GenerateKeyFiles.
func LoadPrivateKey(path string) (ed25519.PrivateKey, error) {
	seed, err := readKey(path, ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// LoadPublicKey reads a base64 public key file.
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	b, err := readKey(path, ed25519.PublicKeySize)
	if err != nil {
		return nil, err
	}
	return ed25519.PublicKey(b), nil
}
