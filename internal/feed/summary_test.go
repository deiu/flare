package feed

import (
	"strings"
	"testing"
)

// TestCutSummaryEndsAtAWord covers ruling R428: a summary longer than
// SummaryRunes ends at a whole word with "…", and a text with no white space
// in its first SummaryRunes runes is cut at SummaryRunes.
func TestCutSummaryEndsAtAWord(t *testing.T) {
	a200 := strings.Repeat("a", 200)
	words := strings.Repeat("word ", 39) + "wordy" // 200 runes, the last word ends at rune 200
	cases := []struct {
		name, in, want string
	}{
		{"short text stays whole", "A short summary.", "A short summary."},
		{"exactly 200 runes stays whole", a200, a200},
		{"the 201st rune is a space", a200 + " tail", a200 + "…"},
		{"cut at the last space", words + "longer tail", strings.Repeat("word ", 38) + "word…"},
		{"spaces before the cut are dropped", strings.Repeat("b", 190) + "   " + strings.Repeat("c", 20), strings.Repeat("b", 190) + "…"},
		{"a line break counts as a space", strings.Repeat("d", 150) + "\n" + strings.Repeat("e", 100), strings.Repeat("d", 150) + "…"},
		{"no space cuts at 200 runes", strings.Repeat("é", 300), strings.Repeat("é", 200) + "…"},
		{"only leading space cuts at 200 runes", " " + strings.Repeat("f", 300), " " + strings.Repeat("f", 199) + "…"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CutSummary(c.in); got != c.want {
				t.Errorf("CutSummary = %q (%d runes), want %q", got, len([]rune(got)), c.want)
			}
		})
	}
}
