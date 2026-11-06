package finding

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// Action types. The first group comes from the pipeline (main design 6.1
// step 5); the engine adds relaunch, remove_package and remove_or_mitigate.
const (
	ActionBrewUpgrade      = "brew_upgrade"
	ActionBumpDependency   = "bump_dependency"
	ActionRemovePackage    = "remove_package"
	ActionUpdateOS         = "update_os"
	ActionUpdateApp        = "update_app"
	ActionRelaunch         = "relaunch"
	ActionRebuildImage     = "rebuild_image"
	ActionRemoveOrMitigate = "remove_or_mitigate"
)

// Action is what the person does to fix a finding. Flare shows the command
// and never runs it (main design 6.1).
type Action struct {
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Command string   `json:"command"`
	Steps   []string `json:"steps"`
}

// buildAction picks the action of a match. A malicious package is removed,
// whatever the feed says. With no usable fix there is nothing to update to.
// Otherwise the pipeline's action stands, except that an app whose update is
// already on disk needs only a relaunch.
func buildAction(m match.Match, fix match.Fix) Action {
	c := m.Component
	name := c.Name
	// The engine of an app is the app to the person: with no fix, they
	// remove or limit Arc, not a "chrome" that is not on the Mac.
	if host := hostProduct(c); host != "" {
		name = host
	}
	// An app is named as the person knows it ("Cursor", "Google Chrome"),
	// not by its mapping ID ("cursor", "chrome"). The engine component of a
	// host browser has the path of the host, so it gets the host's name.
	if c.Kind == inventory.KindApp {
		name = appName(c, name)
	}
	hasFixed := len(m.Affected.Action.FixedVersions) > 0

	typ := m.Affected.Action.Type
	switch {
	case m.Record.Kind == feed.KindMalicious:
		typ = ActionRemovePackage
	case fix.NoFix || !hasFixed:
		typ = ActionRemoveOrMitigate
	case typ == ActionUpdateApp && relaunchFixes(m, fix):
		typ = ActionRelaunch
	}

	// The engine of an app is fixed by updating the app. The fixed version is
	// a Chrome or Firefox version, which the person never sees on the app.
	// Flare cannot know whether the maker has shipped that engine yet,
	// because it never asks the vendor (inventory-stays-on-the-mac), so the
	// action says to check for an update, not that an update fixes it. The
	// type stays update_app, because Group joins the engine findings by it.
	// With no fix, the normal no-fix action stays: an update would not help.
	if host := hostProduct(c); host != "" && typ != ActionRemoveOrMitigate && typ != ActionRemovePackage {
		return Action{
			Type:  ActionUpdateApp,
			Title: "Check " + name + " for an update",
			Steps: []string{"Open " + name + " and look for an update."},
		}
	}

	a := Action{Type: typ, Steps: []string{}}
	switch typ {
	case ActionRemovePackage:
		a.Title = "Remove " + name
		a.Steps = []string{
			"Remove " + name + " from the project.",
			"Change to a safe version if one exists.",
			"Rotate the secrets on this Mac, because install scripts can already have run.",
		}
	case ActionRemoveOrMitigate:
		if hasFixed {
			a.Title = "No fix in your major version: upgrade to a supported major, or remove " + name
		} else {
			a.Title = "No fix exists: remove " + name + " or limit its use"
		}
	case ActionBrewUpgrade:
		pkg := sourceOr(c)
		a.Title = fmt.Sprintf("Upgrade %s to %s", name, fix.Version)
		a.Command = "brew upgrade " + pkg
		if c.Kind == inventory.KindCask {
			a.Command = "brew upgrade --cask " + pkg
		}
	case ActionBumpDependency:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
		a.Command = bumpCommand(c.Ecosystem, name, fix.Version)
		if c.Dep != nil && c.Dep.LockFile != "" {
			a.Steps = []string{"Commit the updated lock file " + c.Dep.LockFile + "."}
		}
	case ActionUpdateOS:
		product := osProduct(name)
		a.Title = osTitle(product, fix.Version)
	case ActionUpdateApp:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
	case ActionRelaunch:
		a.Title = "Relaunch " + name
	case ActionRebuildImage:
		a.Title = "Rebuild " + imageOr(c) + " on a newer tag"
	default:
		a.Title = fmt.Sprintf("Update %s to %s", name, fix.Version)
	}

	// A fix in a higher major is a bigger step than the person may expect,
	// so the title says it. A relaunch has no version to choose.
	if fix.OtherMajor && typ != ActionRelaunch && typ != ActionRemovePackage && typ != ActionRemoveOrMitigate {
		a.Title = fmt.Sprintf("Upgrade to a supported major (%s)", fix.Version)
	}
	return a
}

// hostProduct is the product ID of the app that ships the engine a component
// stands for, or "" for any other component.
func hostProduct(c inventory.Component) string {
	if c.App == nil {
		return ""
	}
	return c.App.HostProduct
}

// appName returns the name of an app as the person knows it: the name of its
// bundle without ".app", which is also the name that things.describe gives
// the thing of the app. A path that is not a bundle gives fallback, so the
// title never holds a folder name that is not the app.
func appName(c inventory.Component, fallback string) string {
	base := filepath.Base(c.Location.Path)
	if !strings.HasSuffix(base, ".app") || base == ".app" {
		return fallback
	}
	return strings.TrimSuffix(base, ".app")
}

