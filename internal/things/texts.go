package things

import (
	"strings"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// Codes that only things use, for a place that Flare could not check in this
// scan. Task 3 sets them on a thing; the sentences are below.
const (
	// NotCheckedScanIncomplete means that Flare could not finish the check of
	// the place in this scan, for example because the feed sync was off or an
	// area failed.
	NotCheckedScanIncomplete = "scan_incomplete"
	// NotCheckedFeedStale means that the vulnerability data for this kind of
	// software is out of date.
	NotCheckedFeedStale = "feed_stale"
)

// Hints that a feed record carries and that the match passes on as reasons.
// match keeps its own copies private, and the pipeline names them in two
// other packages, so the sentences here name them as plain codes.
const (
	hintMappingNotExact    = "mapping_not_exact"
	hintNoVersionRange     = "no_version_range"
	hintPartialRange       = "partial_version_range"
	hintFixedFromDate      = "fixed_version_from_date"
	hintHomebrewConfidence = "homebrew_confidence_"
	hintHomebrewRange      = "homebrew_range_"
)

// sentences holds one plain sentence for each reason code that a scan output
// can hold: the confidence reasons of a match and the reasons of the "not
// checked" list. The words are for the person, so they name no internal term.
// A sentence says what Flare does not know, or why it did not look.
var sentences = map[string]string{
	// Confidence reasons of a match.
	match.ReasonVersionNotComparable: "Flare cannot compare this version with the fixed version. It may or may not be affected.",
	match.ReasonRangeInverted:        "The report gives a range of affected versions that ends before it starts. Flare cannot tell if this version is affected.",
	match.ReasonHomebrewVsUpstream:   "Homebrew may have added the fix to its own build. Flare compares only the version of the original project.",
	match.ReasonVendorBuild:          "Apple builds this tool itself and may have fixed it without changing the version. Flare compares only the version number.",
	match.ReasonCaskVersionMayLag:    "This app updates itself, so Homebrew may show an older version than the one that runs. The app may already have the fix.",
	match.ReasonGoLineIsAFloor:       "The go line of go.mod is the lowest Go version that can build this code. The Go that builds it may be newer and may have the fix.",
	match.ReasonBrowserEngine:        "This app may already have the fix. Flare compares its browser engine version only.",
	hintMappingNotExact:              "Flare is not sure that this report is about this exact software. It has not confirmed the link.",
	hintNoVersionRange:               "The report does not say which versions are affected. Flare cannot tell if this version is.",
	hintPartialRange:                 "The report gives only some of the affected versions. This version may be affected or not.",
	hintFixedFromDate:                "Flare worked out the fixed version from the date of the advisory and the maker's releases. It may be higher than the real one.",

	// Reasons of the "not checked" list.
	inventory.ReasonNotInMapping:           "Flare does not know which vulnerability reports apply to this item, so it did not check it.",
	inventory.ReasonEcosystemNotInFeed:     "Flare has no vulnerability data for this kind of software, so it did not check it.",
	inventory.ReasonDistroNotInFeed:        "Flare could not read the packages of this image, or has no data for its system.",
	inventory.ReasonNoTag:                  "This image has no tag that names one exact version, so Flare cannot tell which version it is.",
	inventory.ReasonUnparsed:               "Flare could not read this item well enough to check it.",
	inventory.ReasonEngineVersionUnknown:   "Flare could not read the version of the browser engine in this app, so it did not check it.",
	inventory.ReasonNotFromRegistry:        "This package does not come from a public package registry, so Flare has no reports for it.",
	inventory.ReasonEOLProductUnknown:      "Flare does not know when support ends for this base image, so it could not check it.",
	inventory.ReasonFormatNotSupported:     "Flare does not read this kind of lock file yet, so it did not check it.",
	inventory.ReasonDockerNotRunning:       "Docker was not running, so Flare did not look at your images. Flare never starts Docker.",
	inventory.ReasonImageTooLarge:          "This image is too large for Flare to read, so it did not check it.",
	inventory.ReasonLinkNotFollowed:        "This item is a link to another place. Flare never follows a link, so it did not check it.",
	inventory.ReasonGoCallCheckFailed:      "Flare could not finish the check of which flawed functions this code calls. The flaws still count.",
	inventory.ReasonGoCallMemoryLimit:      "The check of which flawed functions this code calls needed too much memory. The flaws still count.",
	inventory.ReasonGoModulesNotDownloaded: "The check of which flawed functions this code calls needs its modules on this Mac. Run go mod download in that folder.",
	inventory.ReasonNoCodeFolders:          "You have not chosen any code folders, so Flare did not look at your code.",
	inventory.ReasonFolderNotFound:         "Flare could not find this code folder. Its disk may not be connected, or the folder was moved. Flare keeps its last problems until you remove the folder from Flare's code folders.",
	inventory.ReasonFolderNotReadable:      "Flare has no permission to read this code folder. Give Flare access in System Settings, Privacy & Security, Files and Folders or Full Disk Access, or check the permissions of the folder. Flare keeps its last problems until it can read the folder.",
	inventory.ReasonBrowserDataNotReadable: "Flare has no permission to read the Chrome data folder or the extensions folder of a Chrome profile, so Flare did not check the Chrome extensions there. Give Flare Full Disk Access in System Settings, Privacy & Security, or check the permissions of the folder, then scan again. Flare keeps its last problems until it can read the folder.",
	inventory.ReasonCloudFolderNotWalked:   "This is a cloud folder. Flare does not look inside cloud folders on its own, because that can download files. Add the folders with your code to Flare's code folders to check them.",
	inventory.ReasonLinkedWorktree:         "This is a linked Git worktree. Flare skips worktrees, because a flaw on a branch reaches your main folder only through a merge, and Flare sees it then. Turn on \"Scan Git worktrees\" in the Settings of Flare to check them.",
	inventory.ReasonExcludedFolder:         "You excluded this folder in the Settings of Flare, so Flare did not scan it or anything in it. Remove it from the excluded folders to check it.",
	inventory.ReasonScanBudget:             "The scan ran out of time before it reached this image. The next scan will read it.",
	inventory.ReasonKernelHeaders:          "Kernel headers: a container uses the host's kernel. Flare did not check these packages of the image, because the headers hold no running code.",
	inventory.ReasonImageNotPulled:         "Image not pulled: Flare has no package data for this image. Pull it with docker pull, and the next scan checks it.",
	inventory.ReasonSourceLeftOut:          "Kernel and firmware packages: Flare leaves out their vulnerability data, because a container runs on the host's kernel. Some of these packages are tools that run in a container, such as perf or bpftool. Rebuild the image from a current base image to get their fixes.",

	// Codes that only things use.
	NotCheckedScanIncomplete: "Flare could not finish the check of this place in this scan. Its list may be missing items.",
	NotCheckedFeedStale:      "The vulnerability data for this kind of software is out of date. Flare may miss new flaws.",
}

// prefixSentences holds the sentence of the codes that end in a variable part.
var prefixSentences = map[string]string{
	// The part after the prefix is the Chrome channel, for example extended.
	match.ReasonChromeChannelPrefix: "Flare has no data for this Chrome channel. It compares the version with the stable channel only.",
	// The part after the prefix is what the source said, for example low.
	hintHomebrewConfidence: "Homebrew is not sure about this report. This version may or may not be affected.",
	hintHomebrewRange:      "Homebrew says that the affected versions are not clear. This version may or may not be affected.",
}

// reasonSentences holds the sentence of each thing reason (things design,
// section 3.2). The detail view shows it under the label of the reason.
var reasonSentences = map[string]string{
	ReasonMalicious:    "This software was made to do harm. Remove it now.",
	ReasonExploited:    "Attackers already use this flaw. Update as soon as you can.",
	ReasonReachable:    "This software talks to the network or the internet, so a flaw here can be used from outside. Update soon.",
	ReasonCritical:     "A flaw here is very serious. Update soon.",
	ReasonCriticalDev:  "A critical flaw is in a package that builds or tests the code. It runs on this Mac when you build or test. Update it soon.",
	ReasonMayBeBehind:  "Flare cannot tell if this has the latest security fixes. It may be behind.",
	ReasonOutOfSupport: "The maker no longer gives security fixes for this version. Move to a version that is still supported.",
	ReasonSecurityFix:  "This has a known security flaw. Update when you can.",
	ReasonUnused:       "Not used on this Mac: no container, Compose file or shipped Dockerfile uses this image, so its flaws cannot do harm now. Remove it, or pull a new copy before you use it.",
	ReasonBuildOnly:    "Used only to build: no container runs this image and no shipped stage starts from it, so its flaws can do harm only while you build.",
}

// Texts gives the sentence of each code it knows. A code that it does not
// know is left out, so the caller can tell a missing sentence from an empty
// one.
func Texts(codes []string) map[string]string {
	out := make(map[string]string, len(codes))
	for _, c := range codes {
		if s, ok := sentences[c]; ok {
			out[c] = s
			continue
		}
		if s, ok := reasonSentences[c]; ok {
			out[c] = s
			continue
		}
		for p, s := range prefixSentences {
			if strings.HasPrefix(c, p) {
				out[c] = s
				break
			}
		}
	}
	return out
}
