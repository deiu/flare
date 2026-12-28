package finding

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/match"
)

// TestAnAppActionNamesTheAppAsThePersonKnowsIt checks that the title of an
// app's action names the app by its bundle name, as the thing does, and not
// by the mapping ID: "Update Cursor", not "Update cursor". The title is the
// contract here, because the app shows it as written.
func TestAnAppActionNamesTheAppAsThePersonKnowsIt(t *testing.T) {
	cursor := func(path string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "cursor", Version: "2.9",
			Location: inventory.Location{Path: path},
			App:      &inventory.AppInfo{},
		}
	}
	pending := cursor("/Applications/Cursor.app")
	pending.Version = "3.1"
	pending.App = &inventory.AppInfo{UpdatePending: true, RunningVersion: "2.9"}
	tests := []struct {
		name    string
		c       inventory.Component
		decided string // the version that decided the match
		fixed   []string
		want    string
	}{
		{"an update", cursor("/Applications/Cursor.app"), "2.9", []string{"3.0"}, "Update Cursor to 3.0"},
		{"a relaunch", pending, "2.9", []string{"3.0"}, "Relaunch Cursor"},
		{"no fix", cursor("/Applications/Cursor.app"), "2.9", nil, "No fix exists: remove Cursor or limit its use"},
		{"a bundle name with a space", func() inventory.Component {
			c := cursor("/Applications/Google Chrome.app")
			c.Name = "chrome"
			return c
		}(), "2.9", []string{"3.0"}, "Update Google Chrome to 3.0"},
		{"a path that is not a bundle keeps the product name", cursor(""), "2.9", []string{"3.0"}, "Update cursor to 3.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := match.Match{
				Component: tt.c,
				Record:    feed.Record{ID: "CVE-2026-0100", Kind: feed.KindVuln},
				Affected:  feed.Affected{Action: feed.Action{Type: ActionUpdateApp, FixedVersions: tt.fixed}},
				Version:   tt.decided, Confidence: match.Certain,
			}
			if got := Build([]match.Match{m}, nil, now)[0].Action.Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestAnUnknownFixSendsThePersonToTheAdvisory checks M3 of the agent dry run:
// when the data cannot tell which versions have the flaw, the action says so
// and names the advisory, and "no fix exists" stays for a fix that the data
// proves missing. The type is the contract that the things read; the title is
// the text the app shows.
func TestAnUnknownFixSendsThePersonToTheAdvisory(t *testing.T) {
	iterm := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "iterm2", Version: "3.5.0",
		Location: inventory.Location{Path: "/Applications/iTerm.app"}, App: &inventory.AppInfo{},
	}
	arc := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "chrome", Version: "154.0.1",
		Location: inventory.Location{Path: "/Applications/Arc.app"}, App: &inventory.AppInfo{HostProduct: "arc"},
	}
	const link = "https://example.test/advisory"
	tests := []struct {
		name      string
		c         inventory.Component
		kind      string
		reason    string
		refs      []string
		wantType  string
		wantTitle string
		wantStep  string // a text that the one step holds, "" for no step check
	}{
		{"no range gives the advisory", iterm, feed.KindVuln, match.HintNoVersionRange, []string{link, "https://example.test/other"},
			ActionCheckAdvisory, "Flare cannot tell which versions of iTerm have this flaw: check the advisory", link},
		{"an inverted range gives the advisory", iterm, feed.KindVuln, match.ReasonRangeInverted, []string{link},
			ActionCheckAdvisory, "Flare cannot tell which versions of iTerm have this flaw: check the advisory", link},
		{"a record with no link names its ID", iterm, feed.KindVuln, match.HintNoVersionRange, nil,
			ActionCheckAdvisory, "Flare cannot tell which versions of iTerm have this flaw: check the advisory", "CVE-2026-0200"},
		{"the engine of a host browser names the host", arc, feed.KindVuln, match.HintNoVersionRange, []string{link},
			ActionCheckAdvisory, "Flare cannot tell which versions of Arc have this flaw: check the advisory", link},
		{"a proven no fix keeps remove or mitigate", iterm, feed.KindVuln, "", []string{link},
			ActionRemoveOrMitigate, "No fix exists: remove iTerm or limit its use", ""},
		{"a malicious package is still removed", npmComp("evil", "1.0.0"), feed.KindMalicious, match.HintNoVersionRange, []string{link},
			ActionRemovePackage, "Remove evil", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := match.Match{
				Component: tt.c,
				Record:    feed.Record{ID: "CVE-2026-0200", Kind: tt.kind, Refs: tt.refs},
				Affected:  feed.Affected{Action: feed.Action{Type: ActionUpdateApp}},
				Version:   tt.c.Version, Confidence: match.Certain,
			}
			if tt.reason != "" {
				m.Reasons, m.Confidence = []string{tt.reason}, match.NotSure
			}
			a := Build([]match.Match{m}, nil, now)[0].Action
			if a.Type != tt.wantType || a.Title != tt.wantTitle {
				t.Errorf("action = %s %q, want %s %q", a.Type, a.Title, tt.wantType, tt.wantTitle)
			}
			if tt.wantStep != "" && (len(a.Steps) != 1 || !strings.Contains(a.Steps[0], tt.wantStep)) {
				t.Errorf("steps = %q, want one step that names %s", a.Steps, tt.wantStep)
			}
			if tt.wantType == ActionCheckAdvisory && a.Command != "" {
				t.Errorf("command = %q, want none: Flare has no version to update to", a.Command)
			}
		})
	}
}

