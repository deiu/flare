// Package macapps scans the Mac apps in the Applications folders: the version
// from each Info.plist, the update channel of Firefox and Chrome, and whether
// a downloaded update is waiting for a relaunch. The result stays on the Mac
// (docs/conventions/inventory-stays-on-the-mac.md).
package macapps

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"howett.net/plist"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// InputKind is the kind of the inputs that this scanner gives to the cache.
const InputKind = "macapp"

const (
	firefoxBundleID = "org.mozilla.firefox"
	chromeBundleID  = "com.google.Chrome"
	safariApp       = "Safari.app"
	firefoxPrefFile = "Contents/Resources/defaults/pref/channel-prefs.js"
	// geckoIniFile holds the Gecko version of a Firefox build in its
	// Milestone line. Firefox and its forks (Zen) ship it.
	geckoIniFile = "Contents/Resources/platform.ini"
	// receiptFile is in every copy that the Mac App Store installed (R737).
	// Only its presence counts; the scan never reads it.
	receiptFile = "Contents/_MASReceipt/receipt"
)

// geckoMilestoneRe reads the Gecko version from platform.ini.
var geckoMilestoneRe = regexp.MustCompile(`(?m)^Milestone=(\d+(?:\.\d+)*)\s*$`)

// chromiumVersionRe is the version of a Chromium build: four numbers.
var chromiumVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`)

// firefoxChannelRe reads the update channel from the pref line that Firefox
// ships in channel-prefs.js.
var firefoxChannelRe = regexp.MustCompile(`pref\(\s*"app\.update\.channel"\s*,\s*"([^"]*)"\s*\)`)

// Result is what a scan found. Inputs is one entry per bundle with a readable
// Info.plist, for the scan cache. Errors holds problems that did not stop the
// scan (an unreadable folder, a process list that failed).
type Result struct {
	Components []inventory.Component
	NotChecked []inventory.NotChecked
	Errors     []string
	Inputs     []inventory.Input
}

// Folders lists the folders that Scan reads for apps: <root>/Applications,
// then <home>/Applications. The system folder comes first, and a base that is
// empty gives none. The app watches the same list for new apps, so the scan
// and the watch read one list.
func Folders(root, home string) []string {
	var out []string
	for _, base := range []string{root, home} {
		if base != "" {
			out = append(out, filepath.Join(base, "Applications"))
		}
	}
	return out
}

// Scan reads every app in <root>/Applications and <home>/Applications: the
// bundles there and in one level of subfolders such as Utilities. A link is
// never followed, so a link to a bundle outside these folders is not read;
// it is listed as not checked instead.
//
// cache and procs may be nil. previous gives the input stored by the last scan
// for an app path; it is where RunningVersion comes from, because a running
// app that was updated on disk reports the old version only in what an
// earlier scan stored (ruling R12). With no stored version RunningVersion
// stays empty and the matcher checks the version on disk.
//
// An app with no version is still a component, with an empty version, and
// the matcher decides: a mapped product then gets not_sure with
// version_not_comparable, instead of Flare hiding the app. A bundle with no
// readable Info.plist or no bundle ID goes to NotChecked as unparsed.
func Scan(root, home string, cache inventory.Cache, procs ProcessLister, previous func(path string) (inventory.Input, bool)) (Result, error) {
	var res Result
	var apps []string
	seen := map[string]bool{}
	for i, dir := range Folders(root, home) {
		// Only the system Applications folder (the first) holds the system
		// Safari. Folders leaves out an empty root, so the first folder is
		// the system one only when there is a root.
		for _, app := range findApps(dir, i == 0 && root != "", &res) {
			if !seen[app] {
				seen[app] = true
				apps = append(apps, app)
			}
		}
	}

	// The process table is read only when there is an app to check against it.
	var running []Process
	if procs != nil && len(apps) > 0 {
		var err error
		running, err = procs.Running()
		if err != nil {
			// Without the process list no update is reported as pending; the
			// apps are still listed, so a scan is not lost for this.
			res.Errors = append(res.Errors, fmt.Sprintf("process list: %v", err))
			running = nil
		}
	}
	for _, app := range apps {
		scanApp(app, cache, running, previous, &res)
	}
	return res, nil
}

