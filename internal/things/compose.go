package things

// This file puts the entries of the Docker group into the one group thing of
// the output (rulings R568 and R569), and takes them out again for every
// reader that looks a thing up by its ID. Inside the engine each entry stays
// a thing of its own (ruling R553): only the output holds the group.

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// GroupName is the name of the group thing (spec 2, the owner's words).
const GroupName = "Docker images"

// DockerGroup is the view of the Docker group, in the order of ruling R569:
// the Dockerfiles by repo, the containers (and the Compose lines that no
// container runs), the images built on this Mac with no repo, the packages
// with no fix, the images whose use Flare cannot tell, the unused images,
// and the FROM lines that Flare cannot check. Every list is [] when empty,
// so the app reads one shape.
type DockerGroup struct {
	Summary    DockerSummary `json:"summary"`
	Repos      []DockerRepo  `json:"repos"`
	Containers []Thing       `json:"containers"`
	Built      []Thing       `json:"built"`
	NoFix      []Thing       `json:"no_fix"`
	Others     []Thing       `json:"other"`
	Unused     []Thing       `json:"unused"`
	NotChecked []DockerFrom  `json:"not_checked"`
	// DockerOff says that Docker did not answer in this scan: the image
	// entries are the kept ones of the last scan that saw them, and the
	// group shows the line "Docker is not running" in place of the FROM
	// lines that Flare cannot check.
	DockerOff bool `json:"docker_off"`
	// Order holds the entry IDs in the order of the list, the most urgent
	// first, which is not the order of the view. The app hides an entry
	// that the person just ignored and then picks the main entry of what is
	// left by the rule of mainEntry, which needs this order (the
	// controller's ruling on Task 10).
	Order []string `json:"order"`
}

// DockerSummary holds the counts of the short line of the group row: the
// Dockerfiles and the repos with an entry, the running and the stopped
// containers of the containers entries, and the images of the unused entry
// (ruling R569).
type DockerSummary struct {
	Dockerfiles  int `json:"dockerfiles"`
	Repos        int `json:"repos"`
	Running      int `json:"running"`
	Stopped      int `json:"stopped"`
	UnusedImages int `json:"unused_images"`
}

// DockerRepo is one repo of the "Dockerfiles" section: its FROM lines, and
// the images built on this Mac that Flare links to it (ruling R561).
type DockerRepo struct {
	Name     string       `json:"name"`
	Location string       `json:"location"`
	Lines    []DockerLine `json:"lines"`
	Built    []Thing      `json:"built"`
}

// DockerLine is one FROM line, keyed by its Dockerfile, its stage (StageID,
// its name else its index) and its reference as written (ruling R554), with
// its tag and pull entries. Two stages that start from one ref are two
// lines, because each has its own role. Stage is shipped when any entry of
// the line is shipped, else build.
type DockerLine struct {
	Dockerfile string  `json:"dockerfile"`
	StageID    string  `json:"stage_id,omitempty"`
	Ref        string  `json:"ref"`
	Stage      string  `json:"stage"`
	Entries    []Thing `json:"entries"`
}

// DockerFrom is a FROM line whose image is not on this Mac (ruling R565),
// with the docker pull that lets the next scan check it. Command is empty
// when the ref fails the check of ruling R562.
type DockerFrom struct {
	Dockerfile string `json:"dockerfile"`
	Ref        string `json:"ref"`
	Repo       string `json:"repo,omitempty"`
	Command    string `json:"command,omitempty"`
}

// Compose returns the list with the entries of the Docker group in one group
// thing, at the place of its main entry (mainEntry; ruling R568, as the
// controller changed it on Task 8). Every other
// thing keeps its place, an image thing of an older build too. A list with
// no entry gets no group: the Docker not running line and the FROM lines
// that are not pulled are in the not checked list of the output already,
// and a group with no entry would have no time word or reason to take
// (builder ruling on Task 8).
func Compose(list []Thing, nc []inventory.NotChecked) []Thing {
	out := make([]Thing, 0, len(list))
	var entries []Thing
	var at []int // the place in out of each entry
	for _, t := range list {
		if t.Kind != KindDockerEntry {
			out = append(out, t)
			continue
		}
		at = append(at, len(out))
		entries = append(entries, t)
	}
	if len(entries) == 0 {
		return out
	}
	main := mainEntry(entries)
	return slices.Insert(out, at[main], groupThing(entries, main, nc))
}

