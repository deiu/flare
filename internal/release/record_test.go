package release

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const team = "9NH9RD9DM5"

func rel(version string, build int, cert, key string) Release {
	return Release{Version: version, Build: build, SHA256: "sha-" + version, EdSignature: "sig-" + version,
		EdPublicKey: key, CertSHA256: cert, TeamID: team,
		Date: time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC), Notes: []string{"a note"}}
}

func TestAddRefusesWhatSparkleWouldNotAccept(t *testing.T) {
	last := rel("0.9.0", 100, "certA", "keyA")
	otherTeam := rel("0.10.0", 101, "certA", "keyA")
	otherTeam.TeamID = "X836BQV3KR"
	sameVersion := last
	sameVersion.SHA256 = "other"
	rows := []struct {
		name    string
		record  []Release
		next    Release
		changed bool
		wantErr error
	}{
		{"the first release has nothing to compare", []Release{}, rel("0.1.0", 1, "certA", "keyA"), true, nil},
		{"a new key with the same certificate", []Release{last}, rel("0.10.0", 101, "certA", "keyB"), true, nil},
		{"a new certificate with the same key", []Release{last}, rel("0.10.0", 101, "certB", "keyA"), true, nil},
		{"both changed", []Release{last}, rel("0.10.0", 101, "certB", "keyB"), false, ErrBothChanged},
		{"another team", []Release{last}, otherTeam, false, ErrTeam},
		{"a lower version", []Release{last}, rel("0.8.0", 101, "certA", "keyA"), false, ErrNotNewer},
		{"a higher version with a lower build", []Release{last}, rel("0.9.1", 99, "certA", "keyA"), false, ErrNotNewer},
		{"0.10.0 is newer than 0.9.0", []Release{last}, rel("0.10.0", 101, "certA", "keyA"), true, nil},
		{"the same release again changes nothing", []Release{last}, last, false, nil},
		{"another release with the same version", []Release{last}, sameVersion, false, ErrVersionReused},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, changed, err := Add(r.record, r.next, team)
			if r.wantErr == nil && err != nil || r.wantErr != nil && !errors.Is(err, r.wantErr) {
				t.Fatalf("err = %v, want %v", err, r.wantErr)
			}
			if changed != r.changed {
				t.Fatalf("changed = %v, want %v", changed, r.changed)
			}
			if changed && !reflect.DeepEqual(got[len(got)-1], r.next) {
				t.Fatal("the new release is not at the end")
			}
			if !changed && err == nil && !reflect.DeepEqual(got, r.record) {
				t.Fatal("an unchanged record was altered")
			}
		})
	}
}

func TestARecordReadsBackAsItWasWritten(t *testing.T) {
	in := []Release{rel("0.1.0", 1, "certA", "keyA"), rel("0.2.0", 2, "certA", "keyA")}
	p := filepath.Join(t.TempDir(), "releases.json")
	if err := WriteRecord(p, in); err != nil {
		t.Fatal(err)
	}
	out, err := LoadRecord(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("got %+v", out)
	}
}

func TestAddRefusesAnEntryWithAnEmptyGuardField(t *testing.T) {
	last := rel("0.9.0", 100, "certA", "keyA")
	rows := map[string]func(*Release){
		"no certificate hash": func(r *Release) { r.CertSHA256 = "" },
		"no public key":       func(r *Release) { r.EdPublicKey = "" },
		"no file hash":        func(r *Release) { r.SHA256 = "" },
		"no signature":        func(r *Release) { r.EdSignature = "" },
	}
	for name, clear := range rows {
		for _, record := range [][]Release{{}, {last}} {
			t.Run(name, func(t *testing.T) {
				next := rel("0.10.0", 101, "certA", "keyA")
				clear(&next)
				if _, changed, err := Add(record, next, team); !errors.Is(err, ErrIncomplete) || changed {
					t.Fatalf("err = %v, changed = %v", err, changed)
				}
			})
		}
	}
}
