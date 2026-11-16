package finding

import (
	"strconv"
	"testing"
)

// The title of several alerts has no "Flare" (macOS prints the app name above
// it), no period and no time word that reads like a tab: "now" (the owner's
// words, ruling R703). The body names the top alert, as before.
func TestBannerOfSeveralAlertsSaysNow(t *testing.T) {
	a := Notification{VulnID: "MAL-1", Title: "A malicious package is installed.", Malicious: true}
	b := Notification{VulnID: "CVE-1", Title: "Attackers use a flaw in Foo.", Exploited: true}
	for _, n := range []int{2, 12} {
		in := []Notification{a, b}
		for len(in) < n {
			in = append(in, Notification{VulnID: "CVE-9", Title: "x", Exploited: true})
		}
		want := strconv.Itoa(n) + " problems need action now"
		got := BannerFor(in)
		if got == nil || got.Title != want || got.Count != n || got.Body != a.Title+", and "+strconv.Itoa(n-1)+" more." {
			t.Errorf("%d alerts: banner = %+v, want title %q", n, got, want)
		}
	}
}

func TestOneBannerPerScan(t *testing.T) {
	malicious := Notification{VulnID: "MAL-1", Title: "A malicious package is installed.", Action: "Remove it.", Malicious: true}
	kev := Notification{VulnID: "CVE-2026-1", Title: "Attackers use a flaw in Foo.", Action: "Update Foo.", KEV: true, Exploited: true}
	blind := Notification{VulnID: BlindVulnID, Title: "No scan has finished for 4 days", Action: "Open Flare."}
	// A reminder repeats an alert, so it always has Exploited or Malicious
	// set, as the alert had.
	reminder := Notification{VulnID: "CVE-2026-0", Title: "Attackers still use a flaw in Bar.", Action: "Update.", Reminder: true, Exploited: true}
	malReminder := Notification{VulnID: "MAL-0", Title: "A malicious package is still installed.", Action: "Remove it.", Reminder: true, Malicious: true}

	t.Run("no alert gives no banner", func(t *testing.T) {
		if b := BannerFor(nil); b != nil {
			t.Fatalf("banner = %+v, want nil", b)
		}
	})
	t.Run("one alert gives its title and action", func(t *testing.T) {
		b := BannerFor([]Notification{kev})
		if b == nil || b.Title != kev.Title || b.Body != kev.Action || b.Count != 1 {
			t.Fatalf("banner = %+v", b)
		}
	})
	t.Run("three alerts group under the malicious one", func(t *testing.T) {
		b := BannerFor([]Notification{blind, kev, malicious})
		want := Banner{
			Title: "3 problems need action now",
			Body:  malicious.Title + ", and 2 more.",
			Count: 3,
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
			b := BannerFor(c.in)
			if b == nil || b.Body != c.top+", and 1 more." {
				t.Errorf("%s: banner = %+v, want top %q", c.name, b, c.top)
			}
		}
	})
	t.Run("the input order is kept", func(t *testing.T) {
		in := []Notification{blind, kev}
		BannerFor(in)
		if in[0].VulnID != BlindVulnID {
			t.Fatal("BannerFor sorted its input")
		}
	})
}
