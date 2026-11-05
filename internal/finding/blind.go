package finding

import (
	"fmt"
	"time"
)

// blindAfter is how old the feed or the last complete scan may get before
// Flare cannot see (ruling R69). blindConfirm is how long a later scan must
// wait after the first one that saw it: a Mac that was off for days syncs a
// fresh feed at its first scan, and the local pipeline may not have
// published yet, so one scan alone is not proof.
const (
	blindAfter   = 72 * time.Hour
	blindConfirm = 12 * time.Hour
)

// BlindVulnID is the VulnID of the alert. It is not a finding: no key, no
// notified row.
const BlindVulnID = "flare:blind"

// BlindState is what the scans remember about the period in which Flare
// cannot see.
type BlindState struct {
	Since   time.Time
	Alerted bool
}

// Blind decides the alert "Flare cannot see" (ruling R69). Flare is blind
// when the feed, or the last complete scan, is 72 hours old or more. A zero
// feedTime means that no feed is known, so only the scan age decides. The
// first scan that sees it only stores the time; the alert comes from a scan
// at least 12 hours later, once per period. A scan that is not blind clears
// the state, so a later period starts again.
func Blind(feedTime, lastComplete time.Time, st BlindState, now time.Time) (*Notification, BlindState) {
	var feedAge time.Duration
	if !feedTime.IsZero() {
		feedAge = now.Sub(feedTime)
	}
	scanAge := now.Sub(lastComplete)
	if feedAge < blindAfter && scanAge < blindAfter {
		return nil, BlindState{}
	}
	if st.Since.IsZero() {
		st.Since = now
	}
	if st.Alerted || now.Sub(st.Since) < blindConfirm {
		return nil, st
	}
	st.Alerted = true
	title := fmt.Sprintf("Flare has not finished a scan for %d days.", int(scanAge/(24*time.Hour)))
	if feedAge >= scanAge {
		title = fmt.Sprintf("Flare has had no new security data for %d days.", int(feedAge/(24*time.Hour)))
	}
	return &Notification{
		VulnID:      BlindVulnID,
		Title:       title,
		Severity:    "high",
		Action:      "Flare can miss new problems. Open Flare to see why.",
		FindingKeys: []string{},
	}, st
}