// findApps lists the .app bundles in dir and in one level of subfolders. A
// folder that does not exist is normal (no ~/Applications) and is not an
// error.
func findApps(dir string, system bool, res *Result) []string {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", dir, err))
		}
		return nil
	}
	var apps []string
	entries, err := os.ReadDir(resolved)
	if err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", dir, err))
		return nil
	}
	for _, e := range entries {
		path := filepath.Join(resolved, e.Name())
		// Safari is a link into /System/Cryptexes on every current Mac. The
		// Apple OS scanner reads it as part of the system, so reading it here
		// too would give one finding twice, and listing the link as not
		// checked would show a false gap.
		if system && e.Name() == safariApp {
			continue
		}
		if skipLink(path, e, res) {
			continue
		}
		if !e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".app") {
			apps = append(apps, path)
			continue
		}
		subs, err := os.ReadDir(path)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			continue
		}
		for _, s := range subs {
			sub := filepath.Join(path, s.Name())
			if skipLink(sub, s, res) {
				continue
			}
			if s.IsDir() && strings.HasSuffix(s.Name(), ".app") {
				apps = append(apps, sub)
			}
		}
	}
	return apps
}

// skipLink reports whether e is a link that the scan will not follow, and
// lists it as not checked. A link could lead outside the Applications
// folders, so it is never read; but a silent skip would let an app that the
// person runs read as "no findings" (doubt-means-not-sure). Only a link to an
// app or to a folder counts; a link to a plain file is not an app.
func skipLink(path string, e os.DirEntry, res *Result) bool {
	if e.Type()&os.ModeSymlink == 0 {
		return false
	}
	if !strings.HasSuffix(e.Name(), ".app") {
		if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
			return true
		}
	}
	nc := unparsed(path)
	nc.Reason = inventory.ReasonLinkNotFollowed
	res.NotChecked = append(res.NotChecked, nc)
	return true
}

func scanApp(app string, cache inventory.Cache, running []Process, previous func(string) (inventory.Input, bool), res *Result) {
	plistPath := filepath.Join(app, "Contents", "Info.plist")
	info, err := os.Stat(plistPath)
	if err != nil {
		res.NotChecked = append(res.NotChecked, unparsed(app))
		return
	}
	fingerprint := fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size())
	// The Firefox channel is not in the plist, so a change of the channel file
	// must also change the fingerprint.
	if pref, err := os.Stat(filepath.Join(app, firefoxPrefFile)); err == nil {
		fingerprint += fmt.Sprintf("|%d:%d", pref.ModTime().UnixNano(), pref.Size())
	}

	// The same for the files that give the engine version.
	for _, f := range engineFiles(app) {
		if st, err := os.Stat(f); err == nil {
			fingerprint += fmt.Sprintf("|%d:%d", st.ModTime().UnixNano(), st.Size())
		}
	}
	// The receipt can appear when the App Store replaces a direct download,
	// or go in the other direction, with no change to Info.plist. Its own
	// label keeps it apart from the other parts, and a fingerprint of an
	// older build has no such part, so every App Store copy is read again
	// (R737).
	if st, ok := receiptOf(app); ok {
		fingerprint += fmt.Sprintf("|receipt:%d:%d", st.ModTime().UnixNano(), st.Size())
	}

	var input inventory.Input
	hit := false
	if cache != nil {
		input, hit = cache.Get(app, fingerprint)
	}
	if !hit {
		input = readApp(app, plistPath, fingerprint)
	}

	// The stored input is the same data as `previous` gives; it is the fallback
	// for a caller with no previous function.
	var prev *inventory.Component
	if previous != nil {
		if in, ok := previous(app); ok {
			prev = firstApp(in)
		}
	} else if hit {
		prev = firstApp(input)
	}

	// The process list changes without any file changing, so pending is
	// worked out on every scan, also for a cached input.
	comps := make([]inventory.Component, len(input.Components))
	for i, c := range input.Components {
		if c.App != nil {
			a := *c.App
			c.App = &a
			applyPending(&c, info.ModTime(), app, running, prev)
		}
		comps[i] = c
	}
	input.Components = comps

	if len(input.Components) == 0 && len(input.NotChecked) == 0 {
		return
	}
	res.Components = append(res.Components, input.Components...)
	res.NotChecked = append(res.NotChecked, input.NotChecked...)
	// A bundle that failed to parse is not stored, so the next scan reads it
	// again and a fixed file is seen at once.
	if len(input.NotChecked) == 0 {
		res.Inputs = append(res.Inputs, input)
	}
}