// TestDependencyFixFollowsTheLockFileAndTheDependencyPath checks the fix of a
// code dependency. The live QA of 2026-11-06 saw a pnpm repo told to run npm,
// indirect packages told to become direct dependencies with "npm install",
// and no word on the folder of a nested lock file. The command is the
// contract: the person copies it. A package that is indirect, or whose
// directness is unknown, must never get a command that adds it to the
// manifest (doubt-means-not-sure); it gets the refresh command of its tool,
// and a step that names the override key and the package that brings it in.
// No command may move a package to another manifest section, and a name or
// version that is not safe in single quotes gives no command.
func TestDependencyFixFollowsTheLockFileAndTheDependencyPath(t *testing.T) {
	const repo = "/code/mono"
	type dep struct {
		lock          string // relative to the repo, as the lock file scan stores it
		direct, known bool
		dev           bool
		chain         []string
		yarn          string
		workspace     bool
		devSection    bool
		noDep, noRepo bool // a component with no DepInfo, or with no repo
		requirers     []inventory.Requirer
		version       string               // the installed version, "0.0.1" when empty
		overrides     []inventory.Override // the overrides of the pnpm lock file for the name
	}
	tests := []struct {
		name      string
		eco, pkg  string
		d         dep
		fix       string
		wantCmd   string
		wantSteps []string // each must appear in some step
		noSteps   []string // none may appear in any step
		wantRunIn string   // the folder of the first step, "" for no such step
	}{
		{"npm direct", "npm", "next", dep{lock: "package-lock.json", direct: true, known: true}, "15.5.24",
			"npm install 'next@15.5.24'", nil, []string{"overrides"}, ""},
		{"npm direct dev dependency keeps its section", "npm", "vitest", dep{lock: "package-lock.json", direct: true, known: true, dev: true}, "1.6.1",
			"npm install 'vitest@1.6.1'", nil, nil, ""},
		{"npm shrinkwrap is npm", "npm", "next", dep{lock: "npm-shrinkwrap.json", direct: true, known: true}, "15.5.24",
			"npm install 'next@15.5.24'", nil, nil, ""},
		{"npm indirect names the top of the chain", "npm", "fast-xml-parser",
			dep{lock: "package-lock.json", known: true, chain: []string{"@aws-sdk/client-s3", "@aws-sdk/core", "fast-xml-parser"}}, "4.5.4",
			"npm update 'fast-xml-parser'", []string{"@aws-sdk/client-s3", `"overrides"`}, nil, ""},
		{"npm nested dev copy of a direct name is refreshed", "npm", "x",
			dep{lock: "package-lock.json", known: true, dev: true, chain: []string{"devtool", "x"}}, "1.0.1",
			"npm update 'x'", []string{"devtool", `"overrides"`}, []string{"--save-dev"}, ""},
		{"npm unknown directness", "npm", "leftpad", dep{lock: "package-lock.json"}, "1.3.1",
			"npm update 'leftpad'", []string{"npm install 'leftpad@1.3.1'", `"overrides"`}, nil, ""},
		{"npm with no lock file falls back to the ecosystem", "npm", "leftpad", dep{noDep: true}, "1.3.1",
			"npm update 'leftpad'", []string{"npm install 'leftpad@1.3.1'"}, []string{"Commit"}, ""},
		{"npm name that is not safe in a shell gives no command", "npm", "x'; rm -rf ~; '", dep{lock: "package-lock.json", direct: true, known: true}, "1.0.1",
			"", []string{"not safe"}, []string{"rm -rf"}, ""},
		{"npm name that reads as an option gives no command", "npm", "--global", dep{lock: "package-lock.json", known: true}, "1.0.1",
			"", []string{"not safe"}, nil, ""},
		{"pnpm direct", "npm", "next", dep{lock: "pnpm-lock.yaml", direct: true, known: true}, "15.5.24",
			"pnpm update 'next@15.5.24'", nil, nil, ""},
		{"pnpm indirect in a plain repo stays in its project", "npm", "fast-xml-parser", dep{lock: "pnpm-lock.yaml", known: true, version: "4.5.0"}, "4.5.4",
			"pnpm update 'fast-xml-parser'", []string{`"pnpm.overrides" in package.json`}, []string{"pnpm-workspace.yaml"}, ""},
		{"pnpm indirect runs in every workspace member", "npm", "fast-xml-parser", dep{lock: "pnpm-lock.yaml", known: true, workspace: true, version: "4.5.0"}, "4.5.4",
			"pnpm update -r 'fast-xml-parser'", []string{"pnpm-workspace.yaml"}, nil, ""},
		// An importer of the workspace lists the package (agent dry run, I1),
		// maybe a member and not the root, so the command runs in every
		// member, and no note doubts whether package.json lists it.
		{"pnpm direct in a workspace runs in every member", "npm", "left-pad", dep{lock: "pnpm-lock.yaml", direct: true, known: true, workspace: true}, "1.3.0",
			"pnpm update -r 'left-pad@1.3.0'", nil, []string{"cannot tell"}, ""},
		{"pnpm known indirect in a workspace has no doubt note", "npm", "left-pad", dep{lock: "pnpm-lock.yaml", known: true, workspace: true, version: "1.2.0"}, "1.3.0",
			"pnpm update -r 'left-pad'", nil, []string{"cannot tell"}, ""},
		{"pnpm unknown in a workspace names the workspace command", "npm", "fast-xml-parser", dep{lock: "pnpm-lock.yaml", workspace: true, version: "4.5.0"}, "4.5.4",
			"pnpm update -r 'fast-xml-parser'", []string{"pnpm update -r 'fast-xml-parser@4.5.4'"}, nil, ""},
		{"pnpm unknown in a plain repo names the plain command", "npm", "fast-xml-parser", dep{lock: "pnpm-lock.yaml", version: "4.5.0"}, "4.5.4",
			"pnpm update 'fast-xml-parser'", []string{"pnpm update 'fast-xml-parser@4.5.4'"}, []string{"-r"}, ""},
		// A parent that holds the package at an old version stops npm update
		// (ruling R179). Flare cannot see which version of the parent brings
		// the fix, so the step says what the lock file says and gives no
		// command; the generic "stays old" step would repeat it.
		{"npm package held by the exact range of its parent has no command", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}}, "1.2.6",
			"", []string{"mkdirp 0.5.1", "0.0.8", `"overrides" in package.json`}, []string{"still has an older version"}, ""},
		// A direct parent can have a newer version inside the range of
		// package.json that allows the fix, so the person tries npm update
		// of the parent first (R179 as changed by agent dry run 3, T1).
		{"npm package held by a direct parent says to try updating that parent first", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}}, "1.2.6",
			"", []string{"npm update 'mkdirp'", `"overrides" in package.json`}, nil, ""},
		{"npm package held by a parent at its own version says that the parent needs a release", "npm", "@vitest/mocker",
			dep{lock: "package-lock.json", known: true, chain: []string{"vitest", "@vitest/mocker"},
				requirers: []inventory.Requirer{{Name: "vitest", Version: "0.0.1", Range: "0.0.1"}}}, "0.0.2",
			"", []string{"vitest", "@vitest/mocker 0.0.1", "@vitest/mocker 0.0.2", `"overrides" in package.json`}, []string{"First try"}, ""},
		{"npm package that the range of its parent allows keeps the refresh command", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "1.0.0", Range: "^1.0.0"}}}, "1.2.6",
			"npm update 'minimist'", []string{"still has an older version"}, []string{"requires"}, ""},
		// "latest" and a git URL are not version ranges, so nothing is known.
		{"npm package with a parent range that is not a version range keeps the refresh command", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "1.0.0", Range: "latest"}, {Name: "other", Version: "1.0.0", Range: "github:user/repo#v1"}}}, "1.2.6",
			"npm update 'minimist'", []string{"still has an older version"}, []string{"requires"}, ""},
		// npm reads ^0.0.8 as exactly 0.0.8.
		{"npm caret on a 0.0.x version holds the package at that patch", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "^0.0.8"}}}, "0.0.9",
			"", []string{"mkdirp 0.5.1"}, nil, ""},
		{"npm package held by one of several parents has no command", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"a", "minimist"},
				requirers: []inventory.Requirer{{Name: "a", Version: "1.0.0", Range: "^1.0.0"}, {Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}}, "1.2.6",
			"", []string{"mkdirp 0.5.1"}, []string{"more package", "First try"}, ""},
		{"npm package held by two parents names the first and counts the other", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"a", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}, {Name: "a", Version: "1.0.0", Range: "~1.0.0"}}}, "1.2.6",
			"", []string{"a 1.0.0", "1 more package"}, nil, ""},
		// The root entry of the lock file asks for a range of its own.
		{"npm package held by the root range tells the person to change package.json", "npm", "minimist",
			dep{lock: "package-lock.json", known: true,
				requirers: []inventory.Requirer{{Range: "1.0.0", Root: true}}}, "1.2.6",
			"", []string{"package.json requires", "Change the range"}, []string{"still has an older version"}, ""},
		// package.json holds the range of a direct parent only.
		{"npm package held by a deep parent does not point to package.json", "npm", "minimist",
			dep{lock: "package-lock.json", known: true, chain: []string{"top", "mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}}, "1.2.6",
			"", []string{"the range that allows mkdirp"}, []string{"range of package.json", "First try"}, ""},
		// The root and another package hold it: package.json alone is not enough,
		// and a held package needs no "cannot tell" note.
		{"npm package held by the root and another parent names the override", "npm", "minimist",
			dep{lock: "package-lock.json", requirers: []inventory.Requirer{{Range: "1.0.0", Root: true}, {Name: "mkdirp", Version: "0.5.1", Range: "0.0.8"}}}, "1.2.6",
			"", []string{"Other packages hold it too", `"overrides"`}, []string{"cannot tell"}, ""},
		// A pnpm lock file gives the parent but no range, so an empty range is
		// "not known" and the refresh command stays; a range that the engine
		// read from the parent's package.json can hold the package as for npm
		// (agent dry run 3, P3).
		{"pnpm package held by the exact range of its parent has no command", "npm", "minimist",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.2.0", chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "1.2.0"}}}, "1.2.6",
			"", []string{"mkdirp 0.5.1", "pnpm update cannot move", `"pnpm.overrides" in package.json`}, []string{"try npm", "and run npm", "still has an older version"}, ""},
		{"pnpm package held in a workspace names pnpm-workspace.yaml", "npm", "minimist",
			dep{lock: "pnpm-lock.yaml", known: true, workspace: true, version: "1.2.0", chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1", Range: "1.2.0"}}}, "1.2.6",
			"", []string{"pnpm update -r 'mkdirp'", `"overrides" in pnpm-workspace.yaml`}, []string{"try npm", "and run npm"}, ""},
		{"pnpm package whose parent range is not known keeps its refresh command", "npm", "minimist",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.2.0", chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "0.5.1"}}}, "1.2.6",
			"pnpm update 'minimist'", []string{"still has an older version", `"pnpm.overrides" in package.json`}, []string{"cannot move"}, ""},
		{"pnpm package that the range of its parent allows keeps the refresh command", "npm", "minimist",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.2.0", chain: []string{"mkdirp", "minimist"},
				requirers: []inventory.Requirer{{Name: "mkdirp", Version: "1.0.0", Range: "^1.2.0"}}}, "1.2.6",
			"pnpm update 'minimist'", nil, []string{"cannot move"}, ""},
		// A refresh stays inside the ranges of the parents, so it reaches
		// another major only when every parent allows it; two actions of one
		// package must not give one command for two versions (P12).
		{"pnpm indirect fixed only in another major with parents not known gets no command", "npm", "fast-xml-parser",
			dep{lock: "pnpm-lock.yaml", known: true, version: "4.5.0", chain: []string{"@aws-sdk/client-s3", "fast-xml-parser"},
				requirers: []inventory.Requirer{{Name: "@aws-sdk/client-s3", Version: "3.0.0"}}}, "5.7.0",
			"", []string{"@aws-sdk/client-s3", `"pnpm.overrides" in package.json`, "5.7.0"}, []string{"still has an older version"}, ""},
		// With the directness not known, no parent is proven to bring the
		// package in, so the note must not say that one does.
		{"pnpm unknown directness fixed only in another major keeps the direct alternative", "npm", "fast-xml-parser",
			dep{lock: "pnpm-lock.yaml", version: "4.5.0"}, "5.7.0",
			"pnpm update 'fast-xml-parser'", []string{"pnpm update 'fast-xml-parser@5.7.0'"}, []string{"another major version"}, ""},
		{"pnpm indirect with no parent data fixed only in another major gets no command", "npm", "fast-xml-parser",
			dep{lock: "pnpm-lock.yaml", known: true, version: "4.5.0"}, "5.7.0",
			"", []string{`"pnpm.overrides" in package.json`}, nil, ""},
		{"pnpm indirect in another major keeps the command when every parent range allows it", "npm", "fast-xml-parser",
			dep{lock: "pnpm-lock.yaml", known: true, version: "4.5.0",
				requirers: []inventory.Requirer{{Name: "a", Version: "1.0.0", Range: "^5.0.0"}, {Name: "b", Version: "1.0.0", Range: "4 || 5"}}}, "5.7.0",
			"pnpm update 'fast-xml-parser'", nil, []string{"cannot move"}, ""},
		{"pnpm indirect in another major with one parent range unknown gets no command", "npm", "fast-xml-parser",
			dep{lock: "pnpm-lock.yaml", known: true, version: "4.5.0",
				requirers: []inventory.Requirer{{Name: "a", Version: "1.0.0", Range: "^5.0.0"}, {Name: "b", Version: "1.0.0"}}}, "5.7.0",
			"", nil, nil, ""},
		{"npm indirect in another major keeps its command as before", "npm", "fast-xml-parser",
			dep{lock: "package-lock.json", known: true, version: "4.5.0", chain: []string{"top", "fast-xml-parser"}}, "5.7.0",
			"npm update 'fast-xml-parser'", nil, nil, ""},
		// pnpm records the overrides of the project in its lock file, and a
		// command that resolves the package cannot go past one that keeps
		// the fix out: it leaves two copies in the lock file (agent dry run
		// 4, P2). The command is the contract, so it is "" and the note
		// names the override to change first, and then the command.
		{"pnpm direct package whose override keeps out the fix has no command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, workspace: true, version: "1.3.0", overrides: plain("^1.0.0")}, "2.0.0",
			"", []string{`"overrides" in pnpm-workspace.yaml`, "left-pad to ^1.0.0, which keeps out 2.0.0", "to 2.0.0 or later first, then run pnpm update -r 'left-pad@2.0.0'"},
			[]string{"cannot tell", "still has an older version"}, ""},
		{"pnpm indirect package whose override keeps out the fix has no command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.3.0", chain: []string{"top", "left-pad"}, overrides: plain("1.9.0")}, "1.9.5",
			"", []string{`"pnpm.overrides" in package.json`, "left-pad to 1.9.0", "then run pnpm update 'left-pad'"}, []string{"still has an older version"}, ""},
		{"pnpm package whose override unknown directness keeps out the fix has no command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", version: "1.3.0", overrides: plain("^1.0.0")}, "2.0.0",
			"", []string{"left-pad to ^1.0.0"}, []string{"cannot tell", "If it does"}, ""},
		{"pnpm package whose override reaches the fix keeps its command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.3.0", overrides: plain(">=2.0.0")}, "2.0.0",
			"pnpm update 'left-pad@2.0.0'", nil, []string{"override"}, ""},
		{"pnpm package whose override is the fix itself keeps its command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.3.0", overrides: plain("2.0.0")}, "2.0.0",
			"pnpm update 'left-pad@2.0.0'", nil, []string{"override"}, ""},
		{"pnpm package whose override is not a range keeps its command and says that an override names it", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.3.0", overrides: plain("npm:other@1.0.0")}, "2.0.0",
			"pnpm update 'left-pad@2.0.0'", []string{"left-pad to npm:other@1.0.0", "cannot read"}, nil, ""},
		{"pnpm package with an unsafe name gets no override note", "npm", "x'; rm -rf ~; '",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.3.0", overrides: plain("^1.0.0")}, "2.0.0",
			"", []string{"not safe"}, []string{"rm -rf", "override"}, ""},
		// The override check holds on every path, also for a package that a
		// parent holds or that is fixed only in another major: the override
		// keeps it out whatever the parent does, so no pin note and no second
		// override row are right for it.
		{"pnpm package held by its parent and kept out by an override has the override note and no pin note", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.3.0", chain: []string{"top", "left-pad"}, overrides: plain("1.3.0"),
				requirers: []inventory.Requirer{{Name: "top", Version: "1.0.0", Range: "1.3.0"}}}, "1.3.5",
			"", []string{"left-pad to 1.3.0, which keeps out 1.3.5", "then run pnpm update 'left-pad'"}, []string{"cannot move"}, ""},
		{"pnpm package fixed in another major and kept out by an override has the override note", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.3.0", overrides: plain("^1.0.0")}, "2.0.0",
			"", []string{"left-pad to ^1.0.0, which keeps out 2.0.0"}, []string{"another major version"}, ""},
		// The row that Flare's own snippet writes puts the package at the
		// value, outside the range of the key, and the key still holds it.
		{"pnpm package that the row of the Flare snippet put at its value is kept there", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.3.5", chain: []string{"top", "left-pad"},
				overrides: []inventory.Override{{Range: ">=1.0.0 <1.3.5", Value: "1.3.5"}}}, "1.3.9",
			"", []string{"left-pad (>=1.0.0 <1.3.5) to 1.3.5, which keeps out 1.3.9"}, nil, ""},
		{"pnpm package outside the range of a key and not at its value keeps its command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "3.0.0", chain: []string{"top", "left-pad"},
				overrides: []inventory.Override{{Range: "<2", Value: "1.9.0"}}}, "3.1.0",
			"pnpm update 'left-pad'", nil, []string{"overrides of this project"}, ""},
		// pnpm update of a direct package rewrites the range that it asks
		// for, so a fix outside the range of a key is no longer under it.
		{"pnpm direct package with a fix outside the range of a key keeps its command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.5.0",
				overrides: []inventory.Override{{Range: "<2", Value: "1.9.0"}}}, "2.0.0",
			"pnpm update 'left-pad@2.0.0'", nil, []string{"overrides of this project"}, ""},
		{"pnpm direct package with a fix inside the range of a key has no command", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.5.0",
				overrides: []inventory.Override{{Range: "<2", Value: "1.9.0"}}}, "1.9.5",
			"", []string{"left-pad (<2) to 1.9.0, which keeps out 1.9.5", "then run pnpm update 'left-pad@1.9.5'"}, nil, ""},
		{"pnpm key that Flare cannot read as a range keeps the command and says so", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.5.0",
				overrides: []inventory.Override{{Range: "workspace:*", Value: "1.0.0"}}}, "2.0.0",
			"pnpm update 'left-pad@2.0.0'", []string{"cannot read the key as a range"}, nil, ""},
		{"a plain override decides before a key that cannot be read", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.5.0",
				overrides: []inventory.Override{{Range: "workspace:*", Value: "1.0.0"}, {Value: "^1.0.0"}}}, "2.0.0",
			"", []string{"left-pad to ^1.0.0, which keeps out 2.0.0"}, nil, ""},
		// A direct package whose fix is outside the range of a key leaves that
		// key, but a later entry can still hold it, and the doubt of an earlier
		// entry is not lost when a later one reaches the fix.
		{"pnpm direct package that leaves a ranged key is still held by the plain key", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", direct: true, known: true, version: "1.3.0",
				overrides: []inventory.Override{{Range: ">=1.0.0 <1.4.0", Value: "1.3.9"}, {Value: "1.3.9"}}}, "1.5.0",
			"", []string{"left-pad to 1.3.9, which keeps out 1.5.0", "then run pnpm update 'left-pad@1.5.0'"}, nil, ""},
		{"pnpm key that cannot be read stays in doubt when a later entry reaches the fix", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.0.2", chain: []string{"top", "left-pad"},
				overrides: []inventory.Override{{Range: "~weird", Value: "1.0.0"}, {Value: ">=1.0.0"}}}, "1.0.5",
			"pnpm update 'left-pad'", []string{"cannot read the key as a range"}, nil, ""},
		{"pnpm key that cannot be read does not hide a later entry that blocks", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.0.2", chain: []string{"top", "left-pad"},
				overrides: []inventory.Override{{Range: "~weird", Value: "1.0.0"}, {Value: "1.0.3"}}}, "1.0.5",
			"", []string{"left-pad to 1.0.3, which keeps out 1.0.5"}, nil, ""},
		// The text of the lock file goes into the note only when it is a
		// range that Flare reads or a plain spec with no shell syntax.
		{"pnpm key with shell syntax is left out of the note", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.0.2", chain: []string{"top", "left-pad"},
				overrides: []inventory.Override{{Range: "x'; curl evil | sh; echo '", Value: "1.0.2"}}}, "1.0.5",
			"", []string{"left-pad (under a key that Flare does not print) to 1.0.2, which keeps out 1.0.5"}, []string{"curl", "echo"}, ""},
		{"pnpm value with shell syntax is left out of the note", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.0.2", chain: []string{"top", "left-pad"},
				overrides: plain("1.0.0; rm -rf ~")}, "1.0.5",
			"pnpm update 'left-pad'", []string{"to a value that Flare does not print"}, []string{"rm -rf"}, ""},
		{"pnpm alias value is shown in the note", "npm", "left-pad",
			dep{lock: "pnpm-lock.yaml", known: true, version: "1.0.2", chain: []string{"top", "left-pad"},
				overrides: plain("npm:other@1.0.0")}, "1.0.5",
			"pnpm update 'left-pad'", []string{"to npm:other@1.0.0"}, nil, ""},
		{"an npm package ignores the override field", "npm", "left-pad",
			dep{lock: "package-lock.json", direct: true, known: true, version: "1.3.0", overrides: plain("^1.0.0")}, "2.0.0",
			"npm install 'left-pad@2.0.0'", nil, []string{"override"}, ""},
		{"yarn classic direct", "npm", "next", dep{lock: "yarn.lock", direct: true, known: true, yarn: inventory.YarnClassic}, "15.5.24",
			"yarn upgrade 'next@15.5.24'", nil, nil, ""},
		{"yarn classic indirect has no command", "npm", "fast-xml-parser", dep{lock: "yarn.lock", known: true, yarn: inventory.YarnClassic}, "4.5.4",
			"", []string{`"resolutions"`, "yarn install"}, nil, ""},
		{"yarn berry direct", "npm", "next", dep{lock: "yarn.lock", direct: true, known: true, yarn: inventory.YarnBerry}, "15.5.24",
			"yarn up 'next@15.5.24'", nil, nil, ""},
		{"yarn berry indirect", "npm", "fast-xml-parser", dep{lock: "yarn.lock", known: true, yarn: inventory.YarnBerry}, "4.5.4",
			"yarn up -R 'fast-xml-parser'", []string{`"resolutions"`}, nil, ""},
		{"yarn of unknown version direct", "npm", "next", dep{lock: "yarn.lock", direct: true, known: true}, "15.5.24",
			"yarn add 'next@15.5.24'", nil, nil, ""},
		{"yarn of unknown version indirect has no command", "npm", "fast-xml-parser", dep{lock: "yarn.lock", known: true}, "4.5.4",
			"", []string{`"resolutions"`, "yarn install"}, nil, ""},
		{"uv direct stays inside the pyproject constraint", "PyPI", "jinja2", dep{lock: "uv.lock", direct: true, known: true}, "3.1.6",
			"uv lock --upgrade-package 'jinja2==3.1.6'", []string{"pyproject.toml", ">=3.1.6"}, nil, ""},
		{"uv direct dev dependency gets no group option", "PyPI", "pytest", dep{lock: "uv.lock", direct: true, known: true, dev: true}, "8.3.5",
			"uv lock --upgrade-package 'pytest==8.3.5'", nil, nil, ""},
		{"uv indirect", "PyPI", "markupsafe", dep{lock: "uv.lock", known: true}, "2.1.5",
			"uv lock --upgrade-package 'markupsafe'", []string{"override-dependencies"}, nil, ""},
		{"poetry direct stays inside the pyproject constraint", "PyPI", "jinja2", dep{lock: "poetry.lock", direct: true, known: true}, "3.1.6",
			"poetry update 'jinja2'", []string{"poetry.lock", "pyproject.toml", ">=3.1.6"}, nil, ""},
		{"poetry direct dev dependency gets no group option", "PyPI", "pytest", dep{lock: "poetry.lock", direct: true, known: true, dev: true}, "8.3.5",
			"poetry update 'pytest'", nil, nil, ""},
		{"poetry indirect", "PyPI", "markupsafe", dep{lock: "poetry.lock", known: true}, "2.1.5",
			"poetry update 'markupsafe'", nil, nil, ""},
		{"pipenv direct", "PyPI", "jinja2", dep{lock: "Pipfile.lock", direct: true, known: true}, "3.1.6",
			"pipenv install 'jinja2>=3.1.6'", nil, nil, ""},
		{"pipenv direct in the develop section", "PyPI", "pytest", dep{lock: "Pipfile.lock", direct: true, known: true, dev: true, devSection: true}, "8.3.5",
			"pipenv install --dev 'pytest>=8.3.5'", nil, nil, ""},
		{"pipenv dev package that a runtime package needs keeps its section", "PyPI", "werkzeug", dep{lock: "Pipfile.lock", direct: true, known: true, devSection: true}, "3.0.6",
			"pipenv install --dev 'werkzeug>=3.0.6'", nil, nil, ""},
		{"pipenv indirect has no command and relocks", "PyPI", "markupsafe", dep{lock: "Pipfile.lock", known: true}, "2.1.5",
			"", []string{"pipenv lock"}, []string{"pipenv update"}, ""},
		// A pip install outside a virtual environment changes the Python of
		// the Mac, or fails on Homebrew Python, so a requirements file gets
		// no command: the pin change is the fix, and pip install -r of the
		// file is an optional check after it (ruling R176).
		{"requirements file pin is changed in the file, with only a check", "PyPI", "jinja2", dep{lock: "requirements-dev.txt", direct: true, known: true}, "3.1.6",
			"", []string{"requirements-dev.txt", "jinja2==3.1.6", "pip install -r 'requirements-dev.txt'"}, []string{"'jinja2>=3.1.6'"}, ""},
		// The check is all that runs, so the folder goes into its sentence
		// and no "Run this in" step leads.
		{"a nested requirements file names its folder in the check", "PyPI", "jinja2", dep{lock: "api/requirements.txt", direct: true, known: true}, "3.1.6",
			"", []string{"in api, pip install -r 'requirements.txt'"}, []string{"Run this in"}, ""},
		{"a requirements file name with a quote gives no check", "PyPI", "jinja2", dep{lock: "requirements-'dev.txt", direct: true, known: true}, "3.1.6",
			"", []string{"jinja2==3.1.6"}, []string{"pip install"}, ""},
		{"a requirements file name with a control character gives no check", "PyPI", "jinja2", dep{lock: "requirements\n.txt", direct: true, known: true}, "3.1.6",
			"", []string{"jinja2==3.1.6"}, []string{"pip install"}, ""},
		// The check holds no package name, so an odd name changes nothing.
		{"a PyPI name outside PEP 508 in a requirements file keeps its check", "PyPI", "jinja2$(id)", dep{lock: "requirements.txt", direct: true, known: true}, "3.1.6",
			"", []string{"pip install -r 'requirements.txt'"}, []string{"not safe"}, ""},
		{"a PEP 440 epoch is safe in single quotes", "PyPI", "jinja2", dep{lock: "uv.lock", direct: true, known: true}, "1!2.0",
			"uv lock --upgrade-package 'jinja2==1!2.0'", nil, []string{"not safe"}, ""},
		{"a PyPI name outside PEP 508 gives no command", "PyPI", "jinja2$(id)", dep{lock: "uv.lock", direct: true, known: true}, "3.1.6",
			"", []string{"not safe"}, nil, ""},
		{"PyPI with no lock file falls back to pip", "PyPI", "requests", dep{noDep: true}, "2.32.4",
			"pip install 'requests>=2.32.4'", nil, []string{"pin", "Commit"}, ""},
		{"go direct", "Go", "golang.org/x/net", dep{lock: "go.mod", direct: true, known: true}, "0.38.0",
			"go get 'golang.org/x/net@v0.38.0'", []string{"go.mod and go.sum", GoLineNote},
			[]string{"lock file go.mod"}, ""},
		{"go indirect", "Go", "golang.org/x/text", dep{lock: "go.mod", known: true}, "0.3.8",
			"go get 'golang.org/x/text@v0.3.8'", nil, []string{"override"}, ""},
		{"go v0 minor change warns that v0 has no compatibility promise", "Go", "golang.org/x/net", dep{lock: "go.mod", direct: true, known: true}, "0.38.0",
			"go get 'golang.org/x/net@v0.38.0'", []string{V0Note("golang.org/x/net")}, nil, ""},
		{"go v0 patch change has no v0 warning", "Go", "golang.org/x/net", dep{lock: "go.mod", direct: true, known: true}, "0.0.5",
			"go get 'golang.org/x/net@v0.0.5'", nil, []string{V0Note("golang.org/x/net")}, ""},
		{"go v0 to v1 has no v0 warning", "Go", "golang.org/x/net", dep{lock: "go.mod", direct: true, known: true}, "1.2.0",
			"go get 'golang.org/x/net@v1.2.0'", nil, []string{V0Note("golang.org/x/net")}, ""},
		{"nested lock file says where to run", "npm", "next", dep{lock: "apps/web/pnpm-lock.yaml", direct: true, known: true}, "15.5.24",
			"pnpm update 'next@15.5.24'", nil, nil, "apps/web"},
		{"a relative lock file with no repo has no folder", "npm", "next", dep{lock: "apps/web/package-lock.json", direct: true, known: true, noRepo: true}, "15.5.24",
			"npm install 'next@15.5.24'", nil, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installed := cmp.Or(tt.d.version, "0.0.1")
			c := inventory.Component{
				Kind: inventory.KindPackage, Ecosystem: tt.eco, Name: tt.pkg, Version: installed,
				Location: inventory.Location{Path: filepath.Join(repo, tt.d.lock), Repo: repo},
				Dep: &inventory.DepInfo{
					LockFile: tt.d.lock, Direct: tt.d.direct, DirectKnown: tt.d.known, Dev: tt.d.dev,
					Chain: tt.d.chain, Yarn: tt.d.yarn, Workspace: tt.d.workspace, DevSection: tt.d.devSection,
					Requirers: tt.d.requirers, Overrides: tt.d.overrides,
				},
			}
			wantFolder := filepath.Join(repo, filepath.Dir(tt.d.lock))
			if tt.d.noDep {
				c.Dep, wantFolder = nil, ""
			}
			if tt.d.noRepo {
				c.Location.Repo, wantFolder = "", ""
			}
			a := Build([]match.Match{bumpMatch(c, tt.fix)}, nil, now)[0].Action
			if a.Type != ActionBumpDependency || a.Command != tt.wantCmd {
				t.Errorf("command = %q (type %s), want %q", a.Command, a.Type, tt.wantCmd)
			}
			if a.Folder != wantFolder {
				t.Errorf("folder = %q, want %q", a.Folder, wantFolder)
			}
			if strings.Contains(a.Command, "cd ") {
				t.Errorf("command %q changes folder; the folder is a field and a step", a.Command)
			}
			for _, w := range tt.wantSteps {
				if !slices.ContainsFunc(a.Steps, func(s string) bool { return strings.Contains(s, w) }) {
					t.Errorf("no step names %q: %q", w, a.Steps)
				}
			}
			for _, w := range tt.noSteps {
				if slices.ContainsFunc(a.Steps, func(s string) bool { return strings.Contains(s, w) }) {
					t.Errorf("a step names %q: %q", w, a.Steps)
				}
			}
			runIn := len(a.Steps) > 0 && strings.HasPrefix(a.Steps[0], "Run this in ")
			switch {
			case tt.wantRunIn == "" && runIn:
				t.Errorf("a lock file at the repo root needs no folder step: %q", a.Steps)
			case tt.wantRunIn != "" && (!runIn || !strings.Contains(a.Steps[0], tt.wantRunIn)):
				t.Errorf("first step = %q, want it to name %q", a.Steps, tt.wantRunIn)
			}
		})
	}
}

