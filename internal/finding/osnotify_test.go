package finding

import (
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/match"
)

const macGroupID = "update_os:Flare:apple-os:macOS:/sys"

// notifyRelease is a release finding at tier notify, with or without KEV.
func notifyRelease(release, fix, installed string, kev bool) Finding {
	f := osFinding("macOS", release, fix, Notify, kev)
	f.Component.Version = installed
	f.Key = "os_release|Flare:apple-os|macOS|/sys|" + installed + "|" + release
	f.VulnID = release
	f.Facts = Facts{Severity: feed.SeverityHigh, KEV: kev, Confidence: "certain", Class: ClassTool}
	return f
}

func TestTwoKEVReleasesOfOneOSAreOneNotification(t *testing.T) {
	fs := []Finding{
		notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true),
		notifyRelease("SOFA-macOS-15.10", "15.10", "15.5", true),
	}
	got, rec := Notifications(fs, nil, now, false, nil)
	if len(got) != 1 {
		t.Fatalf("want one notification, got %+v", got)
	}
	n := got[0]
	if n.VulnID != macGroupID || n.Title != "Update macOS to 15.10" || len(n.FindingKeys) != 2 {
		t.Errorf("group notification wrong: %+v", n)
	}
	for _, s := range rec {
		if s.VulnID != macGroupID {
			t.Errorf("sent state must be kept under the group ID, got %q", s.VulnID)
		}
	}
}

func TestAnotherKEVReleaseOfAnAlreadyNotifiedOSGroupIsQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)}, nil, now, false, nil)
	fs := []Finding{
		notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true),
		notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true),
	}
	if got, _ := Notifications(fs, sent, now, false, nil); len(got) != 0 {
		t.Errorf("a third release is not more urgent when the group is notify and KEV: %+v", got)
	}
}

func TestAnOSUpdateThatIsStillBehindKeepsTheGroupQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true)}, nil, now, false, nil)
	// The person updated to 15.6, which is still behind 15.7: the keys change
	// with the installed version, the group does not.
	fs := []Finding{notifyRelease("SOFA-macOS-15.7", "15.7", "15.6", true)}
	if got, _ := Notifications(fs, sent, now, false, nil); len(got) != 0 {
		t.Errorf("same group, not more urgent: %+v", got)
	}
}

func TestAnOSGroupNotifiesAgainWhenItBecomesMoreUrgent(t *testing.T) {
	// A release that is not in KEV does not alert (ruling R69); the summary
	// told the person about it.
	sent := rowsOf([]Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", false)}, ChannelSummary, now)
	fs := []Finding{
		notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", false),
		notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true),
	}
	got, _ := Notifications(fs, sent, now, false, nil)
	if len(got) != 1 || got[0].VulnID != macGroupID || !got[0].KEV || len(got[0].FindingKeys) != 2 {
		t.Errorf("a new KEV release must notify once with the whole group: %+v", got)
	}
}

func TestOSNotificationTitleNamesTheHighestFixOfTheWholeGroup(t *testing.T) {
	list := notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", false)
	list.Tier = List
	fs := []Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true), list}
	got, _ := Notifications(fs, nil, now, false, nil)
	if len(got) != 1 || got[0].Title != "Update macOS to 15.7" || got[0].Action != got[0].Title || len(got[0].FindingKeys) != 2 {
		t.Errorf("the title must match the group's fix: %+v", got)
	}
}

func TestTwoOSComponentsAtDifferentPathsNeverShareANotification(t *testing.T) {
	a := notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
	b := notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
	b.Component.Location.Path = "/other/SystemVersion.plist"
	b.Key += "|other"
	got, _ := Notifications([]Finding{a, b}, nil, now, false, nil)
	if len(got) != 2 {
		t.Errorf("want two notifications, got %+v", got)
	}
}

// noFixRelease is a release finding of the same macOS whose record has no
// fixed version, so its action is remove_or_mitigate and not update_os.
func noFixRelease(release string, kev bool) Finding {
	f := notifyRelease(release, "", "15.5", kev)
	f.Fix = match.Fix{NoFix: true}
	f.Facts.NoFix = true
	f.Action = Action{Type: ActionRemoveOrMitigate, Title: "No fix exists: remove macOS or limit its use"}
	return f
}

// TestAnOSReleaseWithNoFixStaysInTheOSGroup checks ruling R31 for a release
// whose action is not update_os: it is still one problem of the same OS, so
// it shares the group's notify-once state and its notification.
func TestAnOSReleaseWithNoFixStaysInTheOSGroup(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)}, nil, now, false, nil)
	fs := []Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true), noFixRelease("SOFA-macOS-15.7", true)}
	if got, _ := Notifications(fs, sent, now, false, nil); len(got) != 0 {
		t.Errorf("a release with no fix of an already notified OS group must stay quiet: %+v", got)
	}

	got, rec := Notifications(fs, nil, now, false, nil)
	if len(got) != 1 || got[0].VulnID != macGroupID || got[0].Title != "Update macOS to 15.6" || len(got[0].FindingKeys) != 2 {
		t.Errorf("want one group notification with both releases and the fix of the one that has it: %+v", got)
	}
	for key, s := range rec {
		if s.VulnID != macGroupID {
			t.Errorf("sent state of %s is under %q, want the group ID", key, s.VulnID)
		}
	}

	// A KEV release with no fix waits for the summary (ruling R69), which
	// builds its item the same way as an alert.
	s, _ := BuildSummary([]Finding{noFixRelease("SOFA-macOS-15.7", true)}, nil, time.Time{}, now)
	only := s.New
	if len(only) != 1 || only[0].VulnID != macGroupID || only[0].Action != "No fix exists: remove macOS or limit its use" {
		t.Errorf("a group with no fix must keep the finding's own action and no update title: %+v", only)
	}
}
