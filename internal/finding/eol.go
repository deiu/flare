package finding

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// EOLLookup returns the end-of-life cycles of one product, as db.EOL does.
type EOLLookup func(product string) ([]feed.EOLCycle, error)

// runtimeProduct returns the endoflife.date product and the ecosystem to
// compare versions in for a runtime component, or "" when the component is
// not a runtime that has end-of-life data. The Go standard library follows
// the Go release line (ruling R9).
func runtimeProduct(c inventory.Component) (product, compareEco string) {
	if c.Kind != inventory.KindRuntime {
		return "", ""
	}
	switch {
	case c.Ecosystem == feed.EcoRuntime && c.Name == "node":
		return "nodejs", feed.EcoRuntime
	case c.Ecosystem == feed.EcoRuntime && c.Name == "python":
		return "python", feed.EcoRuntime
	case c.Ecosystem == "Go" && c.Name == "stdlib":
		return "go", "Go:stdlib"
	}
	return "", ""
}

// cycleOf returns the release line of a runtime version as the end-of-life
// data names it: node cycles are one number ("16"), python and Go cycles are
// two ("3.9", "1.21"). A version that has no line returns an error.
func cycleOf(product, compareEco, v string) (string, error) {
	major, err := version.Major(compareEco, v)
	if err != nil {
		return "", err
	}
	// Node cycles are the first number, except the old 0.x lines, whose cycle
	// is "0.10" or "0.12": cutting them to "0" would name no cycle.
	if first, _, _ := strings.Cut(major, "."); product == "nodejs" && first != "0" {
		major = first
	}
	return major, nil
}