// mainEntry returns the index of the entry that gives the group row its time
// word, its words and its action: the first entry in the order of the list
// that is not put aside with "Tomorrow", else, when every entry is put
// aside, the one whose mark ends first. Without this the row of the group
// would stay in Today with the steps of an entry that the person put aside,
// and the press would seem to do nothing (controller ruling on Task 8, which
// changes the words of R568: "its first entry"). A thing has TomorrowUntil
// only while its mark holds (tomorrowStep), so a set value is a mark of now.
func mainEntry(entries []Thing) int {
	first := -1
	for i, e := range entries {
		if e.TomorrowUntil == nil {
			return i
		}
		if first < 0 || e.TomorrowUntil.Before(*entries[first].TomorrowUntil) {
			first = i
		}
	}
	return first
}

// Flatten returns the list with the group thing replaced by its entries, in
// the order of the group view. Every reader that finds a thing by its ID
// reads the list through it, so that an ignore or a "Tomorrow" mark acts on
// one entry (ruling R577). A list with no group is returned as it is.
func Flatten(list []Thing) []Thing {
	out := make([]Thing, 0, len(list))
	for _, t := range list {
		if t.Kind != KindDocker || t.Docker == nil {
			out = append(out, t)
			continue
		}
		out = append(out, t.Docker.entries()...)
	}
	return out
}

// EntryActions returns one action group for each entry of the list that has
// an active finding: the action of the entry, the highest tier of its
// findings and their keys (spec 4, "one action per entry"; ruling R568). An
// entry that this scan kept as not checked has no active finding, so it
// gives none, as its findings gave none before the group. The order is the
// order of the list; the caller sorts by tier.
func EntryActions(list []Thing, active []finding.Finding) []finding.ActionGroup {
	byID := map[string][]finding.Finding{}
	for _, f := range active {
		if f.Tier == finding.Hidden {
			continue
		}
		if id, _, kind := IDOf(f); kind == KindDockerEntry {
			byID[id] = append(byID[id], f)
		}
	}
	out := []finding.ActionGroup{}
	for _, t := range Flatten(list) {
		fs := byID[t.ID]
		if t.Kind != KindDockerEntry || len(fs) == 0 {
			continue
		}
		g := finding.ActionGroup{Action: t.Action, Tier: fs[0].Tier, FindingKeys: make([]string, 0, len(fs))}
		for _, f := range fs {
			if tierRank[f.Tier] > tierRank[g.Tier] {
				g.Tier = f.Tier
			}
			g.FindingKeys = append(g.FindingKeys, f.Key)
		}
		slices.Sort(g.FindingKeys)
		out = append(out, g)
	}
	return out
}

// entries returns the entries of the group in the order of the view.
func (g *DockerGroup) entries() []Thing {
	var out []Thing
	for _, r := range g.Repos {
		for _, l := range r.Lines {
			out = append(out, l.Entries...)
		}
		out = append(out, r.Built...)
	}
	for _, s := range [][]Thing{g.Containers, g.Built, g.NoFix, g.Others, g.Unused} {
		out = append(out, s...)
	}
	return out
}

