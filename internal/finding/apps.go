package finding

import (
	"slices"
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// homebrewAltStep is the last step of an app action whose app a Homebrew
// cask installed, when the entry's own steps are the main way to update it
// (R506). It points at the command, which ApplyAppGuides builds in Go.
const homebrewAltStep = "Or, because Homebrew installed {name}, run the command below."

// appStoreSteps are the steps of the update of a copy that the App Store
// installed (R737). They take the place of the entry's steps and of the
// defaults: the App Store updates that copy, and the app's own Check for
// Updates, or a Homebrew cask, is for the direct download.
var appStoreSteps = []string{
	"Open the App Store.",
	"Click Updates in the sidebar.",
	"Find {name} and click Update.",
}

// BuiltInAppDefaults returns the two default entries of app guidance (spec
// 5.3, R504). They are the only app guidance in the engine's code: a feed
// with no apps shard (an older pipeline, or a sync that failed) still gives
// every app update these steps. A test keeps them equal to the defaults of
// mapping/apps.yaml, so both say the same words.
func BuiltInAppDefaults() []feed.AppGuide {
	return []feed.AppGuide{
		{
			ID:   feed.AppDefault,
			Name: "Any app",
			UpdateSteps: []string{
				"Open {name}.",
				"In the menu bar, choose {name}, then Check for Updates. Some apps put it under Help or in Settings.",
				"If {name} came from the App Store, open the App Store and choose Updates instead.",
			},
		},
		{
			ID:          feed.AppDefaultRelaunch,
			Name:        "Any app with a downloaded update",
			UpdateSteps: []string{"Quit {name} and open it again, so the downloaded update is used."},
		},
	}
}

// AppGuides is the app guidance of one scan: the entries of the apps shard
// by bundle ID, the mapped products by ID and the cask tokens installed on
// this Mac. NewAppGuides makes it.
type AppGuides struct {
	byBundle map[string]feed.AppGuide
	products map[string]feed.Product
	update   feed.AppGuide
	relaunch feed.AppGuide
	caskroom map[string]bool
}

// NewAppGuides indexes the entries of the apps shard and the products of the
// mapping. A default entry that the shard lacks comes from
// BuiltInAppDefaults, so an older feed with no shard still has both. caskroom
// holds the cask folder names of this Mac (homebrew.CaskTokens), the only
// tokens that can go into a command (spec 5.4).
func NewAppGuides(entries []feed.AppGuide, products []feed.Product, caskroom map[string]bool) AppGuides {
	g := AppGuides{
		byBundle: map[string]feed.AppGuide{},
		products: make(map[string]feed.Product, len(products)),
		caskroom: caskroom,
	}
	for _, d := range BuiltInAppDefaults() {
		g.setDefault(d)
	}
	for _, e := range entries {
		if e.ID == feed.AppDefault || e.ID == feed.AppDefaultRelaunch {
			g.setDefault(e)
			continue
		}
		// The pipeline refuses a bundle ID in two entries, so the first one
		// wins only for data that did not come from a checked file.
		for _, b := range e.BundleIDs {
			if _, ok := g.byBundle[b]; !ok {
				g.byBundle[b] = e
			}
		}
	}
	for _, p := range products {
		g.products[p.ID] = p
	}
	return g
}

func (g *AppGuides) setDefault(e feed.AppGuide) {
	if e.ID == feed.AppDefault {
		g.update = e
	} else {
		g.relaunch = e
	}
}

// Entry returns the named entry of the app of c. The engine component of a
// host browser (Arc, Zen) has no bundle ID of its own and the product name of
// its engine, so it finds the entry of its host through the bundle IDs that
// the mapping gives the host product (R505). Any other component has no
// entry.
func (g AppGuides) Entry(c inventory.Component) (feed.AppGuide, bool) {
	if c.App == nil {
		return feed.AppGuide{}, false
	}
	if host := c.App.HostProduct; host != "" {
		for _, b := range g.products[host].BundleIDs {
			if e, ok := g.byBundle[b]; ok {
				return e, true
			}
		}
		return feed.AppGuide{}, false
	}
	if c.Kind != inventory.KindApp || c.App.BundleID == "" {
		return feed.AppGuide{}, false
	}
	e, ok := g.byBundle[c.App.BundleID]
	return e, ok
}

// ApplyAppGuides gives each app update its steps from the apps shard, and the
// Homebrew command when a cask of the app is installed (spec 5.3 and 5.4). It
// is a pass over the built findings, not a part of buildAction, so Build
// keeps its signature and every reader of Finding.Action sees the result
// (R511). Only the steps and the command of update_app and relaunch change:
// with no fix or an unknown fix an update would not help, or Flare cannot
// name one (R514). A copy that the App Store installed gets the App Store
// steps and no command (R737). Finding.App is set on every finding of an app
// with an entry, whatever its action. The type and
// the title stay, because Group joins actions by type and the title names
// the version.
func ApplyAppGuides(fs []Finding, g AppGuides) {
	for i := range fs {
		f := &fs[i]
		c := f.Component
		host := hostProduct(c)
		if c.Kind != inventory.KindApp && host == "" {
			continue
		}
		entry, named := g.Entry(c)
		// The entry describes the app, so every finding of the app carries
		// it, also one whose action stays as it is (R514): the thing reads
		// its description and links from it.
		f.App = nil
		if named {
			e := entry
			f.App = &e
		}
		if f.Action.Type != ActionUpdateApp && f.Action.Type != ActionRelaunch {
			continue
		}
		// In a default step {name} is the app's own name, the one the title
		// uses; in a named entry it is the entry's name (R504).
		fill := entry.Name
		if !named {
			fallback := c.Name
			if host != "" {
				fallback = host
			}
			fill = appName(c, fallback)
		}

		var steps []string
		command := ""
		if f.Action.Type == ActionRelaunch {
			// The update is already on disk, so no command applies (R506).
			steps = g.relaunch.UpdateSteps
			if named && len(entry.RelaunchSteps) > 0 {
				steps = entry.RelaunchSteps
			}
		} else if c.App != nil && c.App.AppStore {
			// The cask installs its own copy, not this one, so an App
			// Store copy gets no brew command (R737).
			steps = appStoreSteps
		} else {
			steps = g.update.UpdateSteps
			if named {
				steps = entry.UpdateSteps
			}
			product := c.Name
			if host != "" {
				product = host
			}
			if token := g.installedCask(g.products[product].Casks, entry.Casks); token != "" {
				command = "brew upgrade --cask " + token
				// With homebrew_only the command is the main way, and the
				// entry's steps already say to run it (R506).
				if !named || entry.Updates != feed.UpdatesHomebrewOnly {
					// The full slice expression makes append copy, so
					// the step never lands in the entry's own slice, which
					// every finding of the app shares.
					steps = append(steps[:len(steps):len(steps)], homebrewAltStep)
				}
			}
		}
		filled := make([]string, len(steps))
		for j, s := range steps {
			filled[j] = strings.ReplaceAll(s, feed.AppNamePlaceholder, fill)
		}
		f.Action.Steps = filled
		f.Action.Command = command
	}
}

// installedCask returns the first cask of the app that is a safe word and the
// name of a folder in a Caskroom on this Mac (R506). Commands are never data
// (spec 5.4): the shard only names tokens, and the pattern and the folder
// decide whether one is used.
//
// The casks of the app are those that both the mapped product and the entry
// name, in the product's order; when only one of them names casks, its list
// (fix round 1 of the Task 6 review). Either list alone can name another
// app: the entry firefox covers Firefox and Firefox ESR (R503), and the
// product intellij-idea covers Ultimate and Community Edition. The product
// comes first because it is the narrower one for Firefox; the intersection,
// not an order, is what keeps an ESR copy installed by hand from getting the
// command of a firefox cask. The engine component of a host browser passes
// only its host's casks, so Arc never gets the command of the Chrome cask
// (R505).
func (g AppGuides) installedCask(product, entry []string) string {
	casks := product
	switch {
	case len(product) == 0:
		casks = entry
	case len(entry) > 0:
		casks = slices.DeleteFunc(slices.Clone(product), func(t string) bool { return !slices.Contains(entry, t) })
	}
	for _, t := range casks {
		if feed.ValidCaskToken(t) && g.caskroom[t] {
			return t
		}
	}
	return ""
}