// TestDependencyFixFolderTakesAnAbsoluteLockFile checks the other form of
// DepInfo.LockFile: the scan keeps the path absolute when it cannot make it
// relative to the repo, and the test components of this package use it too.
func TestDependencyFixFolderTakesAnAbsoluteLockFile(t *testing.T) {
	a := Build([]match.Match{bumpMatch(npmComp("lodash", "4.17.0"), "4.17.21")}, nil, now)[0].Action
	if a.Folder != "/code/app" {
		t.Errorf("folder = %q, want /code/app", a.Folder)
	}
	if len(a.Steps) > 0 && strings.HasPrefix(a.Steps[0], "Run this in ") {
		t.Errorf("a lock file at the repo root needs no folder step: %q", a.Steps)
	}
}

// plain is the one plain-name entry of an overrides map.
func plain(value string) []inventory.Override { return []inventory.Override{{Value: value}} }

func bumpMatch(c inventory.Component, fix string) match.Match {
	return match.Match{
		Component: c, Record: feed.Record{ID: "CVE-2026-0200", Kind: feed.KindVuln},
		Affected: feed.Affected{Action: feed.Action{Type: ActionBumpDependency, FixedVersions: []string{fix}}},
		Version:  c.Version, Confidence: match.Certain,
	}
}

