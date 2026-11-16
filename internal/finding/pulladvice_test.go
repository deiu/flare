package finding

import (
	"errors"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
)

var (
	shownAt  = time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	pulledAt = time.Date(2026, 11, 16, 9, 30, 0, 0, time.UTC)
)

func nodeRelease(cycle, variant, ref string) *inventory.BaseImageInfo {
	return &inventory.BaseImageInfo{Product: "nodejs", Cycle: cycle, Variant: variant, Ref: ref}
}

// pullFinding is an image package finding of the tag ref, with the pull tag,
// release and tag time that the Docker scan sets.
func pullFinding(ref string, rel *inventory.BaseImageInfo, taggedAt time.Time) Finding {
	f := Finding{
		VulnID: "CVE-1", Severity: feed.Severity{Level: feed.SeverityHigh}, Confidence: certain,
		Component: inventory.Component{
			Kind: inventory.KindImagePackage, Location: inventory.Location{ImageRef: ref},
			Docker: &inventory.DockerUse{Use: inventory.UseUsed, Pull: ref, TaggedAt: taggedAt, Release: rel},
		},
	}
	f.Facts = FactsOf(f)
	f.Tier = Tier(f.Facts)
	return f
}

func pullData(product string) ([]feed.EOLCycle, error) {
	if product != "nodejs" {
		return nil, errors.New("no data for " + product)
	}
	return []feed.EOLCycle{
		{Product: "nodejs", Cycle: "16", EOL: true, Latest: "16.20.2"},
		{Product: "nodejs", Cycle: "22", Latest: "22.9.0"},
	}, nil
}

// goData holds the go rows of the end-of-life source as it stores them
// (product "go", cycles "1.N") at the release of Go 1.27, when Go supports
// its two newest lines.
func goData(product string) ([]feed.EOLCycle, error) {
	if product != "go" {
		return nil, errors.New("no data for " + product)
	}
	return []feed.EOLCycle{
		{Product: "go", Cycle: "1.24", EOL: true, Latest: "1.24.13"},
		{Product: "go", Cycle: "1.25", EOL: true, Latest: "1.25.9"},
		{Product: "go", Cycle: "1.26", Latest: "1.26.4"},
		{Product: "go", Cycle: "1.27", Latest: "1.27.1"},
	}, nil
}