// groupThing makes the group thing of the entries, which are in the order
// of the list (ruling R568). The time word, the reason, the effort and the
// action are those of the main entry (mainEntry), and so are not_sure and
// the detail, so that the words of the row agree with each other; when
// every entry is put aside, the group is put aside until the main entry's
// mark ends. The flaws count each flaw ID once over every entry, because one
// CVE can be in two images; the flaw list stays empty, as each entry has its
// own.
func groupThing(entries []Thing, main int, nc []inventory.NotChecked) Thing {
	top := entries[main]
	t := Thing{
		ID: GroupID, Place: PlaceMac, Kind: KindDocker, Name: GroupName,
		When: top.When, Reason: top.Reason, NotSure: top.NotSure, Detail: top.Detail,
		Effort: top.Effort, Action: top.Action,
		Actions: make([]finding.Action, 0, len(entries)), FindingKeys: []string{}, FlawList: []Flaw{},
	}
	allKept := true
	for _, e := range entries {
		t.Actions = append(t.Actions, e.Action)
		t.FindingKeys = append(t.FindingKeys, e.FindingKeys...)
		allKept = allKept && e.NotChecked != ""
	}
	slices.Sort(t.FindingKeys)
	t.FindingKeys = slices.Compact(t.FindingKeys)
	if top.TomorrowUntil != nil {
		until := *top.TomorrowUntil
		t.TomorrowUntil = &until
	}
	// The group is not checked only when no entry was: one entry that this
	// scan checked is enough for the row to show current data.
	if allKept {
		t.NotChecked = top.NotChecked
	}
	t.Flaws, t.Critical, t.Counts = groupCounts(entries)
	t.Docker = dockerGroup(entries, nc)
	t.Docker.Order = make([]string, 0, len(entries))
	for _, e := range entries {
		t.Docker.Order = append(t.Docker.Order, e.ID)
	}
	return t
}

// groupCounts counts the flaws of the entries by flaw ID, each once, with
// the strongest level and facts that any entry gives it, by the rules of
// flawList.
func groupCounts(entries []Thing) (flaws, critical int, c FlawCounts) {
	byID := map[string]Flaw{}
	for _, e := range entries {
		for _, fl := range e.FlawList {
			cur, ok := byID[fl.ID]
			if !ok {
				byID[fl.ID] = fl
				continue
			}
			if severityRank[fl.Level] > severityRank[cur.Level] {
				cur.Level = fl.Level
			}
			cur.Exploited = cur.Exploited || fl.Exploited
			cur.Likely = cur.Likely || fl.Likely
			byID[fl.ID] = cur
		}
	}
	for _, fl := range byID {
		if fl.Exploited {
			c.Exploited++
		} else if fl.Likely {
			// A flaw used in real attacks is not counted as likely too.
			c.Likely++
		}
		switch fl.Level {
		case feed.SeverityCritical:
			c.Critical++
		case feed.SeverityHigh:
			c.High++
		case feed.SeverityMedium:
			c.Medium++
		case feed.SeverityLow:
			c.Low++
		default:
			c.Unknown++
		}
	}
	return len(byID), c.Critical, c
}

// lineKey is a FROM line of the view: its Dockerfile, its stage and its ref
// as written.
type lineKey struct{ dockerfile, stage, ref string }