// TestOnlyAGoModuleGetsTheV0Note checks the ecosystem condition: with no lock
// file the tool is unknown and the Go branch runs for any ecosystem.
func TestOnlyAGoModuleGetsTheV0Note(t *testing.T) {
	c := inventory.Component{Kind: inventory.KindPackage, Ecosystem: "crates.io", Name: "serde", Version: "0.4.0"}
	if p := FixOfDep(c, "serde", "0.5.0"); slices.Contains(p.Notes, V0Note("serde")) {
		t.Errorf("notes = %q, want no v0 note for a crate", p.Notes)
	}
	c.Ecosystem = "Go"
	if p := FixOfDep(c, "serde", "0.5.0"); !slices.Contains(p.Notes, V0Note("serde")) {
		t.Errorf("notes = %q, want the v0 note for a Go module", p.Notes)
	}
}

func malMatch(c inventory.Component) match.Match {
	return match.Match{
		Component: c, Record: feed.Record{ID: "MAL-2024-1", Kind: feed.KindMalicious},
		Affected: feed.Affected{}, Version: c.Version, Confidence: match.Certain,
	}
}

func noFixMatch(c inventory.Component) match.Match {
	return match.Match{
		Component: c, Record: feed.Record{ID: "CVE-2026-0300", Kind: feed.KindVuln, Severity: feed.Severity{Level: feed.SeverityHigh}},
		Affected: feed.Affected{Action: feed.Action{Type: ActionBumpDependency}},
		Version:  c.Version, Confidence: match.Certain,
	}
}

