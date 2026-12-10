package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
	"github.com/deiu/flare/internal/inventory/extensions"
	"github.com/deiu/flare/internal/inventory/lockfiles"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
	_ "modernc.org/sqlite" // the driver that edb registers, for a raw read in a test
)

var testNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// writeLodash writes an npm project with a runtime lodash 4.17.20, which the
// frozen feed has a record for.
func writeLodash(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json": `{"name":"app","dependencies":{"lodash":"4.17.20"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"lodash":"4.17.20"}},
			"node_modules/lodash":{"version":"4.17.20","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.20.tgz","integrity":"sha512-a"}}}`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// resolved returns dir with its symbolic links resolved, as the scanners
// store paths (the macOS temp folder is under a link).
func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// builtFeed builds the frozen feed from the seq folders and returns its folder.
func builtFeed(t *testing.T, seqDirs ...string) string {
	t.Helper()
	dir := t.TempDir()
	testfeed.Build(t, dir, seqDirs...)
	return dir
}

func codeOptions(t *testing.T, feedDir string, folders ...string) Options {
	t.Helper()
	return Options{
		DataDir:       t.TempDir(),
		FeedURL:       feedDir,
		PubKeyPath:    testfeed.PubKeyPath(),
		Folders:       folders,
		Areas:         []string{AreaCode},
		Workers:       1,
		Home:          t.TempDir(),
		Root:          t.TempDir(),
		Now:           func() time.Time { return testNow },
		NoNotifyState: true,
		// No test reads the process table or the Docker of the real Mac.
		Procs:  noProcs{},
		Docker: dockerStopped,
		// Nor does any test run lsof on it.
		Ports: fixedPorts{},
		// Nor does any test depend on the Gos of the real Mac.
		LocalGos: func() []LocalGo { return nil },
	}
}

func keysOf(fs []finding.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Key)
	}
	return out
}

func TestRunRefusesOptionsItCannotUse(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Options)
	}{
		{"an empty home folder", func(o *Options) { o.Home = "" }},
		{"an empty data folder", func(o *Options) { o.DataDir = "" }},
		{"an unknown area", func(o *Options) { o.Areas = []string{"phone"} }},
		{"a scan that keeps its state and records notifications", func(o *Options) { o.NoNotifyState, o.KeepState = false, true }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, t.TempDir())
			tc.change(&o)
			if _, _, err := Run(context.Background(), o); !errors.Is(err, ErrBadOptions) {
				t.Errorf("Run error = %v, want ErrBadOptions", err)
			}
		})
	}
}

func TestRunStopsWhenAnotherEngineHoldsTheLock(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	release, err := lock.Acquire(filepath.Join(o.DataDir, "engine.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, _, err := Run(context.Background(), o); !errors.Is(err, lock.ErrLocked) {
		t.Errorf("Run error = %v, want lock.ErrLocked", err)
	}
}

func TestRunRefusesAFeedThatFailsVerification(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	seq1 := builtFeed(t, "seq1")

	other := filepath.Join(t.TempDir(), "other.key.pub")
	if err := feed.GenerateKeyFiles(filepath.Join(t.TempDir(), "other.key"), other); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		setup func(t *testing.T, o *Options)
		cause error
	}{
		{"a manifest signed by another key", func(t *testing.T, o *Options) { o.PubKeyPath = other }, feedsync.ErrBadSignature},
		{"a manifest of another key than the stored feed", func(t *testing.T, o *Options) {
			if _, _, err := Run(context.Background(), *o); err != nil {
				t.Fatalf("first scan: %v", err)
			}
			// The same feed signed again by a key that the stored feed does not
			// accept, trusted alone with --pubkey.
			dir := t.TempDir()
			priv, pub := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
			if err := feed.GenerateKeyFiles(priv, pub); err != nil {
				t.Fatal(err)
			}
			key, err := feed.LoadPrivateKey(priv)
			if err != nil {
				t.Fatal(err)
			}
			pubKey, err := feed.LoadPublicKey(testfeed.PubKeyPath())
			if err != nil {
				t.Fatal(err)
			}
			env, err := os.ReadFile(filepath.Join(seq1, "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			m, err := feed.VerifyManifest(env, pubKey)
			if err != nil {
				t.Fatal(err)
			}
			resigned := builtFeed(t, "seq1")
			signed, err := feed.SignManifest(m, key)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(resigned, "manifest.json"), signed, 0o644); err != nil {
				t.Fatal(err)
			}
			o.FeedURL, o.PubKeyPath = resigned, pub
		}, feedsync.ErrSeqBackward},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, seq1, repo)
			tc.setup(t, &o)
			out, _, err := Run(context.Background(), o)
			if !errors.Is(err, ErrFeedRefused) || !errors.Is(err, tc.cause) {
				t.Fatalf("Run error = %v, want ErrFeedRefused wrapping %v", err, tc.cause)
			}
			if len(out.Findings) != 0 {
				t.Errorf("a refused feed gave findings %v", keysOf(out.Findings))
			}
		})
	}
}

func TestRunGoesOnWhenAnAreaOrAnInputFails(t *testing.T) {
	good := t.TempDir()
	writeLodash(t, good)
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "package-lock.json"), []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		folders  []string
		findings int
	}{
		{"a scan whose only folder is gone fails the code area", []string{filepath.Join(t.TempDir(), "gone")}, 0},
		{"a lock file that cannot be parsed leaves the others", []string{broken, good}, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := Run(context.Background(), codeOptions(t, builtFeed(t, "seq1"), tc.folders...))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(out.Errors) != 1 {
				t.Errorf("Errors = %q, want one line", out.Errors)
			}
			if len(out.Findings) != tc.findings {
				t.Errorf("findings = %v, want %d", keysOf(out.Findings), tc.findings)
			}
			if out.FeedSeq != 1 {
				t.Errorf("FeedSeq = %d, want 1: the run must go on to the sync", out.FeedSeq)
			}
		})
	}
}

func TestTheOutputHasTheFeedTime(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.FeedGenerated == nil {
		t.Fatal("FeedGenerated is nil after a sync")
	}
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	want, ok, err := db.FeedGenerated()
	if err != nil || !ok {
		t.Fatalf("stored feed time: %v, %v", ok, err)
	}
	if !out.FeedGenerated.Equal(want) {
		t.Errorf("FeedGenerated = %v, want the stored %v", out.FeedGenerated, want)
	}
}

func TestAFailedAreaIsListedAndAnInputErrorIsNot(t *testing.T) {
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, "package-lock.json"), []byte(`{"lockfileVersion":3,"packages":{`), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		folder string
		want   []string
	}{
		{"a scan whose only folder is gone fails the code area", filepath.Join(t.TempDir(), "gone"), []string{AreaCode}},
		{"a broken lock file is an input error only", broken, []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := Run(context.Background(), codeOptions(t, builtFeed(t, "seq1"), tc.folder))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(out.Errors) != 1 {
				t.Fatalf("Errors = %q, want one line", out.Errors)
			}
			if out.FailedAreas == nil || !slices.Equal(out.FailedAreas, tc.want) {
				t.Errorf("FailedAreas = %#v, want %#v", out.FailedAreas, tc.want)
			}
		})
	}
}

// TestCodeAreaWithNoFoldersIsNotCheckedAndNotAnError checks that a scan
// with no code folder (none given, none stored) gives a no_code_folders
// entry and no error line, so a whole scan before the person chose folders
// does not fail; and that it deletes no stored code finding, because the
// code was not checked.
func TestCodeAreaWithNoFoldersIsNotCheckedAndNotAnError(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	first := mustRun(t, o)
	if len(first.Findings) != 1 {
		t.Fatalf("findings = %v, want the lodash finding", keysOf(first.Findings))
	}

	o.Folders = nil
	out := mustRun(t, o)
	if len(out.Errors) != 0 {
		t.Errorf("Errors = %q, want none", out.Errors)
	}
	var reasons []string
	for _, nc := range out.NotChecked {
		reasons = append(reasons, nc.Reason)
	}
	if !slices.Equal(reasons, []string{inventory.ReasonNoCodeFolders}) {
		t.Errorf("not checked reasons = %v, want only no_code_folders", reasons)
	}
	var seen map[string]time.Time
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		seen, err = db.FindingsFirstSeen()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := seen[first.Findings[0].Key]; !ok {
		t.Errorf("the stored lodash finding was deleted by a scan that read no code")
	}
}

// writeDockerfile writes a Dockerfile on debian:buster, which the frozen
// feed's eol data says is out of support.
func writeDockerfile(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM debian:buster\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// storedKeys reads the keys of the stored findings.
func storedKeys(t *testing.T, o Options) map[string]time.Time {
	t.Helper()
	var seen map[string]time.Time
	if err := withDB(o, func(db *edb.DB) error {
		var err error
		seen, err = db.FindingsFirstSeen()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return seen
}

// keyUnder returns the key of the one finding whose path is under dir.
func keyUnder(t *testing.T, fs []finding.Finding, dir string) string {
	t.Helper()
	for _, f := range fs {
		if strings.HasPrefix(f.Component.Location.Path, dir+string(filepath.Separator)) {
			return f.Key
		}
	}
	t.Fatalf("findings = %v, want one under %s", keysOf(fs), dir)
	return ""
}

// TestACodeFolderThatCannotBeReadKeepsItsFindingsAndItsRepo checks ruling
// R290 for the lock files and the Dockerfiles: when one of two chosen
// folders is gone (an unplugged volume) or cannot be read (no permission),
// the scan still reads the other, lists that one as not checked with its
// reason and gives no error line. Flare cannot see that folder, so its
// stored finding stays and its repo stays in the list as not checked, never
// done (doubt-means-not-sure).
func TestACodeFolderThatCannotBeReadKeepsItsFindingsAndItsRepo(t *testing.T) {
	unplug := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Rename(dir, dir+"-away"); err != nil {
			t.Fatal(err)
		}
	}
	lock := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
	}
	tests := []struct {
		name   string
		area   string
		write  func(t *testing.T, dir string)
		lose   func(t *testing.T, dir string)
		reason string
		// inRepo puts the chosen folder at repo/sub, with repo/.git above
		// it, so the repo thing is at a place above the chosen folder.
		inRepo bool
	}{
		{"a gone folder of lock files", AreaCode, writeLodash, unplug, inventory.ReasonFolderNotFound, false},
		{"a gone folder of Dockerfiles", AreaDocker, writeDockerfile, unplug, inventory.ReasonFolderNotFound, false},
		{"an unreadable folder of lock files", AreaCode, writeLodash, lock, inventory.ReasonFolderNotReadable, false},
		{"an unreadable folder of Dockerfiles", AreaDocker, writeDockerfile, lock, inventory.ReasonFolderNotReadable, false},
		{"a gone folder inside a repo whose .git is above it", AreaCode, writeLodash, unplug, inventory.ReasonFolderNotFound, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.reason == inventory.ReasonFolderNotReadable && os.Geteuid() == 0 {
				t.Skip("root reads a folder with no permissions")
			}
			root := resolved(t, t.TempDir())
			here, lost := filepath.Join(root, "here"), filepath.Join(root, "lost")
			place := lost
			if tc.inRepo {
				place = filepath.Join(root, "repo")
				lost = filepath.Join(place, "sub")
				if err := os.MkdirAll(filepath.Join(place, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			tc.write(t, here)
			tc.write(t, lost)
			o := thingOptions(t, tc.area)
			saveFolders(t, o, here, lost)
			first := mustRun(t, at(o, 0))
			if len(first.Findings) != 2 {
				t.Fatalf("findings = %v, want one in each folder", keysOf(first.Findings))
			}
			lostKey := keyUnder(t, first.Findings, lost)

			tc.lose(t, lost)
			out := mustRun(t, at(o, 1))
			if len(out.Errors) != 0 || len(out.FailedAreas) != 0 {
				t.Fatalf("errors = %q, failed areas = %v, want none", out.Errors, out.FailedAreas)
			}
			if len(out.Findings) != 1 || keyUnder(t, out.Findings, here) == "" {
				t.Errorf("findings = %v, want the one of the folder that was read", keysOf(out.Findings))
			}
			if !slices.ContainsFunc(out.NotChecked, func(e inventory.NotChecked) bool {
				return e.Reason == tc.reason && e.Location == lost
			}) {
				t.Errorf("not checked = %+v, want the lost folder with %s", out.NotChecked, tc.reason)
			}
			if out.Texts[tc.reason] == "" {
				t.Errorf("texts = %v, want the sentence of %s", out.Texts, tc.reason)
			}
			if _, ok := storedKeys(t, o)[lostKey]; !ok {
				t.Errorf("the stored finding of the lost folder was deleted")
			}
			list, done, _ := outThings(t, out)
			if len(done) != 0 {
				t.Errorf("done = %+v, want none: Flare did not look at the lost folder", done)
			}
			reason, kept := "", false
			for _, th := range list {
				if thingAt(th, place) {
					reason, kept = th.NotChecked, true
				}
			}
			if !kept || reason != tc.reason {
				t.Errorf("thing of the lost folder kept = %v with not checked %q, want kept with %s", kept, reason, tc.reason)
			}
		})
	}
}

// browserExtensionFeed builds the frozen feed with one more publish: a
// browser extension product for the Chrome extension ID chromeExtID and the
// Firefox add-on ID firefoxExtID, and, when withShard is set, a record in the
// flare-browser-extension shard that affects its versions below 2.0. Without
// the shard the feed is one that maps the extension but does not list the
// shard yet.
func browserExtensionFeed(t *testing.T, withShard bool) string {
	t.Helper()
	seq := t.TempDir()
	files := map[string]string{
		"mapping.jsonl": `{"op":"put","id":"testext","product":{"id":"testext","kind":"browser_extension","name":"Test Extension","extension_ids":["` + chromeExtID + `","` + firefoxExtID + `"],"version_scheme":"dotted","exact":true}}`,
	}
	if withShard {
		files["flare-browser-extension.jsonl"] = `{"op":"put","id":"CVE-2024-99901","vuln":{"id":"CVE-2024-99901","modified":"2024-05-10T00:00:00Z","kind":"vuln","summary":"A flaw in Test Extension","severity":{"level":"high","source":"cve.org"},` +
			`"affected":[{"ecosystem":"Flare:browser-extension","package":"testext","ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"2.0"}]}],"action":{"type":"update_app","fixed_versions":["2.0"]}}]}}`
	}
	for name, line := range files {
		if err := os.WriteFile(filepath.Join(seq, name), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return builtFeed(t, "seq1", seq)
}

// The extension IDs of browserExtensionFeed.
const (
	chromeExtID  = "dddddddddddddddddddddddddddddddd"
	firefoxExtID = "testext@example.org"
)

// writeChromeExtension installs the Chrome extension chromeExtID at version
// in the Default profile under home.
func writeChromeExtension(t *testing.T, home, version string) {
	t.Helper()
	ext := filepath.Join(home, "Library", "Application Support", "Google", "Chrome", "Default", "Extensions", chromeExtID, version+"_0")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ext, "manifest.json"), []byte(`{"version":"`+version+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeFirefoxExtension installs the Firefox add-on firefoxExtID at version
// in a Firefox profile under home.
func writeFirefoxExtension(t *testing.T, home, version string) {
	t.Helper()
	profile := filepath.Join(home, "Library", "Application Support", "Firefox", "Profiles", "test.default-release")
	if err := os.MkdirAll(profile, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"addons":[{"id":"` + firefoxExtID + `","version":"` + version + `","type":"extension","location":"app-profile"}]}`
	if err := os.WriteFile(filepath.Join(profile, "extensions.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAScanNeedsTheBrowserExtensionShardOfAnExtensionOnTheMac checks ruling
// R710: a Chrome extension or a Firefox add-on on the Mac makes the scan sync
// the flare-browser-extension shard, so that a mapped extension is matched
// against its records. The raw component has no ecosystem before
// match.Resolve, so before R710 the scan never synced the shard, and the
// mapped extension was not checked (ecosystem_not_in_feed).
func TestAScanNeedsTheBrowserExtensionShardOfAnExtensionOnTheMac(t *testing.T) {
	for name, install := range map[string]func(t *testing.T, home, version string){
		"a Chrome extension": writeChromeExtension,
		"a Firefox add-on":   writeFirefoxExtension,
	} {
		t.Run(name, func(t *testing.T) {
			o := codeOptions(t, browserExtensionFeed(t, true))
			o.Areas = []string{AreaMac}
			install(t, o.Home, "1.0")
			out := mustRun(t, o)
			if len(out.Findings) != 1 || finding.KeyEcosystem(out.Findings[0].Key) != feed.EcoBrowserExt {
				t.Fatalf("findings = %v, not checked = %+v; want the one finding of the extension", keysOf(out.Findings), out.NotChecked)
			}
			if len(out.Missing) != 0 || len(out.Stale) != 0 || len(out.Errors) != 0 {
				t.Errorf("missing = %v, stale = %v, errors = %q; want none", out.Missing, out.Stale, out.Errors)
			}
		})
	}
}

// TestAChromeExtensionGetsItsFindingWhenTheFeedCatchesUp checks the order in
// which R710 and R711 reach a Mac: the new engine scans first against a feed
// that maps no extension and does not list the shard, and a later scan
// against the next feed, which has both, finds the flaw of the extension.
// The Extensions folder does not change between the scans, so the second
// scan reads it from the stored input.
func TestAChromeExtensionGetsItsFindingWhenTheFeedCatchesUp(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = []string{AreaMac}
	writeChromeExtension(t, o.Home, "1.0")
	before := mustRun(t, o)
	if len(before.Findings) != 0 || len(before.Errors) != 0 {
		t.Fatalf("first scan: findings %v, errors %q; want none", keysOf(before.Findings), before.Errors)
	}
	if !slices.ContainsFunc(before.NotChecked, func(e inventory.NotChecked) bool {
		return e.Kind == inventory.KindExtension && e.Reason == inventory.ReasonNotInMapping
	}) {
		t.Fatalf("first scan: not checked = %+v, want the extension as not in the mapping", before.NotChecked)
	}
	o.FeedURL = browserExtensionFeed(t, true)
	after := mustRun(t, at(o, 1))
	if len(after.Findings) != 1 || finding.KeyEcosystem(after.Findings[0].Key) != feed.EcoBrowserExt {
		t.Errorf("second scan: findings %v, not checked %+v; want the one finding of the extension", keysOf(after.Findings), after.NotChecked)
	}
	if len(after.Missing) != 0 || len(after.Errors) != 0 {
		t.Errorf("second scan: missing %v, errors %q; want none", after.Missing, after.Errors)
	}
}

// TestAChromeFolderThatCannotBeReadKeepsItsFindingsAndItsThing checks ruling
// R709: since macOS 27.2 the Chrome data folder gives "operation not
// permitted" to a process without Full Disk Access. When the Chrome folder,
// or the Extensions folder of a profile, cannot be listed, the scan lists it
// as not checked with the reason browser_data_not_readable and gives no
// error line. Flare cannot see the extensions there, so their stored finding
// stays and their thing stays in the list with that reason, never done
// (hide-only-on-evidence, doubt-means-not-sure). "Check again" of the mac
// area gives the thing the same reason in the check block, which the app
// shows as "could not check" (R674).
func TestAChromeFolderThatCannotBeReadKeepsItsFindingsAndItsThing(t *testing.T) {
	chrome := filepath.Join("Library", "Application Support", "Google", "Chrome")
	tests := []struct {
		name string
		dir  string // the folder that cannot be read, under home
		// check makes the first scan one of the whole Mac and the second
		// the check of the mac area that the app runs.
		check bool
	}{
		{"the Chrome folder", chrome, false},
		{"the Extensions folder of a profile", filepath.Join(chrome, "Default", "Extensions"), false},
		{"the Chrome folder in a check", chrome, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, browserExtensionFeed(t, true))
			o.Areas = []string{AreaMac}
			o.NoNotifyState = false
			if tc.check {
				o.Areas, o.Docker = nil, dockerStopped
			}
			writeChromeExtension(t, o.Home, "1.0")
			first := mustRun(t, at(o, 0))
			if len(first.Findings) != 1 || len(first.Errors) != 0 {
				t.Fatalf("first scan: findings %v, errors %q; want the one extension finding and no error", keysOf(first.Findings), first.Errors)
			}
			key := first.Findings[0].Key
			list, _, _ := outThings(t, first)
			thingID := ""
			for _, th := range list {
				if slices.Contains(th.FindingKeys, key) {
					thingID = th.ID
				}
			}
			if thingID == "" {
				t.Fatalf("first scan: things %+v, want one that holds %s", list, key)
			}

			dir := filepath.Join(o.Home, tc.dir)
			if err := os.Chmod(dir, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o755) })
			if _, err := os.ReadDir(dir); err == nil {
				t.Skip("this user can read a folder with no permissions (root)")
			}
			var out finding.Output
			if tc.check {
				out = checkArea(t, o, 1, AreaMac)
				if out.Check == nil || len(out.Check.Errors) != 0 || out.Check.NotChecked[thingID] != inventory.ReasonBrowserDataNotReadable {
					t.Fatalf("check = %+v, want no error and the thing %s not checked with %s", out.Check, thingID, inventory.ReasonBrowserDataNotReadable)
				}
				// The merge keeps the saved thing as it was shown; the check
				// block holds its reason.
				list, _, _ := outThings(t, out)
				if !slices.ContainsFunc(list, func(th things.Thing) bool { return th.ID == thingID }) {
					t.Errorf("things = %+v, want the saved thing %s kept", list, thingID)
				}
			} else {
				out = mustRun(t, at(o, 1))
			}
			// No error line and no failed area: the output is complete, and
			// the not checked entry says what Flare did not check.
			if len(out.Errors) != 0 || len(out.FailedAreas) != 0 {
				t.Fatalf("errors = %q, failed areas = %v, want none", out.Errors, out.FailedAreas)
			}
			if !slices.ContainsFunc(out.NotChecked, func(e inventory.NotChecked) bool {
				return e.Reason == inventory.ReasonBrowserDataNotReadable && e.Location == dir
			}) {
				t.Errorf("not checked = %+v, want the folder with %s", out.NotChecked, inventory.ReasonBrowserDataNotReadable)
			}
			if out.Texts[inventory.ReasonBrowserDataNotReadable] == "" {
				t.Errorf("texts = %v, want the sentence of %s", out.Texts, inventory.ReasonBrowserDataNotReadable)
			}
			if _, ok := storedKeys(t, o)[key]; !ok {
				t.Errorf("the stored finding of the extension was deleted")
			}
			// The input of the Extensions folder stays too, so that the next
			// scan that can read the folder reuses it (R709).
			extDir := filepath.Join(o.Home, chrome, "Default", "Extensions")
			inputKept := false
			if err := withDB(o, func(db *edb.DB) error {
				_, ok, err := db.Input(extensions.KindExtension, extDir)
				inputKept = ok
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if !inputKept {
				t.Errorf("the stored input %s was deleted", extDir)
			}
			list, done, _ := outThings(t, out)
			if len(done) != 0 {
				t.Errorf("done = %+v, want none: Flare did not look at the extensions", done)
			}
			reason, kept := "", false
			for _, th := range list {
				if th.ID == thingID {
					reason, kept = th.NotChecked, true
				}
			}
			if !tc.check && (!kept || reason != inventory.ReasonBrowserDataNotReadable) {
				t.Errorf("thing %s kept = %v with not checked %q, want kept with %s", thingID, kept, reason, inventory.ReasonBrowserDataNotReadable)
			}
		})
	}
}

// thingAt says whether a thing is at a folder: a repo thing there, or the
// entry of a Dockerfile in it, whose location is the Dockerfile (R553).
func thingAt(th things.Thing, folder string) bool {
	return th.Location == folder || th.Kind == things.KindDockerEntry && filepath.Dir(th.Location) == folder
}

// TestAFolderInsideACodeFolderThatCannotBeListedKeepsItsFindingsAndItsRepo
// checks ruling R292 for the lock files and the Dockerfiles: when a repo
// deeper inside the chosen folder cannot be listed (no permission, as macOS
// privacy gives for Documents when the person chose the home folder), the
// scan lists that folder once in each area as not checked with its reason
// and gives no error line. Its stored finding stays and its repo stays in
// the list as not checked, never done, while the fixed repo next to it is
// done and its finding goes (doubt-means-not-sure).
func TestAFolderInsideACodeFolderThatCannotBeListedKeepsItsFindingsAndItsRepo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder with no permissions")
	}
	writeBoth := func(t *testing.T, dir string) {
		t.Helper()
		writeLodash(t, dir)
		writeDockerfile(t, dir)
	}
	tests := []struct {
		name  string
		areas []string
		write func(t *testing.T, dir string)
		kinds []inventory.Kind // one not checked entry of each
	}{
		{"lock files", []string{AreaCode}, writeLodash, []inventory.Kind{inventory.KindPackage}},
		{"Dockerfiles", []string{AreaDocker}, writeDockerfile, []inventory.Kind{inventory.KindBaseImage}},
		{"both areas", []string{AreaCode, AreaDocker}, writeBoth, []inventory.Kind{inventory.KindPackage, inventory.KindBaseImage}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := resolved(t, t.TempDir())
			fixed, shut := filepath.Join(root, "fixed"), filepath.Join(root, "work", "shut")
			for _, repo := range []string{fixed, shut} {
				tc.write(t, repo)
				if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			o := thingOptions(t, tc.areas...)
			saveFolders(t, o, root)
			first := mustRun(t, at(o, 0))
			fixedKey, shutKey := keyUnder(t, first.Findings, fixed), keyUnder(t, first.Findings, shut)
			list, _, _ := outThings(t, first)
			var fixedIDs []string
			for _, th := range list {
				if thingAt(th, fixed) {
					fixedIDs = append(fixedIDs, th.ID)
				}
			}
			slices.Sort(fixedIDs)

			// The fixed repo drops the files that gave its findings, and the
			// other repo can no longer be listed.
			for _, name := range []string{"package-lock.json", "Dockerfile"} {
				if err := os.Remove(filepath.Join(fixed, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(shut, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(shut, 0o755) })

			out := mustRun(t, at(o, 1))
			if len(out.Errors) != 0 || len(out.FailedAreas) != 0 {
				t.Fatalf("errors = %q, failed areas = %v, want none", out.Errors, out.FailedAreas)
			}
			for _, kind := range tc.kinds {
				n := 0
				for _, e := range out.NotChecked {
					if e.Kind == kind && e.Reason == inventory.ReasonFolderNotReadable && e.Location == shut {
						n++
					}
				}
				if n != 1 {
					t.Errorf("not checked = %+v, want the shut folder once as %s with %s", out.NotChecked, kind, inventory.ReasonFolderNotReadable)
				}
			}
			stored := storedKeys(t, o)
			if _, ok := stored[shutKey]; !ok {
				t.Errorf("the stored finding of the folder that cannot be listed was deleted")
			}
			if _, ok := stored[fixedKey]; ok {
				t.Errorf("the finding of the fixed repo is still stored")
			}
			list, done, _ := outThings(t, out)
			// Each thing of the shut folder (its repo, the entry of its
			// Dockerfile) stays, and each thing of the fixed one is done.
			kept := 0
			for _, th := range list {
				if thingAt(th, shut) {
					kept++
					if th.NotChecked != inventory.ReasonFolderNotReadable {
						t.Errorf("thing %s of the shut folder has not checked %q, want %s", th.ID, th.NotChecked, inventory.ReasonFolderNotReadable)
					}
				}
			}
			if kept != len(fixedIDs) {
				t.Errorf("things of the shut folder kept = %d, want %d", kept, len(fixedIDs))
			}
			var doneIDs []string
			for _, d := range done {
				doneIDs = append(doneIDs, d.ID)
			}
			slices.Sort(doneIDs)
			if len(fixedIDs) == 0 || !slices.Equal(doneIDs, fixedIDs) {
				t.Errorf("done = %q, want only the things of the fixed folder %q", doneIDs, fixedIDs)
			}
		})
	}
}

// TestAScanOfTheHomeSkipsItsLibraryAndItsTrash checks ruling R293 through
// the engine: when the person chose the home folder, the lock file scan and
// the Dockerfile scan both leave <home>/Library and <home>/.Trash out, with
// no finding and no not checked entry there, even for a folder that macOS
// privacy protects, while the project next to them is read.
func TestAScanOfTheHomeSkipsItsLibraryAndItsTrash(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder with no permissions")
	}
	tests := []struct {
		name  string
		area  string
		write func(t *testing.T, dir string)
	}{
		{"lock files", AreaCode, writeLodash},
		{"Dockerfiles", AreaDocker, writeDockerfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The home is given as the temp folder is written (under the
			// macOS link /var), as the engine gets it from the system.
			home := t.TempDir()
			top := resolved(t, home)
			proj := filepath.Join(top, "proj")
			for _, dir := range []string{proj, filepath.Join(top, "Library", "x"), filepath.Join(top, ".Trash", "y")} {
				tc.write(t, dir)
			}
			mail := filepath.Join(top, "Library", "Mail")
			if err := os.MkdirAll(mail, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(mail, 0o755) })
			o := codeOptions(t, builtFeed(t, "seq1"), home)
			o.Home, o.Areas = home, []string{tc.area}

			out := mustRun(t, o)
			if len(out.Errors) != 0 {
				t.Errorf("errors = %q, want none", out.Errors)
			}
			// Docker does not run in the tests, which gives an entry with no
			// path; no entry may name a folder in the home.
			for _, e := range out.NotChecked {
				if strings.HasPrefix(e.Location, top) {
					t.Errorf("not checked %+v, want no entry in the home", e)
				}
			}
			if len(out.Findings) == 0 {
				t.Fatalf("no finding, want the one of the project")
			}
			for _, f := range out.Findings {
				if p := f.Component.Location.Path; !strings.HasPrefix(p, proj+string(filepath.Separator)) {
					t.Errorf("finding %s at %s, want findings only under %s", f.Key, p, proj)
				}
			}
		})
	}
}

// TestACloudFolderInTheHomeKeepsItsFindingsAndItsRepo checks ruling R293
// for a cloud folder in <home>/Library (here a Dropbox folder of
// CloudStorage): when the person chose it, its repo is read; when the person
// keeps only the home, the walk does not enter it, so its stored finding
// stays and its repo stays in the list as not checked with the cloud
// reason, never done, in the lock file area and in the Dockerfile area.
func TestACloudFolderInTheHomeKeepsItsFindingsAndItsRepo(t *testing.T) {
	tests := []struct {
		name  string
		area  string
		kind  inventory.Kind
		write func(t *testing.T, dir string)
	}{
		{"lock files", AreaCode, inventory.KindPackage, writeLodash},
		{"Dockerfiles", AreaDocker, inventory.KindBaseImage, writeDockerfile},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			top := resolved(t, home)
			dropbox := filepath.Join(top, "Library", "CloudStorage", "Dropbox")
			repo := filepath.Join(dropbox, "proj")
			tc.write(t, repo)
			if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			o := thingOptions(t, tc.area)
			o.Home = home
			saveFolders(t, o, home, dropbox)
			first := mustRun(t, at(o, 0))
			key := keyUnder(t, first.Findings, repo)

			saveFolders(t, o, home)
			out := mustRun(t, at(o, 1))
			if len(out.Errors) != 0 || len(out.FailedAreas) != 0 {
				t.Fatalf("errors = %q, failed areas = %v, want none", out.Errors, out.FailedAreas)
			}
			n := 0
			for _, e := range out.NotChecked {
				if e.Kind == tc.kind && e.Reason == inventory.ReasonCloudFolderNotWalked && e.Location == dropbox {
					n++
				}
			}
			if n != 1 {
				t.Errorf("not checked = %+v, want the Dropbox folder once as %s with %s", out.NotChecked, tc.kind, inventory.ReasonCloudFolderNotWalked)
			}
			if _, ok := storedKeys(t, o)[key]; !ok {
				t.Errorf("the stored finding of the cloud folder was deleted")
			}
			list, done, _ := outThings(t, out)
			reason, kept := "", false
			for _, th := range list {
				if thingAt(th, repo) {
					reason, kept = th.NotChecked, true
				}
			}
			if !kept || reason != inventory.ReasonCloudFolderNotWalked {
				t.Errorf("thing of the cloud folder kept = %v with not checked %q, want kept with %s", kept, reason, inventory.ReasonCloudFolderNotWalked)
			}
			if len(done) != 0 {
				t.Errorf("done = %+v, want none", done)
			}
		})
	}
}

// TestAChosenFolderThatCannotBeListedDuringTheScanKeepsItsFindings checks
// ruling R292 for a chosen folder that the resolve could list but the walk
// could not: the person took Flare's access away during the scan. The walk
// lists it, so the scan covers nothing in it and its finding stays.
func TestAChosenFolderThatCannotBeListedDuringTheScanKeepsItsFindings(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root lists a folder with no permissions")
	}
	top := resolved(t, t.TempDir())
	here, root := filepath.Join(top, "here"), filepath.Join(top, "shut")
	writeDockerfile(t, here)
	writeDockerfile(t, root)
	o := thingOptions(t, AreaDocker)
	saveFolders(t, o, here, root)
	key := keyUnder(t, mustRun(t, at(o, 0)).Findings, root)

	// The docker area connects to Docker after the resolve and before the
	// walk of the Dockerfiles: the folder is shut at that moment.
	o.Docker = func(context.Context, string) (docker.API, error) {
		if err := os.Chmod(root, 0); err != nil {
			t.Error(err)
		}
		return nil, docker.ErrNotRunning
	}
	t.Cleanup(func() { os.Chmod(root, 0o755) })
	out := mustRun(t, at(o, 1))
	if len(out.Errors) != 0 {
		t.Fatalf("errors = %q, want none", out.Errors)
	}
	if !slices.ContainsFunc(out.NotChecked, func(e inventory.NotChecked) bool {
		return e.Reason == inventory.ReasonFolderNotReadable && e.Location == root
	}) {
		t.Errorf("not checked = %+v, want the shut folder with %s", out.NotChecked, inventory.ReasonFolderNotReadable)
	}
	if _, ok := storedKeys(t, o)[key]; !ok {
		t.Error("the finding of the folder that the walk could not list was deleted")
	}
}

// TestAGoneLinkedCodeFolderKeepsItsFindingsAndItsRepo checks ruling R290
// for a chosen folder that is a link to a volume. Its findings and its repo
// are stored under the volume path. When the volume is unplugged, the link
// cannot be resolved; a whole scan must still keep the findings (no cleanup
// as the findings of a removed folder), and the repo must stay in the list
// as not checked, not leave it with no word.
func TestAGoneLinkedCodeFolderKeepsItsFindingsAndItsRepo(t *testing.T) {
	root := resolved(t, t.TempDir())
	here, disk := filepath.Join(root, "here"), filepath.Join(root, "disk")
	code := filepath.Join(disk, "code")
	writeLodash(t, here)
	writeLodash(t, code)
	link := filepath.Join(root, "link")
	if err := os.Symlink(code, link); err != nil {
		t.Fatal(err)
	}
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas, o.NoNotifyState = nil, false
	saveFolders(t, o, here, link)
	key := keyUnder(t, mustRun(t, at(o, 0)).Findings, disk)

	if err := os.Rename(disk, filepath.Join(root, "away")); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, at(o, 1))
	if len(out.Errors) != 0 {
		t.Fatalf("errors = %q, want none", out.Errors)
	}
	if _, ok := storedKeys(t, o)[key]; !ok {
		t.Error("the finding under the gone link was cleaned up")
	}
	list, done, _ := outThings(t, out)
	reason := ""
	for _, th := range list {
		if th.Location == code {
			reason = th.NotChecked
		}
	}
	if reason != inventory.ReasonFolderNotFound || len(done) != 0 {
		t.Errorf("repo on the disk not checked = %q, done = %+v, want it kept with %s and nothing done", reason, done, inventory.ReasonFolderNotFound)
	}
}

// TestOneResolveOfTheFoldersServesTheWholeScan checks that the scan decides
// which stored findings it covered from the same resolve of the folders that
// the scanners read (ruling R290). Here the volume comes back during the
// scan, after the lock file scan found it gone: a second resolve would see
// it and delete its finding as fixed, though no scanner read it.
func TestOneResolveOfTheFoldersServesTheWholeScan(t *testing.T) {
	root := resolved(t, t.TempDir())
	here, vol := filepath.Join(root, "here"), filepath.Join(root, "vol")
	writeLodash(t, here)
	writeLodash(t, vol)
	o := thingOptions(t, AreaCode, AreaDocker)
	saveFolders(t, o, here, vol)
	key := keyUnder(t, mustRun(t, at(o, 0)).Findings, vol)

	if err := os.Rename(vol, vol+"-away"); err != nil {
		t.Fatal(err)
	}
	// The docker area runs after the code area, and connects to Docker
	// first: the volume is mounted again at that moment.
	o.Docker = func(context.Context, string) (docker.API, error) {
		if err := os.Rename(vol+"-away", vol); err != nil {
			t.Error(err)
		}
		return nil, docker.ErrNotRunning
	}
	out := mustRun(t, at(o, 1))
	if len(out.Errors) != 0 {
		t.Fatalf("errors = %q, want none", out.Errors)
	}
	if _, ok := storedKeys(t, o)[key]; !ok {
		t.Error("the finding of the folder that no scanner read was deleted")
	}
}

// feedWithout builds the frozen seq1 feed with every shard but the one in
// file (for example "npm.jsonl"), as a feed that does not list that shard.
func feedWithout(t *testing.T, file string) string {
	t.Helper()
	src := filepath.Join(testfeed.Root(), "seq1")
	dir := t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == file {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return builtFeed(t, dir)
}

// TestRunKeepsFirstSeenUntilACoveredScanMissesTheFinding runs three scans of
// two repos, A and B, which both have the lodash finding. The first and the
// third scan see B's finding; the middle scan changes one thing. B's finding
// keeps its first time unless the middle scan covered B and did not see it
// (ruling R21).
func TestRunKeepsFirstSeenUntilACoveredScanMissesTheFinding(t *testing.T) {
	t1, t2, t3 := testNow, testNow.Add(time.Hour), testNow.Add(2*time.Hour)
	seq2Dirs := []string{"seq1", "seq2"}
	feeds := map[string]string{
		"seq1":   builtFeed(t, "seq1"),
		"seq2":   builtFeed(t, seq2Dirs...),
		"no-npm": feedWithout(t, "npm.jsonl"),
	}
	// The same seq 2 feed, whose npm files cannot be read: npm is stale.
	gone := t.TempDir()
	m := testfeed.Build(t, gone, seq2Dirs...)
	for _, path := range []string{m.Shards["npm"].Snapshot.Path, m.Shards["npm"].Deltas[0].Path} {
		if err := os.Remove(filepath.Join(gone, path)); err != nil {
			t.Fatal(err)
		}
	}
	feeds["seq2-npm-gone"] = gone

	tests := []struct {
		name        string
		removeB     bool     // the middle scan runs with no lock file in B
		middleAreas []string // nil is every area
		onlyA       bool     // the middle scan selects folder A only
		middleFeed  string
		thirdFeed   string
		noSync      bool // the middle scan runs with NoSync
		want        time.Time
	}{
		{"a finding seen again keeps its first time", false, nil, false, "seq1", "seq1", false, t1},
		{"a scan without the code area keeps a code finding", true, []string{AreaMac}, false, "seq1", "seq1", false, t1},
		{"a complete scan without the finding makes it new when it comes back", true, nil, false, "seq1", "seq1", false, t3},
		{"a code-only scan without the finding makes it new when it comes back", true, []string{AreaCode}, false, "seq1", "seq1", false, t3},
		{"a scan with a stale npm shard keeps a finding it did not see", true, nil, false, "seq2-npm-gone", "seq2", false, t1},
		{"a scan of a feed with no npm shard keeps a finding it did not see", true, nil, false, "no-npm", "seq1", false, t1},
		{"a scan of folder A keeps the findings of folder B", false, nil, true, "seq1", "seq1", false, t1},
		{"a scan with NoSync keeps a finding it did not see", true, nil, false, "seq1", "seq1", true, t1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repoA, repoB := resolved(t, t.TempDir()), resolved(t, t.TempDir())
			writeLodash(t, repoA)
			writeLodash(t, repoB)
			o := codeOptions(t, "")
			scan := func(at time.Time, feedName string, areas []string, folders ...string) finding.Output {
				t.Helper()
				o.Now = func() time.Time { return at }
				o.FeedURL = feeds[feedName]
				o.Areas = areas
				o.Folders = folders
				out, _, err := Run(context.Background(), o)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}

			scan(t1, "seq1", []string{AreaCode}, repoA, repoB)
			if tc.removeB {
				if err := os.Remove(filepath.Join(repoB, "package-lock.json")); err != nil {
					t.Fatal(err)
				}
			}
			middle := []string{repoA, repoB}
			if tc.onlyA {
				middle = []string{repoA}
			}
			o.NoSync = tc.noSync
			scan(t2, tc.middleFeed, tc.middleAreas, middle...)
			o.NoSync = false
			writeLodash(t, repoB)
			out := scan(t3, tc.thirdFeed, []string{AreaCode}, repoA, repoB)

			var b *finding.Finding
			for i, f := range out.Findings {
				if strings.HasPrefix(f.Component.Location.Path, repoB+string(filepath.Separator)) {
					b = &out.Findings[i]
				}
			}
			if b == nil {
				t.Fatalf("findings = %v, want the lodash finding of B", keysOf(out.Findings))
			}
			if !b.FirstSeen.Equal(tc.want) {
				t.Errorf("FirstSeen = %v, want %v", b.FirstSeen, tc.want)
			}
		})
	}
}

func TestRunWithNoSyncUsesTheStoredFeed(t *testing.T) {
	repo := t.TempDir()
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	if _, _, err := Run(context.Background(), o); err != nil {
		t.Fatalf("first scan: %v", err)
	}
	// A feed and a key that do not exist prove that nothing is read.
	o.NoSync = true
	o.FeedURL = filepath.Join(t.TempDir(), "gone")
	o.PubKeyPath = filepath.Join(t.TempDir(), "gone.pub")
	out, _, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("scan with NoSync: %v", err)
	}
	if out.FeedSeq != 1 || len(out.Findings) != 1 {
		t.Errorf("FeedSeq = %d, findings = %v, want seq 1 and the lodash finding", out.FeedSeq, keysOf(out.Findings))
	}
}

// TestRunShardWithNoDataGoesToNotChecked checks the two ways a needed shard
// can have no data: the feed does not list it, or its file cannot be read.
// The components of its ecosystem are not checked, never silently clean.
func TestRunShardWithNoDataGoesToNotChecked(t *testing.T) {
	tests := []struct {
		name        string
		feed        func(t *testing.T) string
		wantStale   bool
		wantMissing bool
	}{
		{"a shard that the feed does not list", func(t *testing.T) string {
			return feedWithout(t, "npm.jsonl")
		}, false, true},
		{"a shard whose file is gone", func(t *testing.T) string {
			dir := t.TempDir()
			m := testfeed.Build(t, dir, "seq1")
			if err := os.Remove(filepath.Join(dir, m.Shards["npm"].Snapshot.Path)); err != nil {
				t.Fatal(err)
			}
			return dir
		}, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			writeLodash(t, repo)
			out, _, err := Run(context.Background(), codeOptions(t, tc.feed(t), repo))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(out.Findings) != 0 {
				t.Errorf("findings = %v, want none", keysOf(out.Findings))
			}
			if _, ok := out.Stale["npm"]; ok != tc.wantStale {
				t.Errorf("Stale = %v, want npm stale: %v", out.Stale, tc.wantStale)
			}
			if got := slices.Contains(out.Missing, "npm"); got != tc.wantMissing {
				t.Errorf("Missing = %v, want npm missing: %v", out.Missing, tc.wantMissing)
			}
			found := false
			for _, nc := range out.NotChecked {
				if nc.Name == "lodash" && nc.Reason == inventory.ReasonEcosystemNotInFeed {
					found = true
				}
			}
			if !found {
				t.Errorf("NotChecked = %+v, want lodash with %s", out.NotChecked, inventory.ReasonEcosystemNotInFeed)
			}
		})
	}
}

// TestRunReadsStoredFoldersAndSavesItsOutput checks what agent access needs
// from a scan (engine design 12.3 and 12.4): a scan given no folders reads
// the folders that the owner stored, and only a scan of the whole Mac (every
// area, the stored folders) replaces the output that the MCP server reads. A
// partial run would hide the rest of the Mac from the agent. A run that
// records no notification saves none, because none was sent. The pillow
// finding is in KEV with a fix, so it alerts once a recording scan ended the
// first scan (rulings R69 and R70).
func TestRunReadsStoredFoldersAndSavesItsOutput(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writePillow(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = nil
	runFirstScan(t, o)
	if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{repo}}) }); err != nil {
		t.Fatal(err)
	}
	saved := func() finding.Output {
		t.Helper()
		var out finding.Output
		if err := withDB(o, func(db *edb.DB) error {
			body, ok, err := db.LastOutput()
			if err != nil || !ok {
				return fmt.Errorf("last output: ok %v, err %v", ok, err)
			}
			return json.Unmarshal(body, &out)
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	at := func(h int) func() time.Time {
		return func() time.Time { return testNow.Add(time.Duration(h) * time.Hour) }
	}

	whole := o
	whole.Now = at(0)
	out := mustRun(t, whole)
	if len(out.Findings) != 1 || len(out.Notifications) != 1 {
		t.Fatalf("findings %v, notifications %d, want the pillow finding of the stored folder and its alert",
			keysOf(out.Findings), len(out.Notifications))
	}
	if s := saved(); !slices.Equal(keysOf(s.Findings), keysOf(out.Findings)) || !s.Generated.Equal(out.Generated) || len(s.Notifications) != 0 {
		t.Errorf("saved output has findings %v at %v with %d notifications, want %v at %v with none (nothing was recorded)",
			keysOf(s.Findings), s.Generated, len(s.Notifications), keysOf(out.Findings), out.Generated)
	}

	partial := []struct {
		name string
		edit func(o *Options)
	}{
		{"one area", func(o *Options) { o.Areas = []string{AreaCode} }},
		{"folders given on the command line", func(o *Options) { o.Folders = []string{repo} }},
	}
	for i, p := range partial {
		po := o
		po.Now = at(i + 1)
		p.edit(&po)
		mustRun(t, po)
		if s := saved(); !s.Generated.Equal(testNow) {
			t.Errorf("%s: the saved output is from %v, want the whole scan of %v kept", p.name, s.Generated, testNow)
		}
	}

	// Ruling R42: a whole scan in which an area failed replaces the output
	// with its error lines, so the agent reads it as incomplete and never
	// keeps an old scan while one bad input fails every scan.
	failed := o
	failed.Now = at(4)
	failed.Docker = func(context.Context, string) (docker.API, error) { return nil, errors.New("the socket broke") }
	mustRun(t, failed)
	if s := saved(); !s.Generated.Equal(testNow.Add(4*time.Hour)) || len(s.Errors) == 0 {
		t.Errorf("after a whole scan with a failed area: saved output from %v with errors %v, want that scan with its error line", s.Generated, s.Errors)
	}

	recorded := o
	recorded.Now = at(5)
	recorded.NoNotifyState = false
	mustRun(t, recorded)
	if s := saved(); !s.Generated.Equal(testNow.Add(5*time.Hour)) || len(s.Notifications) != 1 {
		t.Errorf("saved output from %v with %d notifications, want the recorded scan with its notification", s.Generated, len(s.Notifications))
	}
}

// unusedRecord is a record of an ecosystem, for a shard that a test marks as
// unused.
func unusedRecord(id, eco, pkg string) feed.Entry {
	r := feed.Record{ID: id, Kind: feed.KindVuln, Affected: []feed.Affected{{Ecosystem: eco, Package: pkg}}}
	return feed.Entry{Op: feed.OpPut, ID: id, Vuln: &r}
}

// TestRunDropsOnlyTheShardsThatThisScanKnowsAreUnused covers ruling R62: a
// scan drops a shard that no scan needed for 40 days only when it saw
// everything that could need it.
func TestRunDropsOnlyTheShardsThatThisScanKnowsAreUnused(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	gone := filepath.Join(t.TempDir(), "gone")
	// A code folder that the person removed from the settings, with its
	// lock file still on the disk.
	removed := resolved(t, t.TempDir())
	// A code folder with a repo inside that cannot be listed.
	shut := resolved(t, t.TempDir())
	writeLodash(t, filepath.Join(shut, "open"))
	writeLodash(t, filepath.Join(shut, "private"))
	if err := os.Chmod(filepath.Join(shut, "private"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(shut, "private"), 0o755) })
	tests := []struct {
		name       string
		areas      []string
		folders    []string
		docker     func(context.Context, string) (docker.API, error)
		wantPkg    bool // the old package shard is kept
		wantDistro bool // the old distro shard is kept
		perms      bool // the row needs a user that permissions stop
		// stored, when set, is the path of a lock file that an earlier scan
		// read, stored as an input with a component of the package shard.
		stored string
	}{
		{"a whole scan with Docker answering drops both", nil, []string{repo}, (&fakeDocker{}).connect, false, false, false, ""},
		{"Docker stopped drops the package shard only", nil, []string{repo}, dockerStopped, false, true, false, ""},
		{"no code folder still drops the package shard", nil, nil, (&fakeDocker{}).connect, false, false, false, ""},
		{"a code area error drops nothing", nil, []string{gone}, (&fakeDocker{}).connect, true, true, false, ""},
		// A folder that no scan read has no stored input, so nothing in it
		// needs a shard yet; the scan that reads it syncs the shards before
		// the match (ruling R294).
		{"a gone code folder that no scan read drops both", nil, []string{repo, gone}, (&fakeDocker{}).connect, false, false, false, ""},
		{"a folder inside a code folder that no scan listed drops both", nil, []string{shut}, (&fakeDocker{}).connect, false, false, true, ""},
		// The inputs of a folder that was read before and is not read now
		// stay stored, and keep the shards they need (ruling R294).
		{"a stored input in a gone code folder keeps its shard", nil, []string{repo, gone}, (&fakeDocker{}).connect, true, false, false, filepath.Join(gone, "pom.xml")},
		{"a stored input in a folder that cannot be listed keeps its shard", nil, []string{shut}, (&fakeDocker{}).connect, true, false, true, filepath.Join(shut, "private", "pom.xml")},
		// The cleanup deletes the input of a removed folder, so it keeps
		// no shard (ruling R294).
		{"a stored input in a removed code folder keeps no shard", nil, []string{repo}, (&fakeDocker{}).connect, false, false, false, filepath.Join(removed, "pom.xml")},
		{"a scan of one area drops nothing", []string{AreaCode}, []string{repo}, (&fakeDocker{}).connect, true, true, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.perms && os.Geteuid() == 0 {
				t.Skip("root lists a folder with no permissions")
			}
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas, o.Docker = tc.areas, tc.docker
			if err := withDB(o, func(db *edb.DB) error {
				if err := db.SaveSettings(edb.Settings{Folders: tc.folders}); err != nil {
					return err
				}
				if tc.stored != "" {
					// A scan clears the inputs of other cache stamps.
					if err := db.UseCacheStamps(slowCacheVersion, buildStamp(), docker.KindImage); err != nil {
						return err
					}
					in := inventory.Input{Kind: lockfiles.KindLockfile, Path: tc.stored, Fingerprint: "1", Components: []inventory.Component{
						{Kind: inventory.KindPackage, Ecosystem: "Maven", Name: "log4j", Version: "2.14.0"},
					}}
					if err := db.SaveInputs([]inventory.Input{in}, nil); err != nil {
						return err
					}
				}
				old := testNow.Add(-40 * 24 * time.Hour)
				for shard, e := range map[string]feed.Entry{
					"maven":     unusedRecord("M-1", "Maven", "log4j"),
					"debian-12": unusedRecord("D-1", "Debian:12", "openssl"),
				} {
					if _, err := db.ApplyShard(shard, true, 1, func(fn func(feed.Entry) error) error { return fn(e) }); err != nil {
						return err
					}
					if err := db.MarkShardsNeeded([]string{shard}, old); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// The prune runs before the cleanup, so a shard that only a
			// stored input which the cleanup deletes needed goes at the
			// second scan.
			mustRun(t, o)
			mustRun(t, o)
			kept := func(shard string) (ok bool) {
				if err := withDB(o, func(db *edb.DB) (err error) { _, ok, err = db.ShardSeq(shard); return }); err != nil {
					t.Fatal(err)
				}
				return
			}
			if tc.stored != "" {
				var stored bool
				if err := withDB(o, func(db *edb.DB) (err error) { _, stored, err = db.Input(lockfiles.KindLockfile, tc.stored); return }); err != nil {
					t.Fatal(err)
				}
				if stored != tc.wantPkg {
					t.Errorf("stored input kept = %v, want %v", stored, tc.wantPkg)
				}
			}
			if got := kept("maven"); got != tc.wantPkg {
				t.Errorf("package shard kept = %v, want %v", got, tc.wantPkg)
			}
			if got := kept("debian-12"); got != tc.wantDistro {
				t.Errorf("distro shard kept = %v, want %v", got, tc.wantDistro)
			}
		})
	}
}

func TestPruningNeedsAScanThatKnowsTheShardsOfTheMac(t *testing.T) {
	images := dockerCoverage{images: true}
	rows := []struct {
		name         string
		o            Options
		whole        bool
		errored      map[string]bool
		dock         dockerCoverage
		pkgs, distro bool
	}{
		{"a whole clean scan", Options{}, true, nil, images, true, true},
		{"a scan of one area", Options{}, false, nil, images, false, false},
		{"a scan with no sync", Options{NoSync: true}, true, nil, images, false, false},
		{"a scan with a frozen feed", Options{FrozenFeed: true}, true, nil, images, false, false},
		{"a mac area error", Options{}, true, map[string]bool{AreaMac: true}, images, false, false},
		{"a code area error", Options{}, true, map[string]bool{AreaCode: true}, images, false, false},
		{"images that were not all read", Options{}, true, nil, dockerCoverage{}, true, false},
		{"a docker area error", Options{}, true, map[string]bool{AreaDocker: true}, images, true, false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			pkgs, distro := mayPruneShards(r.o, r.whole, r.errored, r.dock)
			if pkgs != r.pkgs || distro != r.distro {
				t.Errorf("mayPruneShards = %v, %v, want %v, %v", pkgs, distro, r.pkgs, r.distro)
			}
		})
	}
}

// TestRunCleansUpOnlyAfterAScanThatSawTheWholeMac covers ruling R63: a row
// of a fixed finding or a removed folder goes only when the scan had the
// complete findings list.
func TestRunCleansUpOnlyAfterAScanThatSawTheWholeMac(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	tests := []struct {
		name  string
		areas []string
		clean bool
	}{
		{"a whole scan deletes them", nil, true},
		{"a scan of one area keeps them", []string{AreaCode}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas = tc.areas
			old := testNow.Add(-40 * 24 * time.Hour)
			if err := withDB(o, func(db *edb.DB) error {
				if err := db.SaveSettings(edb.Settings{Folders: []string{repo}}); err != nil {
					return err
				}
				if err := db.SaveFindings([]edb.StoredFinding{
					{Key: "removed", Area: AreaCode, Path: "/no/longer/listed/package-lock.json", FirstSeen: old, JSON: []byte(`{}`)},
				}, nil); err != nil {
					return err
				}
				// "moved" is the row of an old key of the lodash vuln, which a
				// live finding under a new key keeps quiet (R28, R59).
				return db.SaveNotified([]edb.NotifiedRow{
					{Key: "fixed", VulnID: "G", Tier: "list", Facts: []byte(`{}`), Date: old},
					{Key: "moved", VulnID: "CVE-2021-23337", Tier: "list", Facts: []byte(`{}`), Date: old},
				})
			}); err != nil {
				t.Fatal(err)
			}
			// The first scan starts the 30 days of the notified row; a second
			// scan 31 days later deletes it.
			mustRun(t, o)
			o.Now = func() time.Time { return testNow.Add(31 * 24 * time.Hour) }
			out := mustRun(t, o)
			var removed, live, fixedKept, movedKept bool
			if err := withDB(o, func(db *edb.DB) error {
				n, err := db.Notified()
				_, fixedKept = n["fixed"]
				_, movedKept = n["moved"]
				_, removed, _ = db.FindingJSON("removed")
				live = true
				for _, k := range keysOf(out.Findings) {
					_, found, _ := db.FindingJSON(k)
					live = live && found
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if removed == tc.clean {
				t.Errorf("finding of a removed folder kept = %v, want %v", removed, !tc.clean)
			}
			if fixedKept == tc.clean {
				t.Errorf("notified row of a fixed finding kept = %v, want %v", fixedKept, !tc.clean)
			}
			if !movedKept {
				t.Error("the notified row of a vuln that a live finding still has was deleted")
			}
			if len(out.Findings) == 0 || !live {
				t.Errorf("the live finding of the stored folder is gone (findings %d, stored %v)", len(out.Findings), live)
			}
		})
	}
}

// TestRunCleansUpUnlessAChosenCodeFolderIsNotRead covers ruling R294. A
// folder inside a chosen folder that the walk cannot list (macOS privacy on
// Documents when the person chose the home folder) does not stop the
// cleanup: an old done row goes, and the stored finding under that folder
// stays. A chosen folder that is gone does stop it, because its last known
// path can be wrong: here it is a link inside a volume that is gone, so the
// stored finding is under a path that no form of the chosen folder holds,
// and a cleanup would delete it as the finding of a removed folder.
func TestRunCleansUpUnlessAChosenCodeFolderIsNotRead(t *testing.T) {
	tests := []struct {
		name string
		// setup writes the code under root and returns the chosen folders
		// and the folder whose stored finding must stay.
		setup func(t *testing.T, root string) (folders []string, kept string)
		lose  func(t *testing.T, root string)
		clean bool
		perms bool // the row needs a user that permissions stop
	}{
		{
			name: "a folder inside a code folder that cannot be listed cleans up",
			setup: func(t *testing.T, root string) ([]string, string) {
				writeLodash(t, filepath.Join(root, "open"))
				writeLodash(t, filepath.Join(root, "work", "shut"))
				return []string{root}, filepath.Join(root, "work", "shut")
			},
			lose: func(t *testing.T, root string) {
				shut := filepath.Join(root, "work", "shut")
				if err := os.Chmod(shut, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(shut, 0o755) })
			},
			clean: true,
			perms: true,
		},
		{
			name: "a chosen folder through a link in a gone volume cleans up nothing",
			setup: func(t *testing.T, root string) ([]string, string) {
				writeLodash(t, filepath.Join(root, "here"))
				real := filepath.Join(root, "disk", "real")
				writeLodash(t, real)
				if err := os.Symlink(real, filepath.Join(root, "disk", "link")); err != nil {
					t.Fatal(err)
				}
				return []string{filepath.Join(root, "here"), filepath.Join(root, "disk", "link")}, real
			},
			lose: func(t *testing.T, root string) {
				if err := os.Rename(filepath.Join(root, "disk"), filepath.Join(root, "away")); err != nil {
					t.Fatal(err)
				}
			},
			clean: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.perms && os.Geteuid() == 0 {
				t.Skip("root lists a folder with no permissions")
			}
			root := resolved(t, t.TempDir())
			folders, kept := tc.setup(t, root)
			o := thingOptions(t)
			saveFolders(t, o, folders...)
			key := keyUnder(t, mustRun(t, at(o, 0)).Findings, kept)

			tc.lose(t, root)
			// A done row older than the 7 days that Cleanup keeps it.
			if err := withDB(o, func(db *edb.DB) error {
				return db.SaveThings(nil, nil, []edb.DoneRow{{ID: "old", Body: []byte(`{}`), When: "today", DoneAt: testNow.Add(-8 * 24 * time.Hour)}}, thingsStamp(), nil)
			}); err != nil {
				t.Fatal(err)
			}
			out := mustRun(t, at(o, 1))
			if len(out.Errors) != 0 || len(out.FailedAreas) != 0 {
				t.Fatalf("errors = %q, failed areas = %v, want none", out.Errors, out.FailedAreas)
			}
			var oldKept bool
			if err := withDB(o, func(db *edb.DB) error {
				rows, err := db.DoneSince(time.Time{})
				oldKept = slices.ContainsFunc(rows, func(r edb.DoneRow) bool { return r.ID == "old" })
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if oldKept == tc.clean {
				t.Errorf("old done row kept = %v, want %v", oldKept, !tc.clean)
			}
			if _, ok := storedKeys(t, o)[key]; !ok {
				t.Error("the stored finding of the folder that was not read was deleted")
			}
		})
	}
}

func TestScanReportsTheDataSize(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// One real megabyte in the data folder, and a link to eight megabytes
	// elsewhere that must not count.
	if err := os.WriteFile(filepath.Join(o.DataDir, "extra.bin"), make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(outside, make([]byte, 8<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(o.DataDir, "link.bin")); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, o)
	if out.Storage.LimitBytes != 500<<20 {
		t.Errorf("LimitBytes = %d, want 500 MB", out.Storage.LimitBytes)
	}
	if got := out.Storage.DataBytes; got < 1<<20 || got >= 8<<20 {
		t.Errorf("DataBytes = %d, want the files of the data folder: at least 1 MB, never the linked 8 MB", got)
	}
}

func TestRunEmptiesTmpAtTheStartAndFollowsNoLink(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("owner file"), 0o600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(o.DataDir, "tmp")
	if err := os.MkdirAll(filepath.Join(tmp, "sync-old", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "sync-old", "deep", "shard.bin"), []byte("left over"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A link to a folder with a file: removing the link must not touch it.
	if err := os.Symlink(outside, filepath.Join(tmp, "link")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, o)
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("tmp holds %v (err %v) after a scan, want an empty folder that still exists", left, err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("a file outside the data folder was deleted through a link: %v", err)
	}
}

func TestRunRemovesATmpThatIsALinkWithoutTouchingItsTarget(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("owner file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(o.DataDir, "tmp")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, o)
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("a file behind a tmp link was deleted: %v", err)
	}
}

// TestRunKeepsTheFindingsOfAStoredFolderThatIsALink covers ruling R63: the
// scanners store paths with links resolved, and on macOS /var is a link, so
// a stored folder as the owner typed it must still cover them.
func TestRunKeepsTheFindingsOfAStoredFolderThatIsALink(t *testing.T) {
	repo := t.TempDir() // not resolved: /var/folders/... is /private/var/folders/...
	if resolved(t, repo) == repo {
		t.Skip("the temp folder of this system holds no link")
	}
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = nil
	if err := withDB(o, func(db *edb.DB) error { return db.SaveSettings(edb.Settings{Folders: []string{repo}}) }); err != nil {
		t.Fatal(err)
	}
	first := mustRun(t, o)
	if len(first.Findings) != 1 {
		t.Fatalf("findings = %v, want the lodash finding", keysOf(first.Findings))
	}
	key := first.Findings[0].Key
	if err := withDB(o, func(db *edb.DB) error {
		return db.AddMark(edb.MarkRecord{Scope: edb.ScopeKey, Value: key, Who: edb.WhoOwner, Verdict: edb.VerdictIrrelevant, Reason: "r", Date: testNow, Tier: "list"})
	}); err != nil {
		t.Fatal(err)
	}
	mustRun(t, o)
	var stored bool
	if err := withDB(o, func(db *edb.DB) (err error) { _, stored, err = db.FindingJSON(key); return }); err != nil {
		t.Fatal(err)
	}
	if !stored {
		t.Error("the finding under a stored folder that is a link was deleted")
	}
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(o.DataDir, "engine.db")+"?_pragma=query_only(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var since string
	if err := raw.QueryRow(`SELECT gone_since FROM marks WHERE value = ?`, key).Scan(&since); err != nil || since != "" {
		t.Errorf("gone_since of the mark = %q, %v, want empty", since, err)
	}
}

func TestRunGoesOnWhenTmpCannotBeEmptied(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	stuck := filepath.Join(o.DataDir, "tmp", "stuck")
	if err := os.MkdirAll(stuck, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stuck, "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A folder that cannot be written cannot lose its files.
	if err := os.Chmod(stuck, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(stuck, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root can remove the file anyway")
	}
	out := mustRun(t, o)
	if len(out.Errors) == 0 || len(out.Findings) != 1 {
		t.Errorf("errors %v, findings %d, want an error line and the scan's findings", out.Errors, len(out.Findings))
	}
}

// TestRunKeepsTheNotifiedRowOfAnImageThatDockerCouldNotShow covers ruling R63:
// an image that updated and stays vulnerable has a new key and an old row;
// while Docker is stopped the stored finding is not in the scan, but its
// notification ID must still keep the old row.
func TestRunKeepsTheNotifiedRowOfAnImageThatDockerCouldNotShow(t *testing.T) {
	o := codeOptions(t, builtFeed(t, "seq1"))
	o.Areas = nil
	stored := finding.Finding{
		Key: "new-digest-key", VulnID: "CVE-2024-5535",
		Component: inventory.Component{Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "openssl", Location: inventory.Location{Path: "sha256:d2"}},
	}
	body, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	old := testNow.Add(-60 * 24 * time.Hour)
	if err := withDB(o, func(db *edb.DB) error {
		if err := db.SaveFindings([]edb.StoredFinding{{Key: stored.Key, Area: AreaDocker, Path: "sha256:d2", FirstSeen: old, JSON: body}}, nil); err != nil {
			return err
		}
		return db.SaveNotified([]edb.NotifiedRow{{Key: "old-digest-key", VulnID: finding.NotifyID(stored), Tier: "notify", Facts: []byte(`{}`), Date: old}})
	}); err != nil {
		t.Fatal(err)
	}
	for _, at := range []time.Time{testNow, testNow.Add(31 * 24 * time.Hour)} {
		o.Now = func() time.Time { return at }
		mustRun(t, o) // Docker is stopped in both scans
	}
	var kept bool
	if err := withDB(o, func(db *edb.DB) error {
		n, err := db.Notified()
		_, kept = n["old-digest-key"]
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !kept {
		t.Error("the notified row went while a stored image finding still has its vuln")
	}
}

func TestAStoredMoveComesBeforeTheBuildURL(t *testing.T) {
	w := newMovedWorld(t, func(n string) string { return n })

	out, _, err := Run(context.Background(), w.o)
	if err != nil {
		t.Fatal(err)
	}
	if out.FeedSource != w.host || len(out.Errors) != 0 {
		t.Fatalf("FeedSource, Errors = %q, %q, want %q and none", out.FeedSource, out.Errors, w.host)
	}
	if got, ok := w.movedURL(t); !ok || got != w.newURL {
		t.Fatalf("stored move = %q, %v, want %q", got, ok, w.newURL)
	}

	// The build's address is gone. The next scan reads the stored move first,
	// and the new host names itself as moved_to, which is no move and no line.
	if err := os.RemoveAll(w.fallback); err != nil {
		t.Fatal(err)
	}
	out, _, err = Run(context.Background(), w.o)
	if err != nil {
		t.Fatalf("scan after the build address was removed: %v", err)
	}
	if out.FeedSource != w.host || len(out.Errors) != 0 {
		t.Errorf("FeedSource, Errors = %q, %q, want %q and none", out.FeedSource, out.Errors, w.host)
	}
}

func TestAMoveThatIsRefusedIsALineOfTheOutput(t *testing.T) {
	w := newMovedWorld(t, func(string) string { return "ftp://feed.example.org/f" })
	out, _, err := Run(context.Background(), w.o)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Errors) != 1 {
		t.Errorf("Errors = %q, want one line for the refused move", out.Errors)
	}
	if out.FeedSource != "folder" {
		t.Errorf("FeedSource = %q, want folder: the sync went on from the old feed", out.FeedSource)
	}
	if got, ok := w.movedURL(t); ok {
		t.Errorf("a refused move stored %q", got)
	}
}

func TestFeedNeitherFollowsNorStoresAMove(t *testing.T) {
	w := newMovedWorld(t, func(n string) string { return n })
	w.o.FeedURL = w.fallback
	out, st, err := Run(context.Background(), w.o)
	if err != nil {
		t.Fatal(err)
	}
	if out.FeedSource != "folder" || len(out.Errors) != 0 {
		t.Errorf("FeedSource, Errors = %q, %q, want folder and none: --feed adds no output line", out.FeedSource, out.Errors)
	}
	if !strings.Contains(st.FeedInfo, "--feed") || !strings.Contains(st.FeedInfo, w.newURL) {
		t.Errorf("FeedInfo = %q, want a line that names --feed and the new address", st.FeedInfo)
	}
	if got, ok := w.movedURL(t); ok {
		t.Errorf("--feed stored %q", got)
	}
}

// TestANotNewerScanCoversAsAfterA304 scans a feed of seq 2 and then a host
// that serves seq 1 of the same feed. The stored data is the data of the last
// scan, so the scan covers as it does after a 304: a lock file that is gone
// clears its finding. The older manifest is one line of the errors (R394).
func TestANotNewerScanCoversAsAfterA304(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	current := builtFeed(t, "seq1", "seq2")
	o := codeOptions(t, current, repo)
	scan := func(feedDir string) finding.Output {
		t.Helper()
		o.FeedURL = feedDir
		out, _, err := Run(context.Background(), o)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		return out
	}
	// stored is how many findings the engine database holds, seen or not.
	stored := func() int {
		t.Helper()
		db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		m, err := db.FindingsFirstSeen()
		if err != nil {
			t.Fatal(err)
		}
		return len(m)
	}
	if out := scan(current); len(out.Findings) != 1 || stored() != 1 {
		t.Fatalf("first scan findings = %v, stored %d, want the lodash finding", keysOf(out.Findings), stored())
	}
	if err := os.Remove(filepath.Join(repo, "package-lock.json")); err != nil {
		t.Fatal(err)
	}

	out := scan(builtFeed(t, "seq1"))
	if n := stored(); n != 0 {
		t.Errorf("a not newer scan left %d stored findings, want 0: it covered the repo and the lock file is gone", n)
	}
	if out.FeedSeq != 2 {
		t.Errorf("FeedSeq = %d, want the stored 2", out.FeedSeq)
	}
	if len(out.Errors) != 1 {
		t.Errorf("Errors = %q, want one line for the older feed", out.Errors)
	}
}

// TestCoverageOfTheDistroSignalShards checks ruling R525: a stale distro
// signal shard keeps the stored findings of the ecosystems that read it, as a
// stale package shard does (R36), and one that the feed does not list keeps
// nothing, because an older feed holds those CVEs in epss and severity. The
// gaps hold the missing shards too, as Run makes them.
func TestCoverageOfTheDistroSignalShards(t *testing.T) {
	const (
		npmKey    = "vuln|npm|lodash|/r:package-lock.json|4.17.20|CVE-2021-23337"
		debianKey = "vuln|Debian:12|openssl|sha256:d1|3.0.11-1~deb12u2|CVE-2024-5535"
	)
	clean := map[string]bool{AreaCode: true, AreaDocker: true}
	dock := dockerCoverage{images: true}
	repo := resolved(t, t.TempDir())
	o := Options{Folders: []string{repo}}
	tests := []struct {
		name            string
		gaps            map[string]string
		missing         []string
		wantNPM, wantDb bool // whether each stored finding may be deleted
	}{
		{"a stale epss-debian keeps only the Debian findings", map[string]string{"epss-debian": "hash"}, nil, true, false},
		{"a stale severity-debian keeps only the Debian findings", map[string]string{"severity-debian": "hash"}, nil, true, false},
		{"a stale epss-alpine keeps no Debian finding", map[string]string{"epss-alpine": "hash"}, nil, true, true},
		{"a missing epss-debian keeps nothing", map[string]string{"epss-debian": "not in the feed"}, []string{"epss-debian"}, true, true},
		{"a missing debian-12 still keeps its findings", map[string]string{"debian-12": "not in the feed"}, []string{"debian-12"}, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := findingCoverage(coverage(o, inventory.ResolveFolders(o.Folders), clean, dock, tc.gaps, tc.missing), tc.gaps, tc.missing)
			if got == nil {
				t.Fatal("coverage is off, want on")
			}
			if g := got(npmKey, AreaCode, filepath.Join(repo, "package-lock.json")); g != tc.wantNPM {
				t.Errorf("npm finding covered = %v, want %v", g, tc.wantNPM)
			}
			if g := got(debianKey, AreaDocker, ""); g != tc.wantDb {
				t.Errorf("Debian image finding covered = %v, want %v", g, tc.wantDb)
			}
		})
	}
}

// TestTheToolchainActionComesFromTheScanOfThisMac checks R664 through a whole
// scan: the action of a Go toolchain in the module cache of the home folder
// has the command that removes its folder, and its steps name a go.mod in
// the code folders that asks for that version, and no folder when no go.mod
// does. A scan that did not read every code folder says another thing than
// one that read them all and saw no such go.mod. The command is the
// contract: the person pastes it.
func TestTheToolchainActionComesFromTheScanOfThisMac(t *testing.T) {
	const (
		asks     = "a go.mod asks for the toolchain"
		other    = "a go.mod asks for another Go"
		mac      = "the code folders are not read"
		worktree = "a linked worktree is not read"
		broken   = "a go.mod cannot be read"
		excluded = "a folder is excluded"
	)
	first := map[string]string{}
	for _, tt := range []struct {
		name     string
		goMod    string
		areas    []string
		worktree bool // a linked worktree of app, which the walk skips (R659)
		broken   bool // a second go.mod that the scan cannot read
		excluded bool // a folder with a go.mod that the person excluded (R843)
		named    bool
	}{
		{asks, "module example.com/app\n\ngo 1.22.0\n\ntoolchain go1.22.1\n", []string{AreaCode, AreaMac}, false, false, false, true},
		{other, "module example.com/app\n\ngo 1.23.0\n", []string{AreaCode, AreaMac}, false, false, false, false},
		{mac, "module example.com/app\n\ngo 1.22.0\n\ntoolchain go1.22.1\n", []string{AreaMac}, false, false, false, false},
		{worktree, "module example.com/app\n\ngo 1.23.0\n", []string{AreaCode, AreaMac}, true, false, false, false},
		{broken, "module example.com/app\n\ngo 1.23.0\n", []string{AreaCode, AreaMac}, false, true, false, false},
		{excluded, "module example.com/app\n\ngo 1.23.0\n", []string{AreaCode, AreaMac}, false, false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas = tt.areas
			o.Home = resolved(t, o.Home)
			// The code folder has no Git, so it is the repo of the go.mod,
			// and the steps name it.
			repo := resolved(t, t.TempDir())
			project := filepath.Join(repo, "app")
			if err := os.MkdirAll(project, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(project, "go.mod"), []byte(tt.goMod), 0o644); err != nil {
				t.Fatal(err)
			}
			if tt.worktree {
				wt := filepath.Join(repo, "wt")
				admin := filepath.Join(project, ".git", "worktrees", "wt")
				for _, dir := range []string{admin, wt} {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+admin+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tt.broken {
				// Go still reads a go.mod that Flare could not, so the
				// mode of the file, not its text, keeps Flare out.
				dir := filepath.Join(repo, "tool")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/tool\n\ntoolchain go1.22.1\n"), 0o000); err != nil {
					t.Fatal(err)
				}
			}
			o.Folders = []string{repo}
			if tt.excluded {
				// The go.mod in the excluded folder asks for the toolchain,
				// but Flare did not read it, so it cannot say that none does.
				dir := filepath.Join(repo, "gen")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/gen\n\ntoolchain go1.22.1\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := withDB(o, func(db *edb.DB) error {
					return db.SaveSettings(edb.Settings{ExcludedFolders: []string{dir}})
				}); err != nil {
					t.Fatal(err)
				}
			}
			toolchain := filepath.Join(o.Home, "go", "pkg", "mod", "golang.org", "toolchain@v0.0.1-go1.22.1.darwin-arm64")
			writeFakeGo(t, toolchain, "go1.22.1")

			out := mustRun(t, o)
			want := "chmod -R u+w '" + toolchain + "' && rm -rf '" + toolchain + "'"
			found := false
			for _, f := range out.Findings {
				if f.Component.Runtime == nil || f.Component.Runtime.Manager != "gotoolchain" {
					continue
				}
				found = true
				if f.Action.Command != want {
					t.Errorf("command = %q, want %q", f.Action.Command, want)
				}
				named := slices.ContainsFunc(f.Action.Steps, func(s string) bool { return strings.Contains(s, repo) })
				if named != tt.named {
					t.Errorf("steps = %q, want the go.mod folder named = %v", f.Action.Steps, tt.named)
				}
				if len(f.Action.Steps) > 0 {
					first[tt.name] = f.Action.Steps[0]
				}
			}
			if !found {
				t.Fatalf("no finding of the toolchain in %v", keysOf(out.Findings))
			}
		})
	}
	// "No go.mod asks for it" is said only when the code folders were read.
	if first[other] == "" || first[other] == first[mac] {
		t.Errorf("first step with the code folders read = %q, and not read = %q; want two different claims", first[other], first[mac])
	}
	// A walk that skipped a linked worktree did not read every go.mod, so it
	// makes the claim of a scan that read none.
	if first[worktree] != first[mac] {
		t.Errorf("first step with a skipped worktree = %q, want the one of a scan that did not read the code folders, %q", first[worktree], first[mac])
	}
	// The same holds for a folder that the person excluded (R843).
	if first[excluded] != first[mac] {
		t.Errorf("first step with an excluded folder = %q, want the one of a scan that did not read the code folders, %q", first[excluded], first[mac])
	}
	// The same holds for a go.mod that the scan could not read.
	if first[broken] != first[mac] {
		t.Errorf("first step with a go.mod that cannot be read = %q, want the one of a scan that did not read the code folders, %q", first[broken], first[mac])
	}
}

// TestCodeIsReadInFullOnlyWhenEveryGoModWasRead checks the decision behind
// "Flare saw no go.mod in your code folders" (R664): the code area must have
// run with no error line, and no go.mod or folder may be left unread. A file
// that is not a go.mod and that Flare could not read does not matter.
func TestCodeIsReadInFullOnlyWhenEveryGoModWasRead(t *testing.T) {
	ok := map[string]bool{AreaCode: true, AreaMac: true}
	entry := func(name, reason string) []inventory.NotChecked {
		return []inventory.NotChecked{{Kind: inventory.KindPackage, Name: name, Location: "/w/x/" + name, Reason: reason}}
	}
	tests := []struct {
		name       string
		clean      map[string]bool
		notChecked []inventory.NotChecked
		want       bool
	}{
		{"every folder and go.mod was read", ok, nil, true},
		{"the code area did not run", map[string]bool{AreaMac: true}, nil, false},
		{"the code area had an error line", map[string]bool{AreaCode: false, AreaMac: true}, nil, false},
		{"a linked worktree was skipped", ok, entry("wt", inventory.ReasonLinkedWorktree), false},
		{"a folder was excluded", ok, entry("gen", inventory.ReasonExcludedFolder), false},
		{"a chosen folder is gone", ok, entry("x", inventory.ReasonFolderNotFound), false},
		{"a folder cannot be read", ok, entry("x", inventory.ReasonFolderNotReadable), false},
		{"a cloud folder was not walked", ok, entry("x", inventory.ReasonCloudFolderNotWalked), false},
		{"a go.mod was too large", ok, entry("go.mod", inventory.ReasonUnparsed), false},
		{"another lock file was too large", ok, entry("package-lock.json", inventory.ReasonUnparsed), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codeReadInFull(tt.clean, tt.notChecked); got != tt.want {
				t.Errorf("codeReadInFull = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestTheCommandLineToolsStepsComeFromTheScanOfThisMac checks R667 through a
// whole scan: the action of the Command Line Tools Python names another
// Python that the runtime scan found on this Mac, and has the Low step. A
// Python with a flaw of its own that Flare shows is never named; the test feed
// gives Homebrew 3.12.1 a CPython flaw that 3.12.6 fixes.
func TestTheCommandLineToolsStepsComeFromTheScanOfThisMac(t *testing.T) {
	golden := filepath.Join(filepath.Dir(testfeed.Root()), "layer1", "mac-runtimes", "input", "root",
		"Library", "Developer", "CommandLineTools", "Library", "Frameworks", "Python3.framework", "Versions", "3.9", "Resources", "Info.plist")
	plist, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, brew string
		named      bool
	}{
		{"a Homebrew Python with no flaw is named", "3.13.1", true},
		{"a Homebrew Python with a flaw of its own is not named", "3.12.1", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o := codeOptions(t, builtFeed(t, "seq1"))
			o.Areas = []string{AreaMac}
			resources := filepath.Join(o.Root, "Library", "Developer", "CommandLineTools", "Library", "Frameworks", "Python3.framework", "Versions", "3.9", "Resources")
			if err := os.MkdirAll(resources, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(resources, "Info.plist"), plist, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(o.Root, "opt", "homebrew", "Cellar", "python@3.13", tt.brew), 0o755); err != nil {
				t.Fatal(err)
			}

			out := mustRun(t, o)
			found := false
			for _, f := range out.Findings {
				if f.Component.Runtime == nil || f.Component.Runtime.Manager != "apple" || f.Action.Title != "Update the Command Line Tools" {
					continue
				}
				found = true
				if len(f.Action.Steps) != 3 {
					t.Errorf("steps = %q, want three with the Low step", f.Action.Steps)
					continue
				}
				if named := strings.Contains(f.Action.Steps[1], tt.brew) && strings.Contains(f.Action.Steps[1], "Homebrew"); named != tt.named {
					t.Errorf("second step = %q, want Homebrew %s named = %v", f.Action.Steps[1], tt.brew, tt.named)
				}
			}
			if !found {
				t.Fatalf("no Command Line Tools finding in %v", keysOf(out.Findings))
			}
		})
	}
}

// A scan gives a finding the notes of its record title (R726, R727): a
// record titled after a package that the component bundles, on Windows only,
// gets both notes, and the other record of the same package gets none. The
// title, the confidence and the tier stay as the rules give them.
func TestRunGivesAFindingTheNotesOfItsRecordTitle(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeLodash(t, repo)
	seq := t.TempDir()
	const summary = "launch-editor: escapeCmdArgs() omits % escaping on Windows"
	line := `{"op":"put","id":"GHSA-test-0001","vuln":{"id":"GHSA-test-0001","modified":"2024-03-02T00:00:00Z","kind":"vuln","summary":"` + summary + `","severity":{"level":"high","source":"osv"},` +
		`"affected":[{"ecosystem":"npm","package":"lodash","ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"4.17.21"}]}],"action":{"type":"bump_dependency","fixed_versions":["4.17.21"]}}]}}`
	if err := os.WriteFile(filepath.Join(seq, "npm.jsonl"), []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := mustRun(t, codeOptions(t, builtFeed(t, "seq1", seq), repo))
	var noted, plain int
	for _, f := range out.Findings {
		if f.Component.Name != "lodash" {
			continue
		}
		if f.RecordID == "GHSA-test-0001" {
			noted++
			want := []string{finding.BundledNote("lodash", "launch-editor"), finding.OtherOSNote([]string{"Windows"}, true)}
			if !slices.Equal(f.Notes, want) || f.Summary != summary || f.Confidence != "certain" {
				t.Errorf("notes %q, title %q, confidence %q; want %q, the record title and certain", f.Notes, f.Summary, f.Confidence, want)
			}
			continue
		}
		plain++
		if len(f.Notes) != 0 {
			t.Errorf("finding %s has notes %q, want none", f.RecordID, f.Notes)
		}
	}
	if noted != 1 || plain == 0 {
		t.Fatalf("got %d noted and %d other lodash findings, want 1 and at least 1", noted, plain)
	}
}
