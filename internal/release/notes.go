package release

import (
	"errors"
	"fmt"
	"html"
	"os"
	"strings"
	"unicode/utf8"
)

// ErrNotes is a notes file that the appcast and the notes page cannot show.
var ErrNotes = errors.New("the release notes are not valid")

const (
	maxNotes     = 20
	maxNoteRunes = 300
)

// ReadNotes reads one note for each line that is not empty. The limits keep
// the update window and the page short enough to read.
func ReadNotes(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var notes []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > maxNoteRunes {
			return nil, fmt.Errorf("%w: a line is over %d characters", ErrNotes, maxNoteRunes)
		}
		notes = append(notes, line)
	}
	if len(notes) == 0 || len(notes) > maxNotes {
		return nil, fmt.Errorf("%w: need 1 to %d notes, got %d", ErrNotes, maxNotes, len(notes))
	}
	return notes, nil
}

// NotesFragment is the notes as an HTML list. Each note is escaped, which also
// keeps "]]>" out of the CDATA section that holds it in the appcast.
func NotesFragment(notes []string) string {
	var b strings.Builder
	b.WriteString("<ul>")
	for _, n := range notes {
		b.WriteString("<li>" + html.EscapeString(n) + "</li>")
	}
	b.WriteString("</ul>")
	return b.String()
}

// NotesPage is the whole page of one release. It loads nothing from outside,
// so the Content-Security-Policy of the downloads host can stay closed (R681).
func NotesPage(version string, notes []string) []byte {
	title := html.EscapeString("Flare " + version)
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + title + `</title>
<style>
:root { color-scheme: light dark; }
body { font: 16px/1.5 system-ui, sans-serif; max-width: 40rem; margin: 2rem auto; padding: 0 1rem; }
a { color: inherit; }
</style>
</head>
<body>
<h1>` + title + `</h1>
` + NotesFragment(notes) + `
<p><a href="https://flarescan.dev/">Back to flarescan.dev</a></p>
</body>
</html>
`)
}
