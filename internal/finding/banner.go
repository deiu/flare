package finding

import (
	"fmt"
	"slices"
	"sort"
)

// Banner is the one message a scan shows for all its alerts (ruling R69).
// The person gets one banner, not one per alert.
type Banner struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Count int    `json:"count"`
	// Threat is true when an alert of the banner is of a proven threat
	// (malicious or exploited), a reminder of one too. Only such a banner
	// plays a sound, and the app cannot tell it from the words (ruling
	// R788). It is left out of the JSON when false.
	Threat bool `json:"threat,omitempty"`
}

// BannerFor groups the alerts of one scan. It returns nil when there is no
// alert. cardOf maps a finding key to the ID of its card in the Urgent tab:
// the thing ID, and the group ID for an entry of the Docker group. When
// every alert is new, the banner counts cards, because the person counts
// cards and not flaw IDs (ruling R788): one card gives the words of the most
// urgent alert, more give "<N> new urgent items". A banner that holds a
// reminder or the alert "Flare cannot see" keeps the owner's words of R703
// and counts alerts.
func BannerFor(alerts []Notification, cardOf map[string]string) *Banner {
	if len(alerts) == 0 {
		return nil
	}
	ordered := append([]Notification(nil), alerts...)
	sort.SliceStable(ordered, func(i, j int) bool {
		ri, rj := alertRank(ordered[i]), alertRank(ordered[j])
		if ri != rj {
			return ri < rj
		}
		return ordered[i].VulnID < ordered[j].VulnID
	})
	top := ordered[0]
	threat := slices.ContainsFunc(ordered, func(n Notification) bool { return n.Malicious || n.Exploited })
	if allNew(ordered) {
		n := countCards(ordered, cardOf)
		if n == 1 {
			return &Banner{Title: top.Title, Body: top.Action, Count: 1, Threat: threat}
		}
		return &Banner{
			Title:  fmt.Sprintf("%d new urgent items", n),
			Body:   fmt.Sprintf("%s, and %d more.", top.Title, n-1),
			Count:  n,
			Threat: threat,
		}
	}
	if len(ordered) == 1 {
		return &Banner{Title: top.Title, Body: top.Action, Count: 1, Threat: threat}
	}
	return &Banner{
		Title:  fmt.Sprintf("%d problems need action now", len(ordered)),
		Body:   fmt.Sprintf("%s, and %d more.", top.Title, len(ordered)-1),
		Count:  len(ordered),
		Threat: threat,
	}
}

// allNew reports whether every alert tells a new finding: no 3-day reminder
// and no alert "Flare cannot see".
func allNew(alerts []Notification) bool {
	for _, n := range alerts {
		if n.Reminder || n.VulnID == BlindVulnID {
			return false
		}
	}
	return true
}

// countCards counts the cards that the alerts name. An alert counts each
// card of its keys that cardOf knows; an alert with no known key counts as
// a card of its own, so that a missing map never hides an alert from the
// count.
func countCards(alerts []Notification, cardOf map[string]string) int {
	cards := map[string]bool{}
	own := 0
	for _, n := range alerts {
		found := false
		for _, k := range n.FindingKeys {
			if id, ok := cardOf[k]; ok {
				cards[id] = true
				found = true
			}
		}
		if !found {
			own++
		}
	}
	return len(cards) + own
}

// alertRank orders alerts by threat: a malicious package, then a flaw that
// attackers use, then "Flare cannot see", then a reminder. A reminder is read
// first, because it repeats an alert and so has Malicious or Exploited set
// too, and news must come before what the person was told already. It reads
// Exploited and never KEV, because the KEV flag of a group comes from all its
// members while Exploited comes from the due findings only (ruling R59).
func alertRank(n Notification) int {
	switch {
	case n.Reminder:
		return 3
	case n.Malicious:
		return 0
	case n.Exploited:
		return 1
	case n.VulnID == BlindVulnID:
		return 2
	}
	return 4
}
