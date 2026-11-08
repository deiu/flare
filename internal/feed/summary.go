package feed

import (
	"strings"
	"unicode"
)

// SummaryRunes is the most runes of text that a record summary keeps, not
// counting the "…" that CutSummary adds.
const SummaryRunes = 200

// summaryEllipsis marks a summary that CutSummary shortened, so that a reader
// knows that the advisory says more.
const summaryEllipsis = "…"

// CutSummary returns the summary of a record from its text. Every converter
// calls it, so that the summaries of all sources end in the same way (ruling
// R428). A text of at most SummaryRunes runes stays whole. A longer text is
// cut at the last white space at or before rune SummaryRunes, because a cut
// inside a word ("Remote code exec") reads like a typo in the app and in an
// agent's answer; the white space before the cut is dropped. A text with no
// white space there (one long word, or a script with no spaces) is cut at
// SummaryRunes runes. A shortened summary ends with "…".
func CutSummary(s string) string {
	r := []rune(s)
	if len(r) <= SummaryRunes {
		return s
	}
	// Index SummaryRunes is the first rune that does not fit: white space
	// there means that the first SummaryRunes runes end with a whole word.
	// Index 0 is left out, because a cut there keeps nothing.
	for i := SummaryRunes; i > 0; i-- {
		if !unicode.IsSpace(r[i]) {
			continue
		}
		if kept := strings.TrimRightFunc(string(r[:i]), unicode.IsSpace); kept != "" {
			return kept + summaryEllipsis
		}
		break
	}
	return string(r[:SummaryRunes]) + summaryEllipsis
}
