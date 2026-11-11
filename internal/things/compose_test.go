package things

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// groupFindings gives one finding for each section of the Docker group, an
// app finding and an image finding of an older build, which stay at the top
// level.
func groupFindings() []finding.Finding {
	const appDF, apiDF = "/code/app/Dockerfile", "/code/api/Dockerfile"
	inUse := func(u inventory.DockerUse) inventory.DockerUse { u.Use = inventory.UseUsed; return u }
	apiBase := fromBase(apiDF, "node:16", inventory.StageShipped)
	apiBase.Location.Repo = "/code/api"
	containers := []inventory.ContainerRef{{Name: "web-1", State: "running"}, {Name: "web-2", State: "exited"}}
	compose := inventory.ComposeRef{Files: []string{"/code/app/compose.yaml"}, Service: "cache", Image: "redis:7"}
	return []finding.Finding{
		fnd(app("/Applications/Arc.app", "1.0"), "CVE-9", feed.SeverityHigh, fix("1.1")),
		fnd(used("web:1", "openssl", inUse(inventory.DockerUse{Containers: containers, Pull: "web:1"})), "CVE-1", feed.SeverityHigh, fix("3.0.13"), kev),
		fnd(fromBase(appDF, "node:16", inventory.StageShipped), "eol:nodejs:16", feed.SeverityUnknown, eol),
		fnd(used("node:16", "openssl", inUse(inventory.DockerUse{Froms: []inventory.FromRef{fromLine(appDF, "node:16", true)}})), "CVE-1", feed.SeverityCritical, fix("3.0.13")),
		fnd(used("golang:1.25", "openssl", inventory.DockerUse{Use: inventory.UseBuildStage, Froms: []inventory.FromRef{fromLine(appDF, "golang:1.25", false)}}), "CVE-2", feed.SeverityMedium, fix("3.0.13")),
		fnd(used("app:dev", "openssl", inUse(inventory.DockerUse{Built: true, Repo: "/code/app"})), "CVE-3", feed.SeverityMedium, fix("3.0.13")),
		fnd(apiBase, "eol:nodejs:16", feed.SeverityUnknown, eol),
		fnd(used("redis:7", "openssl", inUse(inventory.DockerUse{Compose: []inventory.ComposeRef{compose}, Pull: "redis:7"})), "CVE-4", feed.SeverityMedium, fix("3.0.13")),
		fnd(used("tool:dev", "openssl", inUse(inventory.DockerUse{Built: true})), "CVE-5", feed.SeverityMedium, fix("3.0.13")),
		fnd(used("web:1", "glibc", inUse(inventory.DockerUse{Containers: containers, Pull: "web:1"})), "CVE-6", feed.SeverityHigh, noFixYet),
		fnd(used("misc:1", "openssl", inventory.DockerUse{}), "CVE-7", feed.SeverityMedium, fix("3.0.13")),
		fnd(used("old:1", "openssl", inventory.DockerUse{Use: inventory.UseUnused}), "CVE-1", feed.SeverityHigh, fix("3.0.13")),
		fnd(imagePkg("legacy:1", "openssl"), "CVE-8", feed.SeverityMedium, fix("3.0.13")),
	}
}

