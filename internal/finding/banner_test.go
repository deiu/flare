package finding

import "testing"

func TestOneBannerPerScan(t *testing.T) {
	malicious := Notification{VulnID: "MAL-1", Title: "A malicious package is installed.", Action: "Remove it.", Malicious: true}
	kev := Notification{VulnID: "CVE-2026-1", Title: "Attackers use a flaw in Foo.", Action: "Update Foo.", KEV: true, Exploited: true}
	blind := Notification{VulnID: BlindVulnID, Title: "No scan has finished for 4 days", Action: "Open Flare."}
	// A reminder repeats an alert, so it always has Exploited or Malicious
	// set, as the alert had.
	reminder := Notification{VulnID: "CVE-2026-0", Title: "Attackers still use a flaw in Bar.", Action: "Update.", Reminder: true, Exploited: true}
	malReminder := Notification{VulnID: "MAL-0", Title: "A malicious package is still installed.", Action: "Remove it.", Reminder: true, Malicious: true}

	t.Run("no alert gives no banner", func(t *testing.T) {
		if b := BannerFor(nil, nil); b != nil {
			t.Fatalf("banner = %+v, want nil", b)
		}
	})
	t.Run("one alert gives its title and action", func(t *testing.T) {
		b := BannerFor([]Notification{kev}, nil)
		if b == nil || b.Title != kev.Title || b.Body != kev.Action || b.Count != 1 {
			t.Fatalf("banner = %+v", b)
		}
	})
	t.Run("three alerts group under the malicious one", func(t *testing.T) {
		b := BannerFor([]Notification{blind, kev, malicious}, nil)
		want := Banner{
			Title: "3 problems need action now",
			Body:  malicious.Title + ", and 2 more.",
			Count: 3, Threat: true,
		}
		if b == nil || *b != want {
			t.Fatalf("banner = %+v, want %+v", b, want)
		}
	})
	t.Run("the top alert follows the order of threat", func(t *testing.T) {
		// A group's KEV flag comes from all members, so only Exploited
		// may rank an alert.
		kevOnly := Notification{VulnID: "A", Title: "kev flag only", KEV: true}
		second := Notification{VulnID: "CVE-2026-0", Title: "Second exploited.", Exploited: true}
		cases := []struct {
			name string
			in   []Notification
			top  string
		}{
			{"exploited before blind", []Notification{blind, kev}, kev.Title},
			{"blind before reminder", []Notification{reminder, blind}, blind.Title},
			{"a new exploited alert before a malicious reminder", []Notification{malReminder, kev}, kev.Title},
			{"an exploited reminder after a new exploited alert", []Notification{reminder, kev}, kev.Title},
			{"a reminder before a KEV flag alone", []Notification{kevOnly, reminder}, reminder.Title},
			{"ties go by VulnID", []Notification{kev, second}, second.Title},
		}
		for _, c := range cases {
			b := BannerFor(c.in, nil)
			if b == nil || b.Body != c.top+", and 1 more." {
				t.Errorf("%s: banner = %+v, want top %q", c.name, b, c.top)
			}
		}
	})
	t.Run("the input order is kept", func(t *testing.T) {
		in := []Notification{blind, kev}
		BannerFor(in, nil)
		if in[0].VulnID != BlindVulnID {
			t.Fatal("BannerFor sorted its input")
		}
	})
}

// The cards of the tests below: two repo things and the Docker group, whose
// two entries are one card of the Urgent tab.
var testCards = map[string]string{
	"k-api-1": "repo|/code/api", "k-api-2": "repo|/code/api",
	"k-web-1": "repo|/code/web",
	"k-img-a": "docker", "k-img-b": "docker",
}

