// Package things makes the things of app design D from the active findings:
// one unit per update that the person does in one sitting (things design,
// section 3). A thing never changes a finding, its tier or its confidence;
// it only groups them and names the one step that fixes them.
package things

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
	"github.com/deiu/flare/internal/version"
)

// Places, as the app shows them: "Apps and tools" and "In your code".
const (
	PlaceMac  = "mac"
	PlaceCode = "code"
)

// Thing kinds.
const (
	KindApp       = "app"
	KindMacOS     = "macos"
	KindSafari    = "safari"
	KindHomebrew  = "homebrew"
	KindRuntime   = "runtime"
	KindExtension = "extension"
	KindImage     = "image"
	KindRepo      = "repo"
)

// Time words (things design, section 3.2).
const (
	Today    = "today"
	ThisWeek = "this_week"
	Later    = "later"
)

// Label is a code that programs read and the words that the app shows.
type Label struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// Thing is one unit that the person fixes in one sitting. The JSON names are
// the contract that the app and the agent read.
type Thing struct {
	ID       string `json:"id"`
	Place    string `json:"place"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Location string `json:"location"`
	When     string `json:"when"`
	Reason   Label  `json:"reason"`
	NotSure  bool   `json:"not_sure"`
	// Version is the installed version, when every finding of the thing
	// agrees on one (thingVersion). UpdatedFrom and UpdatedAt are set by the
	// engine when a check finds the thing at another version than before.
	Version     string           `json:"version,omitempty"`
	UpdatedFrom string           `json:"updated_from,omitempty"`
	UpdatedAt   *time.Time       `json:"updated_at,omitempty"`
	Effort      Label            `json:"effort"`
	Action      finding.Action   `json:"action"`
	Actions     []finding.Action `json:"actions"`
	Flaws       int              `json:"flaws"`
	Critical    int              `json:"critical"`
	FindingKeys []string         `json:"finding_keys"`
	// Counts and FlawList are the flaws of the thing for the detail view:
	// every vulnerability ID once, so their numbers agree with Flaws and
	// Critical.
	Counts   FlawCounts `json:"counts"`
	FlawList []Flaw     `json:"flaw_list"`
	// TomorrowUntil and NotChecked are set by the engine, not by Build.
	TomorrowUntil *time.Time `json:"tomorrow_until,omitempty"`
	NotChecked    string     `json:"not_checked,omitempty"`
	// Detail says why a reachable thing is reachable, with the name of the
	// thing. It is empty for every other reason.
	Detail string `json:"detail,omitempty"`
	// Note says why an update of a host browser may not fix its engine
	// findings. It is empty for every other thing.
	Note string `json:"note,omitempty"`
	// Plan is the fix plan of a repo thing, one entry for each project
	// folder (repo fix plan design, section 3). DependabotURL is the
	// Dependabot page of a repo with a GitHub remote. Both are empty for
	// every other thing.
	Plan          []PlanFolder `json:"plan,omitempty"`
	DependabotURL string       `json:"dependabot_url,omitempty"`
	// Description and the two links come from the apps shard entry of an
	// app thing (R507, R515). They are empty for every other thing.
	Description     string `json:"description,omitempty"`
	ReleaseNotesURL string `json:"release_notes_url,omitempty"`
	HomepageURL     string `json:"homepage_url,omitempty"`
	// Entry is what an entry of the Docker group says on top of its thing
	// (ruling R553). It is nil for every other thing.
	Entry *DockerEntry `json:"docker_entry,omitempty"`
	// Docker holds the sections of the group thing of the output, whose
	// entries are whole things (ruling R568). It is nil for every other
	// thing, and in the engine, which keeps the entries flat until Compose.
	Docker *DockerGroup `json:"docker,omitempty"`
	// Paths says where the scan looks for the thing: the area of each
	// component to its paths. It is stored, not shown.
	Paths map[string][]string `json:"-"`
}

// Reason codes, from the strongest to the weakest (things design, section
// 3.2). The first six come from a finding; the last two are what a thing
// has when no finding gives one of the first six.
const (
	ReasonMalicious = "malicious"
	ReasonExploited = "exploited"
	ReasonReachable = "reachable"
	ReasonCritical  = "critical"
	// ReasonCriticalDev ranks with critical and only names where the flaw
	// is. It replaces critical when every certain critical flaw of the
	// findings that decide the reason is in a dev dependency (ruling R668).
	ReasonCriticalDev  = "critical_dev"
	ReasonMayBeBehind  = "may_be_behind"
	ReasonOutOfSupport = "out_of_support"
	ReasonSecurityFix  = "security_fix"
)

// reasonLabels are the owner's words of board D, verbatim. The app shows
// them, so a change here is a change the owner must approve.
var reasonLabels = map[string]string{
	ReasonMalicious:    "Malicious package",
	ReasonExploited:    "Used in real attacks",
	ReasonReachable:    "Reachable from the internet",
	ReasonCritical:     "Critical flaw",
	ReasonMayBeBehind:  "May be behind on security fixes",
	ReasonOutOfSupport: "Out of support",
	ReasonSecurityFix:  "Security fix",
	// Not a board D word: the Docker group plan gives it (ruling R563), and
	// the owner checks it.
	ReasonUnused:    "Not used on this Mac",
	ReasonBuildOnly: "Used only to build",
	// Not a board D word either: the owner approved the row words
	// "Critical (deps)" of the app (ruling R668), and this label is the
	// builder's, for the owner to check.
	ReasonCriticalDev: "Critical flaw in a dev dependency",
}

// Effort codes (things design, section 3.3).
const (
	EffortRelaunch   = "relaunch"
	EffortUpdate     = "update"
	EffortRestart    = "restart"
	EffortOneCommand = "one_command"
	EffortCodeChange = "code_change"
	EffortRebuild    = "rebuild"
	EffortNoFix      = "no_fix"
	// EffortCheckUpdate is the engine of a host browser: Flare cannot know
	// whether the maker has shipped the newer engine, so the person can only
	// check for an update (stage 1 polish plan, Task 1).
	EffortCheckUpdate = "check_update"
	// EffortAppStore and EffortDownload say how an app gets its update. The
	// spec gives the words (spec 5.3, R507).
	EffortAppStore = "app_store"
	EffortDownload = "download"
	// EffortCheckAdvisory is a thing whose main action is check_advisory: the
	// data cannot tell whether a fix exists, so "No fix yet" would claim too
	// much and "Update" would promise an update that Flare cannot name
	// (agent dry run, M3).
	EffortCheckAdvisory = "check_advisory"
)

// effortLabels are the owner's words of board D, verbatim.
var effortLabels = map[string]string{
	EffortRelaunch:   "Relaunch, 1 min",
	EffortUpdate:     "Update, a few min",
	EffortRestart:    "Restart, about 20 min",
	EffortOneCommand: "One command",
	EffortCodeChange: "Code change",
	EffortRebuild:    "Rebuild",
	EffortNoFix:      "No fix yet",
	EffortAppStore:   "Update in the App Store",
	EffortDownload:   "Download the new version",
	// Not a board D word: the stage 1 polish plan gives it.
	EffortCheckUpdate: "Check for an update",
	// Not a board D word: the agent dry run fixes plan, Task 5, gives it.
	EffortCheckAdvisory: "Check the advisory",
	// Not board D words: the Docker group plan gives them (ruling R563).
	EffortPull:   "Pull a new copy",
	EffortRemove: "Remove the images",
	// Not board D words: the Docker pull advice plan gives them (ruling R689).
	EffortMoveTag:     "Move to a supported tag",
	EffortWaitRebuild: "Wait for a new copy",
}

// Scan areas, as the engine names them (engine.AreaMac, AreaCode and
// AreaDocker). The engine will import this package, so this package cannot
// use engine.areaOf; areaOf below must give the same area for every kind.
const (
	areaMac    = "mac"
	areaCode   = "code"
	areaDocker = "docker"
)

// areaOf returns the scan area that reads a component kind. It is a copy of
// engine.areaOf; TestThingsGivesEachComponentKindTheEnginesArea in
// internal/engine checks that the two agree.
func areaOf(k inventory.Kind) string {
	switch k {
	case inventory.KindPackage:
		return areaCode
	case inventory.KindImagePackage, inventory.KindBaseImage:
		return areaDocker
	}
	return areaMac
}

// KindArea returns the scan area that checks a thing of a kind. A thing read
// back from JSON has no Paths, so the merge of a check into the saved output
// (R671) and the app decide its area by its kind. It must give the area that
// areaOf gives the components of such a thing; a kind that a later build adds
// is a Mac thing, as ID gives it.
func KindArea(kind string) string {
	switch kind {
	case KindRepo:
		return areaCode
	case KindImage, KindDockerEntry, KindDocker:
		return areaDocker
	}
	return areaMac
}

// IDOf returns the thing ID, place and kind of a finding. Every caller that
// has a finding uses it, not ID of its component, because the entry of a
// Docker finding depends on the finding too: a flaw with no fix goes to the
// no_fix entry of its package (ruling R555, entryOf).
func IDOf(f finding.Finding) (id, place, kind string) {
	if e, ok := entryOfFinding(f); ok {
		return e.id, e.place, KindDockerEntry
	}
	return ID(f.Component)
}

// ID returns the thing ID, place and kind of a component (things design,
// section 3.1). The ID never holds the installed version, so an update keeps
// the ID and the next scan can say that the thing is done. A Dockerfile base
// image and an image package with a Docker use are entries of the Docker
// group (ruling R553); ID gives the entry of a finding with a fix, and IDOf
// the one of any finding.
func ID(c inventory.Component) (id, place, kind string) {
	if e, ok := entryOf(c, false); ok {
		return e.id, e.place, KindDockerEntry
	}
	switch {
	case c.Kind == inventory.KindApp || c.App != nil && c.App.HostProduct != "":
		// The engine component of a host browser has the path of the host
		// app, so one update of Arc is one thing (ruling R60).
		return "app|" + c.Location.Path, PlaceMac, KindApp
	case c.Kind == inventory.KindOS:
		// Apple ships Safari updates also apart from macOS, so Safari is a
		// thing of its own. The name test is the one of finding.osProduct.
		if strings.EqualFold(c.Name, "safari") {
			return KindSafari, PlaceMac, KindSafari
		}
		return KindMacOS, PlaceMac, KindMacOS
	case c.Kind == inventory.KindFormula, c.Kind == inventory.KindCask, homebrewRuntime(c):
		// One brew upgrade command fixes all of Homebrew.
		return KindHomebrew, PlaceMac, KindHomebrew
	case c.Kind == inventory.KindRuntime:
		return "runtime|" + manager(c) + "|" + c.Name + "|" + majorLine(c), PlaceMac, KindRuntime
	case c.Kind == inventory.KindExtension:
		return "extension|" + extensionHost(c) + "|" + sourceOr(c), PlaceMac, KindExtension
	case c.Kind == inventory.KindPackage:
		return "repo|" + repoOf(c), PlaceCode, KindRepo
	case c.Kind == inventory.KindImagePackage:
		// An image package with no Docker use was stored by an older build:
		// it keeps the image thing of that build (ruling R555). A Docker
		// image is on this Mac, not in the code (the things design left the
		// place open; my call).
		return "image|" + c.Location.ImageRef, PlaceMac, KindImage
	}
	// A component kind that a later scan adds still makes a thing, because a
	// finding must never drop out of the list without a word.
	return string(c.Kind) + "|" + c.Location.Path, PlaceMac, string(c.Kind)
}

// homebrewRuntime reports whether Homebrew installed a runtime. Its folder is
// a formula, so brew upgrade fixes it, and finding.Key gives it the key of
// its formula (ruling R30).
func homebrewRuntime(c inventory.Component) bool {
	return c.Kind == inventory.KindRuntime && manager(c) == "homebrew"
}

// manager returns the runtime manager, or "" for a component without runtime
// data, so that a stored component that lacks it never panics.
func manager(c inventory.Component) string {
	if c.Runtime == nil {
		return ""
	}
	return c.Runtime.Manager
}

// majorLine returns the release line of a runtime ("20" for node, "3.12" for
// python, "1.22" for the Go standard library). A version with no line gives
// the full version, so that two runtimes are never joined on a guess.
func majorLine(c inventory.Component) string {
	m, err := version.Major(compareEcosystem(c), c.Version)
	if err != nil || m == "" {
		return c.Version
	}
	return m
}

// compareEcosystem is the ecosystem that version.Major needs for a runtime.
// It is a copy of finding.fixEcosystem, which is not exported.
func compareEcosystem(c inventory.Component) string {
	if c.Ecosystem == "Go" && (c.Name == "stdlib" || c.Name == "toolchain") {
		return "Go:" + c.Name
	}
	if c.Ecosystem == feed.EcoRuntime && c.Name == "node" {
		return feed.EcoRuntime + ":node"
	}
	return c.Ecosystem
}

// extensionHost returns the folder of the extension's host: the extensions
// folder of VS Code or Cursor, the Extensions folder of a Chrome profile, or
// the Firefox profile. The extension scan puts a path below it in
// Location.Path, and for the VS Code folder scan that path names the version
// (publisher.name-1.2.3), so only the parent folder is stable.
func extensionHost(c inventory.Component) string {
	return filepath.Dir(c.Location.Path)
}

// sourceOr returns the raw identity the scanner saw, else the component name.
func sourceOr(c inventory.Component) string {
	if c.SourceID != "" {
		return c.SourceID
	}
	return c.Name
}

// repoOf returns the folder of the repo thing of a package: its group when
// the scan set one, else its repo. The group is the main folder of a linked
// Git worktree, or a project folder in the home folder kept in Git
// (inventory.GroupOf, ruling R436): the person sees one repo with two
// working folders as one thing, and the projects of a home repo as many.
// Location.Repo stays in the finding key, so marks keep their findings. The
// lock file scan sets Location.Repo with inventory.RepoOf; a component with
// none has its folder in its place. A Dockerfile is no part of a repo
// thing: its base images are entries of the Docker group (ruling R566).
func repoOf(c inventory.Component) string {
	if c.Location.Group != "" {
		return c.Location.Group
	}
	if c.Location.Repo != "" {
		return c.Location.Repo
	}
	return filepath.Dir(c.Location.Path)
}

// Build makes the things of the active findings, in the order the app shows
// them. Hidden findings and unverified advisories make no thing and do not
// count. The result depends only on the findings, not on their order. It
// knows no scan time, so a plan gives no command that keeps a cooldown (BuildAt).
func Build(active []finding.Finding) []Thing {
	return BuildAt(active, time.Time{})
}

// BuildAt is Build for a scan at now. The plan of a repo counts the date of
// a command that keeps the cooldown of the repo from now (R728); the zero
// time gives no such command.
func BuildAt(active []finding.Finding, now time.Time) []Thing {
	byID := map[string][]finding.Finding{}
	for _, f := range active {
		if f.Tier == finding.Hidden || IsAdvisory(f) {
			continue
		}
		id, _, _ := IDOf(f)
		byID[id] = append(byID[id], f)
	}
	type built struct {
		t   Thing
		top finding.Finding
	}
	all := make([]built, 0, len(byID))
	for id, fs := range byID {
		sort.Slice(fs, func(i, j int) bool { return MoreUrgent(fs[i], fs[j]) })
		all = append(all, built{t: makeThing(id, fs, now), top: fs[0]})
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.t.When != b.t.When {
			return whenRank[a.t.When] > whenRank[b.t.When]
		}
		if c := compareUrgency(a.top, b.top); c != 0 {
			return c > 0
		}
		return a.t.ID < b.t.ID
	})
	out := make([]Thing, len(all))
	for i, b := range all {
		out[i] = b.t
	}
	return out
}

// Merge puts the kept things (stored things that this scan could not check)
// into a list that Build made. Each goes after the built things of its time
// word, because a kept thing has no finding of this scan to rank it by; the
// kept things keep their own order among themselves.
func Merge(built, kept []Thing) []Thing {
	out := make([]Thing, 0, len(built)+len(kept))
	out = append(out, built...)
	out = append(out, kept...)
	slices.SortStableFunc(out, func(a, b Thing) int { return whenRank[b.When] - whenRank[a.When] })
	return out
}

// makeThing makes one thing from its findings, most urgent first.
func makeThing(id string, fs []finding.Finding, now time.Time) Thing {
	top := fs[0]
	_, place, kind := IDOf(top)
	t := Thing{
		ID:          id,
		Place:       place,
		Kind:        kind,
		When:        when(fs),
		FindingKeys: []string{},
		Paths:       map[string][]string{},
	}
	t.Name, t.Location = describe(top.Component, kind)
	t.Version = thingVersion(kind, fs)
	entry, isEntry := entryOfFinding(top)
	if isEntry {
		t.Name, t.Location = entryName(entry, top.Component)
	}
	// The reason names why the thing has its time word, so it comes only
	// from the findings that gave that word (agent dry run, T6).
	why := topTier(fs)
	code := reason(why)
	t.Reason = Label{Code: code, Label: reasonLabels[code]}
	t.NotSure = code == ReasonMayBeBehind
	if code == ReasonReachable {
		t.Detail = reachableDetail(t, why)
	}

	// The actions of a thing are the groups of finding.Group: one update of
	// macOS or Safari, or of one package copy in one major line, fixes every
	// finding of its group, so its action names the highest fix that they
	// need (things design, section 3; agent dry run, T2). The main action is
	// the group of the most urgent finding, so it never names a lower fix
	// than another action of the same update.
	groups := finding.Group(fs)
	t.Action = top.Action
	for _, g := range groups {
		if slices.Contains(g.FindingKeys, top.Key) {
			t.Action = g.Action
			break
		}
	}
	// A repo and Homebrew have one action that covers every finding with a
	// fix. It is the main action only when the most urgent finding has a fix:
	// a malicious package must be removed and a flaw with no fix cannot be
	// updated away, so then that finding's action comes first and the
	// combined action follows it (controller ruling on the plan, Task 1).
	// Homebrew is the one exception: when the most urgent finding has an
	// unknown fix, the person cannot act on it now, while brew upgrade fixes
	// the others at once, so the upgrade leads and the advisory follows
	// (design 2026-12-07, goal 3). A repo keeps the rule, because its
	// combined action is a plan of steps, not one command.
	var combined *finding.Action
	switch kind {
	case KindHomebrew:
		if a, ok := brewAction(fs); ok {
			combined = &a
		}
	case KindRepo:
		combined = &finding.Action{
			Type:  finding.ActionBumpDependency,
			Title: "Update the dependencies of " + filepath.Base(repoOf(top.Component)),
			Steps: []string{},
		}
	}
	t.Actions = []finding.Action{}
	if combined != nil && hasFix(top.Action) {
		t.Action = *combined
	} else if combined != nil && kind == KindHomebrew && top.Action.Type == finding.ActionCheckAdvisory {
		// The upgrade fixes other findings now, so it leads (design
		// 2026-12-07, goal 3), but it leaves the most urgent one: the
		// step says so, as BrewNoCommandStep does for a name left out, so
		// that the card does not look fixed by the one command and an
		// agent does not stop after it (review of 2026-12-07).
		lead := *combined
		lead.Steps = append(slices.Clone(lead.Steps), UpgradeLeavesAnUnknownFix)
		t.Action = lead
		// The lead is the combined action with one more step, so the
		// combined action is not listed a second time.
		combined = nil
	}
	for _, a := range []*finding.Action{&t.Action, combined} {
		if a != nil && !slices.ContainsFunc(t.Actions, func(b finding.Action) bool { return sameAction(*a, b) }) {
			t.Actions = append(t.Actions, *a)
		}
	}
	for _, g := range groups {
		if !slices.ContainsFunc(t.Actions, func(a finding.Action) bool { return sameAction(a, g.Action) }) {
			t.Actions = append(t.Actions, g.Action)
		}
	}
	if kind == KindRepo {
		t.Plan = buildPlan(fs, now)
		t.DependabotURL = DependabotURL(repoOf(top.Component))
	}
	onlyAdvisory := !slices.ContainsFunc(fs, func(f finding.Finding) bool { return f.Action.Type != finding.ActionCheckAdvisory })
	updates := ""
	if kind == KindApp {
		// fs is most urgent first, so the first entry found is the one of the
		// most urgent finding that has one.
		for _, f := range fs {
			if f.App != nil {
				t.Description, t.ReleaseNotesURL, t.HomepageURL = f.App.Description, f.App.ReleaseNotesURL, f.App.HomepageURL
				updates = f.App.Updates
				break
			}
		}
	}
	e := effort(t.Action, kind, top.Component, t.Plan, onlyAdvisory, updates)
	t.Effort = Label{Code: e, Label: effortLabels[e]}
	if isEntry {
		// An entry has one action, whatever its findings: the one step that
		// the person does for the FROM line, the containers or the images
		// (rulings R562 and R564). It takes the place of the actions above.
		fillEntry(&t, entry, fs)
	}

	flaws, critical := map[string]bool{}, map[string]bool{}
	paths := map[string]map[string]bool{}
	for _, f := range fs {
		flaws[f.VulnID] = true
		if f.Severity.Level == feed.SeverityCritical {
			critical[f.VulnID] = true
		}
		t.FindingKeys = append(t.FindingKeys, f.Key)
		area := areaOf(f.Component.Kind)
		p := f.Component.Location.Path
		if f.Component.Kind == inventory.KindImagePackage {
			p = f.Component.Location.ImageRef
		}
		if paths[area] == nil {
			paths[area] = map[string]bool{}
		}
		paths[area][p] = true
	}
	t.Flaws, t.Critical = len(flaws), len(critical)
	t.FlawList, t.Counts = flawList(fs, t.Name)
	t.Note = engineNote(t.Name, fs)
	sort.Strings(t.FindingKeys)
	for area, set := range paths {
		list := make([]string, 0, len(set))
		for p := range set {
			list = append(list, p)
		}
		sort.Strings(list)
		t.Paths[area] = list
	}
	return t
}

// describe returns the name and the location that the app shows for a thing.
// The things design leaves them to the builder; they are the words the person
// knows the unit by, and they never hold the version.
func describe(c inventory.Component, kind string) (name, location string) {
	switch kind {
	case KindApp:
		return strings.TrimSuffix(filepath.Base(c.Location.Path), ".app"), c.Location.Path
	case KindMacOS:
		return "macOS", ""
	case KindSafari:
		return "Safari", ""
	case KindHomebrew:
		return "Homebrew", ""
	case KindRuntime:
		// A Go toolchain in the module cache is a copy that Go downloaded
		// by itself; "go 1.25" reads as a Go that the person installed
		// (R664). The name only changes, not the ID, which holds the line,
		// so the name names the line too: two toolchains of one line are
		// one thing.
		if manager(c) == inventory.ManagerGoToolchain {
			return "Go toolchain " + majorLine(c), manager(c)
		}
		return sourceOr(c) + " " + majorLine(c), manager(c)
	case KindExtension:
		return c.Name, extensionHost(c)
	case KindRepo:
		repo := repoOf(c)
		return filepath.Base(repo), repo
	case KindImage:
		return c.Location.ImageRef, ""
	}
	return c.Name, c.Location.Path
}

// thingVersion is the installed version of a thing, or "" when the findings
// do not name one version. A repo, a Docker thing, an image and the Homebrew
// thing hold many products under one fixed ID. The products of one scan may
// agree, but the next scan may hold another one, and a change of version
// would then read as an update of a thing that was not updated. So they have
// none. The engine finding of a host browser carries the version of its app,
// not its own (AppInfo.HostVersion); one from an older build has no such
// version, and then the answer is "" and not a wrong one.
func thingVersion(kind string, fs []finding.Finding) string {
	switch kind {
	case KindRepo, KindDocker, KindDockerEntry, KindImage, KindHomebrew:
		return ""
	}
	version, name := "", ""
	for i, f := range fs {
		v := f.Component.Version
		own := true
		if a := f.Component.App; a != nil && a.HostProduct != "" {
			v, own = a.HostVersion, false
		}
		if i > 0 && v != version {
			return ""
		}
		if own {
			if name != "" && f.Component.Name != name {
				return ""
			}
			name = f.Component.Name
		}
		version = v
	}
	return version
}

// whenRank orders the time words, Today first.
var whenRank = map[string]int{Later: 1, ThisWeek: 2, Today: 3}

// when returns the time word of a thing from its most urgent finding (things
// design, section 3.2): notify is Today, top is This week, list is Later. A
// due engine finding of a host browser is Today although its tier is top,
// because board D shows "Update Arc" in Today (ruling R66).
func when(fs []finding.Finding) string {
	out := Later
	for _, f := range fs {
		switch {
		case f.Tier == finding.Notify || finding.EngineDue(f):
			return Today
		case f.Tier == finding.Top:
			out = ThisWeek
		}
	}
	return out
}

// topTier returns the findings of the highest tier of a thing, in their
// order. The time word comes from the most urgent finding (when), so these
// are the findings that put the thing in its time word: a thing in "later"
// whose reason came from another finding would say why something else is
// urgent.
func topTier(fs []finding.Finding) []finding.Finding {
	best := 0
	for _, f := range fs {
		best = max(best, tierRank[f.Tier])
	}
	out := make([]finding.Finding, 0, len(fs))
	for _, f := range fs {
		if tierRank[f.Tier] == best {
			out = append(out, f)
		}
	}
	return out
}

// reason returns the strongest reason of a thing (things design, section
// 3.2) from the findings of its highest tier (topTier). The first four
// reasons count only from certain findings: a finding that is not sure says
// only that the thing may be behind, so a guess never shows as "Used in real
// attacks" (doubt-means-not-sure). An exposed finding is reachable only at
// tier top or notify: a high flaw is listed even when exposed (main design
// 7.2), and "Reachable from the internet" beside "later" would say that it
// is urgent while the time word says it is not (agent dry run, T6).
//
// A flaw of an image that nothing runs and nothing ships gives none of the
// first four reasons, so "Used in real attacks" never says that it can do
// harm now (spec 2, anti-goal 2). A thing whose findings of this tier all
// are such flaws, with no doubt among them, is unused when every image is
// unused, else used only to build (ruling R563, as the controller narrowed
// it on Task 7).
//
// A critical reason whose critical flaws all are in dev dependencies is
// critical_dev, so the row says that the flaw is in a tool that builds or
// tests the code and not in the app (ruling R668). A package with no
// dependency data counts as runtime, because missing data never lowers
// urgency.
func reason(fs []finding.Finding) string {
	var malicious, exploited, reachable, critical, criticalRuntime, doubt bool
	onlyEOL, notRun, buildOnly := true, len(fs) > 0, false
	for _, f := range fs {
		if !finding.FactsOf(f).ImageUnused {
			notRun = false
		} else if f.Component.Docker.Use == inventory.UseBuildStage {
			buildOnly = true
		}
	}
	for _, f := range fs {
		if f.Kind != finding.KindEOL {
			onlyEOL = false
		}
		if f.Confidence != match.Certain {
			doubt = true
			continue
		}
		if finding.FactsOf(f).ImageUnused {
			continue
		}
		// The malicious test is the one of finding.buildAction: the kind
		// of the record.
		malicious = malicious || f.Kind == finding.KindMalicious
		exploited = exploited || finding.Exploited(finding.FactsOf(f))
		reachable = reachable || f.Exposed && (f.Tier == finding.Top || f.Tier == finding.Notify)
		if f.Severity.Level == feed.SeverityCritical {
			critical = true
			// The dev flag of the tier rule: FactsOf leaves it false with
			// no dependency data, so such a package counts as runtime.
			criticalRuntime = criticalRuntime || !finding.FactsOf(f).Dev
		}
	}
	switch {
	case malicious:
		return ReasonMalicious
	case exploited:
		return ReasonExploited
	case reachable:
		return ReasonReachable
	case critical && !criticalRuntime:
		return ReasonCriticalDev
	case critical:
		return ReasonCritical
	case doubt:
		return ReasonMayBeBehind
	case notRun && buildOnly:
		return ReasonBuildOnly
	case notRun:
		return ReasonUnused
	case onlyEOL:
		return ReasonOutOfSupport
	}
	return ReasonSecurityFix
}

// The exposure reasons of internal/inventory/ports. ports does not export
// them and its reason for an open port ends in the port number.
const exposureInternetContent = "opens internet content"

// reachableDetail says why a reachable thing is reachable: the exposure reason
// of its most urgent exposed finding that is certain, the same findings that
// give the reason. fs is most urgent first. An exposure reason that this code
// does not know keeps its engine text after the name.
//
// The sentence names the thing by Thing.Name (ruling R104), except for the
// Homebrew thing: its name is the group "Homebrew", and "Homebrew listens on
// port 5432" is untrue, so it names the formula or cask of the finding that
// gives the detail (ruling R133).
func reachableDetail(t Thing, fs []finding.Finding) string {
	for _, f := range fs {
		if !f.Exposed || f.Confidence != match.Certain || f.ExposedReason == "" {
			continue
		}
		name := t.Name
		if t.Kind == KindHomebrew {
			name = homebrewName(f.Component)
		}
		if f.ExposedReason == exposureInternetContent {
			return name + " opens web pages"
		}
		return name + " " + f.ExposedReason
	}
	return ""
}

// homebrewName returns the name that Homebrew knows a component by: the Cellar
// folder of a Homebrew runtime, as finding.FormulaIdentity gives it, else the
// formula or cask name that match.Resolve keeps in SourceID.
func homebrewName(c inventory.Component) string {
	if homebrewRuntime(c) {
		return finding.FormulaIdentity(c).Name
	}
	return sourceOr(c)
}

// brewAction returns the one command that upgrades every formula, cask and
// Homebrew runtime of the thing whose finding has a fix. The action type of
// such a finding varies: a cask or a formula that the mapping links to a
// product, and a Homebrew runtime, are matched against upstream records and
// get update_app, but brew upgrade is still how the person updates them. A
// formula or cask is named by SourceID, the Homebrew name that match.Resolve
// keeps; a runtime by its Cellar folder, as finding.FormulaIdentity gives
// it. It is false when no finding has a fix; the action of the most urgent
// finding then stays.
func brewAction(fs []finding.Finding) (finding.Action, bool) {
	formulas, casks := map[string]bool{}, map[string]bool{}
	skipped := 0
	for _, f := range fs {
		if !hasFix(f.Action) {
			continue
		}
		// A name that is not a safe word is left out of the command, as the
		// action of its finding leaves it out (R650).
		switch {
		case f.Component.Kind == inventory.KindCask:
			if n := sourceOr(f.Component); feed.ValidCaskToken(n) {
				casks[n] = true
			} else {
				skipped++
			}
		case homebrewRuntime(f.Component):
			if n := finding.FormulaIdentity(f.Component).Name; feed.ValidFormulaName(n) {
				formulas[n] = true
			} else {
				skipped++
			}
		default:
			if n := sourceOr(f.Component); feed.ValidFormulaName(n) {
				formulas[n] = true
			} else {
				skipped++
			}
		}
	}
	var parts []string
	if len(formulas) > 0 {
		parts = append(parts, "brew upgrade "+strings.Join(sorted(formulas), " "))
	}
	if len(casks) > 0 {
		parts = append(parts, "brew upgrade --cask "+strings.Join(sorted(casks), " "))
	}
	if len(parts) == 0 {
		return finding.Action{}, false
	}
	steps := []string{}
	if skipped > 0 {
		// The thing must not look fixed by the command while a finding of a
		// package with no command stays (R650). The name is not repeated,
		// because it is not safe to paste.
		steps = append(steps, finding.BrewNoCommandStep)
	}
	return finding.Action{
		Type:    finding.ActionBrewUpgrade,
		Title:   "Upgrade Homebrew packages",
		Command: strings.Join(parts, " && "),
		Steps:   steps,
	}, true
}

// UpgradeLeavesAnUnknownFix is the step of a Homebrew upgrade that leads a
// thing whose most urgent finding has an unknown fix. It names no package,
// as BrewNoCommandStep names none.
const UpgradeLeavesAnUnknownFix = "This command does not fix every package: the data names no upgrade target for at least one of them. Read its advisory below."

// hasFix reports whether an action fixes its finding by an update. A
// malicious package is removed, remove_or_mitigate means that no fix exists,
// and check_advisory means that Flare cannot tell which version fixes it.
func hasFix(a finding.Action) bool {
	return a.Type != finding.ActionRemoveOrMitigate && a.Type != finding.ActionRemovePackage &&
		a.Type != finding.ActionCheckAdvisory
}

// sorted gives the names in a fixed order, so the command is the same on
// every scan and does not depend on map order.
func sorted(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sameAction compares two actions field by field, because Action holds a
// slice and so cannot be compared with ==.
func sameAction(a, b finding.Action) bool {
	return a.Type == b.Type && a.Title == b.Title && a.Command == b.Command && a.Folder == b.Folder && slices.Equal(a.Steps, b.Steps)
}

// effort returns the effort code of a thing (things design, section 3.3).
// A repo takes its effort from its plan before anything else (repo fix plan
// design, section 3, as ruling R716 changes it): "One command" when the
// plan has only update and refresh steps, each has a command, and the whole
// plan is one command; "Update" when it has more commands; else "Code
// change". A remove step, a
// new major, a step with no command or a Go version step asks the person to
// change code, and so does a pip step, whose fix is the pin in the requirements file
// and which has only an optional check, no command (ruling R176). A repo
// whose most urgent package has no fix is "Code change" too, because its
// plan can still hold updates that the person can do now (review of the
// plan, fix round 1). A repo whose every finding has an unknown fix
// (onlyAdvisory) is "Check the advisory", as any other thing whose main
// action is check_advisory: its plan has only the advisory steps, and "Code
// change" would ask for a change that Flare cannot name (ruling R464).
//
// For any other thing the type of the main action comes first, because the
// main action fixes the most urgent finding: an image of an older build
// whose most urgent finding has no fix has "No fix yet", not "Rebuild". An
// entry of the Docker group gets its effort from its entry kind
// (fillEntry). An update of the engine
// of a host browser is a check for an update: its type is update_app, so the
// component of the most urgent finding, top, tells it apart. Otherwise the
// kind decides.
func effort(a finding.Action, kind string, top inventory.Component, plan []PlanFolder, onlyAdvisory bool, updates string) string {
	if kind == KindRepo {
		if onlyAdvisory {
			return EffortCheckAdvisory
		}
		if !onlyUpdates(plan) {
			return EffortCodeChange
		}
		// "One command" is true only when the plan holds one command in
		// all: with more, an agent that ran the first command stopped
		// before the urgent flaw of a later step (dry run 4, P1). A plan
		// of more commands is still updates only, so it takes the words
		// of an update (ruling R716).
		if planCommands(plan) == 1 {
			return EffortOneCommand
		}
		return EffortUpdate
	}
	switch a.Type {
	case finding.ActionRelaunch:
		return EffortRelaunch
	case finding.ActionUpdateOS:
		// The update_os of the Python of the Command Line Tools comes through
		// Software Update too, but it installs without a restart.
		if top.Kind != inventory.KindOS {
			return EffortUpdate
		}
		return EffortRestart
	case finding.ActionRemoveOrMitigate:
		return EffortNoFix
	case finding.ActionCheckAdvisory:
		return EffortCheckAdvisory
	}
	if a.Type == finding.ActionUpdateApp && top.App != nil && top.App.HostProduct != "" {
		return EffortCheckUpdate
	}
	// How an app updates decides the effort of its main update (R507). A
	// homebrew_only app is one command only when the action has one.
	if kind == KindApp && a.Type == finding.ActionUpdateApp {
		// A copy that the App Store installed gets its update there, whatever
		// the entry says: the same app can also be a direct download, so
		// only the receipt of this copy knows (R737). top is the component
		// of the main action; the engine of a host browser has returned
		// above, and its component never carries the flag.
		if top.App != nil && top.App.AppStore {
			return EffortAppStore
		}
		switch {
		case updates == feed.UpdatesAppStore:
			return EffortAppStore
		case updates == feed.UpdatesVendorDownload:
			return EffortDownload
		case updates == feed.UpdatesHomebrewOnly && a.Command != "":
			return EffortOneCommand
		}
	}
	switch kind {
	case KindHomebrew:
		return EffortOneCommand
	case KindImage:
		return EffortRebuild
	}
	return EffortUpdate
}

// onlyUpdates reports whether a plan has only update and refresh steps, each
// with a command for every package, and no pip folder: the fix of a pip
// folder is an edit of the requirements file, and its pip install -r is only
// a check.
func onlyUpdates(plan []PlanFolder) bool {
	if len(plan) == 0 {
		return false
	}
	for _, f := range plan {
		if f.Tool == finding.ToolPip {
			return false
		}
		for _, s := range f.Steps {
			if s.Kind != StepUpdate && s.Kind != StepRefresh || len(s.Commands) == 0 ||
				slices.ContainsFunc(s.Packages, func(p PlanPackage) bool { return p.NoCommand }) {
				return false
			}
		}
	}
	return true
}

// planCommands counts the commands of every step of every folder of a plan.
// A go get step counts its go mod tidy, and a split pnpm step both of its
// commands, because the person runs each of them. A folder runs its
// commands once more for each linked worktree folded into it (SameIn,
// R611), because each copy has its own lock file.
func planCommands(plan []PlanFolder) int {
	n := 0
	for _, f := range plan {
		for _, s := range f.Steps {
			n += len(s.Commands) * (1 + len(f.SameIn))
		}
	}
	return n
}

// tierRank and severityRank copy the orders of package finding, which does
// not export them.
var tierRank = map[string]int{finding.Hidden: 1, finding.List: 2, finding.Top: 3, finding.Notify: 4}

var severityRank = map[string]int{
	feed.SeverityUnknown:  0,
	feed.SeverityLow:      1,
	feed.SeverityMedium:   2,
	feed.SeverityHigh:     3,
	feed.SeverityCritical: 4,
}

// compareUrgency orders two findings as finding.Group orders its groups:
// tier, then exploited (KEV or a vendor note, ruling R69), then exposed, then
// severity, then EPSS. It returns 1 when a is more urgent, -1 when b is, and
// 0 on a tie.
func compareUrgency(a, b finding.Finding) int {
	ea, eb := finding.Exploited(finding.FactsOf(a)), finding.Exploited(finding.FactsOf(b))
	switch {
	case tierRank[a.Tier] != tierRank[b.Tier]:
		return sign(tierRank[a.Tier] > tierRank[b.Tier])
	case ea != eb:
		return sign(ea)
	case a.Exposed != b.Exposed:
		return sign(a.Exposed)
	case severityRank[a.Severity.Level] != severityRank[b.Severity.Level]:
		return sign(severityRank[a.Severity.Level] > severityRank[b.Severity.Level])
	case a.EPSS != b.EPSS:
		return sign(a.EPSS > b.EPSS)
	}
	return 0
}

// MoreUrgent orders the findings of one thing; the key makes the order
// total, so the main action does not depend on the order of the input. The
// MCP server lists the findings of a thing in this order too, so the agent
// reads them in the order that picked the main action.
func MoreUrgent(a, b finding.Finding) bool {
	if c := compareUrgency(a, b); c != 0 {
		return c > 0
	}
	return a.Key < b.Key
}

// sign turns "a comes first" into the 1 or -1 of compareUrgency, so each
// case of the switch reads as one comparison.
func sign(aFirst bool) int {
	if aFirst {
		return 1
	}
	return -1
}
