// Package finding decides how severe a finding is and how urgent it is for
// the person, which is the decision that makes Flare notify or stay quiet.
package finding

import (
	"strings"

	"github.com/deiu/flare/internal/feed"
)

// severityRank orders the levels. A level that is not in the table ranks as
// unknown, so a bad value in the feed can never rank above a real level.
var severityRank = map[string]int{
	feed.SeverityUnknown:  0,
	feed.SeverityLow:      1,
	feed.SeverityMedium:   2,
	feed.SeverityHigh:     3,
	feed.SeverityCritical: 4,
}

// rankOf returns the rank of a severity level.
func rankOf(level string) int { return severityRank[level] }

// Severity returns the severity of a record: the highest known level among
// the signals of its CVE IDs, else the level of the record itself (pipeline
// ruling 1). The chosen signal keeps its vector and source so the person can
// see where the level came from.
//
// A malicious package is critical with source "malicious" whatever the feed
// says, because it is treated like KEV (main design 7.4). An OS release lists
// Apple's own IDs as aliases, so it takes every alias and not only CVE IDs
// (engine design 3.3 and main design 7.1).
func Severity(rec feed.Record, sig map[string]feed.Signal) feed.Severity {
	if rec.Kind == feed.KindMalicious {
		return feed.Severity{Level: feed.SeverityCritical, Source: "malicious"}
	}

	ids := make([]string, 0, 1+len(rec.Aliases))
	ids = append(ids, rec.ID)
	for _, a := range rec.Aliases {
		if rec.Kind == feed.KindOSRelease || strings.HasPrefix(a, "CVE-") {
			ids = append(ids, a)
		}
	}

	best := rec.Severity
	bestRank := -1
	for _, id := range ids {
		s, ok := sig[id]
		// A signal with an unknown level says nothing, so it must not replace
		// a level that the record knows.
		if !ok || rankOf(s.Severity.Level) == 0 {
			continue
		}
		// Strictly greater keeps the first signal on a tie, so the result does
		// not depend on map order.
		if r := rankOf(s.Severity.Level); r > bestRank {
			best, bestRank = s.Severity, r
		}
	}
	return best
}
