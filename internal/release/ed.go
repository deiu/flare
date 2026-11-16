package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
)

// ErrSignature is an EdDSA signature that does not verify.
var ErrSignature = errors.New("the EdDSA signature does not verify")

// VerifyEd checks Sparkle's signature of a whole file: standard base64 of an
// ed25519 signature, against the standard base64 public key. The release tool
// runs it before a signature goes into the record, so a wrong key or a changed
// file never reaches the appcast.
func VerifyEd(publicKey, signature string, file []byte) error {
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return ErrSignature
	}
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrSignature
	}
	if !ed25519.Verify(pub, file, sig) {
		return ErrSignature
	}
	return nil
}