// relaunchFixes reports whether a relaunch is enough (ruling R14): the
// running copy decided the match, and the version on disk is already at or
// above the fix. A disk copy that is still below the fix needs an update, and
// a version that cannot be compared is not shown to be fixed.
func relaunchFixes(m match.Match, fix match.Fix) bool {
	c := m.Component
	if c.App == nil || !c.App.UpdatePending || m.Version == c.Version {
		return false
	}
	cmp, err := version.Compare(fixEcosystem(c), c.Version, fix.Version)
	return err == nil && cmp >= 0
}

// sourceOr returns the raw identity the scanner saw (the formula or cask
// name), else the component name.
func sourceOr(c inventory.Component) string {
	if c.SourceID != "" {
		return c.SourceID
	}
	return c.Name
}

// imageOr returns the image reference, else the component name.
func imageOr(c inventory.Component) string {
	if c.Location.ImageRef != "" {
		return c.Location.ImageRef
	}
	return c.Name
}

// bumpCommand returns the command that moves a dependency to a fixed
// version, or "" for an ecosystem with no known command.
func bumpCommand(ecosystem, pkg, fix string) string {
	switch ecosystem {
	case "npm":
		return "npm install " + pkg + "@" + fix
	case "PyPI":
		return "pip install '" + pkg + ">=" + fix + "'"
	case "Go":
		return "go get " + pkg + "@v" + strings.TrimPrefix(fix, "v")
	}
	return ""
}

// osProduct names the product of an OS component the way the person knows it.
func osProduct(name string) string {
	if strings.EqualFold(name, "safari") {
		return "Safari"
	}
	return "macOS"
}

func osTitle(product, fixVersion string) string {
	return fmt.Sprintf("Update %s to %s", product, fixVersion)
}

// groupKey is what makes findings one action: the same step, with the same title, on the same
// thing in the same place.
type groupKey struct{ typ, title, name, location, fix string }

// Group collects findings into actions (main design 7.3): 40 CVEs in one
// image with the same rebuild are one action. A group takes the highest tier
// of its findings. Hidden findings make no group. The order is tier, then
// KEV or a vendor note first (ruling R69), then exposed, then severity, then the highest EPSS, then name.
func Group(fs []Finding) []ActionGroup {
	type agg struct {
		g       ActionGroup
		kev     bool // KEV or a vendor note
		exposed bool
		sev     int
		epss    float64
		name    string
	}
	byKey := map[groupKey]*agg{}
	highest := map[groupKey]Finding{}
	for _, f := range fs {
		if f.Tier == Hidden {
			continue
		}
		k := groupKey{f.Action.Type, f.Action.Title, f.Component.Name, locationOf(f.Component), f.Fix.Version}
		if f.Action.Type == ActionUpdateOS {
			// Each release of one OS component has its own fix, but the person
			// does one update that covers them all: the highest fix. So the
			// fix and the title stay out of the key.
			k.title, k.fix = "", ""
		}
		if host := hostProduct(f.Component); host != "" && f.Action.Type == ActionUpdateApp {
			// The engine of a host browser is fixed by one update of the host
			// (ruling R60), and its title names no version, so each Chrome or
			// Firefox fix would otherwise make its own "Check <App> for an
			// update" group (ruling R66). The host's own findings name an app
			// version in their title, so they stay a group of their own.
			k.name, k.fix = host, ""
		}
		a, ok := byKey[k]
		if !ok {
			a = &agg{g: ActionGroup{Action: f.Action, Tier: f.Tier}, name: k.name}
			byKey[k] = a
		}
		if f.Action.Type == ActionUpdateOS && higherFix(f, highest[k]) {
			highest[k] = f
			a.g.Action.Title = osTitle(osProduct(f.Component.Name), f.Fix.Version)
		}
		a.g.FindingKeys = append(a.g.FindingKeys, f.Key)
		if tierRank[f.Tier] > tierRank[a.g.Tier] {
			a.g.Tier = f.Tier
		}
		a.kev = a.kev || Exploited(FactsOf(f))
		a.exposed = a.exposed || f.Exposed
		a.sev = max(a.sev, rankOf(f.Severity.Level))
		a.epss = max(a.epss, f.EPSS)
	}

	aggs := make([]*agg, 0, len(byKey))
	for _, a := range byKey {
		sort.Strings(a.g.FindingKeys)
		aggs = append(aggs, a)
	}
	sort.Slice(aggs, func(i, j int) bool {
		a, b := aggs[i], aggs[j]
		switch {
		case a.g.Tier != b.g.Tier:
			return tierRank[a.g.Tier] > tierRank[b.g.Tier]
		case a.kev != b.kev:
			return a.kev
		case a.exposed != b.exposed:
			return a.exposed
		case a.sev != b.sev:
			return a.sev > b.sev
		case a.epss != b.epss:
			return a.epss > b.epss
		case a.name != b.name:
			return a.name < b.name
		}
		// The first key is unique to a group, so the order is total.
		return a.g.FindingKeys[0] < b.g.FindingKeys[0]
	})

	out := make([]ActionGroup, len(aggs))
	for i, a := range aggs {
		out[i] = a.g
	}
	return out
}

// higherFix reports whether the fix of f is above the fix of cur. A cur with
// no fix is below any f. Fixes that cannot be compared leave cur in place.
func higherFix(f, cur Finding) bool {
	if cur.Fix.Version == "" {
		return true
	}
	c, err := version.Compare(fixEcosystem(f.Component), f.Fix.Version, cur.Fix.Version)
	return err == nil && c > 0
}