func TestPullAdviceFollowsTheTagAndThePullTime(t *testing.T) {
	seen := map[ImageFlaw]time.Time{}
	for _, ref := range []string{"node:16", "node:16-alpine", "node:22", "worker:1", "myorg/app:1.0-buster"} {
		seen[ImageFlaw{Ref: ref, Flaw: "CVE-1"}] = shownAt
	}
	onlyOld := func(string) ([]feed.EOLCycle, error) {
		return []feed.EOLCycle{{Product: "nodejs", Cycle: "16", EOL: true, Latest: "16.20.2"}}, nil
	}
	buster := &inventory.BaseImageInfo{Product: "debian", Cycle: "10", CycleIn: inventory.CycleInCodename}
	// parsed builds the release as the Docker scan does, so that a row ties
	// the codename guard to ParseBaseImage.
	parsed := func(name, tag string) *inventory.BaseImageInfo {
		b, reason := docker.ParseBaseImage(name, tag)
		if reason != "" {
			t.Fatalf("ParseBaseImage(%s, %s): %s", name, tag, reason)
		}
		return &inventory.BaseImageInfo{Product: b.Product, Cycle: b.Cycle, Variant: b.Variant, CycleIn: b.CycleIn, Ref: name + ":" + tag}
	}
	distro := func(product string) EOLLookup {
		return func(p string) ([]feed.EOLCycle, error) {
			if p != product {
				return nil, errors.New("no data for " + p)
			}
			if product == "ubuntu" {
				return []feed.EOLCycle{{Product: p, Cycle: "20.04", EOL: true}, {Product: p, Cycle: "24.04", Latest: "24.04.1"}}, nil
			}
			return []feed.EOLCycle{{Product: p, Cycle: "10", EOL: true}, {Product: p, Cycle: "12", Latest: "12.7"}}, nil
		}
	}
	tests := []struct {
		name   string
		f      Finding
		lookup EOLLookup
		shown  map[ImageFlaw]time.Time
		want   *PullAdvice
	}{
		{"an out of support tag names the newest supported line", pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), pullData, seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "node:16", MoveTo: "node:22"}},
		{"a flavour stays", pullFinding("node:16-alpine", nodeRelease("16", "-alpine", "node:16-alpine"), time.Time{}), pullData, seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "node:16-alpine", MoveTo: "node:22-alpine"}},
		{"no supported line names no tag", pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), onlyOld, seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "node:16"}},
		{"rule 1 wins over a later pull", pullFinding("node:16", nodeRelease("16", "", "node:16"), pulledAt), pullData, seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "node:16", MoveTo: "node:22"}},
		{"a pull after the flaw was shown waits", pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt), pullData, seen,
			&PullAdvice{Rule: PullRebuildPending, Tag: "node:22", PulledOn: "16 November 2026"}},
		{"a tag of no release waits too", pullFinding("worker:1", nil, pulledAt), pullData, seen,
			&PullAdvice{Rule: PullRebuildPending, Tag: "worker:1", PulledOn: "16 November 2026"}},
		{"a pull before the flaw was shown changes nothing", pullFinding("node:22", nodeRelease("22", "", "node:22"), shownAt.Add(-time.Hour)), pullData, seen, nil},
		{"a pull at the time it was shown changes nothing", pullFinding("node:22", nodeRelease("22", "", "node:22"), shownAt), pullData, seen, nil},
		{"no tag time changes nothing", pullFinding("node:22", nodeRelease("22", "", "node:22"), time.Time{}), pullData, seen, nil},
		{"no stored sight changes nothing", pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt), pullData, nil, nil},
		{"a flaw first shown after the pull changes nothing", pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt), pullData,
			map[ImageFlaw]time.Time{{Ref: "node:22", Flaw: "CVE-2"}: shownAt}, nil},
		{"a built image changes nothing", func() Finding {
			f := pullFinding("node:16", nodeRelease("16", "", "node:16"), pulledAt)
			f.Component.Docker.Built, f.Component.Docker.Pull, f.Component.Docker.Release = true, "", nil
			return f
		}(), pullData, seen, nil},
		{"an image with no pull tag changes nothing", func() Finding {
			f := pullFinding("node:22", nil, pulledAt)
			f.Component.Docker.Pull = ""
			return f
		}(), pullData, seen, nil},
		{"a Debian tag named by its release name gets rule 1", pullFinding("debian:buster", parsed("debian", "buster"), time.Time{}), distro("debian"), seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "debian:buster", MoveTo: "debian:12"}},
		{"an Ubuntu tag named by its release name gets rule 1", pullFinding("ubuntu:focal", parsed("ubuntu", "focal"), time.Time{}), distro("ubuntu"), seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "ubuntu:focal", MoveTo: "ubuntu:24.04"}},
		{"a release taken from another image's release name gets no rule 1", pullFinding("myorg/app:1.0-buster", buster, time.Time{}), func(string) ([]feed.EOLCycle, error) {
			return []feed.EOLCycle{{Product: "debian", Cycle: "10", EOL: true}}, nil
		}, seen, nil},
		{"a Go tag out of support moves to the newest Go line", pullFinding("golang:1.25", parsed("golang", "1.25"), time.Time{}), goData, seen,
			&PullAdvice{Rule: PullOutOfSupport, Tag: "golang:1.25", MoveTo: "golang:1.27"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := []Finding{tt.f}
			if err := ApplyPullAdvice(fs, tt.lookup, tt.shown, time.UTC); err != nil {
				t.Fatal(err)
			}
			got := fs[0].Pull
			if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
				t.Errorf("Pull = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestPullAdviceLookupErrorChangesNothingAndIsReturned(t *testing.T) {
	seen := map[ImageFlaw]time.Time{{Ref: "node:16", Flaw: "CVE-1"}: shownAt, {Ref: "node:22", Flaw: "CVE-1"}: shownAt, {Ref: "worker:1", Flaw: "CVE-1"}: shownAt}
	fail := errors.New("data is gone")
	fs := []Finding{
		pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}),
		pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt),
		pullFinding("worker:1", nil, pulledAt),
	}
	err := ApplyPullAdvice(fs, func(string) ([]feed.EOLCycle, error) { return nil, fail }, seen, time.UTC)
	if !errors.Is(err, fail) {
		t.Errorf("error = %v, want the lookup error", err)
	}
	if fs[0].Pull != nil || fs[1].Pull != nil {
		t.Errorf("findings of a product with no data got advice: %+v %+v", fs[0].Pull, fs[1].Pull)
	}
	if fs[2].Pull == nil || fs[2].Pull.Rule != PullRebuildPending {
		t.Errorf("a finding that needs no lookup lost rule 2: %+v", fs[2].Pull)
	}
}