func TestComposeMakesOneGroupInTheViewOrder(t *testing.T) {
	const appDF = "/code/app/Dockerfile"
	list := Build(groupFindings())
	nc := []inventory.NotChecked{
		{Kind: inventory.KindBaseImage, Name: "redis:6", Location: appDF, Reason: inventory.ReasonImageNotPulled},
		{Kind: inventory.KindBaseImage, Name: "-bad", Location: "/code/other/Dockerfile", Reason: inventory.ReasonImageNotPulled},
	}
	out := Compose(list, nc)

	// The group sits where its most urgent entry was, and every other thing
	// keeps its order.
	var want []string
	var entries []Thing
	for _, th := range list {
		if th.Kind != KindDockerEntry {
			want = append(want, th.ID)
			continue
		}
		if len(entries) == 0 {
			want = append(want, GroupID)
		}
		entries = append(entries, th)
	}
	if got := ids(out); !slices.Equal(got, want) {
		t.Fatalf("top-level things = %v, want %v", got, want)
	}
	var g Thing
	for _, th := range out {
		if th.ID == GroupID {
			g = th
		}
	}
	if g.Kind != KindDocker || g.Place != PlaceMac || g.Name != "Docker images" || g.Docker == nil {
		t.Fatalf("group = %+v, want the docker group thing", g)
	}
	top := entries[0]
	if g.When != top.When || g.Reason != top.Reason || g.Effort != top.Effort || !sameAction(g.Action, top.Action) {
		t.Errorf("group when %q, reason %v, effort %v, action %+v; want those of its first entry %s", g.When, g.Reason, g.Effort, g.Action, top.ID)
	}
	// The app picks the main entry by the engine's rule, which needs the
	// order of the list; the view holds the entries in another order.
	if !slices.Equal(g.Docker.Order, ids(entries)) {
		t.Errorf("group order = %v, want the entries in the order of the list %v", g.Docker.Order, ids(entries))
	}
	if len(g.Actions) != len(entries) || len(g.FlawList) != 0 {
		t.Errorf("group has %d actions and %d flaws in its list, want %d and 0", len(g.Actions), len(g.FlawList), len(entries))
	}
	var keys []string
	flaws := map[string]bool{}
	for _, e := range entries {
		keys = append(keys, e.FindingKeys...)
		for _, fl := range e.FlawList {
			flaws[fl.ID] = true
		}
	}
	slices.Sort(keys)
	if !slices.Equal(g.FindingKeys, keys) {
		t.Errorf("group keys = %v, want every key of its entries %v", g.FindingKeys, keys)
	}
	// CVE-1 is in three images; it counts once.
	if g.Flaws != len(flaws) || g.Flaws != 8 || g.Counts.Critical != 1 || g.Critical != 1 || g.Counts.Exploited != 1 {
		t.Errorf("group flaws %d, critical %d, counts %+v; want 8 flaws, each once, 1 critical and 1 exploited", g.Flaws, g.Critical, g.Counts)
	}
	if g.NotChecked != "" {
		t.Errorf("group not checked = %q, want none while its entries were checked", g.NotChecked)
	}

	d := g.Docker
	type line struct {
		dockerfile, ref, stage string
		entries                []string
	}
	var repos []string
	var lines []line
	var repoBuilt []string
	for _, r := range d.Repos {
		repos = append(repos, r.Name+" "+r.Location)
		for _, l := range r.Lines {
			lines = append(lines, line{l.Dockerfile, l.Ref, l.Stage, ids(l.Entries)})
		}
		repoBuilt = append(repoBuilt, ids(r.Built)...)
	}
	if want := []string{"api /code/api", "app /code/app"}; !slices.Equal(repos, want) {
		t.Errorf("repos = %v, want %v", repos, want)
	}
	wantLines := []line{
		{"/code/api/Dockerfile", "node:16", inventory.StageShipped, []string{"docker|from|/code/api/Dockerfile|0|node|tag"}},
		{appDF, "node:16", inventory.StageShipped, []string{"docker|from|" + appDF + "|0|node|tag", "docker|from|" + appDF + "|0|node|pull"}},
		{appDF, "golang:1.25", inventory.StageBuild, []string{"docker|from|" + appDF + "|0|golang|pull"}},
	}
	if !reflect.DeepEqual(lines, wantLines) {
		t.Errorf("FROM lines = %v, want %v", lines, wantLines)
	}
	sections := map[string][]string{
		"repo built": repoBuilt, "containers": ids(d.Containers), "built": ids(d.Built),
		"no fix": ids(d.NoFix), "other": ids(d.Others), "unused": ids(d.Unused),
	}
	wantSections := map[string][]string{
		"repo built": {"docker|built|app:dev"},
		"containers": {"docker|containers|web:1", "docker|compose|redis:7"},
		"built":      {"docker|built|tool:dev"},
		"no fix":     {"docker|no_fix|Debian|glibc"},
		"other":      {"docker|image|misc:1"},
		"unused":     {"docker|unused"},
	}
	if !reflect.DeepEqual(sections, wantSections) {
		t.Errorf("sections = %v, want %v", sections, wantSections)
	}
	wantFrom := []DockerFrom{
		{Dockerfile: appDF, Ref: "redis:6", Repo: "/code/app", Command: "docker pull 'redis:6'"},
		{Dockerfile: "/code/other/Dockerfile", Ref: "-bad"},
	}
	if !reflect.DeepEqual(d.NotChecked, wantFrom) {
		t.Errorf("not checked = %+v, want %+v", d.NotChecked, wantFrom)
	}
	if want := (DockerSummary{Dockerfiles: 2, Repos: 2, Running: 1, Stopped: 1, UnusedImages: 1}); d.Summary != want || d.DockerOff {
		t.Errorf("summary = %+v, docker off %v; want %+v and Docker on", d.Summary, d.DockerOff, want)
	}

	t.Run("with Docker off the group lists no FROM line as not pulled", func(t *testing.T) {
		off := append(slices.Clone(nc), inventory.NotChecked{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning})
		g := Compose(list, off)
		for _, th := range g {
			if th.ID == GroupID && (!th.Docker.DockerOff || len(th.Docker.NotChecked) != 0) {
				t.Errorf("docker off %v, not checked %+v; want Docker off and no line", th.Docker.DockerOff, th.Docker.NotChecked)
			}
		}
	})
	t.Run("the group is not checked only when every entry is kept", func(t *testing.T) {
		kept := slices.Clone(list)
		for i := range kept {
			if kept[i].Kind == KindDockerEntry {
				kept[i].NotChecked = inventory.ReasonDockerNotRunning
			}
		}
		if g := Compose(kept, nil); g[slices.Index(ids(g), GroupID)].NotChecked != inventory.ReasonDockerNotRunning {
			t.Errorf("group = %+v, want it not checked when every entry is", g)
		}
	})
	t.Run("an entry put aside with Tomorrow does not lead the group", func(t *testing.T) {
		aside := slices.Clone(list)
		first := slices.IndexFunc(aside, func(th Thing) bool { return th.Kind == KindDockerEntry })
		until := time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
		aside[first].TomorrowUntil = &until
		next := first + 1 + slices.IndexFunc(aside[first+1:], func(th Thing) bool { return th.Kind == KindDockerEntry })
		got := Compose(aside, nil)
		g := got[slices.Index(ids(got), GroupID)]
		if g.When != aside[next].When || !sameAction(g.Action, aside[next].Action) || g.TomorrowUntil != nil {
			t.Errorf("group when %q, action %q, put aside %v; want those of %s, not put aside", g.When, g.Action.Title, g.TomorrowUntil, aside[next].ID)
		}
		// The group sits where its main entry was.
		var before []string
		for _, th := range aside[:next] {
			if th.Kind != KindDockerEntry {
				before = append(before, th.ID)
			}
		}
		if at := slices.Index(ids(got), GroupID); !slices.Equal(ids(got)[:at], before) {
			t.Errorf("things before the group = %v, want %v", ids(got)[:at], before)
		}
	})
	t.Run("a group whose entries are all put aside ends with the first mark", func(t *testing.T) {
		aside := slices.Clone(list)
		late, early := time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC), time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC)
		var last int
		for i := range aside {
			if aside[i].Kind == KindDockerEntry {
				aside[i].TomorrowUntil, last = &late, i
			}
		}
		aside[last].TomorrowUntil = &early
		got := Compose(aside, nil)
		g := got[slices.Index(ids(got), GroupID)]
		if g.TomorrowUntil == nil || !g.TomorrowUntil.Equal(early) || g.When != aside[last].When || !sameAction(g.Action, aside[last].Action) {
			t.Errorf("group put aside until %v, when %q, action %q; want %v and those of %s", g.TomorrowUntil, g.When, g.Action.Title, early, aside[last].ID)
		}
	})
	t.Run("two stages that start from one ref are two lines", func(t *testing.T) {
		a, b := fromBase(appDF, "node:18", inventory.StageShipped), fromBase(appDF, "node:18", inventory.StageBuild)
		a.BaseImage.StageName, b.BaseImage.StageName = "a", "b"
		got := Compose(Build([]finding.Finding{
			fnd(a, "eol:nodejs:18", feed.SeverityUnknown, eol), fnd(b, "eol:nodejs:18b", feed.SeverityUnknown, eol),
		}), nil)
		var stages []string
		for _, l := range got[0].Docker.Repos[0].Lines {
			stages = append(stages, l.StageID+" "+l.Stage)
		}
		if want := []string{"a shipped", "b build"}; !slices.Equal(stages, want) {
			t.Errorf("lines = %v, want %v", stages, want)
		}
	})
	t.Run("a list with no entry has no group", func(t *testing.T) {
		plain := Build(groupFindings()[:1])
		if got := Compose(plain, nc); !slices.Equal(ids(got), ids(plain)) {
			t.Errorf("things = %v, want %v with no group", ids(got), ids(plain))
		}
	})
}