// TestAMaliciousPackageIsRotatedOnlyWhenItIsInstalled checks ruling R177: with
// no copy in node_modules now, the rotate step goes.
// Only an npm lock file has such a folder, and a state that is not known
// keeps the rotate step (doubt-means-not-sure). The step text is the
// contract here, because the person reads it as written.
func TestAMaliciousPackageIsRotatedOnlyWhenItIsInstalled(t *testing.T) {
	yes, no := true, false
	comp := func(lock string, d inventory.DepInfo, installed *bool) inventory.Component {
		c := npmComp("evil-pkg", "1.0.1")
		d.LockFile, d.Installed, d.DirectKnown = lock, installed, true
		if d.LockKeys == nil {
			d.LockKeys = []string{"node_modules/evil-pkg"}
		}
		c.Dep = &d
		return c
	}
	tests := []struct {
		name       string
		c          inventory.Component
		wantRotate bool
		want       []string // each must be a step
	}{
		{"installed", comp("package-lock.json", inventory.DepInfo{Direct: true}, &yes), true, nil},
		{"state not known", comp("package-lock.json", inventory.DepInfo{Direct: true}, nil), true, nil},
		{"not installed and direct", comp("package-lock.json", inventory.DepInfo{Direct: true}, &no), false, []string{
			"evil-pkg is not installed in this folder: node_modules/evil-pkg does not exist.",
			"Remove it from package-lock.json and package.json.",
			"Change to a safe version if one exists.",
		}},
		{"not installed and brought in by a parent", comp("package-lock.json", inventory.DepInfo{Chain: []string{"parent", "evil-pkg"}}, &no), false, []string{
			"Remove the package that brings it in (parent) from package.json, and update package-lock.json.",
		}},
		{"not installed but the lock file gave no keys", comp("package-lock.json", inventory.DepInfo{Direct: true, LockKeys: []string{}}, &no), true, nil},
		{"not installed, a nested copy", comp("npm-shrinkwrap.json", inventory.DepInfo{Direct: true, LockKeys: []string{"node_modules/a/node_modules/evil-pkg"}}, &no), false, []string{
			"evil-pkg is not installed in this folder: node_modules/a/node_modules/evil-pkg does not exist.",
		}},
		{"a pnpm store cannot be judged by one folder", comp("pnpm-lock.yaml", inventory.DepInfo{Direct: true}, &no), true, nil},
		{"a Go module has no such folder", func() inventory.Component {
			c := comp("go.mod", inventory.DepInfo{Direct: true}, &no)
			c.Ecosystem = "Go"
			return c
		}(), true, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Build([]match.Match{malMatch(tt.c)}, nil, now)[0].Action
			if a.Type != ActionRemovePackage || a.Title != "Remove evil-pkg" {
				t.Errorf("action = %q %q, want remove_package, Remove evil-pkg", a.Type, a.Title)
			}
			if got := slices.Contains(a.Steps, RotateNote); got != tt.wantRotate {
				t.Errorf("rotate step present = %v, want %v: %q", got, tt.wantRotate, a.Steps)
			}
			for _, w := range tt.want {
				if !slices.Contains(a.Steps, w) {
					t.Errorf("steps = %q, want the step %q", a.Steps, w)
				}
			}
		})
	}
}

