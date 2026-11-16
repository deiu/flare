package release

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The refusals of Add (R679). Each one is a release that Sparkle would not
// accept or that would strand the people who already have the app.
var (
	ErrNotNewer      = errors.New("the release is not newer than the last one")
	ErrTeam          = errors.New("the release is signed by another team")
	ErrBothChanged   = errors.New("the certificate and the EdDSA key both changed")
	ErrVersionReused = errors.New("the version is already released with other bytes")
	// ErrIncomplete is an entry that lacks a field that the rotation guard
	// compares. An empty certificate or key would equal the empty field of
	// another entry and turn the guard of ErrBothChanged off.
	ErrIncomplete = errors.New("the release entry lacks its certificate, key, hash or signature")
)

// Release is one entry of release/releases.json.
type Release struct {
	Version              string    `json:"version"`
	Build                int       `json:"build"`
	Commit               string    `json:"commit"`
	Date                 time.Time `json:"date"`
	Length               int64     `json:"length"`
	SHA256               string    `json:"sha256"`
	EdSignature          string    `json:"ed_signature"`
	EdPublicKey          string    `json:"ed_public_key"`
	CertSHA256           string    `json:"certificate_sha256"`
	CertName             string    `json:"certificate_name"`
	TeamID               string    `json:"team_id"`
	MinimumSystemVersion string    `json:"minimum_system_version"`
	Notes                []string  `json:"notes"`
}

// LoadRecord reads the record, oldest release first.
func LoadRecord(path string) ([]Release, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r []Release
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return r, nil
}

// WriteRecord writes the record through a temp file and a rename, so a crash
// never leaves half a record.
func WriteRecord(path string, r []Release) error {
	if r == nil {
		r = []Release{}
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".releases-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Add returns the record with next at the end, and whether it changed. An
// entry equal to the last one in version, bytes and signature is the same
// release, so a rerun of the release tool is safe. Sparkle accepts an update
// that changes the certificate or the EdDSA key but never both, so a release
// that changes both would be refused by every installed app.
func Add(record []Release, next Release, team string) ([]Release, bool, error) {
	if next.CertSHA256 == "" || next.EdPublicKey == "" || next.SHA256 == "" || next.EdSignature == "" {
		return nil, false, ErrIncomplete
	}
	if next.TeamID != team {
		return nil, false, ErrTeam
	}
	nv, err := parseVersion(next.Version)
	if err != nil {
		return nil, false, err
	}
	if len(record) == 0 {
		return append(append([]Release{}, record...), next), true, nil
	}
	last := record[len(record)-1]
	if last.Version == next.Version && last.SHA256 == next.SHA256 && last.EdSignature == next.EdSignature {
		return record, false, nil
	}
	for _, r := range record {
		if r.Version == next.Version {
			return nil, false, ErrVersionReused
		}
	}
	lv, err := parseVersion(last.Version)
	if err != nil {
		return nil, false, err
	}
	if !versionLess(lv, nv) || next.Build <= last.Build {
		return nil, false, ErrNotNewer
	}
	if next.CertSHA256 != last.CertSHA256 && next.EdPublicKey != last.EdPublicKey {
		return nil, false, ErrBothChanged
	}
	return append(append([]Release{}, record...), next), true, nil
}

func parseVersion(v string) ([3]int, error) {
	var out [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, fmt.Errorf("version %q is not three numbers", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, fmt.Errorf("version %q is not three numbers", v)
		}
		out[i] = n
	}
	return out, nil
}

func versionLess(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