func TestFlattenGivesBackTheEntries(t *testing.T) {
	list := Build(groupFindings())
	// A kept entry, an entry whose kind a later build added and an entry
	// with no entry data must not drop out of the view.
	kept := list[slices.IndexFunc(list, func(th Thing) bool { return th.Kind == KindDockerEntry })]
	kept.ID, kept.NotChecked = "docker|containers|kept:1", inventory.ReasonDockerNotRunning
	future := Thing{ID: "docker|future|x", Kind: KindDockerEntry, Entry: &DockerEntry{Entry: "future", Commands: []DockerCommand{}}}
	bare := Thing{ID: "docker|bare", Kind: KindDockerEntry}
	list = append(list, kept, future, bare)

	composed := Compose(list, nil)
	body, err := json.Marshal(composed)
	if err != nil {
		t.Fatal(err)
	}
	var read []Thing
	if err := json.Unmarshal(body, &read); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]Thing{"in memory": Flatten(composed), "after JSON": Flatten(read)} {
		a, b := ids(got), ids(list)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("%s: flat IDs = %v, want %v", name, a, b)
		}
		if slices.Contains(a, GroupID) {
			t.Errorf("%s: the flat list holds the group", name)
		}
	}
	for _, th := range Flatten(read) {
		if th.ID == kept.ID && th.NotChecked != inventory.ReasonDockerNotRunning {
			t.Errorf("kept entry = %+v, want it with its reason", th)
		}
	}
	if got := Flatten(list); !slices.Equal(ids(got), ids(list)) {
		t.Errorf("a list with no group = %v, want it as it is", ids(got))
	}
}
