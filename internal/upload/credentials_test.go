package upload

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCreds(t *testing.T, mode os.FileMode, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	// WriteFile is bound by the umask, so the mode is set again.
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCredentialsFileWithAWideModeIsRefused(t *testing.T) {
	const good = "access_key_id=AKIDTEST\nsecret_access_key=test-secret-0123\n"
	cases := []struct {
		name    string
		mode    os.FileMode
		content string
		wantErr error // nil means the file loads
	}{
		{"0600 loads", 0o600, good, nil},
		{"comments, blank lines, spaces and other keys are ignored", 0o600, "# the bucket key\n\n  access_key_id = AKIDTEST \nsecret_access_key=test-secret-0123\nregion=ignored\n", nil},
		{"0400 loads", 0o400, good, nil},
		{"0640 is refused", 0o640, good, ErrCredentialsMode},
		{"0644 is refused", 0o644, good, ErrCredentialsMode},
		{"0604 is refused", 0o604, good, ErrCredentialsMode},
		{"no secret line is refused", 0o600, "access_key_id=AKIDTEST\n", ErrCredentialsIncomplete},
		{"no key ID line is refused", 0o600, "secret_access_key=test-secret-0123\n", ErrCredentialsIncomplete},
		{"an empty value is refused", 0o600, "access_key_id=\nsecret_access_key=test-secret-0123\n", ErrCredentialsIncomplete},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := LoadCredentials(writeCreds(t, tc.mode, tc.content))
			if tc.wantErr == nil {
				if err != nil {
					t.Fatal(err)
				}
				if c.AccessKeyID != "AKIDTEST" || c.SecretAccessKey != "test-secret-0123" {
					t.Fatal("the credentials do not hold the values of the file")
				}
				return
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("want %v, got %v", tc.wantErr, err)
			}
			if c != (Credentials{}) {
				t.Fatal("a refused file returned credentials")
			}
		})
	}
}

func TestCredentialsErrorsNeverHoldAValueOfTheFile(t *testing.T) {
	// The secret sits on a line that LoadCredentials cannot use, so a careless
	// error that quotes the line would leak it.
	p := writeCreds(t, 0o600, "access_key_id=AKIDTEST\nsecret_access_key_typo=test-secret-0123\n")
	_, err := LoadCredentials(p)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, leak := range []string{"AKIDTEST", "test-secret-0123"} {
		if strings.Contains(err.Error(), leak) {
			t.Fatal("the error holds a value of the file")
		}
	}
}
