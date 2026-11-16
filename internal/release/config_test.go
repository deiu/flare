package release

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigRefusesABadConfig(t *testing.T) {
	good := `{"feed_url":"https://d.example/appcast.xml","public_url":"https://d.example/","bucket":"b","account_id":"a","team_id":"T","minimum_system_version":"15.0","ed_account":"ed25519","ed_public_key":"%KEY%"}`
	key32 := base64.StdEncoding.EncodeToString(make([]byte, 32))
	key31 := base64.StdEncoding.EncodeToString(make([]byte, 31))
	rows := []struct {
		name    string
		content string
		wantErr bool
	}{
		{"a good config with a key", strings.ReplaceAll(good, "%KEY%", key32), false},
		{"a good config with no key yet", strings.ReplaceAll(good, "%KEY%", ""), false},
		{"an http feed URL", strings.ReplaceAll(strings.ReplaceAll(good, "https://d.example/appcast.xml", "http://d.example/appcast.xml"), "%KEY%", ""), true},
		{"an empty bucket", strings.ReplaceAll(strings.ReplaceAll(good, `"bucket":"b"`, `"bucket":""`), "%KEY%", ""), true},
		{"a key of 31 bytes", strings.ReplaceAll(good, "%KEY%", key31), true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(p, []byte(r.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadConfig(p)
			if r.wantErr != errors.Is(err, ErrConfig) || (!r.wantErr && err != nil) {
				t.Fatalf("err = %v, want ErrConfig %v", err, r.wantErr)
			}
		})
	}
}

func TestTheCommittedConfigLoads(t *testing.T) {
	c, err := LoadConfig("../../release/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.URL("Flare.dmg"); got != "https://downloads.flarescan.dev/Flare.dmg" {
		t.Fatalf("URL = %q", got)
	}
}
