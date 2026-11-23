package match

import (
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/version"
)

// firefoxBundleID is the bundle ID that Firefox and Firefox ESR share. Only
// the update channel tells them apart (engine design, section 8, rule 6).
const firefoxBundleID = "org.mozilla.firefox"

// Resolve gives each app, cask and extension the feed ecosystem and name of
// its product, and moves every component that the feed cannot check to the
// not checked list with the reason (engine design, section 8, rule 5). The
// order of the input is kept in both lists, and the input is not changed.
//
// A cask whose product is also installed as an app is dropped: the app is the
// copy that runs, its version is the one to check, and two components would
// give two findings for one product. Two apps of one product at two paths are
// both kept, because each can have its own version.
//
// An app whose product has an engine (Arc, Zen) also gives the component of
// its browser engine (engineComponent).
//
// A Homebrew formula that a product lists (kind formula) takes the ecosystem
// and name of that product and its version without the Homebrew revision,
// but only when homebrewNames (the normalized names of the packages that the
// Homebrew records list) has no record for the formula: the Homebrew records
// are the better source, and two sources must not give twin findings. Its
// matches are not sure (match.ReasonHomebrewVsUpstream).
//
// Other components already carry their feed ecosystem and name, so only the
// feed coverage check applies to them. A base image is passed on unchanged:
// it is checked against end-of-life data, not records, and has no ecosystem.
func Resolve(products []feed.Product, feedEcos, homebrewNames map[string]bool, comps []inventory.Component) ([]inventory.Component, []inventory.NotChecked) {
	byID := map[string]feed.Product{}
	byBundle := map[string]feed.Product{}
	byCask := map[string]feed.Product{}
	byExtension := map[string]feed.Product{}
	byFormula := map[string]feed.Product{}
	for _, p := range products {
		byID[p.ID] = p
		// The first product wins for a shared key. The mapping allows a shared
		// bundle ID only for products that are not exact, so the pipeline marks
		// their records mapping_not_exact and such a match is never certain.
		for _, b := range p.BundleIDs {
			if _, ok := byBundle[b]; !ok {
				byBundle[b] = p
			}
		}
		for _, c := range p.Casks {
			if _, ok := byCask[c]; !ok {
				byCask[c] = p
			}
		}
		for _, f := range p.Formulas {
			if _, ok := byFormula[strings.ToLower(f)]; !ok && mapping.Ecosystem(p.Kind) != "" {
				byFormula[strings.ToLower(f)] = p
			}
		}
		for _, e := range p.ExtensionIDs {
			if _, ok := byExtension[e]; !ok {
				byExtension[e] = p
			}
		}
	}

	lookup := func(c inventory.Component) (feed.Product, bool) {
		var p feed.Product
		var ok bool
		switch c.Kind {
		case inventory.KindApp:
			bundle := c.SourceID
			if c.App != nil && c.App.BundleID != "" {
				bundle = c.App.BundleID
			}
			if bundle == firefoxBundleID {
				id := "firefox"
				if c.App != nil && c.App.Channel == "esr" {
					id = "firefox-esr"
				}
				p, ok = byID[id]
			} else {
				p, ok = byBundle[bundle]
			}
		case inventory.KindCask:
			p, ok = byCask[c.SourceID]
		case inventory.KindExtension:
			p, ok = byExtension[c.SourceID]
		}
		// A product kind with no Flare ecosystem cannot be looked up in the
		// feed, which is the same as not being in the mapping.
		return p, ok && mapping.Ecosystem(p.Kind) != ""
	}

	// Every product is looked up before any is used, so a cask seen before
	// its app is still dropped.
	type found struct {
		product feed.Product
		ok      bool
	}
	lookups := make([]found, len(comps))
	appProducts := map[string]bool{}
	for i, c := range comps {
		p, ok := lookup(c)
		lookups[i] = found{p, ok}
		if ok && c.Kind == inventory.KindApp {
			appProducts[p.ID] = true
		}
	}

	var out []inventory.Component
	var notChecked []inventory.NotChecked
	for i, c := range comps {
		// The product of an app that ships a browser engine, set below.
		var host *feed.Product
		// A VS Code extension (and its family) is named by the feed and needs no
		// product; only the coverage check below applies to it. A browser
		// extension has no ecosystem until the mapping gives it one.
		hasEcosystem := c.Kind == inventory.KindExtension && c.Ecosystem == "VSCode"
		switch {
		case c.Kind == inventory.KindFormula && c.Ecosystem == "Homebrew":
			// A formula with no product, or with Homebrew records, is checked
			// as it is. It is not "not in the mapping": the Homebrew feed
			// covers it.
			name := strings.ToLower(c.Name)
			if p, ok := byFormula[name]; ok && !homebrewNames[name] {
				c.Ecosystem = mapping.Ecosystem(p.Kind)
				c.Name = p.ID
				c.Version = version.TrimHomebrewRevision(c.Version)
			}
		case !hasEcosystem && (c.Kind == inventory.KindApp || c.Kind == inventory.KindCask || c.Kind == inventory.KindExtension):
			p, ok := lookups[i].product, lookups[i].ok
			if !ok {
				notChecked = append(notChecked, notCheckedOf(c, inventory.ReasonNotInMapping))
				continue
			}
			if c.Kind == inventory.KindCask && appProducts[p.ID] {
				continue
			}
			c.Ecosystem = mapping.Ecosystem(p.Kind)
			c.Name = p.ID
			c.SelfUpdates = c.Kind == inventory.KindCask && p.SelfUpdates
			host = &p
			// A product with an engine whose version is unknown must not look
			// checked through its engine (doubt-means-not-sure).
			if c.Kind == inventory.KindApp && p.Engine != "" && (c.App == nil || c.App.EngineVersion == "") {
				notChecked = append(notChecked, notCheckedOf(c, inventory.ReasonEngineVersionUnknown))
			}
		case c.Kind == inventory.KindBaseImage:
			out = append(out, c)
			continue
		}
		if !feedEcos[c.Ecosystem] {
			reason := inventory.ReasonEcosystemNotInFeed
			if c.Kind == inventory.KindImagePackage {
				reason = inventory.ReasonDistroNotInFeed
			}
			notChecked = append(notChecked, notCheckedOf(c, reason))
			continue
		}
		out = append(out, c)
		if e, ok := engineComponent(c, host, byID); ok {
			out = append(out, e)
		}
	}
	return out, notChecked
}

