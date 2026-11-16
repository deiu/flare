package finding

import (
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// The rules of PullAdvice.Rule.
const (
	// PullOutOfSupport is rule 1: the release of the pull tag is out of
	// support, so a new pull of that tag cannot fix its flaws (R686).
	PullOutOfSupport = "out_of_support"
	// PullRebuildPending is rule 2: the tag was pulled after Flare showed the
	// flaw, so the flaw is still in that copy and only a rebuilt image
	// helps (R687).
	PullRebuildPending = "rebuild_pending"
)

// PullAdvice says why a pull does not fix an image package flaw. Tag is the
// tag that `docker pull` would fetch (DockerUse.Pull). MoveTo is the tag of a
// supported line (rule 1; "" when none can be named) and PulledOn the date
// of the pull (rule 2).
type PullAdvice struct {
	Rule     string `json:"rule"`
	Tag      string `json:"tag"`
	MoveTo   string `json:"move_to,omitempty"`
	PulledOn string `json:"pulled_on,omitempty"`
}

// ImageFlaw names one flaw on one image tag: the key of the clock of rule 2.
// It is not the finding key, because that holds the image digest and a pull
// that brings a new copy gives every finding a new key.
type ImageFlaw struct{ Ref, Flaw string }

// ApplyPullAdvice sets Finding.Pull on the image package findings that a pull
// cannot fix, then their facts and tier (R686 and R687). shown holds the first
// time that a saving scan showed each flaw on each tag. A product whose
// end-of-life data cannot be read leaves its findings unchanged, because
// neither rule may apply on a guess (doubt-means-not-sure); the first such
// error is returned after the whole list is done.
func ApplyPullAdvice(fs []Finding, lookup EOLLookup, shown map[ImageFlaw]time.Time, loc *time.Location) error {
	type data struct {
		cycles []feed.EOLCycle
		err    error
	}
	cache := map[string]data{}
	var first error
	for i := range fs {
		f := &fs[i]
		d := f.Component.Docker
		if f.Component.Kind != inventory.KindImagePackage || d == nil || d.Built || d.Pull == "" {
			continue
		}
		var adv *PullAdvice
		// Rule 1 needs a release that the tag names by the name of a known
		// product. A release taken only from a Debian or Ubuntu release name
		// at the end of another image's tag (myorg/app:1.0-buster) says what
		// that image is built on, not that its own tag is out of support.
		// Only the branch of docker.ParseBaseImage for an image outside the
		// base image table sets CycleInCodename, so debian:buster, which the
		// table names, still gets rule 1.
		if r := d.Release; r != nil && r.CycleIn != inventory.CycleInCodename {
			c, ok := cache[r.Product]
			if !ok {
				c.cycles, c.err = lookup(r.Product)
				cache[r.Product] = c
				if c.err != nil && first == nil {
					first = c.err
				}
			}
			if c.err != nil {
				continue
			}
			if outOfSupport(c.cycles, r.Cycle) {
				adv = &PullAdvice{Rule: PullOutOfSupport, Tag: d.Pull, MoveTo: moveTo(d, c.cycles)}
			}
		}
		if adv == nil && !d.TaggedAt.IsZero() {
			// The clock is the first sight of the flaw on this tag. A flaw
			// that was never shown before the pull is new in the pulled
			// copy and keeps its tier.
			if at, ok := shown[ImageFlaw{Ref: f.Component.Location.ImageRef, Flaw: f.VulnID}]; ok && d.TaggedAt.After(at) {
				adv = &PullAdvice{Rule: PullRebuildPending, Tag: d.Pull, PulledOn: d.TaggedAt.In(loc).Format("2 January 2006")}
			}
		}
		if adv == nil {
			continue
		}
		f.Pull = adv
		f.Facts = FactsOf(*f)
		f.Tier = Tier(f.Facts)
	}
	return first
}

func outOfSupport(cycles []feed.EOLCycle, cycle string) bool {
	for _, c := range cycles {
		if c.Cycle == cycle && c.EOL {
			return true
		}
	}
	return false
}

// moveTo names the tag of the highest supported line with the flavour of the
// pull tag, as the rebuild of a Dockerfile does (R457). It is "" when no line
// is supported or the form needs a name that the table lacks.
func moveTo(d *inventory.DockerUse, cycles []feed.EOLCycle) string {
	latest := latestSupported(cycles, feed.EcoRuntime)
	if latest == nil {
		return ""
	}
	ref, _, _ := strings.Cut(d.Pull, "@")
	i := strings.LastIndex(ref, ":")
	if i < 0 || i < strings.LastIndex(ref, "/") {
		return ""
	}
	repo, tag := ref[:i], ref[i+1:]
	c := inventory.Component{
		Kind: inventory.KindBaseImage, Name: repo, Version: tag, SourceID: d.Pull, BaseImage: d.Release,
	}
	to, _, ok := rebuiltRef(c, repo, latest.Cycle)
	if !ok {
		return ""
	}
	return to
}