// BuildEOL makes the end-of-life findings of the runtimes and of the
// Dockerfile base images (engine design 3.3 and 6.1, last paragraph; main
// design 6.1, Dockerfiles): a runtime or base image whose release line is
// marked eol in the feed data. The finding is certain, because the feed
// states the end of life and no version range is involved; a not_sure one
// would be hidden by Tier. The tier is list: an end-of-life runtime is
// advice, never an alarm. The fix
// of a runtime is the latest release of the highest supported line; the fix
// of a base image is the tag of the highest supported cycle with the same
// flavour (node:16-alpine gives node:22-alpine). The result is sorted by key.
func BuildEOL(comps []inventory.Component, lookup EOLLookup, now time.Time) ([]Finding, error) {
	cache := map[string][]feed.EOLCycle{}
	var out []Finding
	for _, c := range comps {
		var product, eco, cycle string
		if c.Kind == inventory.KindBaseImage {
			// The Dockerfile scan names the product and cycle of a base
			// image from its tag; a tag it could not read is already on
			// the not checked list and has no BaseImage. Cycles of every
			// base image product are dotted numbers ("12", "22.04").
			if c.BaseImage == nil {
				continue
			}
			product, eco, cycle = c.BaseImage.Product, feed.EcoRuntime, c.BaseImage.Cycle
		} else {
			product, eco = runtimeProduct(c)
			if product == "" {
				continue
			}
			var err error
			cycle, err = cycleOf(product, eco, c.Version)
			if err != nil {
				// A version with no release line cannot be shown to be out
				// of support; the runtime scan already lists folders whose
				// name is not a version as not checked.
				continue
			}
		}
		cycles, ok := cache[product]
		if !ok {
			var err error
			if cycles, err = lookup(product); err != nil {
				return nil, fmt.Errorf("end of life data for %s: %w", product, err)
			}
			cache[product] = cycles
		}
		var hit *feed.EOLCycle
		for i := range cycles {
			if cycles[i].Cycle == cycle && cycles[i].EOL {
				hit = &cycles[i]
			}
		}
		if hit == nil {
			continue
		}
		out = append(out, eolFinding(c, product, *hit, latestSupported(cycles, eco), now))
	}

	// Places counts the findings of the same version and cycle, as Build does.
	places := map[string]int{}
	placeKey := func(f Finding) string {
		return f.Component.Ecosystem + "|" + f.Component.Name + "|" + f.Component.Version + "|" + f.VulnID
	}
	for _, f := range out {
		places[placeKey(f)]++
	}
	for i := range out {
		out[i].Blast.Places = places[placeKey(out[i])]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// latestSupported returns the highest cycle that is not end of life, or nil.
// A cycle that cannot be compared is skipped.
func latestSupported(cycles []feed.EOLCycle, eco string) *feed.EOLCycle {
	var best *feed.EOLCycle
	for i := range cycles {
		c := &cycles[i]
		if c.EOL || c.Latest == "" {
			continue
		}
		if best == nil {
			best = c
			continue
		}
		if cmp, err := version.Compare(eco, c.Cycle, best.Cycle); err == nil && cmp > 0 {
			best = c
		}
	}
	return best
}

func eolFinding(c inventory.Component, product string, hit feed.EOLCycle, latest *feed.EOLCycle, now time.Time) Finding {
	id := EOLID(product, hit.Cycle)
	summary := fmt.Sprintf("%s %s is out of support", product, hit.Cycle)
	if hit.EOLDate != "" {
		summary += " since " + hit.EOLDate
	}
	fix := match.Fix{NoFix: true}
	action := Action{Type: ActionUpdateApp, Title: "Move to a supported " + product, Steps: []string{}}
	switch {
	case c.Kind == inventory.KindBaseImage:
		fix, action = rebuildAction(c, latest)
	case latest != nil:
		fix = match.Fix{Version: latest.Latest, OtherMajor: true}
		action.Title = fmt.Sprintf("Update %s to %s", c.Name, latest.Latest)
		// The Command Line Tools Python and a module cache toolchain are not
		// updated as runtimes, and their flaws already say how to fix them,
		// so the end of life says the same and Group makes one action.
		if ra, ok := runtimeAction(c, ActionUpdateApp, fix); ok {
			action = ra
		}
	}
	f := Finding{
		Key:           Key(c, KindEOL, id),
		Component:     c,
		Kind:          KindEOL,
		VulnID:        id,
		RecordID:      id,
		Aliases:       []string{},
		Summary:       summary,
		Severity:      feed.Severity{Level: feed.SeverityUnknown, Source: "endoflife.date"},
		Exposed:       c.Exposure.Exposed,
		ExposedReason: c.Exposure.Reason,
		Confidence:    match.Certain,
		Reasons:       []string{},
		Ranges:        []feed.Range{},
		Fix:           fix,
		Action:        action,
		Proof:         []string{},
		FirstSeen:     now,
		Blast:         Blast{Chain: []string{}},
	}
	// The facts come from FactsOf, as in Build, so a mark of the stored
	// finding stores the same facts that the next scan compares with. The
	// exposure is one of them: an end-of-life finding that becomes exposed
	// comes back from a mark like any other finding (engine design 6.3).
	f.Facts = FactsOf(f)
	f.Tier = Tier(f.Facts)
	return f
}

// rebuildAction is the fix of an end-of-life base image: rebuild on the tag
// of the highest supported cycle, with the flavour of the old tag, so that an
// alpine image stays alpine. The fix version is that tag. The Dockerfile is
// named, because the person edits its FROM line; Flare never edits it. The
// image is named as the Dockerfile writes it (SourceID, such as
// docker.io/library/node:16-alpine), so the step matches the line to change.
//
// The new reference changes the part that names the cycle (ruling R437,
// BaseImageInfo.CycleIn): the start of the tag (node:16 gives node:22), the
// Debian release in a distroless image name, whose tag stays
// (static-debian11:nonroot gives static-debian12:nonroot), or the release
// name at the end of the tag (postgres:16-bookworm gives postgres:16-trixie).
// The fix version is the part that changed: the new tag, or the new
// reference of a distroless image, whose tag does not change.
func rebuildAction(c inventory.Component, latest *feed.EOLCycle) (match.Fix, Action) {
	from := c.SourceID
	repo, ok := strings.CutSuffix(from, ":"+c.Version)
	if from == "" || !ok {
		from, repo = c.Name+":"+c.Version, c.Name
	}
	// A FROM line with no tag has no colon, and the steps quote that line.
	if c.Version == "" {
		from = repo
	}
	if latest == nil {
		return match.Fix{NoFix: true}, Action{
			Type: ActionRebuildImage, Title: "Move " + from + " to a supported base image", Steps: []string{},
		}
	}
	to, fix, ok := rebuiltRef(c, repo, latest.Cycle)
	if !ok {
		// The newest release has no name in the table, so any tag would be a
		// guess that may not exist. The action names the release and lets the
		// person pick the tag; the cycle is the fix.
		release := distroName(c.BaseImage.Product) + " " + latest.Cycle
		return match.Fix{Version: latest.Cycle, OtherMajor: true}, Action{
			Type:  ActionRebuildImage,
			Title: fmt.Sprintf("Rebuild %s on %s", from, release),
			Steps: []string{
				fmt.Sprintf("Change FROM %s in %s to a tag of the same image that is built on %s.", from, c.Location.Path, release),
				"Rebuild the image and test it: a new base image can change system libraries.",
			},
		}
	}
	return match.Fix{Version: fix, OtherMajor: true}, Action{
		Type:  ActionRebuildImage,
		Title: fmt.Sprintf("Rebuild on %s", to),
		Steps: []string{
			fmt.Sprintf("Change FROM %s to FROM %s in %s.", from, to, c.Location.Path),
			"Rebuild the image and test it: a new base image can change system libraries.",
		},
	}
}

// rebuiltRef returns the reference of a base image on cycle, and the part of
// it that changed, from repo, the reference without its tag. It is false when
// the form needs a release name that the table does not have, or the
// reference does not hold the cycle where its form says it is.
func rebuiltRef(c inventory.Component, repo, cycle string) (to, fix string, ok bool) {
	b := c.BaseImage
	switch b.CycleIn {
	case inventory.CycleInName:
		base, found := strings.CutSuffix(repo, "-debian"+b.Cycle)
		if !found {
			return "", "", false
		}
		to = base + "-debian" + cycle
		if c.Version != "" {
			to += ":" + c.Version
		}
		return to, to, true
	case inventory.CycleInCodename:
		name, found := inventory.ReleaseName(b.Product, cycle)
		i := strings.LastIndex(c.Version, "-")
		if !found || i < 0 {
			return "", "", false
		}
		tag := c.Version[:i+1] + name
		return repo + ":" + tag, tag, true
	}
	tag := cycle + b.Variant
	return repo + ":" + tag, tag, true
}

// distroName is the name of an endoflife.date distro product as people write
// it: "debian" is "Debian".
func distroName(product string) string {
	if product == "" {
		return product
	}
	return strings.ToUpper(product[:1]) + product[1:]
}
