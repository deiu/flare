package macapps

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"howett.net/plist"

	"github.com/deiu/flare/internal/inventory"
)

type fakeProcs struct {
	procs []Process
	err   error
}

func (f fakeProcs) Running() ([]Process, error) { return f.procs, f.err }

type fakeCache map[string]inventory.Input

func (f fakeCache) Get(path, fingerprint string) (inventory.Input, bool) {
	in, ok := f[path]
	if !ok || in.Fingerprint != fingerprint {
		return inventory.Input{}, false
	}
	return in, true
}

// newRoot gives a fake file system root and home, both with their real path,
// because the scan resolves links and a temp folder is behind one on macOS.
func newRoot(t *testing.T) (root, home string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home, err = filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root, home
}

// writeApp writes a bundle with an Info.plist of the given keys and returns
// the path of the bundle. A nil keys map writes a bundle with no Info.plist.
func writeApp(t *testing.T, dir, name string, keys map[string]any) string {
	t.Helper()
	app := filepath.Join(dir, name)
	contents := filepath.Join(app, "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	if keys == nil {
		return app
	}
	data, err := plist.Marshal(keys, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return app
}

func setPlistTime(t *testing.T, app string, mtime time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(app, "Contents", "Info.plist"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func writeFirefoxChannel(t *testing.T, app, channel string) {
	t.Helper()
	dir := filepath.Join(app, "Contents", "Resources", "defaults", "pref")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "pref(\"app.update.channel\", \"" + channel + "\");\n"
	if err := os.WriteFile(filepath.Join(dir, "channel-prefs.js"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func scan(t *testing.T, root, home string, procs ProcessLister, previous func(string) (inventory.Input, bool)) Result {
	t.Helper()
	res, err := Scan(root, home, nil, procs, previous)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func byBundle(res Result, id string) (inventory.Component, bool) {
	for _, c := range res.Components {
		if c.SourceID == id {
			return c, true
		}
	}
	return inventory.Component{}, false
}

func TestMacAppsOddPlist(t *testing.T) {
	root, home := newRoot(t)
	apps := filepath.Join(root, "Applications")
	writeApp(t, apps, "NoPlist.app", nil)
	writeApp(t, apps, "NoVersion.app", map[string]any{"CFBundleIdentifier": "com.example.noversion"})
	writeApp(t, apps, "Beta.app", map[string]any{
		"CFBundleIdentifier":         "com.google.Chrome",
		"CFBundleShortVersionString": "1.0 (beta)",
	})
	bad := writeApp(t, apps, "Broken.app", map[string]any{})
	if err := os.WriteFile(filepath.Join(bad, "Contents", "Info.plist"), []byte("not a plist"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := scan(t, root, home, nil, nil)

	beta, ok := byBundle(res, "com.google.Chrome")
	if !ok || beta.Version != "1.0 (beta)" {
		t.Fatalf("the raw version must reach the matcher, got %+v", beta)
	}
	nov, ok := byBundle(res, "com.example.noversion")
	if !ok || nov.Version != "" {
		t.Fatalf("an app with no version must still be a component with an empty version, got %+v", nov)
	}
	if len(res.Components) != 2 {
		t.Fatalf("components = %d, want 2", len(res.Components))
	}
	reasons := map[string]string{}
	for _, nc := range res.NotChecked {
		reasons[filepath.Base(nc.Location)] = nc.Reason
	}
	for _, name := range []string{"NoPlist.app", "Broken.app"} {
		if reasons[name] != inventory.ReasonUnparsed {
			t.Errorf("%s: reason = %q, want %q", name, reasons[name], inventory.ReasonUnparsed)
		}
	}
}

func TestMacAppsVersionKeyAndFolders(t *testing.T) {
	root, home := newRoot(t)
	writeApp(t, filepath.Join(root, "Applications"), "Short.app", map[string]any{
		"CFBundleIdentifier": "com.example.short", "CFBundleShortVersionString": "2.5", "CFBundleVersion": "2500",
	})
	writeApp(t, filepath.Join(root, "Applications"), "Long.app", map[string]any{
		"CFBundleIdentifier": "com.example.long", "CFBundleVersion": "77",
	})
	writeApp(t, filepath.Join(root, "Applications", "Utilities"), "Util.app", map[string]any{
		"CFBundleIdentifier": "com.example.util", "CFBundleShortVersionString": "1",
	})
	writeApp(t, filepath.Join(root, "Applications", "Utilities", "Deeper"), "TooDeep.app", map[string]any{
		"CFBundleIdentifier": "com.example.toodeep", "CFBundleShortVersionString": "1",
	})
	writeApp(t, filepath.Join(home, "Applications"), "Mine.app", map[string]any{
		"CFBundleIdentifier": "com.example.mine", "CFBundleShortVersionString": "3",
	})
	// A link to a bundle outside the Applications folders is never followed.
	outside := writeApp(t, t.TempDir(), "Outside.app", map[string]any{
		"CFBundleIdentifier": "com.example.outside", "CFBundleShortVersionString": "9",
	})
	if err := os.Symlink(outside, filepath.Join(root, "Applications", "Linked.app")); err != nil {
		t.Fatal(err)
	}

	res := scan(t, root, home, nil, nil)

	want := map[string]string{
		"com.example.short": "2.5", "com.example.long": "77",
		"com.example.util": "1", "com.example.mine": "3",
	}
	if len(res.Components) != len(want) {
		t.Fatalf("components = %+v, want %d", res.Components, len(want))
	}
	for id, v := range want {
		c, ok := byBundle(res, id)
		if !ok || c.Version != v {
			t.Errorf("%s: got %+v, want version %s", id, c, v)
		}
		if ok && (c.Kind != inventory.KindApp || c.App == nil || c.App.BundleID != id || c.Location.Path == "") {
			t.Errorf("%s: wrong shape %+v", id, c)
		}
	}
	if len(res.Inputs) != len(want) || res.Inputs[0].Kind != "macapp" || res.Inputs[0].Fingerprint == "" {
		t.Errorf("inputs = %+v", res.Inputs)
	}
}

func TestMacAppsChannels(t *testing.T) {
	cases := []struct {
		name   string
		bundle string
		keys   map[string]any
		pref   string
		want   string
	}{
		{"firefox release", "org.mozilla.firefox", nil, "release", "release"},
		{"firefox esr", "org.mozilla.firefox", nil, "esr", "esr"},
		{"firefox beta", "org.mozilla.firefox", nil, "beta", "beta"},
		{"firefox without a channel file", "org.mozilla.firefox", nil, "", ""},
		{"chrome without KSChannelID is stable", "com.google.Chrome", nil, "", "stable"},
		{"chrome extended is lowercased", "com.google.Chrome", map[string]any{"KSChannelID": "Extended"}, "", "extended"},
		// The values of chrome/common/channel_info_mac.mm (ParseChannelId):
		// Arm and universal builds name the stable channel by the build, and
		// the other channels with the build as a prefix.
		{"chrome universal is stable", "com.google.Chrome", map[string]any{"KSChannelID": "universal"}, "", "stable"},
		{"chrome arm64 is stable", "com.google.Chrome", map[string]any{"KSChannelID": "arm64"}, "", "stable"},
		{"chrome universal extended is extended", "com.google.Chrome", map[string]any{"KSChannelID": "universal-extended"}, "", "extended"},
		{"chrome arm64 beta is beta", "com.google.Chrome", map[string]any{"KSChannelID": "arm64-beta"}, "", "beta"},
		{"other apps have no channel", "com.example.app", map[string]any{"KSChannelID": "beta"}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, home := newRoot(t)
			keys := map[string]any{"CFBundleIdentifier": tc.bundle, "CFBundleShortVersionString": "1"}
			for k, v := range tc.keys {
				keys[k] = v
			}
			app := writeApp(t, filepath.Join(root, "Applications"), "App.app", keys)
			if tc.pref != "" {
				writeFirefoxChannel(t, app, tc.pref)
			}
			res := scan(t, root, home, nil, nil)
			c, ok := byBundle(res, tc.bundle)
			if !ok {
				t.Fatalf("no component in %+v", res)
			}
			if c.App.Channel != tc.want {
				t.Errorf("channel = %q, want %q", c.App.Channel, tc.want)
			}
		})
	}
}

func TestMacAppsChannelChangeBreaksCache(t *testing.T) {
	root, home := newRoot(t)
	app := writeApp(t, filepath.Join(root, "Applications"), "Firefox.app", map[string]any{
		"CFBundleIdentifier": "org.mozilla.firefox", "CFBundleShortVersionString": "130",
	})
	writeFirefoxChannel(t, app, "release")
	first := scan(t, root, home, nil, nil)

	writeFirefoxChannel(t, app, "esr-longer")
	second := scan(t, root, home, nil, nil)
	if first.Inputs[0].Fingerprint == second.Inputs[0].Fingerprint {
		t.Fatal("a changed channel file must change the fingerprint")
	}
}

func TestMacAppsCacheHitIsNotReadAgain(t *testing.T) {
	root, home := newRoot(t)
	writeApp(t, filepath.Join(root, "Applications"), "App.app", map[string]any{
		"CFBundleIdentifier": "com.example.app", "CFBundleShortVersionString": "1",
	})
	first := scan(t, root, home, nil, nil)
	stored := first.Inputs[0]
	stored.Components = []inventory.Component{{Kind: inventory.KindApp, SourceID: "from.cache", Version: "42", App: &inventory.AppInfo{}}}

	res, err := Scan(root, home, fakeCache{stored.Path: stored}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := byBundle(res, "from.cache"); !ok || len(res.Components) != 1 {
		t.Fatalf("a cached input must be used as stored, got %+v", res.Components)
	}
}

func TestMacAppsPendingRelaunch(t *testing.T) {
	plistTime := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	before := plistTime.Add(-time.Hour)
	after := plistTime.Add(time.Hour)

	cases := []struct {
		name        string
		procStart   time.Time
		outside     bool
		prevVersion string
		prevRunning string
		wantPending bool
		wantRunning string
		// helper adds a helper process of the bundle that started before the
		// update; only the main executable decides.
		helper bool
	}{
		{"started before the update with an older stored version", before, false, "100", "", true, "100", false},
		{"started before the update with no stored version", before, false, "", "", true, "", false},
		{"started after the update", after, false, "100", "", false, "", false},
		{"process outside the bundle", before, true, "100", "", false, "", false},
		{"stored version equal to the disk version", before, false, "101", "", true, "", false},
		{"stored running version is kept while still pending", before, false, "101", "100", true, "100", false},
		{"an old helper does not keep a relaunched app pending", after, false, "100", "", false, "", true},
		{"an old helper alone does not make the app pending", time.Time{}, false, "100", "", false, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, home := newRoot(t)
			app := writeApp(t, filepath.Join(root, "Applications"), "Chrome.app", map[string]any{
				"CFBundleIdentifier": "com.google.Chrome", "CFBundleShortVersionString": "101",
				"CFBundleExecutable": "Google Chrome",
			})
			setPlistTime(t, app, plistTime)
			exec := filepath.Join(app, "Contents", "MacOS", "Google Chrome")
			if tc.outside {
				exec = filepath.Join(root, "Applications", "Chrome.app.helper", "x")
			}
			procs := fakeProcs{procs: []Process{{PID: 1, ExecPath: "/usr/sbin/cfprefsd", Start: before}}}
			if !tc.procStart.IsZero() {
				procs.procs = append(procs.procs, Process{PID: 2, ExecPath: exec, Start: tc.procStart})
			}
			if tc.helper {
				procs.procs = append(procs.procs, Process{PID: 3, Start: before, ExecPath: filepath.Join(app,
					"Contents", "Frameworks", "Google Chrome Framework.framework", "Helpers", "chrome_crashpad_handler")})
			}
			var previous func(string) (inventory.Input, bool)
			if tc.prevVersion != "" {
				previous = func(path string) (inventory.Input, bool) {
					if path != app {
						return inventory.Input{}, false
					}
					return inventory.Input{Path: path, Components: []inventory.Component{{
						Kind: inventory.KindApp, Version: tc.prevVersion,
						App: &inventory.AppInfo{RunningVersion: tc.prevRunning},
					}}}, true
				}
			}
			res := scan(t, root, home, procs, previous)
			c, _ := byBundle(res, "com.google.Chrome")
			if c.App.UpdatePending != tc.wantPending || c.App.RunningVersion != tc.wantRunning {
				t.Errorf("pending=%v running=%q, want pending=%v running=%q",
					c.App.UpdatePending, c.App.RunningVersion, tc.wantPending, tc.wantRunning)
			}
		})
	}
}

func TestMacAppsPendingRelaunchIsRecheckedOnCacheHit(t *testing.T) {
	root, home := newRoot(t)
	app := writeApp(t, filepath.Join(root, "Applications"), "Chrome.app", map[string]any{
		"CFBundleIdentifier": "com.google.Chrome", "CFBundleShortVersionString": "101",
		"CFBundleExecutable": "x",
	})
	plistTime := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	setPlistTime(t, app, plistTime)
	first := scan(t, root, home, nil, nil)
	cache := fakeCache{first.Inputs[0].Path: first.Inputs[0]}

	// The plist did not change, but the app started before it did: the process
	// list alone makes the update pending, so the cache cannot hide it.
	procs := fakeProcs{procs: []Process{{PID: 2, ExecPath: filepath.Join(app, "Contents", "MacOS", "x"), Start: plistTime.Add(-time.Hour)}}}
	res, err := Scan(root, home, cache, procs, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := byBundle(res, "com.google.Chrome")
	if !c.App.UpdatePending {
		t.Fatal("a cache hit must not hide a pending relaunch")
	}
}

func TestMacAppsProcessListFailureIsReported(t *testing.T) {
	root, home := newRoot(t)
	writeApp(t, filepath.Join(root, "Applications"), "App.app", map[string]any{
		"CFBundleIdentifier": "com.example.app", "CFBundleShortVersionString": "1",
	})
	res := scan(t, root, home, fakeProcs{err: os.ErrPermission}, nil)
	if len(res.Components) != 1 || len(res.Errors) == 0 {
		t.Fatalf("apps must still be listed and the failure reported, got %+v", res)
	}
}

// writeFramework writes a framework of an app. layout "versioned" puts the
// Info.plist under Versions/A/Resources, as Arc does; "flat" puts it under
// Resources. A true helpers makes the Helpers folder that a browser engine
// has and a utility framework has not.
func writeFramework(t *testing.T, app, name, layout, version string, helpers bool) {
	t.Helper()
	fw := filepath.Join(app, "Contents", "Frameworks", name+".framework")
	base := fw
	if layout == "versioned" {
		base = filepath.Join(fw, "Versions", "A")
	}
	if err := os.MkdirAll(filepath.Join(base, "Resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if helpers {
		if err := os.MkdirAll(filepath.Join(base, "Helpers"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := plist.Marshal(map[string]any{"CFBundleShortVersionString": version}, plist.BinaryFormat)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "Resources", "Info.plist"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMacAppsReadsTheChromiumVersionOfAFramework(t *testing.T) {
	tests := []struct {
		name   string
		layout string
		prep   func(t *testing.T, app string)
		want   string
	}{
		{"the framework with four numbers and a Helpers folder, past others that lack one", "versioned", func(t *testing.T, app string) {
			// These sort before the engine framework and must be skipped: four
			// numbers but no Helpers, and a Helpers folder but three numbers
			// (Electron and Sparkle look like this).
			writeFramework(t, app, "AAA", "versioned", "9.9.9.9", false)
			writeFramework(t, app, "Ab Electron Framework", "versioned", "37.2.0", true)
		}, "154.0.8037.98"},
		{"a framework with the flat layout of Chrome", "flat", nil, "154.0.8037.98"},
		{"an app with only utility frameworks has no engine", "versioned", func(t *testing.T, app string) {
			if err := os.RemoveAll(filepath.Join(app, "Contents", "Frameworks", "ArcCore.framework")); err != nil {
				t.Fatal(err)
			}
			writeFramework(t, app, "Sparkle", "versioned", "2.6.4", false)
		}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, home := newRoot(t)
			app := writeApp(t, filepath.Join(root, "Applications"), "Arc.app", map[string]any{
				"CFBundleIdentifier": "company.thebrowser.Browser", "CFBundleShortVersionString": "1.167.1",
			})
			writeFramework(t, app, "ArcCore", tc.layout, "154.0.8037.98", true)
			if tc.prep != nil {
				tc.prep(t, app)
			}
			res := scan(t, root, home, nil, nil)
			c, ok := byBundle(res, "company.thebrowser.Browser")
			if !ok {
				t.Fatal("Arc not found")
			}
			if c.Version != "1.167.1" {
				t.Errorf("the app version must stay the app's own, got %q", c.Version)
			}
			wantEngine := ""
			if tc.want != "" {
				wantEngine = "chromium"
			}
			if c.App.Engine != wantEngine || c.App.EngineVersion != tc.want {
				t.Errorf("engine = %q %q, want %q %q", c.App.Engine, c.App.EngineVersion, wantEngine, tc.want)
			}
		})
	}
}

func TestMacAppsReadsTheGeckoMilestone(t *testing.T) {
	root, home := newRoot(t)
	app := writeApp(t, filepath.Join(root, "Applications"), "Zen.app", map[string]any{
		"CFBundleIdentifier": "app.zen-browser.zen", "CFBundleShortVersionString": "1.14.11b",
	})
	res := filepath.Join(app, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	ini := "[Build]\nBuildID=20250809085139\nMilestone=141.0.3\nSourceStamp=0585c3\n"
	if err := os.WriteFile(filepath.Join(res, "platform.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	first := scan(t, root, home, nil, nil)
	c, ok := byBundle(first, "app.zen-browser.zen")
	if !ok || c.App.Engine != "gecko" || c.App.EngineVersion != "141.0.3" {
		t.Fatalf("engine = %+v, want gecko 141.0.3", c.App)
	}

	// A new engine inside the same app must not be served from the cache.
	ini = "[Build]\nMilestone=142.0\n"
	if err := os.WriteFile(filepath.Join(res, "platform.ini"), []byte(ini), 0o644); err != nil {
		t.Fatal(err)
	}
	second := scan(t, root, home, nil, nil)
	if first.Inputs[0].Fingerprint == second.Inputs[0].Fingerprint {
		t.Fatal("a changed platform.ini must change the fingerprint")
	}
}

func TestMacAppsChromiumFrameworkChangeBreaksCache(t *testing.T) {
	root, home := newRoot(t)
	app := writeApp(t, filepath.Join(root, "Applications"), "Arc.app", map[string]any{
		"CFBundleIdentifier": "company.thebrowser.Browser", "CFBundleShortVersionString": "1.167.1",
	})
	writeFramework(t, app, "ArcCore", "versioned", "154.0.8037.98", true)
	first := scan(t, root, home, nil, nil)

	writeFramework(t, app, "ArcCore", "versioned", "155.0.1.1", true)
	second := scan(t, root, home, nil, nil)
	if first.Inputs[0].Fingerprint == second.Inputs[0].Fingerprint {
		t.Fatal("a changed engine framework must change the fingerprint")
	}
}

// TestMacAppsSeesTheAppStoreReceiptOfACopy covers R737: only a regular file
// at Contents/_MASReceipt/receipt makes a copy an App Store copy. A link
// could point anywhere and a folder is no receipt.
func TestMacAppsSeesTheAppStoreReceiptOfACopy(t *testing.T) {
	tests := []struct {
		name    string
		receipt func(t *testing.T, path, outside string)
		want    bool
	}{
		{"a receipt file", func(t *testing.T, path, _ string) { writeFile(t, path) }, true},
		{"no receipt", func(*testing.T, string, string) {}, false},
		{"a receipt that is a link to a file", func(t *testing.T, path, outside string) {
			writeFile(t, outside)
			if err := os.Symlink(outside, path); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a receipt that is a folder", func(t *testing.T, path, _ string) {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"a receipt in a folder that is a link", func(t *testing.T, path, outside string) {
			writeFile(t, filepath.Join(outside, "receipt"))
			dir := filepath.Dir(path)
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, dir); err != nil {
				t.Fatal(err)
			}
		}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, home := newRoot(t)
			app := writeApp(t, filepath.Join(root, "Applications"), "Slack.app", map[string]any{
				"CFBundleIdentifier": "com.tinyspeck.slackmacgap", "CFBundleShortVersionString": "4.41",
			})
			dir := filepath.Join(app, "Contents", "_MASReceipt")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			tc.receipt(t, filepath.Join(dir, "receipt"), filepath.Join(home, "receipt"))
			c, ok := byBundle(scan(t, root, home, nil, nil), "com.tinyspeck.slackmacgap")
			if !ok {
				t.Fatal("the app is not listed")
			}
			if c.App.AppStore != tc.want {
				t.Errorf("AppStore = %v, want %v", c.App.AppStore, tc.want)
			}
		})
	}
}

// TestMacAppsReceiptThatAppearsBreaksCache covers R737: the App Store can
// replace a direct download with no change to Info.plist, and a stored input
// must not keep the old answer.
func TestMacAppsReceiptThatAppearsBreaksCache(t *testing.T) {
	root, home := newRoot(t)
	app := writeApp(t, filepath.Join(root, "Applications"), "Slack.app", map[string]any{
		"CFBundleIdentifier": "com.tinyspeck.slackmacgap", "CFBundleShortVersionString": "4.41",
	})
	first := scan(t, root, home, nil, nil)
	stored := first.Inputs[0]

	writeFile(t, filepath.Join(app, "Contents", "_MASReceipt", "receipt"))
	res, err := Scan(root, home, fakeCache{stored.Path: stored}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := byBundle(res, "com.tinyspeck.slackmacgap")
	if !ok || !c.App.AppStore {
		t.Fatalf("component %+v, want the app read again as an App Store copy", c)
	}
}

// writeFile writes a small file and the folders above it.
func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