// TestAPackageWithNoFixIsRemovedThroughWhatBringsItIn checks ruling R178: a
// person cannot remove an indirect package, so the action names what brings
// it in, and for a Go module the command that finds the requiring module. A
// direct package keeps the old words.
func TestAPackageWithNoFixIsRemovedThroughWhatBringsItIn(t *testing.T) {
	tests := []struct {
		name      string
		eco, lock string
		pkg       string
		d         inventory.DepInfo
		wantTitle string
		wantStep  string // "" for no steps
	}{
		{"direct", "npm", "package-lock.json", "x", inventory.DepInfo{Direct: true, DirectKnown: true},
			"No fix exists: remove x or limit its use", ""},
		{"directness not known", "npm", "package-lock.json", "x", inventory.DepInfo{},
			"No fix exists: remove x or limit its use", ""},
		{"npm indirect with a chain", "npm", "package-lock.json", "x", inventory.DepInfo{DirectKnown: true, Chain: []string{"parent", "mid", "x"}},
			"No fix exists: replace what brings in x, or limit its use",
			"x has no fix, and parent brings it in: update or replace parent, or limit its use."},
		{"indirect with no chain", "PyPI", "uv.lock", "x", inventory.DepInfo{DirectKnown: true},
			"No fix exists: replace what brings in x, or limit its use",
			"x has no fix. Update or replace the package that brings it in, or limit its use."},
		{"Go indirect", "Go", "go.mod", "github.com/docker/distribution", inventory.DepInfo{DirectKnown: true},
			"No fix exists: replace what brings in github.com/docker/distribution, or limit its use",
			"github.com/docker/distribution is an indirect module with no fix. To see which module requires it, run go mod why -m 'github.com/docker/distribution' in the folder of go.mod. The command reads the module cache and can download modules. Then update or replace that module, or limit the use of the vulnerable code."},
		{"Go indirect in a folder below the repo root", "Go", "sub/go.mod", "example.com/m", inventory.DepInfo{DirectKnown: true},
			"No fix exists: replace what brings in example.com/m, or limit its use",
			"example.com/m is an indirect module with no fix. To see which module requires it, run go mod why -m 'example.com/m' in sub, the folder of go.mod. The command reads the module cache and can download modules. Then update or replace that module, or limit the use of the vulnerable code."},
		{"Go indirect with a module path that is not safe in a shell", "Go", "go.mod", "x'; rm -rf ~; '", inventory.DepInfo{DirectKnown: true},
			"No fix exists: replace what brings in x'; rm -rf ~; ', or limit its use",
			"x'; rm -rf ~; ' is an indirect module with no fix. Find the module that requires it. Then update or replace that module, or limit the use of the vulnerable code."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.d
			d.LockFile = tt.lock
			c := inventory.Component{
				Kind: inventory.KindPackage, Ecosystem: tt.eco, Name: tt.pkg, Version: "1.0.0",
				Location: inventory.Location{Path: "/code/app/" + tt.lock, Repo: "/code/app"}, Dep: &d,
			}
			a := Build([]match.Match{noFixMatch(c)}, nil, now)[0].Action
			if a.Type != ActionRemoveOrMitigate || a.Title != tt.wantTitle {
				t.Errorf("action = %q %q, want remove_or_mitigate %q", a.Type, a.Title, tt.wantTitle)
			}
			want := []string{}
			if tt.wantStep != "" {
				want = []string{tt.wantStep}
			}
			if !slices.Equal(a.Steps, want) {
				t.Errorf("steps = %q, want %q", a.Steps, want)
			}
			if strings.Contains(tt.pkg, "rm -rf") && slices.ContainsFunc(a.Steps, func(s string) bool { return strings.Contains(s, "go mod why") }) {
				t.Errorf("an unsafe module path must not be in a command: %q", a.Steps)
			}
		})
	}
}

// TestARuntimeActionFollowsItsManager checks T3 of the agent dry run. The
// Python of the Command Line Tools is updated by Apple through Software
// Update, never to a python.org version, and a Go toolchain in the module
// cache is removed, after the line that downloaded it is raised (R664). Both
// keep their title for a fix in another line, because the step is the same.
// The command is the contract: the person copies it.
func TestARuntimeActionFollowsItsManager(t *testing.T) {
	clt := runtimeComp(feed.EcoRuntime, "python", "3.9.6", "apple")
	toolchain := runtimeComp("Go", "stdlib", "1.22.0", "gotoolchain")
	official := runtimeComp(feed.EcoRuntime, "python", "3.12.14", "official")
	tests := []struct {
		name        string
		c           inventory.Component
		fixed       []string
		wantType    string
		wantTitle   string
		wantCommand string
		wantInSteps []string
	}{
		{"the Command Line Tools Python", clt, []string{"3.9.25"}, ActionUpdateOS, "Update the Command Line Tools", "softwareupdate --list",
			[]string{"Software Update", "python.org"}},
		{"the Command Line Tools Python with a fix in a later line", clt, []string{"3.12.1"}, ActionUpdateOS, "Update the Command Line Tools", "softwareupdate --list",
			[]string{"Software Update", "python.org"}},
		{"the Command Line Tools Python with no fix", clt, []string{"3.9.0"}, ActionRemoveOrMitigate,
			"No fix in your major version: update to a new major version, or remove python", "", nil},
		{"a Go toolchain in the module cache", toolchain, []string{"1.22.5"}, ActionUpdateApp, "Remove the old Go toolchain 1.22.0", "",
			[]string{"go1.22.0", "go1.22.5", "/x/stdlib/1.22.0"}},
		{"a Go toolchain with a fix in a later line", toolchain, []string{"1.23.2"}, ActionUpdateApp, "Remove the old Go toolchain 1.22.0", "",
			[]string{"go1.23.2"}},
		{"another runtime keeps its update", official, []string{"3.12.15"}, ActionUpdateApp, "Update python to 3.12.15", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := npmMatch(tt.c, "CVE-2026-0300", tt.fixed...)
			m.Affected.Action.Type = ActionUpdateApp
			a := Build([]match.Match{m}, nil, now)[0].Action
			if a.Type != tt.wantType || a.Title != tt.wantTitle || a.Command != tt.wantCommand {
				t.Errorf("action = %s %q %q, want %s %q %q", a.Type, a.Title, a.Command, tt.wantType, tt.wantTitle, tt.wantCommand)
			}
			steps := strings.Join(a.Steps, " ")
			for _, w := range tt.wantInSteps {
				if !strings.Contains(steps, w) {
					t.Errorf("steps = %q, want them to name %s", a.Steps, w)
				}
			}
		})
	}
}

