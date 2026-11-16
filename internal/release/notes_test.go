package release

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestNotesAreEscaped(t *testing.T) {
	r := rel("0.1.0", 1, "certA", "keyA")
	r.Notes = []string{"<script>alert(1)</script> & done ]]> end"}
	for name, got := range map[string]string{
		"fragment": NotesFragment(r.Notes),
		"page":     string(NotesPage("0.1.0", r.Notes)),
	} {
		if strings.Contains(got, "<script>") {
			t.Fatalf("%s holds a raw script tag", name)
		}
	}
	ac, err := Appcast(testConfig(), []Release{r})
	if err != nil {
		t.Fatal(err)
	}
	// Only the closing of the one CDATA section may hold "]]>".
	m := regexp.MustCompile(`(?s)<!\[CDATA\[(.*)\]\]></description>`).FindSubmatch(ac)
	if m == nil {
		t.Fatal("no CDATA description")
	}
	if strings.Contains(string(m[1]), "]]>") || strings.Contains(string(m[1]), "<script>") {
		t.Fatalf("the CDATA is not safe: %s", m[1])
	}
}

func TestReadNotesRefusesWhatAPageCannotShow(t *testing.T) {
	rows := []struct {
		name    string
		content string
	}{
		{"an empty file", "\n\n  \n"},
		{"21 lines", strings.Repeat("note\n", 21)},
		{"a line of 301 runes", strings.Repeat("é", 301) + "\n"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "notes.txt")
			if err := os.WriteFile(p, []byte(r.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := ReadNotes(p); !errors.Is(err, ErrNotes) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	p := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(p, []byte("one\n\n two \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ReadNotes(p)
	if err != nil || len(got) != 2 || got[1] != "two" {
		t.Fatalf("got %v, %v", got, err)
	}
}