// dockerGroup puts the entries into the sections of ruling R569. An entry
// whose kind this build does not know, or that has no entry data, goes to
// "Other images", so that no entry is lost from the view.
func dockerGroup(entries []Thing, nc []inventory.NotChecked) *DockerGroup {
	g := &DockerGroup{
		Repos: []DockerRepo{}, Containers: []Thing{}, Built: []Thing{}, NoFix: []Thing{},
		Others: []Thing{}, Unused: []Thing{}, NotChecked: []DockerFrom{},
	}
	repos := map[string]*DockerRepo{}
	lines := map[string]map[lineKey]*DockerLine{}
	repoOf := func(location string) *DockerRepo {
		r, ok := repos[location]
		if !ok {
			r = &DockerRepo{Name: filepath.Base(location), Location: location, Lines: []DockerLine{}, Built: []Thing{}}
			repos[location] = r
			lines[location] = map[lineKey]*DockerLine{}
		}
		return r
	}
	var compose []Thing
	dockerfiles := map[string]bool{}
	for _, e := range entries {
		en := e.Entry
		if en == nil {
			g.Others = append(g.Others, e)
			continue
		}
		switch en.Entry {
		case EntryFromTag, EntryFromPull:
			loc := lineRepo(en)
			repoOf(loc)
			k := lineKey{en.Dockerfile, en.StageID, en.Ref}
			l, ok := lines[loc][k]
			if !ok {
				l = &DockerLine{Dockerfile: en.Dockerfile, StageID: en.StageID, Ref: en.Ref, Stage: inventory.StageBuild}
				lines[loc][k] = l
			}
			if en.Stage != inventory.StageBuild {
				l.Stage = inventory.StageShipped
			}
			l.Entries = append(l.Entries, e)
			dockerfiles[en.Dockerfile] = true
		case EntryBuilt:
			if en.Repo != "" {
				r := repoOf(en.Repo)
				r.Built = append(r.Built, e)
				continue
			}
			g.Built = append(g.Built, e)
		case EntryContainers:
			g.Containers = append(g.Containers, e)
			for _, c := range en.Containers {
				if c.State == "running" {
					g.Summary.Running++
				} else {
					g.Summary.Stopped++
				}
			}
		case EntryCompose:
			compose = append(compose, e)
		case EntryNoFix:
			g.NoFix = append(g.NoFix, e)
		case EntryUnused:
			g.Unused = append(g.Unused, e)
			g.Summary.UnusedImages += len(en.Images)
		default:
			g.Others = append(g.Others, e)
		}
	}
	// The Compose lines that no container runs sit after the containers,
	// with the line "Not running now" (ruling R576).
	g.Containers = append(g.Containers, compose...)

	for loc, r := range repos {
		for _, l := range lines[loc] {
			// The tag entry first: the person changes the line, then pulls.
			slices.SortStableFunc(l.Entries, func(a, b Thing) int {
				return cmp.Or(cmp.Compare(lineRank(a), lineRank(b)), strings.Compare(a.ID, b.ID))
			})
			r.Lines = append(r.Lines, *l)
		}
		// The shipped lines first and the build-stage lines after them, each
		// by Dockerfile and then ref (ruling R569).
		slices.SortFunc(r.Lines, func(a, b DockerLine) int {
			return cmp.Or(cmp.Compare(stageRank(a.Stage), stageRank(b.Stage)),
				strings.Compare(a.Dockerfile, b.Dockerfile), strings.Compare(a.Ref, b.Ref), strings.Compare(a.StageID, b.StageID))
		})
		g.Repos = append(g.Repos, *r)
	}
	slices.SortFunc(g.Repos, func(a, b DockerRepo) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Location, b.Location))
	})
	g.Summary.Dockerfiles, g.Summary.Repos = len(dockerfiles), len(g.Repos)

	for _, e := range nc {
		if e.Reason == inventory.ReasonDockerNotRunning {
			g.DockerOff = true
		}
	}
	// With Docker off Flare cannot tell which images are on this Mac, so the
	// group lists no FROM line as not pulled (ruling R565).
	for _, e := range nc {
		if g.DockerOff || e.Reason != inventory.ReasonImageNotPulled {
			continue
		}
		from := DockerFrom{Dockerfile: e.Location, Ref: e.Name, Repo: dockerfileRepo(entries, e.Location)}
		if safeRef(e.Name) {
			from.Command = "docker pull " + quote(e.Name)
		}
		g.NotChecked = append(g.NotChecked, from)
	}
	return g
}

// lineRepo is the repo folder of a FROM line entry. A Dockerfile with no
// repo, which the scan does not give today, is listed under its folder.
func lineRepo(en *DockerEntry) string {
	if en.Repo != "" {
		return en.Repo
	}
	return filepath.Dir(en.Dockerfile)
}

// dockerfileRepo returns the repo of a Dockerfile from an entry of one of
// its FROM lines, or "" when none has one. A not checked entry holds no
// repo, and the group finds the repo only from what the scan gave the
// entries (builder ruling on Task 8).
func dockerfileRepo(entries []Thing, dockerfile string) string {
	for _, e := range entries {
		if en := e.Entry; en != nil && en.Dockerfile == dockerfile && (en.Entry == EntryFromTag || en.Entry == EntryFromPull) {
			return lineRepo(en)
		}
	}
	return ""
}

// lineRank puts the tag entry of a line before its pull entry.
func lineRank(t Thing) int {
	if t.Entry != nil && t.Entry.Entry == EntryFromTag {
		return 0
	}
	return 1
}

// stageRank puts the shipped lines before the build-stage lines.
func stageRank(stage string) int {
	if stage == inventory.StageBuild {
		return 1
	}
	return 0
}
