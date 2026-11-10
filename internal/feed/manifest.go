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

	// The next four fields are inside the signed body, never in the
	// envelope, so a host or a proxy cannot change them (feed hosting spec
	// 5.1 to 5.3, ruling R521). A manifest from before them reads as the zero
	// values, which mean: no expiry, no key change, no move and no filter
	// set. An engine of an older build ignores a field that it does not know,
	// because json.Unmarshal skips unknown fields and the signature covers
	// the body bytes, not the fields that a reader decodes.

	// Expires is the time after which the engine treats the feed as expired.
	Expires time.Time `json:"expires,omitzero"`
	// NextKey is a base64 Ed25519 public key that the engine stores so the
	// signing key can change without a new app build.
	NextKey string `json:"next_key,omitempty"`
	// MovedTo is the absolute base URL where the feed now lives.
	MovedTo string `json:"moved_to,omitempty"`
	// Filters is the FilterSet of the pipeline that published the feed. An
	// engine compares it with the stamp of its stored things, so that the
	// findings that a new filter removes do not count as done (ruling R521).
	Filters string `json:"filters,omitempty"`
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
	m, _, err := VerifyManifestWith(env, []ed25519.PublicKey{pub})
	return m, err
}

// VerifyManifestWith checks the envelope against each key in order and
// returns the manifest and the key that signed it, so the caller can tell a
// feed signed by a built-in key from one signed by a key that the feed
// announced. It returns ErrBadSignature when no key verifies, and when the
// list is empty.
func VerifyManifestWith(env []byte, keys []ed25519.PublicKey) (Manifest, ed25519.PublicKey, error) {
	var e envelope
	if err := json.Unmarshal(env, &e); err != nil {
		return Manifest{}, nil, ErrBadSignature
	}
	body, err := base64.StdEncoding.DecodeString(e.Body)
	if err != nil {
		return Manifest{}, nil, ErrBadSignature
	}
	sig, err := base64.StdEncoding.DecodeString(e.Sig)
	if err != nil {
		return Manifest{}, nil, ErrBadSignature
	}
	for _, pub := range keys {
		// ed25519.Verify panics on a key of the wrong size, so skip it.
		if len(pub) != ed25519.PublicKeySize || !ed25519.Verify(pub, body, sig) {
			continue
		}
		var m Manifest
		if err := json.Unmarshal(body, &m); err != nil {
			return Manifest{}, nil, fmt.Errorf("feed: decode manifest: %w", err)
		}
		return m, pub, nil
	}
	return Manifest{}, nil, ErrBadSignature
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
