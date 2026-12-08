package engine

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/testfeed"
	"github.com/deiu/flare/internal/things"
)

// writeProject writes an npm project with lodash 4.17.20 and minimist 1.2.5,
// which both have a record in the frozen feed. lodash is a dev dependency, so
// its critical finding is a list entry until a KEV entry makes it notify.
func writeProject(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"package.json": `{"name":"app","dependencies":{"minimist":"1.2.5"},"devDependencies":{"lodash":"4.17.20"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"minimist":"1.2.5"},"devDependencies":{"lodash":"4.17.20"}},
			"node_modules/lodash":{"version":"4.17.20","resolved":"https://registry.npmjs.org/lodash/-/lodash-4.17.20.tgz","integrity":"sha512-a","dev":true},
			"node_modules/minimist":{"version":"1.2.5","resolved":"https://registry.npmjs.org/minimist/-/minimist-1.2.5.tgz","integrity":"sha512-b"}}}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// seqFolder writes one feed change folder with a single shard file, for
// testfeed.Build.
func seqFolder(t *testing.T, shard, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, shard+".jsonl"), []byte(body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// lodashFixedLater changes only the lodash record: the fix moves to 4.17.22,
// so the installed 4.17.20 is still affected, with another range and fix.
const lodashFixedLater = `{"op":"put","id":"GHSA-35jh-r3h4-6jhm","vuln":{"id":"GHSA-35jh-r3h4-6jhm","aliases":["CVE-2021-23337"],"modified":"2024-04-01T00:00:00Z","kind":"vuln","summary":"Command injection in lodash","severity":{"level":"high","vector":"CVSS:3.1/AV:N/AC:L/PR:H/UI:N/S:U/C:H/I:H/A:H","source":"osv"},"affected":[{"ecosystem":"npm","package":"lodash","ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"4.17.22"}]}],"action":{"type":"bump_dependency","fixed_versions":["4.17.22"]}}],"refs":["https://github.com/advisories/GHSA-35jh-r3h4-6jhm"]}}`

// lodashInKEV adds the lodash CVE to the KEV list and changes nothing else.
const lodashInKEV = `{"op":"put","id":"CVE-2021-23337","signal":{"cve":"CVE-2021-23337","kev":{"date_added":"2026-11-01","required_action":"Apply updates per vendor instructions."}}}`

// twoRepos returns two folders with the project of writeProject, so the
// output holds findings that count two places.
func twoRepos(t *testing.T) (string, string) {
	t.Helper()
	a, b := resolved(t, t.TempDir()), resolved(t, t.TempDir())
	writeProject(t, a)
	writeProject(t, b)
	return a, b
}

// runJSON runs one scan and returns its output, its stats and the output as
// JSON, the bytes that the app reads.
func runJSON(t *testing.T, o Options) (finding.Output, Stats, []byte) {
	t.Helper()
	out, st, err := Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// The size of the data folder differs between scans that give the same
	// findings, so the byte comparison of these tests leaves it out.
	cmp := out
	cmp.Storage = finding.Storage{}
	body, err := json.Marshal(cmp)
	if err != nil {
		t.Fatal(err)
	}
	return out, st, body
}

// fullRun scans the same folders on the same feed with an empty data folder,
// so every input is read and every component matched. An incremental scan
// must give the same bytes.
func fullRun(t *testing.T, feedDir string, folders ...string) []byte {
	t.Helper()
	_, st, body := runJSON(t, codeOptions(t, feedDir, folders...))
	if st.Reused != 0 || st.InputsCached != 0 {
		t.Fatalf("a scan with an empty data folder reused work: %+v", st)
	}
	return body
}

func TestSecondRunReusesAll(t *testing.T) {
	repoA, repoB := twoRepos(t)
	o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)

	_, first, want := runJSON(t, o)
	if first.Matched != 4 || first.InputsRead != 2 || first.InputsCached != 0 {
		t.Errorf("first scan stats = %+v, want 4 components matched and 2 inputs read, none cached", first)
	}
	_, second, got := runJSON(t, o)
	if second.Matched != 0 || second.Reused != 4 {
		t.Errorf("second scan stats = %+v, want no component matched and 4 reused", second)
	}
	if second.InputsRead != 2 || second.InputsCached != second.InputsRead {
		t.Errorf("second scan stats = %+v, want both inputs from the cache", second)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("second output differs from the first:\n got %s\nwant %s", got, want)
	}
}

// syncOnly applies the feed to the engine database the way `flare-engine
// sync` does, outside a scan, so the scan that follows never sees what the
// sync changed.
func syncOnly(t *testing.T, o Options, feedDir string) {
	t.Helper()
	db, err := edb.Open(filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pub, err := feed.LoadPublicKey(testfeed.PubKeyPath())
	if err != nil {
		t.Fatal(err)
	}
	src, err := feedsync.Open(feedDir)
	if err != nil {
		t.Fatal(err)
	}
	need := feedsync.NeededShards([]string{"npm"})
	if _, err := feedsync.Sync(context.Background(), db, src, feedsync.Trust{Keys: []ed25519.PublicKey{pub}, Exact: true}, need, filepath.Join(o.DataDir, "tmp"), testNow); err != nil {
		t.Fatal(err)
	}
}

func TestDeltaRematchesOnlyChanged(t *testing.T) {
	tests := []struct {
		name string
		// apart applies seq 2 with a separate sync and scans with NoSync.
		apart bool
	}{
		{"the scan syncs the change", false},
		{"a separate sync applied the change", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repoA, repoB := twoRepos(t)
			o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)
			runJSON(t, o)

			seq2 := builtFeed(t, "seq1", seqFolder(t, "npm", lodashFixedLater))
			if tc.apart {
				syncOnly(t, o, seq2)
				o.NoSync = true
			} else {
				o.FeedURL = seq2
			}
			out, st, got := runJSON(t, o)

			if st.Matched != 2 || st.Reused != 2 {
				t.Errorf("stats = %+v, want the 2 lodash components matched and the 2 minimist ones reused", st)
			}
			lodash := 0
			for _, f := range out.Findings {
				if f.Component.Name == "lodash" {
					lodash++
					if f.Fix.Version != "4.17.22" {
						t.Errorf("lodash fix = %q, want 4.17.22 from the new record", f.Fix.Version)
					}
				}
			}
			if lodash != 2 {
				t.Errorf("findings = %v, want the lodash finding of both repos", keysOf(out.Findings))
			}
			want := fullRun(t, seq2, repoA, repoB)
			if tc.apart {
				// A scan with NoSync cannot tell whether its feed is
				// current, so it flags every thing as not checked
				// (checkedPlace) and gives the sentence of that code. Its
				// things differ from a full scan by design; the findings
				// must not.
				var list []things.Thing
				if err := json.Unmarshal(out.Things, &list); err != nil {
					t.Fatal(err)
				}
				for _, th := range list {
					if th.NotChecked != things.NotCheckedScanIncomplete {
						t.Errorf("thing %s of a scan with no sync is not flagged: %q", th.ID, th.NotChecked)
					}
				}
				got, want = withoutKeys(t, got, "things", "texts"), withoutKeys(t, want, "things", "texts")
			}
			if !bytes.Equal(got, want) {
				t.Errorf("output differs from a full scan:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// withoutKeys returns the output JSON without the given top level fields.
func withoutKeys(t *testing.T, body []byte, keys ...string) []byte {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		delete(m, k)
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSignalChangeUpdatesTier(t *testing.T) {
	repoA, repoB := twoRepos(t)
	o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)
	before, _, _ := runJSON(t, o)
	for _, f := range before.Findings {
		if f.Component.Name == "lodash" && f.Tier == finding.Notify {
			t.Fatalf("lodash is %s before the KEV entry; the test proves nothing", f.Tier)
		}
	}

	seq2 := builtFeed(t, "seq1", seqFolder(t, feed.ShardKEV, lodashInKEV))
	o.FeedURL = seq2
	out, st, got := runJSON(t, o)
	if st.Matched != 0 {
		t.Errorf("stats = %+v, want no component matched again", st)
	}
	lodash := 0
	for _, f := range out.Findings {
		if f.Component.Name == "lodash" {
			lodash++
			if f.Tier != finding.Notify || f.KEV == nil {
				t.Errorf("lodash tier = %s, KEV = %v, want notify with the KEV entry", f.Tier, f.KEV)
			}
		}
	}
	if lodash != 2 {
		t.Errorf("findings = %v, want the lodash finding of both repos", keysOf(out.Findings))
	}
	if want := fullRun(t, seq2, repoA, repoB); !bytes.Equal(got, want) {
		t.Errorf("output differs from a full scan:\n got %s\nwant %s", got, want)
	}
}

// TestInputWithAnErrorIsReadAgain checks that an input that gave an error
// line is not cached: a cache hit would drop the error, the area would count
// as clean, and the scan could delete stored findings it never checked
// (ruling R21).
func TestInputWithAnErrorIsReadAgain(t *testing.T) {
	repo := resolved(t, t.TempDir())
	writeProject(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{`), 0o644); err != nil {
		t.Fatal(err)
	}
	o := codeOptions(t, builtFeed(t, "seq1"), repo)
	for scan := 1; scan <= 2; scan++ {
		out, st, _ := runJSON(t, o)
		if len(out.Errors) != 1 {
			t.Errorf("scan %d: Errors = %q, want the broken package.json", scan, out.Errors)
		}
		if st.InputsCached != 0 {
			t.Errorf("scan %d: stats = %+v, want no input from the cache", scan, st)
		}
	}
}

// damageRow writes JSON that cannot be decoded into every row of a cache
// table of the engine database.
func damageRow(t *testing.T, o Options, table string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(o.DataDir, "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE ` + table + ` SET json = '{'`); err != nil {
		t.Fatal(err)
	}
}

// TestDamagedCacheRowIsAMiss checks that a cache row that cannot be decoded
// is made again and overwritten, and never fails the scan: the row is only
// saved work.
func TestDamagedCacheRowIsAMiss(t *testing.T) {
	tests := []struct {
		table string
		want  Stats // the stats of the scan after the damage
	}{
		{"inputs", Stats{Matched: 0, Reused: 4, InputsRead: 2, InputsCached: 0}},
		{"matches", Stats{Matched: 4, Reused: 0, InputsRead: 2, InputsCached: 2}},
	}
	for _, tc := range tests {
		t.Run("a damaged row in "+tc.table, func(t *testing.T) {
			repoA, repoB := twoRepos(t)
			o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)
			_, _, want := runJSON(t, o)
			damageRow(t, o, tc.table)

			_, st, got := runJSON(t, o)
			if st != tc.want {
				t.Errorf("stats after the damage = %+v, want %+v", st, tc.want)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("output after the damage differs from the first:\n got %s\nwant %s", got, want)
			}
			if _, st, _ := runJSON(t, o); st.Matched != 0 || st.InputsCached != 2 {
				t.Errorf("stats of the next scan = %+v, want the damaged rows overwritten and reused", st)
			}
		})
	}
}

// TestRunWithOtherCacheStampsStartsOver checks that a database stored by
// another build, or with another slow cache version, is not reused (ruling
// R25), and that the same stamps reuse it. The lock file inputs are cheap
// caches, so both stamps clear them.
func TestRunWithOtherCacheStampsStartsOver(t *testing.T) {
	tests := []struct {
		name      string
		build     string
		slow      int
		startOver bool
	}{
		{"the same build and slow version reuse the caches", testBuild, slowCacheVersion, false},
		{"another build starts over", "another build", slowCacheVersion, true},
		{"another slow version starts over", testBuild, slowCacheVersion - 1, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repoA, repoB := twoRepos(t)
			o := codeOptions(t, builtFeed(t, "seq1"), repoA, repoB)
			runJSON(t, o)
			db, err := sql.Open("sqlite", "file:"+filepath.Join(o.DataDir, "engine.db"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE cache_meta SET value = ? WHERE key = 'slow_version'`, tc.slow); err != nil {
				t.Fatal(err)
			}
			db.Close()
			useBuildStamp(t, tc.build)

			_, st, _ := runJSON(t, o)
			if tc.startOver && (st.Matched != 4 || st.InputsCached != 0) {
				t.Errorf("stats = %+v, want every component matched and no input from the cache", st)
			}
			if !tc.startOver && (st.Matched != 0 || st.InputsCached == 0) {
				t.Errorf("stats = %+v, want no component matched and the inputs from the cache", st)
			}
		})
	}
}

// TestInputsCachedCountsOnlyReturnedInputs checks the limit that Stats
// claims: a cache hit for an input that the scanner then does not return
// is not counted, so InputsCached is never above InputsRead.
func TestInputsCachedCountsOnlyReturnedInputs(t *testing.T) {
	db, err := edb.Open(filepath.Join(t.TempDir(), "engine.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	in := inventory.Input{Kind: "lockfile", Path: "/a", Fingerprint: "1"}
	if err := db.SaveInputs([]inventory.Input{in}, nil); err != nil {
		t.Fatal(err)
	}
	c := &inputCache{db: db, hits: map[inputKey]bool{}}
	if _, ok := (scanEnv{cache: c}).Cache("lockfile").Get("/a", "1"); !ok {
		t.Fatal("the stored input was not a hit")
	}
	if n := c.cached(nil); n != 0 {
		t.Errorf("cached with no returned input = %d, want 0", n)
	}
	if n := c.cached([]inventory.Input{in}); n != 1 {
		t.Errorf("cached with the input returned = %d, want 1", n)
	}
}

// maliciousFull and maliciousCompact are one malicious record of one npm
// package in the full form and in the compact form that the feed ships
// (design 5.3, R529). The compact line is written by hand, so it is the
// contract as an engine reads it, not what this build's CompactRecord
// happens to write.
const (
	maliciousFull    = `{"op":"put","id":"MAL-2099-7","vuln":{"id":"MAL-2099-7","modified":"2099-01-01T00:00:00Z","kind":"malicious","summary":"Malicious code in proof-evil (npm)","severity":{"level":"unknown","source":"osv"},"affected":[{"ecosystem":"npm","package":"proof-evil","ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}],"action":{"type":"remove_package"}}],"refs":["https://osv.dev/vulnerability/MAL-2099-7","https://example.com/report"]}}`
	maliciousCompact = `{"op":"put","id":"MAL-2099-7","vuln":{"id":"MAL-2099-7","modified":"2099-01-01T00:00:00Z","kind":"malicious","compact":true,"affected":[{"ecosystem":"npm","package":"proof-evil","ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}]}],"refs":["https://example.com/report"]}}`
)

// TestACompactRecordGivesTheFindingOfTheFullRecordThroughTheMatchCache
// checks the one reader of a record that does not go through
// edb.decodeRecord on its next use: the match cache stores the matched
// record as JSON and the next scan reads it back with json.Unmarshal. A
// compact record must give the same finding as the full record in the scan
// that matches it and in the scan that reuses the stored match, so nothing
// may act on a leftover compact flag or a field that the expansion fills.
func TestACompactRecordGivesTheFindingOfTheFullRecordThroughTheMatchCache(t *testing.T) {
	repo := resolved(t, t.TempDir())
	files := map[string]string{
		"package.json": `{"name":"app","dependencies":{"proof-evil":"1.0.0"}}`,
		"package-lock.json": `{"name":"app","lockfileVersion":3,"requires":true,"packages":{
			"":{"name":"app","dependencies":{"proof-evil":"1.0.0"}},
			"node_modules/proof-evil":{"version":"1.0.0","resolved":"https://registry.npmjs.org/proof-evil/-/proof-evil-1.0.0.tgz","integrity":"sha512-e"}}}`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	findings := func(form string) [2][]byte {
		o := codeOptions(t, builtFeed(t, "seq1", seqFolder(t, "npm", form)), repo)
		var out [2][]byte
		for i := range out {
			res, st, _ := runJSON(t, o)
			if i == 1 && (st.Matched != 0 || st.Reused == 0) {
				t.Fatalf("the second scan matched again: %+v", st)
			}
			var mal []finding.Finding
			for _, f := range res.Findings {
				if f.RecordID == "MAL-2099-7" {
					mal = append(mal, f)
				}
			}
			if len(mal) != 1 || mal[0].Kind != feed.KindMalicious || mal[0].Summary != "Malicious code in proof-evil (npm)" ||
				mal[0].Action.Type != feed.ActionRemovePackage || len(mal[0].Proof) == 0 || mal[0].Proof[0] != feed.OSVLinkPrefix+"MAL-2099-7" {
				t.Fatalf("scan %d: the malicious findings are %+v, want one with the derived title, action and link", i+1, mal)
			}
			body, err := json.Marshal(mal)
			if err != nil {
				t.Fatal(err)
			}
			out[i] = body
		}
		return out
	}
	full, compact := findings(maliciousFull), findings(maliciousCompact)
	for i, name := range []string{"the scan that matches", "the scan that reuses the stored match"} {
		if !bytes.Equal(compact[i], full[i]) {
			t.Errorf("%s gives another finding for the compact record:\n got %s\nwant %s", name, compact[i], full[i])
		}
	}
	if !bytes.Equal(full[1], full[0]) {
		t.Errorf("the full record gives another finding from the match cache:\n got %s\nwant %s", full[1], full[0])
	}
}

// TestComponentIDLeavesOutWhatNoMatchReads covers the match cache: a
// container that starts or stops changes the use of an image with no change
// to its packages, and an App Store receipt says how an app updates, not
// which records apply (R737). A stored match must still be found for each.
func TestComponentIDLeavesOutWhatNoMatchReads(t *testing.T) {
	image := inventory.Component{
		Kind: inventory.KindImagePackage, Ecosystem: "Debian:12", Name: "openssl", Version: "3.0.11-1~deb12u2",
		SourceID: "node:22", Location: inventory.Location{ImageRef: "node:22", ImageDigest: "sha256:aaa"},
	}
	used, unused := image, image
	used.Docker = &inventory.DockerUse{Use: inventory.UseUsed, Containers: []inventory.ContainerRef{{Name: "web", State: "running"}}}
	unused.Docker = &inventory.DockerUse{Use: inventory.UseUnused}
	app := func(store bool) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "slack", Version: "4.41",
			SourceID: "com.tinyspeck.slackmacgap", Location: inventory.Location{Path: "/Applications/Slack.app"},
			App: &inventory.AppInfo{BundleID: "com.tinyspeck.slackmacgap", AppStore: store},
		}
	}
	tests := []struct {
		name string
		a, b inventory.Component
	}{
		{"the Docker use of an image package", used, unused},
		{"the App Store receipt of an app", app(true), app(false)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, err := componentID(tc.a)
			if err != nil {
				t.Fatal(err)
			}
			b, err := componentID(tc.b)
			if err != nil {
				t.Fatal(err)
			}
			if a != b {
				t.Errorf("two components that differ only in %s have two IDs", tc.name)
			}
		})
	}
}

// TestHostVersionIsNotPartOfTheComponentID: the engine component of a host
// browser carries the version of its app for the app only, so an update of
// the app must not make the stored matches of the engine miss.
func TestHostVersionIsNotPartOfTheComponentID(t *testing.T) {
	engine := func(host string) inventory.Component {
		return inventory.Component{
			Kind: inventory.KindApp, Ecosystem: "Flare:macapp", Name: "firefox", Version: "160.0.1",
			Location: inventory.Location{Path: "/Applications/Zen.app"},
			App:      &inventory.AppInfo{Channel: "release", HostProduct: "zen", HostVersion: host},
		}
	}
	a, b := engine("1.17.3b"), engine("1.18.0b")
	idA, err := componentID(a)
	if err != nil {
		t.Fatal(err)
	}
	idB, err := componentID(b)
	if err != nil {
		t.Fatal(err)
	}
	if idA != idB {
		t.Error("two engine components that differ only in HostVersion have two IDs")
	}
	if a.App.HostVersion != "1.17.3b" {
		t.Error("componentID changed the component of its caller")
	}
}
