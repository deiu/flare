package finding

import (
	"fmt"
	"sort"
)

// Banner is the one message a scan shows for all its alerts (ruling R69).
// The person gets one banner, not one per alert.
type Banner struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Count int    `json:"count"`
}

// BannerFor groups the alerts of one scan. It returns nil when there is no
// alert. With one alert the banner is that alert; with more, the title counts
// them and the body names the most urgent one.
func BannerFor(alerts []Notification) *Banner {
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
	if len(ordered) == 1 {
		return &Banner{Title: top.Title, Body: top.Action, Count: 1}
	}
	return &Banner{
		Title: fmt.Sprintf("Flare found %d problems that need action today.", len(ordered)),
		Body:  fmt.Sprintf("%s, and %d more.", top.Title, len(ordered)-1),
		Count: len(ordered),
	}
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