// An alert, the banner and an agent read the title of a finding's action, so
// a finding that a pull cannot fix must name what the Docker entry names
// (R582, R689), and its action holds no command.
func TestPullAdviceGivesTheFindingTheTitleOfItsEntry(t *testing.T) {
	seen := map[ImageFlaw]time.Time{{Ref: "node:22", Flaw: "CVE-1"}: shownAt}
	onlyOld := func(string) ([]feed.EOLCycle, error) {
		return []feed.EOLCycle{{Product: "nodejs", Cycle: "16", EOL: true, Latest: "16.20.2"}}, nil
	}
	// withAction gives a finding the action that Build gives it.
	withAction := func(f Finding, typ, title string) Finding {
		f.Action = Action{Type: typ, Title: title, Steps: []string{}}
		if typ == ActionRebuildImage {
			f.Action.Title = imageTitle(f.Component)
		}
		return f
	}
	use := func(f Finding, u string) Finding {
		f.Component.Docker.Use = u
		return f
	}
	malicious := pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{})
	malicious.Kind = KindMalicious
	tests := []struct {
		name   string
		f      Finding
		lookup EOLLookup
		want   string
	}{
		{"rule 1 names the new tag", withAction(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), ActionRebuildImage, ""), pullData,
			"Move node:16 to node:22"},
		{"rule 1 with no supported line names no tag", withAction(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), ActionRebuildImage, ""), onlyOld,
			"Move node:16 to a supported tag"},
		{"rule 2 waits for a new copy", withAction(pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt), ActionRebuildImage, ""), pullData,
			"Wait for a new copy of node:22"},
		{"an image used only to build gets the words of its entry too", withAction(use(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), inventory.UseBuildStage), ActionRebuildImage, ""), pullData,
			"Move node:16 to node:22"},
		{"an unused image out of support names the move", withAction(use(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), inventory.UseUnused), ActionRebuildImage, ""), pullData,
			"Remove node:16, or move to node:22 before you use it"},
		{"an unused image with no supported line names a supported tag", withAction(use(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), inventory.UseUnused), ActionRebuildImage, ""), onlyOld,
			"Remove node:16, or move to a supported tag before you use it"},
		{"an unused image after a pull keeps its words", withAction(use(pullFinding("node:22", nodeRelease("22", "", "node:22"), pulledAt), inventory.UseUnused), ActionRebuildImage, ""), pullData,
			"Remove node:22, or pull a new copy before you use it"},
		{"a malicious package keeps its title", withAction(malicious, ActionRemovePackage, "Remove musl"), pullData,
			"Remove musl"},
		{"a flaw with no fix keeps its title", withAction(pullFinding("node:16", nodeRelease("16", "", "node:16"), time.Time{}), ActionRemoveOrMitigate, "No fix exists: remove musl or limit its use"), pullData,
			"No fix exists: remove musl or limit its use"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := []Finding{tt.f}
			if err := ApplyPullAdvice(fs, tt.lookup, seen, time.UTC); err != nil {
				t.Fatal(err)
			}
			if fs[0].Pull == nil {
				t.Fatal("the finding got no pull advice, so this row proves nothing")
			}
			if got := fs[0].Action.Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
			if a := fs[0].Action; a.Command != "" || a.Folder != "" {
				t.Errorf("action command %q in %q, want none", a.Command, a.Folder)
			}
		})
	}
}
