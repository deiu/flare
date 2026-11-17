package things

import (
	"testing"

	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// TestEveryReasonCodeHasASentence lists every reason code that a scan output
// can hold. When you add an exported Reason constant to internal/match or
// internal/inventory, add it here, or the app shows a bare code.
func TestEveryReasonCodeHasASentence(t *testing.T) {
	codes := []string{
		match.ReasonVersionNotComparable,
		match.ReasonRangeInverted,
		match.ReasonHomebrewVsUpstream,
		match.ReasonVendorBuild,
		match.ReasonCaskVersionMayLag,
		match.ReasonGoLineIsAFloor,
		match.ReasonBrowserEngine,
		match.ReasonChromeChannelPrefix + "extended",
		match.ReasonChromeChannelPrefix + "beta",
		inventory.ReasonNotInMapping,
		inventory.ReasonEcosystemNotInFeed,
		inventory.ReasonDistroNotInFeed,
		inventory.ReasonNoTag,
		inventory.ReasonUnparsed,
		inventory.ReasonEngineVersionUnknown,
		inventory.ReasonNotFromRegistry,
		inventory.ReasonEOLProductUnknown,
		inventory.ReasonFormatNotSupported,
		inventory.ReasonDockerNotRunning,
		inventory.ReasonImageTooLarge,
		inventory.ReasonLinkNotFollowed,
		inventory.ReasonGoCallCheckFailed,
		inventory.ReasonGoCallMemoryLimit,
		inventory.ReasonGoModulesNotDownloaded,
		inventory.ReasonNoCodeFolders,
		inventory.ReasonFolderNotFound,
		inventory.ReasonFolderNotReadable,
		inventory.ReasonBrowserDataNotReadable,
		inventory.ReasonCloudFolderNotWalked,
		inventory.ReasonScanBudget,
		inventory.ReasonKernelHeaders,
		inventory.ReasonSourceLeftOut,
		inventory.ReasonImageNotPulled,
		// Hints that a feed record carries into the reasons of a match.
		"mapping_not_exact",
		"no_version_range",
		"partial_version_range",
		"homebrew_confidence_medium",
		"homebrew_range_unaffected",
		NotCheckedScanIncomplete,
		NotCheckedFeedStale,
		// The reasons of a thing.
		ReasonMalicious,
		ReasonExploited,
		ReasonReachable,
		ReasonCritical,
		ReasonCriticalDev,
		ReasonMayBeBehind,
		ReasonOutOfSupport,
		ReasonSecurityFix,
		ReasonUnused,
		ReasonBuildOnly,
	}
	got := Texts(codes)
	for _, c := range codes {
		if got[c] == "" {
			t.Errorf("reason code %q has no sentence", c)
		}
	}
}

func TestTextsLeavesOutAnUnknownCode(t *testing.T) {
	got := Texts([]string{"no_such_reason", match.ReasonBrowserEngine})
	if _, ok := got["no_such_reason"]; ok {
		t.Error("an unknown code got a sentence")
	}
	if got[match.ReasonBrowserEngine] == "" {
		t.Error("a known code lost its sentence")
	}
}