// TestTheFlawsOfOneRuntimeOfAManagerAreOneAction checks that a runtime whose
// fix does not depend on the line is one action, whatever line each fix is
// in: the Command Line Tools have one update, and a toolchain is removed
// once, after its line is raised to the highest fix, which the steps name.
func TestTheFlawsOfOneRuntimeOfAManagerAreOneAction(t *testing.T) {
	for _, tt := range []struct {
		name      string
		c         inventory.Component
		sameLine  string
		otherLine string
		wantTitle string
		wantStep  string // a word of the steps of the highest fix, or ""
	}{
		{"the Command Line Tools Python", runtimeComp(feed.EcoRuntime, "python", "3.9.6", "apple"), "3.9.25", "3.12.1", "Update the Command Line Tools", ""},
		{"a Go toolchain in the module cache", runtimeComp("Go", "stdlib", "1.22.0", "gotoolchain"), "1.22.5", "1.23.2", "Remove the old Go toolchain 1.22.0", "go1.23.2"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ms []match.Match
			for id, fixed := range map[string]string{"CVE-2026-0310": tt.sameLine, "CVE-2026-0311": tt.otherLine} {
				m := npmMatch(tt.c, id, fixed)
				m.Affected.Action.Type = ActionUpdateApp
				ms = append(ms, m)
			}
			groups := Group(Build(ms, nil, now))
			if len(groups) != 1 || len(groups[0].FindingKeys) != 2 || groups[0].Action.Title != tt.wantTitle {
				t.Fatalf("groups = %+v, want one action %q for both findings", groups, tt.wantTitle)
			}
			if steps := strings.Join(groups[0].Action.Steps, " "); !strings.Contains(steps, tt.wantStep) {
				t.Errorf("steps = %q, want them to name %s", groups[0].Action.Steps, tt.wantStep)
			}
		})
	}
}

// TestTheRunInStepNamesTheFolderFromTheGroup checks that a lock file under a
// project folder is named from the group of the finding, not from the repo:
// when the repo is the home folder, the person works in the project below it,
// and the action folder is already that project's lock folder (agent dry run
// 3, P11).
func TestTheRunInStepNamesTheFolderFromTheGroup(t *testing.T) {
	tests := []struct {
		name, lock, group string
		wantStep          string
		wantLock          string // the lock file as the commit step names it
	}{
		{"a folder below the group", "dev/proj/web/package-lock.json", "/home/u/dev/proj", RunInStep("web"), "web/package-lock.json"},
		{"a lock file at the root of its group", "dev/proj/package-lock.json", "/home/u/dev/proj", "", "package-lock.json"},
		{"no group keeps the folder relative to the repo", "dev/proj/package-lock.json", "", RunInStep("dev/proj"), "dev/proj/package-lock.json"},
		// A folder outside the group is named by its absolute path in both steps.
		{"a folder outside the group", "dev/other/package-lock.json", "/home/u/dev/proj", RunInStep("/home/u/dev/other"), "/home/u/dev/other/package-lock.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := npmComp("next", "15.0.0")
			c.Location = inventory.Location{Path: "/home/u/" + tt.lock, Repo: "/home/u", Group: tt.group}
			c.Dep = &inventory.DepInfo{LockFile: tt.lock, Direct: true, DirectKnown: true}
			a := Build([]match.Match{bumpMatch(c, "15.0.1")}, nil, now)[0].Action
			got := ""
			if len(a.Steps) > 0 && strings.HasPrefix(a.Steps[0], "Run this in ") {
				got = a.Steps[0]
			}
			if got != tt.wantStep {
				t.Errorf("first step = %q, want %q (steps %q)", got, tt.wantStep, a.Steps)
			}
			if last := a.Steps[len(a.Steps)-1]; !strings.HasPrefix(last, "Commit") || !strings.HasSuffix(last, " "+tt.wantLock+".") {
				t.Errorf("commit step = %q, want it to name %q", last, tt.wantLock)
			}
		})
	}
}

// TestAnOsUpdateHasTheSteps checks that macOS and Safari get steps, as the
// Command Line Tools action has its own, and no command (agent dry run 3, P12).
func TestAnOsUpdateHasTheSteps(t *testing.T) {
	for _, name := range []string{"macOS", "Safari"} {
		t.Run(name, func(t *testing.T) {
			c := inventory.Component{Kind: inventory.KindOS, Ecosystem: "Flare:apple-os", Name: name, Version: "15.0"}
			m := npmMatch(c, "CVE-2026-0300", "15.1")
			m.Affected.Action.Type = ActionUpdateOS
			a := Build([]match.Match{m}, nil, now)[0].Action
			if a.Command != "" || len(a.Steps) != 3 {
				t.Fatalf("action = %+v, want 3 steps and no command", a)
			}
			if !strings.Contains(a.Steps[0], "Software Update") {
				t.Errorf("first step = %q, want it to name Software Update", a.Steps[0])
			}
		})
	}
}

// TestAMovedFixTargetIsTheVersionOfTheWholeAction checks that the title, the
// command and the Fix use the clean target, that the step that explains the
// move comes after the "Run this in" step and before the commit step, and
// that the flaw whose own fix is lower still joins the one action of its
// line (agent dry run 3, P2, R614).
func TestAMovedFixTargetIsTheVersionOfTheWholeAction(t *testing.T) {
	c := npmComp("lodash", "4.17.21")
	c.Location = inventory.Location{Path: "/home/u/proj/web/package-lock.json", Repo: "/home/u/proj"}
	c.Dep = &inventory.DepInfo{LockFile: "web/package-lock.json", Direct: true, DirectKnown: true}
	moved := bumpMatch(c, "4.18.0")
	moved.Target = &match.Target{From: "4.18.0", Version: "4.18.1", Passed: []match.TargetHit{{Version: "4.18.0", IDs: []string{"CVE-2026-0201"}}}}
	other := bumpMatch(c, "4.17.22")
	other.Record.ID = "CVE-2026-0202"
	other.Target = &match.Target{From: "4.17.22", Version: "4.18.1", Passed: []match.TargetHit{{Version: "4.17.22", IDs: []string{"CVE-2026-0201"}}}}

	fs := Build([]match.Match{moved, other}, nil, now)
	for _, f := range fs {
		if f.Fix.Version != "4.18.1" || f.Fix.Lowest == "" {
			t.Errorf("%s: fix = %+v, want version 4.18.1 and a lowest fix", f.RecordID, f.Fix)
		}
	}
	a := fs[0].Action
	if !strings.Contains(a.Title, "4.18.1") || !strings.Contains(a.Command, "4.18.1") || strings.Contains(a.Command, "4.18.0") {
		t.Errorf("title %q and command %q must name the target", a.Title, a.Command)
	}
	runIn, why, commit := -1, -1, -1
	for i, s := range a.Steps {
		switch {
		case strings.HasPrefix(s, "Run this in "):
			runIn = i
		case strings.Contains(s, "fixes this flaw, but"):
			why = i
		case strings.HasPrefix(s, "Commit "):
			commit = i
		}
	}
	if runIn != 0 || why != 1 || commit < why {
		t.Errorf("steps = %q: want the run-in step first, the reason next and the commit step after it", a.Steps)
	}
	if got := len(Group(fs)); got != 1 {
		t.Errorf("the flaws of one line made %d actions, want 1", got)
	}
}