// engineComponent makes the second component of an app that ships a browser
// engine (Arc and Chromium, Zen and Gecko): the engine as a Chrome or Firefox
// component at the path of the app, so the records of that product apply to
// it. Gecko is Firefox on the release channel; the ESR records have their own
// version line, and an engine version cannot be placed on it. The component
// carries the host's exposure, and HostProduct, which makes every match of it
// not sure (match.ReasonBrowserEngine) and puts its findings in the update of
// the host. An app with no engine version, or whose product has no engine,
// gives none.
func engineComponent(c inventory.Component, host *feed.Product, byID map[string]feed.Product) (inventory.Component, bool) {
	if host == nil || host.Engine == "" || c.Kind != inventory.KindApp || c.App == nil || c.App.EngineVersion == "" {
		return inventory.Component{}, false
	}
	var name, channel string
	switch host.Engine {
	case feed.EngineChromium:
		name = "chrome"
	case feed.EngineGecko:
		name, channel = "firefox", "release"
	}
	p, ok := byID[name]
	if !ok {
		return inventory.Component{}, false
	}
	return inventory.Component{
		Kind:      inventory.KindApp,
		Ecosystem: mapping.Ecosystem(p.Kind),
		Name:      p.ID,
		Version:   c.App.EngineVersion,
		SourceID:  c.SourceID,
		Location:  c.Location,
		App:       &inventory.AppInfo{Channel: channel, HostProduct: host.ID, HostVersion: c.Version},
		Exposure:  c.Exposure,
	}, true
}

// notCheckedOf names the component the way the person knows it: the scanner's
// name, else its raw identity, and the path, else the image it is in.
func notCheckedOf(c inventory.Component, reason string) inventory.NotChecked {
	name := c.Name
	if name == "" {
		name = c.SourceID
	}
	loc := c.Location.Path
	if loc == "" {
		loc = c.Location.ImageRef
	}
	return inventory.NotChecked{Kind: c.Kind, Name: name, Version: c.Version, Location: loc, Reason: reason}
}
