package upload

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

var (
	// ErrCredentialsMode means group or other may read the credentials file.
	ErrCredentialsMode = errors.New("upload: the credentials file may be read by other users")
	// ErrCredentialsIncomplete means the credentials file lacks a key ID or a
	// secret, or one of them is empty.
	ErrCredentialsIncomplete = errors.New("upload: the credentials file needs access_key_id and secret_access_key lines")
)

// LoadCredentials reads "access_key_id=<id>" and "secret_access_key=<secret>"
// lines. It refuses a file whose mode has any group or other bit, and a file
// that lacks either line. Its errors never hold a value of the file: a line
// that it cannot use is skipped, never quoted, because it may be a secret
// with a typo in its name.
func LoadCredentials(path string) (Credentials, error) {
	f, err := os.Open(path)
	if err != nil {
		return Credentials{}, fmt.Errorf("upload: open the credentials file: %w", err)
	}
	defer f.Close()
	// The mode is read from the open file, so that the file cannot change
	// between the check and the read.
	info, err := f.Stat()
	if err != nil {
		return Credentials{}, fmt.Errorf("upload: stat the credentials file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Credentials{}, ErrCredentialsMode
	}

	var c Credentials
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(name) {
		case "access_key_id":
			c.AccessKeyID = strings.TrimSpace(value)
		case "secret_access_key":
			c.SecretAccessKey = strings.TrimSpace(value)
		}
	}
	if err := sc.Err(); err != nil {
		return Credentials{}, fmt.Errorf("upload: read the credentials file: %w", err)
	}
	if c.AccessKeyID == "" || c.SecretAccessKey == "" {
		return Credentials{}, ErrCredentialsIncomplete
	}
	return c, nil
}
