package finding

import (
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// Urgency tiers, from the most to the least urgent (engine design 3.3).
const (
	Notify = "notify"
	Top    = "top"
	List   = "list"
	Hidden = "hidden"
)

// Finding classes. They decide which exposure rule applies.
const (
	ClassTool  = "tool"
	ClassCode  = "code"
	ClassImage = "image"
)

// certain is the only confidence that the data proves. It matches
// match.Certain; the package does not import match so that match can use the
// tiers later without an import cycle.
const certain = "certain"

// Facts is everything the tier depends on. Fields that the data may lack are
// written so that the zero value never raises urgency: GoCalled is a pointer
// because "no call data" must differ from "not called". Marks and the
// notified table store Facts as JSON, so the JSON names are a stored format.
type Facts struct {
	// Severity is a feed severity level.
	Severity  string `json:"severity"`
	KEV       bool   `json:"kev"`
	Malicious bool   `json:"malicious"`
	Exposed   bool   `json:"exposed"`
	// Confidence is "certain" or "not_sure".
	Confidence string `json:"confidence"`
	Class      string `json:"class"`
	// Dev is true for a dependency that the lock file marks as development.
	Dev bool `json:"dev"`
	// GoCalled is nil without call data, and false when the check found that
	// the vulnerable function is not called.
	GoCalled *bool `json:"go_called"`
	EOL      bool  `json:"eol"`
	// VendorExploited is Apple's or Google's note that the flaw may have been
	// exploited. It counts like KEV, because KEV can list the flaw days later.
	VendorExploited bool `json:"vendor_exploited,omitempty"`
	// NoFix is true when the data proves that the finding has no fix. Only
	// the alert path reads it.
	NoFix bool `json:"no_fix,omitempty"`
	// FixUnknown is true when the data cannot tell whether a fix exists
	// (match.Fix.Unknown). The alert path reads it like NoFix (lacksFix).
	FixUnknown bool `json:"fix_unknown,omitempty"`
	// FixLastAffected is true with FixUnknown when the fix is unknown only
	// because the range closes with last_affected: the data then says that
	// the installed version has the flaw (rulings R483 and R485). Tier reads it.
	FixLastAffected bool `json:"fix_last_affected,omitempty"`
	// ImageUnused is true when the data proves that nothing uses the image
	// of an image package: no container, Compose file or shipped Dockerfile
	// names it (DockerUse.Use is build_stage or unused, R556). A use that is
	// not proven leaves it false. Tier and Alerts read it (R558).
	ImageUnused bool `json:"image_unused,omitempty"`
	// CommandLineTools is true for a runtime of the Command Line Tools
	// (Runtime.Manager apple), which today is only their Python. Apple builds
	// it with fixes of its own, and only an update from Apple can change it.
	// Tier reads it (R667).
	CommandLineTools bool `json:"command_line_tools,omitempty"`
	// PullWaits is true when the flaw of an image package waits for a rebuilt
	// image: the tag was pulled after Flare showed the flaw (PullRebuildPending)
	// and no running container meets an attack with it. Tier and Alerts read
	// it (R687).
	PullWaits bool `json:"pull_waits,omitempty"`
}

// lacksFix reports whether the facts give no fix to install, proven or not.
// The alert rule and the "a fix came" news read this and never NoFix alone:
// a row stored before FixUnknown existed says NoFix for a finding that now
// says FixUnknown, and that change is no news (agent dry run, M3).
func lacksFix(f Facts) bool {
	return f.NoFix || f.FixUnknown
}

// Exploited reports whether attackers use the flaw, by KEV or by a vendor note.
func Exploited(f Facts) bool {
	return f.KEV || f.VendorExploited
}

// ClassOf returns the finding class of a component kind.
func ClassOf(k inventory.Kind) string {
	switch k {
	case inventory.KindPackage:
		return ClassCode
	case inventory.KindImagePackage, inventory.KindBaseImage:
		return ClassImage
	default:
		return ClassTool
	}
}

// Tier returns the urgency tier of a finding. A wrong notify is the owner's
// worst error (engine design 1), so the rules run in a fixed order and every
// path that is not proven stops short of notify.
func Tier(f Facts) string {
	t := tierByRules(f)
	// Ruling R558 changes the tier table of the engine design, section 3.3,
	// which the owner approved ("KEV notifies at any severity"), as the
	// owner chose in the Docker group design, section 6, points 5 and 9: an
	// image that nothing uses, and an image package flaw with no fix, are
	// never urgent. They are the list tier at most, with no notification and
	// no daily summary. A hidden result stays hidden, and an unknown fix is
	// not part of the cap (R450, R452 and R485 decide it). The cap comes
	// last so that it holds for every rule above, a malicious package in an
	// unused image too. The NoFix branch skips a malicious package: its
	// record has no fixed version, but that is not a flaw that waits for a
	// fix (the action is to remove the package), and it alerts (R69), so a
	// used image keeps its tier. Facts has no component kind, so the cap
	// reads the class image: the only other kind of that class, a base
	// image, gives end of life findings, which are list before the cap, and
	// has no Docker use, so ImageUnused is never set for it.
	//
	// Ruling R687 changes the same table and the alert rule R69 once more:
	// a flaw that Flare showed before the person pulled the tag is still in
	// that copy, so a new pull is no action and it waits in the list until
	// the image is rebuilt. PullWaits is false for an exploited or malicious
	// flaw of an image that a running container uses, so that it keeps its
	// tier. It never makes a finding hidden.
	if f.Class == ClassImage && (f.ImageUnused || f.PullWaits || f.NoFix && !f.Malicious) && (t == Notify || t == Top) {
		return List
	}
	// Ruling R667 changes the same tier table, by owner decision of
	// 2026-11-12: a flaw of the Command Line Tools Python that Flare is not
	// sure of is the list tier at most. Every CPython match of that copy is
	// not sure (Apple's build carries fixes that the version does not show),
	// and only an update from Apple can close it, which Flare cannot see
	// coming, so near the top it would stay there for good. A malicious
	// record keeps its tier, and so does a flaw that attackers use (KEV or a
	// vendor note, Exploited): it stays near the top (the High tab), as
	// before, so the person still sees it even when the copy may not have it.
	// It never alerts, before or after this cap, because Alerts needs a
	// certain match. A certain match keeps its tier too, which no flaw of
	// this copy gives today (match adds vendor_build to every match). A
	// hidden result stays hidden: the cap only lowers.
	if f.CommandLineTools && f.Confidence != certain && !f.Malicious && !Exploited(f) && (t == Notify || t == Top) {
		return List
	}
	return t
}

// tierByRules is the tier before the caps of R558 and R667.
func tierByRules(f Facts) string {
	// Main design 7.4: a malicious package is treated like KEV, and main
	// design 7.2 keeps a KEV match that is not certain out of the
	// notifications. So a malicious match notifies only when it is certain:
	// a name that the data cannot pin to this package (a version that cannot
	// be compared, a range hint) is shown near the top with its doubt. A
	// certain one notifies whatever its blast radius, because a malicious
	// package does harm when it is installed, not when it is called.
	if f.Malicious {
		if f.Confidence != certain {
			return Top
		}
		return Notify
	}

	// Main design 7.2 and doubt-means-not-sure: a match that is not proven
	// is never at tier notify. Only high or critical is shown near the top,
	// and KEV does not change that. Anything other than "certain" counts as
	// doubt. The engine group of a host browser can still notify, marked not
	// sure, while its findings keep this tier (ruling R66, in Notifications).
	//
	// A doubt whose fix is unknown (an entry with no range, a version that
	// cannot be compared, an inverted range) is listed and not shown near
	// the top, also when it is high or critical: the data says nothing about
	// this version, and the person can only read the advisory. This is
	// ruling R452, a builder ruling that changes the tier table of the
	// engine design, section 3.3, which the owner approved. It waits for the
	// owner's approval (docs/DECISIONS.md, section 4, item 13). It moves such
	// a finding from top to list, never to hidden, so that a doubt is not
	// lost.
	if f.Confidence != certain {
		if f.Severity == feed.SeverityHigh || f.Severity == feed.SeverityCritical {
			// The data says nothing about the installed version when the
			// fix is unknown for another reason. With last_affected it says
			// that the version has the flaw, so the tier stays (ruling R485).
			if f.FixUnknown && !f.FixLastAffected {
				return List
			}
			return Top
		}
		return Hidden
	}

	// Main design 7.2: KEV notifies at any severity. The blast radius never
	// lowers it (engine design 5.2).
	if Exploited(f) {
		return Notify
	}

	// Engine design 3.3 and the EOL finding form (section 6.1, last
	// paragraph): an end-of-life product has no vulnerability, so it is a
	// list entry. It comes before the severity rules so that a product that
	// is only out of support never alarms the owner.
	if f.EOL {
		return List
	}

	// Main design 7.2: low severity is not shown.
	if f.Severity == feed.SeverityLow {
		return Hidden
	}

	// Main design 7.2, engine design 5.2 and 5.4: critical depends on whether
	// the thing can be reached.
	if f.Severity == feed.SeverityCritical {
		switch f.Class {
		case ClassTool:
			// Mac tools are exposed or not (main design 7.2).
			return exposedOr(f.Exposed)
		case ClassCode:
			// Code dependencies are not exposed on the Mac, so only a
			// runtime dependency notifies. A missing dev flag or call result
			// counts as runtime and called, because missing data never lowers
			// urgency (engine design 5.2 and 5.3).
			if f.GoCalled != nil && !*f.GoCalled {
				// The check proved that the code does not call the flawed
				// function, so the flaw cannot run.
				return List
			}
			// Ruling R668 changes the tier table of the engine design,
			// section 3.3, and main design 7.2, which the owner approved,
			// by owner decision of 2026-11-12: a dev dependency was the
			// list tier, and now it is near the top (the High tab). A
			// build or test tool runs on this Mac, so a flaw such as an
			// arbitrary file write can do harm during a build. It is not
			// in the shipped app, so it does not notify; since ruling R789
			// the daily summary announces it as a new High item. The Go branch
			// above comes first, because a flaw that is not called cannot
			// run in a build either; Go modules have no dev flag, so a
			// real scan does not give both.
			if f.Dev {
				return Top
			}
			return Notify
		case ClassImage:
			// Engine design 5.4: an image is exposed only when a container
			// from it runs and publishes a port.
			return exposedOr(f.Exposed)
		}
		// A class that the rules do not know is never proven exposed.
		return Top
	}

	// Main design 7.1 and 7.2: high, medium and unknown are in the list and
	// never notify.
	return List
}

// exposedOr returns Notify for an exposed finding and Top for the others.
func exposedOr(exposed bool) string {
	if exposed {
		return Notify
	}
	return Top
}

// tierRank orders the tiers. A tier that is not in the table ranks below
// hidden.
var tierRank = map[string]int{Hidden: 1, List: 2, Top: 3, Notify: 4}

// MoreUrgent reports whether a finding became more urgent, which is the only
// reason to notify about it a second time (engine design 3.3 and main design
// 7.2): a higher tier, a new KEV entry or vendor note, a higher severity, or a change from
// not exposed to exposed.
func MoreUrgent(old, cur Facts, oldTier, newTier string) bool {
	return tierRank[newTier] > tierRank[oldTier] ||
		(Exploited(cur) && !Exploited(old)) ||
		rankOf(cur.Severity) > rankOf(old.Severity) ||
		(cur.Exposed && !old.Exposed)
}