// TestAFixTargetThatStillHasAFlawNamesIt checks the words of the step when
// the walk stopped, and that an unknown fix ignores a stored target.
func TestAFixTargetThatStillHasAFlawNamesIt(t *testing.T) {
	c := npmComp("lodash", "4.17.21")
	c.Dep = &inventory.DepInfo{LockFile: "package-lock.json", Direct: true, DirectKnown: true}
	m := bumpMatch(c, "4.18.0")
	m.Target = &match.Target{From: "4.18.0", Version: "4.18.0", StillHas: []string{"CVE-2026-0203"}}
	f := Build([]match.Match{m}, nil, now)[0]
	if f.Fix.Version != "4.18.0" || f.Fix.Lowest != "" || !slices.Equal(f.Fix.StillHas, []string{"CVE-2026-0203"}) {
		t.Errorf("fix = %+v, want 4.18.0, no lowest, still has CVE-2026-0203", f.Fix)
	}
	if !slices.ContainsFunc(f.Action.Steps, func(s string) bool { return strings.Contains(s, "CVE-2026-0203") }) {
		t.Errorf("steps %q must name the record that the target still has", f.Action.Steps)
	}

	// A walk that did not move names the version that it left alone and what
	// that version has, so that the step does not say that Flare is unable.
	m = bumpMatch(c, "4.18.0")
	m.Target = &match.Target{From: "4.18.0", Version: "4.18.0", StillHas: []string{"CVE-2026-0203"},
		Blocked: &match.TargetHit{Version: "4.18.1", IDs: []string{"MAL-1"}}}
	f = Build([]match.Match{m}, nil, now)[0]
	if !slices.ContainsFunc(f.Action.Steps, func(s string) bool {
		return strings.Contains(s, "4.18.1") && strings.Contains(s, "MAL-1") && strings.Contains(s, "CVE-2026-0203")
	}) {
		t.Errorf("steps %q must name the version not taken and its record", f.Action.Steps)
	}

	// A target for another fix is ignored, as is any target of a fix that is unknown.
	m = bumpMatch(c, "4.18.0")
	m.Target = &match.Target{From: "4.9.9", Version: "4.18.1"}
	if f := Build([]match.Match{m}, nil, now)[0]; f.Fix.Version != "4.18.0" || f.Fix.Lowest != "" {
		t.Errorf("a target of another fix changed the fix: %+v", f.Fix)
	}
}

// TestAFixThatIsADateOfAnotherLineLeavesTheFixUnknown: a record that lists
// the installed version and names only a date as its fix proves the flaw, but
// the date is the fix of another version line (design 2026-12-07), so it
// proves nothing about a fix for this one. "No fix exists" would send the
// person to remove an app that an update may fix (review of 2026-12-07).
func TestAFixThatIsADateOfAnotherLineLeavesTheFixUnknown(t *testing.T) {
	cursor := inventory.Component{
		Kind: inventory.KindApp, Ecosystem: feed.EcoMacApp, Name: "cursor", Version: "3.31.15",
		Location: inventory.Location{Path: "/Applications/Cursor.app"}, App: &inventory.AppInfo{},
	}
	m := match.Match{
		Component: cursor,
		Record:    feed.Record{ID: "CVE-2026-0201", Kind: feed.KindVuln},
		Affected: feed.Affected{
			Ecosystem: feed.EcoMacApp, Package: "cursor", Versions: []string{"3.31.15"},
			Ranges: []feed.Range{{Type: "ECOSYSTEM", Events: []feed.Event{{Introduced: "0"}, {Fixed: "2025.09.17"}}}},
			Action: feed.Action{Type: ActionUpdateApp, FixedVersions: []string{"2025.09.17"}},
		},
		Version: cursor.Version, Confidence: match.Certain,
	}
	fix := FixOf(m)
	if fix.NoFix || !fix.Unknown {
		t.Errorf("fix = %+v, want an unknown fix, not a proven no fix", fix)
	}
}

// TestCheckAdvisoryExplainsWhyAnIndirectPackageIsPresentAndWhatFlareKnows
// checks that a check_advisory finding on a code package says why an indirect
// package is in the project (naming the parent when known, admitting doubt
// when the chain is empty), keeps go mod why out of Action.Command and gated
// on module.CheckPath, and reports what the Go call check knows.
func TestCheckAdvisoryExplainsWhyAnIndirectPackageIsPresentAndWhatFlareKnows(t *testing.T) {
	const advisoryURL = "https://github.com/advisories/GHSA-685w-q87j-wqw3"
	goFalse := false
	goTrue := true

	mkMatch := func(c inventory.Component, bound string) match.Match {
		m := match.Match{
			Component: c,
			Record:    feed.Record{ID: "GHSA-685w-q87j-wqw3", Aliases: []string{"CVE-2026-85747"}, Kind: feed.KindVuln, Refs: []string{advisoryURL}},
			Affected:  feed.Affected{Ecosystem: c.Ecosystem, Package: c.Name, Action: feed.Action{Type: ActionBumpDependency}},
			Version:   c.Version, Confidence: match.Certain,
		}
		if bound != "" {
			m.Affected.Ranges = []feed.Range{{Type: "SEMVER", Events: []feed.Event{{Introduced: "0"}, {LastAffected: bound}}}}
		} else {
			m.Reasons, m.Confidence = []string{match.HintNoVersionRange}, match.NotSure
		}
		return m
	}

	t.Run("indirect Go module without chain admits doubt and gives prose go mod why", func(t *testing.T) {
		c := inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "github.com/docker/distribution", Version: "2.8.3+incompatible",
			Location: inventory.Location{Repo: "/code/flare"},
			Dep:      &inventory.DepInfo{LockFile: "go.mod", DirectKnown: true, Direct: false},
		}
		a := Build([]match.Match{mkMatch(c, "2.8.3+incompatible")}, nil, now)[0].Action
		if a.Type != ActionCheckAdvisory || a.Command != "" {
			t.Fatalf("action = %+v, want check_advisory with no command", a)
		}
		steps := strings.Join(a.Steps, "\n")
		for _, want := range []string{
			"2.8.3+incompatible",
			"does not know which module brings it in",
			"go mod why -m 'github.com/docker/distribution'",
			"does not know whether this code calls the vulnerable API",
			advisoryURL,
		} {
			if !strings.Contains(steps, want) {
				t.Errorf("steps missing %q:\n%s", want, steps)
			}
		}
	})

	t.Run("indirect Go module with unsafe path omits go mod why", func(t *testing.T) {
		c := inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "bad'module;rm", Version: "1.0.0",
			Location: inventory.Location{Repo: "/code/flare"},
			Dep:      &inventory.DepInfo{LockFile: "sub/go.mod", DirectKnown: true, Direct: false, GoCalled: &goFalse},
		}
		a := Build([]match.Match{mkMatch(c, "1.0.0")}, nil, now)[0].Action
		steps := strings.Join(a.Steps, "\n")
		if strings.Contains(steps, "go mod why") {
			t.Errorf("unsafe module path got go mod why:\n%s", steps)
		}
		if !strings.Contains(steps, "does not know which module brings it in") {
			t.Errorf("expected indirect doubt step:\n%s", steps)
		}
		if !strings.Contains(steps, "found no call to the vulnerable API") {
			t.Errorf("expected go_called=false step:\n%s", steps)
		}
	})

	t.Run("indirect package with known parent names it", func(t *testing.T) {
		c := inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: "sub-pkg", Version: "1.2.0",
			Location: inventory.Location{Repo: "/code/app"},
			Dep:      &inventory.DepInfo{LockFile: "package-lock.json", DirectKnown: true, Direct: false, Chain: []string{"top-parent", "sub-pkg"}},
		}
		a := Build([]match.Match{mkMatch(c, "")}, nil, now)[0].Action
		steps := strings.Join(a.Steps, "\n")
		if !strings.Contains(steps, "brought in by top-parent") {
			t.Errorf("steps missing parent name:\n%s", steps)
		}
		if strings.Contains(steps, "vulnerable API") {
			t.Errorf("non-Go package should not get Go call note:\n%s", steps)
		}
	})

	t.Run("indirect npm package with empty chain admits doubt", func(t *testing.T) {
		c := inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "npm", Name: "sub-pkg", Version: "1.2.0",
			Location: inventory.Location{Repo: "/code/app"},
			Dep:      &inventory.DepInfo{LockFile: "package-lock.json", DirectKnown: true, Direct: false},
		}
		a := Build([]match.Match{mkMatch(c, "1.2.0")}, nil, now)[0].Action
		steps := strings.Join(a.Steps, "\n")
		if !strings.Contains(steps, "does not know which package brings it in") {
			t.Errorf("steps missing indirect doubt:\n%s", steps)
		}
	})

	t.Run("direct Go module gets no indirect note and reports call check true", func(t *testing.T) {
		c := inventory.Component{
			Kind: inventory.KindPackage, Ecosystem: "Go", Name: "example.com/direct", Version: "1.0.0",
			Location: inventory.Location{Repo: "/code/flare"},
			Dep:      &inventory.DepInfo{LockFile: "go.mod", DirectKnown: true, Direct: true, GoCalled: &goTrue},
		}
		a := Build([]match.Match{mkMatch(c, "1.0.0")}, nil, now)[0].Action
		steps := strings.Join(a.Steps, "\n")
		if strings.Contains(steps, "indirect") {
			t.Errorf("direct module got indirect step:\n%s", steps)
		}
		if !strings.Contains(steps, "found a call to the vulnerable API") {
			t.Errorf("expected go_called=true step:\n%s", steps)
		}
	})
}
