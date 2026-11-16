// Package release holds what the release tool knows about a Flare release:
// the config, the record of past releases, the appcast that Sparkle reads, the
// notes and the check of the EdDSA signature (R679).
package release

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// ErrConfig is a release config that cannot be used.
var ErrConfig = errors.New("release config is not valid")

// Config is release/config.json. It holds no secret: the EdDSA public key is
// public, and the private key stays in the login keychain.
type Config struct {
	FeedURL              string `json:"feed_url"`
	PublicURL            string `json:"public_url"`
	Bucket               string `json:"bucket"`
	AccountID            string `json:"account_id"`
	TeamID               string `json:"team_id"`
	MinimumSystemVersion string `json:"minimum_system_version"`
	EdAccount            string `json:"ed_account"`
	EdPublicKey          string `json:"ed_public_key"`
}

// LoadConfig reads and checks a config file. The key may be empty before the
// first release, so a build that needs it checks that itself (R677).
func LoadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("%w: %v", ErrConfig, err)
	}
	for name, raw := range map[string]string{"feed_url": c.FeedURL, "public_url": c.PublicURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return Config{}, fmt.Errorf("%w: %s must be an https URL", ErrConfig, name)
		}
	}
	for name, v := range map[string]string{"bucket": c.Bucket, "team_id": c.TeamID, "account_id": c.AccountID} {
		if v == "" {
			return Config{}, fmt.Errorf("%w: %s is empty", ErrConfig, name)
		}
	}
	if c.EdPublicKey != "" {
		if k, err := base64.StdEncoding.DecodeString(c.EdPublicKey); err != nil || len(k) != 32 {
			return Config{}, fmt.Errorf("%w: ed_public_key is not base64 of 32 bytes", ErrConfig)
		}
	}
	return c, nil
}

// URL is the public address of a key in the bucket.
func (c Config) URL(key string) string {
	return strings.TrimRight(c.PublicURL, "/") + "/" + key
}
