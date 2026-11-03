// Package actions picks the fix action for one affected package.
package actions

import (
	"strings"

	"github.com/deiu/flare/internal/feed"
)

// For returns the action for one affected package. Malicious package records
// (ID prefix MAL-) always give remove_package. Without fixed versions the
// action is remove_or_mitigate. The fixed slice is copied.
func For(ecosystem, pkg, recordID string, fixed []string) feed.Action {
	if strings.HasPrefix(recordID, "MAL-") {
		return feed.Action{Type: feed.ActionRemovePackage}
	}
	if len(fixed) == 0 {
		return feed.Action{Type: feed.ActionRemoveOrMitigate}
	}
	return feed.Action{
		Type:          fixedType(ecosystem, pkg),
		FixedVersions: append([]string(nil), fixed...),
	}
}

// fixedType returns the action type for a package that has a fixed version.
func fixedType(ecosystem, pkg string) string {
	switch ecosystem {
	case feed.EcoMacApp, feed.EcoBrowserExt, feed.EcoRuntime, "VSCode":
		return feed.ActionUpdateApp
	case feed.EcoAppleOS:
		return feed.ActionUpdateOS
	case "Homebrew":
		return feed.ActionBrewUpgrade
	case "Go":
		if pkg == "stdlib" || pkg == "toolchain" {
			return feed.ActionUpdateApp
		}
		return feed.ActionBumpDependency
	}
	// Distro ecosystems read "Name:release", so match the text before the first colon.
	distro, _, _ := strings.Cut(ecosystem, ":")
	switch distro {
	case "Debian", "Ubuntu", "Alpine":
		return feed.ActionRebuildImage
	}
	return feed.ActionBumpDependency
}