func firstApp(in inventory.Input) *inventory.Component {
	for i := range in.Components {
		if in.Components[i].Kind == inventory.KindApp {
			return &in.Components[i]
		}
	}
	return nil
}

func unparsed(app string) inventory.NotChecked {
	return inventory.NotChecked{
		Kind:     inventory.KindApp,
		Name:     strings.TrimSuffix(filepath.Base(app), ".app"),
		Location: app,
		Reason:   inventory.ReasonUnparsed,
	}
}

// readApp reads the Info.plist of one bundle. It never fails: a plist that
// cannot be read, or that has no bundle ID (the only key that maps an app to
// a product), gives a not checked entry.
func readApp(app, plistPath, fingerprint string) inventory.Input {
	in := inventory.Input{Path: app, Kind: InputKind, Fingerprint: fingerprint}
	data, err := os.ReadFile(plistPath)
	if err != nil {
		in.NotChecked = []inventory.NotChecked{unparsed(app)}
		return in
	}
	var keys map[string]any
	if _, err := plist.Unmarshal(data, &keys); err != nil {
		in.NotChecked = []inventory.NotChecked{unparsed(app)}
		return in
	}
	bundleID := str(keys["CFBundleIdentifier"])
	if bundleID == "" {
		in.NotChecked = []inventory.NotChecked{unparsed(app)}
		return in
	}
	version := str(keys["CFBundleShortVersionString"])
	if version == "" {
		version = str(keys["CFBundleVersion"])
	}
	engine, engineVersion := engineOf(app)
	in.Components = []inventory.Component{{
		Kind:     inventory.KindApp,
		Version:  version,
		SourceID: bundleID,
		Location: inventory.Location{Path: app},
		App: &inventory.AppInfo{BundleID: bundleID, Channel: channelOf(app, bundleID, keys),
			Executable: executableOf(app, keys), Engine: engine, EngineVersion: engineVersion,
			AppStore: hasReceipt(app)},
	}}
	return in
}

// receiptOf gives the stat of the App Store receipt of a bundle. Lstat, and
// only a regular file in a real _MASReceipt folder, because a link could
// point anywhere and a folder is not a receipt: neither proves that the App
// Store installed this copy.
func receiptOf(app string) (os.FileInfo, bool) {
	dir, err := os.Lstat(filepath.Join(app, filepath.Dir(receiptFile)))
	if err != nil || !dir.IsDir() {
		return nil, false
	}
	st, err := os.Lstat(filepath.Join(app, receiptFile))
	if err != nil || !st.Mode().IsRegular() {
		return nil, false
	}
	return st, true
}

// hasReceipt reports whether the App Store installed this copy of the app
// (R737). The fingerprint and the component use the same test, so a cached
// input never holds another answer than a fresh read.
func hasReceipt(app string) bool {
	_, ok := receiptOf(app)
	return ok
}

// engineOf reads the browser engine that an app ships, or "" for none. A
// Gecko app has its Milestone in platform.ini. A Chromium app keeps its
// Chromium version as the version of one of its frameworks, but so does any
// app with a framework, so the framework must have the four numbers of a
// Chromium version and the Helpers folder that only a browser engine has
// (Electron's version has three numbers, and Sparkle has no Helpers). The
// app's own version says nothing about its engine.
func engineOf(app string) (engine, version string) {
	if data, err := os.ReadFile(filepath.Join(app, geckoIniFile)); err == nil {
		if m := geckoMilestoneRe.FindSubmatch(data); m != nil {
			return feed.EngineGecko, string(m[1])
		}
	}
	for _, base := range frameworkBases(app) {
		if _, err := os.Stat(filepath.Join(base, "Helpers")); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join(base, "Resources", "Info.plist"))
		if err != nil {
			continue
		}
		var keys map[string]any
		if _, err := plist.Unmarshal(data, &keys); err != nil {
			continue
		}
		if v := str(keys["CFBundleShortVersionString"]); chromiumVersionRe.MatchString(v) {
			return feed.EngineChromium, v
		}
	}
	return "", ""
}