// The person counts the cards of the Urgent tab, not the flaw IDs, so new
// Urgent alerts of two cards are "2 new urgent items" (spec 2026-11-25,
// Part 2, ruling R788). The title has no "Flare" and no period (R703).
func TestNewUrgentAlertsOfTwoCardsAreCountedByCard(t *testing.T) {
	a := Notification{VulnID: "CVE-2026-1", Title: "Update api deps.", Action: "Run npm update.", FindingKeys: []string{"k-api-1"}}
	b := Notification{VulnID: "CVE-2026-2", Title: "Update api deps again.", Action: "Run npm update.", FindingKeys: []string{"k-api-2"}}
	c := Notification{VulnID: "CVE-2026-3", Title: "Update web deps.", Action: "Run npm update.", FindingKeys: []string{"k-web-1"}}
	// One alert whose flaw is in two things is two cards too.
	both := Notification{VulnID: "CVE-2026-4", Title: "Update both.", Action: "Run npm update.", FindingKeys: []string{"k-api-1", "k-web-1"}}
	cases := []struct {
		name string
		in   []Notification
		want Banner
	}{
		{"three alerts of two things", []Notification{c, b, a}, Banner{Title: "2 new urgent items", Body: a.Title + ", and 1 more.", Count: 2}},
		{"one alert of two things", []Notification{both}, Banner{Title: "2 new urgent items", Body: both.Title + ", and 1 more.", Count: 2}},
	}
	for _, tc := range cases {
		if got := BannerFor(tc.in, testCards); got == nil || *got != tc.want {
			t.Errorf("%s: banner = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestNewUrgentAlertsOfOneCardUseTheWordsOfOneAlert(t *testing.T) {
	a := Notification{VulnID: "CVE-2026-1", Title: "Update api deps.", Action: "Run npm update.", FindingKeys: []string{"k-api-1"}}
	b := Notification{VulnID: "CVE-2026-2", Title: "Update api deps again.", Action: "Run npm audit fix.", FindingKeys: []string{"k-api-2"}}
	want := Banner{Title: a.Title, Body: a.Action, Count: 1}
	if got := BannerFor([]Notification{b, a}, testCards); got == nil || *got != want {
		t.Fatalf("banner = %+v, want %+v", got, want)
	}
}

func TestTwoEntriesOfTheDockerGroupAreOneCard(t *testing.T) {
	a := Notification{VulnID: "CVE-2026-1", Title: "Pull web:1.", Action: "Run docker pull.", FindingKeys: []string{"k-img-a"}}
	b := Notification{VulnID: "CVE-2026-2", Title: "Pull redis:7.", Action: "Run docker pull.", FindingKeys: []string{"k-img-a", "k-img-b"}, Exploited: true}
	want := Banner{Title: b.Title, Body: b.Action, Count: 1, Threat: true}
	if got := BannerFor([]Notification{a, b}, testCards); got == nil || *got != want {
		t.Fatalf("banner = %+v, want %+v", got, want)
	}
}

// A banner that holds a 3-day reminder or the alert "Flare cannot see" keeps
// the owner's words of R703, and its count is the number of alerts, also
// when the alerts are of one card.
func TestABannerWithAReminderKeepsTheOldWords(t *testing.T) {
	news := Notification{VulnID: "CVE-2026-1", Title: "Attackers use a flaw in api.", Action: "Update.", FindingKeys: []string{"k-api-1"}, Exploited: true}
	reminder := Notification{VulnID: "CVE-2026-0", Title: "Attackers still use a flaw in api.", Action: "Update.", FindingKeys: []string{"k-api-2"}, Reminder: true, Exploited: true}
	blind := Notification{VulnID: BlindVulnID, Title: "No scan has finished for 4 days", Action: "Open Flare.", FindingKeys: []string{}}
	cases := []struct {
		name string
		in   []Notification
		want Banner
	}{
		{"a reminder and a new alert of one card", []Notification{reminder, news}, Banner{Title: "2 problems need action now", Body: news.Title + ", and 1 more.", Count: 2, Threat: true}},
		{"the blind alert and a new alert", []Notification{blind, news}, Banner{Title: "2 problems need action now", Body: news.Title + ", and 1 more.", Count: 2, Threat: true}},
		{"a reminder alone", []Notification{reminder}, Banner{Title: reminder.Title, Body: reminder.Action, Count: 1, Threat: true}},
		{"the blind alert alone", []Notification{blind}, Banner{Title: blind.Title, Body: blind.Action, Count: 1}},
	}
	for _, tc := range cases {
		if got := BannerFor(tc.in, testCards); got == nil || *got != tc.want {
			t.Errorf("%s: banner = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// Only a banner with a proven threat plays a sound, and the app cannot tell
// that from the words, so the banner says it (spec Part 2, point 4).
func TestABannerWithAThreatSaysSo(t *testing.T) {
	plain := Notification{VulnID: "CVE-2026-1", Title: "Update api deps.", Action: "Update.", FindingKeys: []string{"k-api-1"}}
	exploited := Notification{VulnID: "CVE-2026-2", Title: "Attackers use a flaw in web.", Action: "Update.", FindingKeys: []string{"k-web-1"}, Exploited: true}
	malicious := Notification{VulnID: "MAL-1", Title: "A malicious package is installed.", Action: "Remove it.", FindingKeys: []string{"k-web-1"}, Malicious: true}
	reminder := Notification{VulnID: "CVE-2026-0", Title: "Attackers still use a flaw in api.", Action: "Update.", FindingKeys: []string{"k-api-2"}, Reminder: true, Exploited: true}
	cases := []struct {
		name string
		in   []Notification
		want bool
	}{
		{"no threat", []Notification{plain}, false},
		{"one exploited alert", []Notification{plain, exploited}, true},
		{"one malicious alert", []Notification{malicious}, true},
		{"a reminder of a threat", []Notification{reminder}, true},
	}
	for _, tc := range cases {
		if got := BannerFor(tc.in, testCards); got == nil || got.Threat != tc.want {
			t.Errorf("%s: banner = %+v, want threat %v", tc.name, got, tc.want)
		}
	}
}
