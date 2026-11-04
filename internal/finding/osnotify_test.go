package finding

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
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
	got, now := Notifications(fs, nil)
	if len(got) != 1 {
		t.Fatalf("want one notification, got %+v", got)
	}
	n := got[0]
	if n.VulnID != macGroupID || n.Title != "Update macOS to 15.10" || len(n.FindingKeys) != 2 {
		t.Errorf("group notification wrong: %+v", n)
	}
	for _, s := range now {
		if s.VulnID != macGroupID {
			t.Errorf("sent state must be kept under the group ID, got %q", s.VulnID)
		}
	}
}

func TestAnotherKEVReleaseOfAnAlreadyNotifiedOSGroupIsQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)}, nil)
	fs := []Finding{
		notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true),
		notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true),
	}
	if got, _ := Notifications(fs, sent); len(got) != 0 {
		t.Errorf("a third release is not more urgent when the group is notify and KEV: %+v", got)
	}
}

func TestAnOSUpdateThatIsStillBehindKeepsTheGroupQuiet(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true)}, nil)
	// The person updated to 15.6, which is still behind 15.7: the keys change
	// with the installed version, the group does not.
	fs := []Finding{notifyRelease("SOFA-macOS-15.7", "15.7", "15.6", true)}
	if got, _ := Notifications(fs, sent); len(got) != 0 {
		t.Errorf("same group, not more urgent: %+v", got)
	}
}

func TestAnOSGroupNotifiesAgainWhenItBecomesMoreUrgent(t *testing.T) {
	_, sent := Notifications([]Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", false)}, nil)
	fs := []Finding{
		notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", false),
		notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", true),
	}
	got, _ := Notifications(fs, sent)
	if len(got) != 1 || got[0].VulnID != macGroupID || !got[0].KEV || len(got[0].FindingKeys) != 2 {
		t.Errorf("a new KEV release must notify once with the whole group: %+v", got)
	}
}

func TestOSNotificationTitleNamesTheHighestFixOfTheWholeGroup(t *testing.T) {
	list := notifyRelease("SOFA-macOS-15.7", "15.7", "15.5", false)
	list.Tier = List
	fs := []Finding{notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true), list}
	got, _ := Notifications(fs, nil)
	if len(got) != 1 || got[0].Title != "Update macOS to 15.7" || got[0].Action != got[0].Title || len(got[0].FindingKeys) != 2 {
		t.Errorf("the title must match the group's fix: %+v", got)
	}
}

func TestTwoOSComponentsAtDifferentPathsNeverShareANotification(t *testing.T) {
	a := notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
	b := notifyRelease("SOFA-macOS-15.6", "15.6", "15.5", true)
	b.Component.Location.Path = "/other/SystemVersion.plist"
	b.Key += "|other"
	got, _ := Notifications([]Finding{a, b}, nil)
	if len(got) != 2 {
		t.Errorf("want two notifications, got %+v", got)
	}
}