// frameworkBases lists the folders of each framework of an app that can hold
// its Resources and Helpers: Versions/A first (Arc), then the framework
// itself (a flat layout, as Chrome has).
func frameworkBases(app string) []string {
	dir := filepath.Join(app, "Contents", "Frameworks")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var bases []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".framework") {
			fw := filepath.Join(dir, e.Name())
			bases = append(bases, filepath.Join(fw, "Versions", "A"), fw)
		}
	}
	return bases
}

// engineFiles lists the files that the engine version is read from, so that a
// change of one changes the fingerprint of the app.
func engineFiles(app string) []string {
	files := []string{filepath.Join(app, geckoIniFile)}
	for _, base := range frameworkBases(app) {
		files = append(files, filepath.Join(base, "Resources", "Info.plist"))
	}
	return files
}

// executableOf names the main executable of a bundle. A bundle with no
// CFBundleExecutable key is launched by its bundle name, the old default.
func executableOf(app string, keys map[string]any) string {
	if exe := str(keys["CFBundleExecutable"]); exe != "" && !strings.ContainsRune(exe, filepath.Separator) {
		return exe
	}
	return strings.TrimSuffix(filepath.Base(app), ".app")
}

// channelOf gives the update channel only for the two apps whose channel
// changes which records apply. Firefox keeps it in a pref file; Chrome keeps
// it in the plist, and a stable Chrome has no such key (ruling R11).
func channelOf(app, bundleID string, keys map[string]any) string {
	switch bundleID {
	case firefoxBundleID:
		data, err := os.ReadFile(filepath.Join(app, firefoxPrefFile))
		if err != nil {
			return ""
		}
		if m := firefoxChannelRe.FindSubmatch(data); m != nil {
			return string(m[1])
		}
	case chromeBundleID:
		// Chrome's own reading of the key (ParseChannelId in
		// chrome/common/channel_info_mac.mm): an Arm or universal build names
		// the stable channel "arm64" or "universal", and puts that word with
		// a dash before the other channels ("universal-extended"). The live
		// QA found "universal" on a stable Chrome.
		ch := strings.ToLower(strings.TrimSpace(str(keys["KSChannelID"])))
		if ch == "arm64" || ch == "universal" {
			return "stable"
		}
		ch = strings.TrimPrefix(ch, "arm64-")
		ch = strings.TrimPrefix(ch, "universal-")
		if ch != "" {
			return ch
		}
		return "stable"
	}
	return ""
}

// applyPending sets UpdatePending and RunningVersion. An update is pending
// when the main executable of the bundle runs and started before the
// Info.plist was last written: the copy in memory is older than the copy on
// disk. Only the main executable counts. A helper (a crash handler, a login
// item) of the old copy can keep running after the person relaunched the
// app, and counting it would keep the old version for ever, so a fixed app
// could still alarm.
func applyPending(c *inventory.Component, plistTime time.Time, app string, running []Process, prev *inventory.Component) {
	c.App.UpdatePending = false
	c.App.RunningVersion = ""
	exe := c.App.Executable
	if exe == "" {
		exe = strings.TrimSuffix(filepath.Base(app), ".app")
	}
	main := filepath.Join(app, "Contents", "MacOS", exe)
	for _, p := range running {
		if p.ExecPath == main && p.Start.Before(plistTime) {
			c.App.UpdatePending = true
			break
		}
	}
	if !c.App.UpdatePending || prev == nil || prev.Version == "" {
		return
	}
	switch {
	case prev.Version != c.Version:
		c.App.RunningVersion = prev.Version
	case prev.App != nil && prev.App.RunningVersion != c.Version:
		// The disk version did not change since the scan that saw the old
		// copy, and that copy is still running.
		c.App.RunningVersion = prev.App.RunningVersion
	}
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
