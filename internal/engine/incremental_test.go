package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/deiu/flare/internal/edb"
	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/feedsync"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/testfeed"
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
const lodashInKEV = `{"op":"put","id":"CVE-2021-23337","signal":{"cve":"CVE-2021-23337","severity":{"level":"critical","source":"nvd"},"kev":{"date_added":"2026-11-01","required_action":"Apply updates per vendor instructions."},"epss":0.012,"percentile":0.78}}`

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
	body, err := json.Marshal(out)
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
	if _, err := feedsync.Sync(context.Background(), db, src, pub, need, filepath.Join(o.DataDir, "tmp")); err != nil {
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
			if want := fullRun(t, seq2, repoA, repoB); !bytes.Equal(got, want) {
				t.Errorf("output differs from a full scan:\n got %s\nwant %s", got, want)
			}
		})
	}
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

	seq2 := builtFeed(t, "seq1", seqFolder(t, feed.ShardSignals, lodashInKEV))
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
