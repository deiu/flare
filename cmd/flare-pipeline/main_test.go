package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/pipeline"
	"github.com/deiu/flare/internal/publish"
	"github.com/deiu/flare/internal/source"
	"github.com/deiu/flare/internal/store"
	"github.com/deiu/flare/internal/upload"
)

// deadURL is a local address where nothing listens, so no test can reach
// the network.
const deadURL = "http://127.0.0.1:1"

// writeConfig writes a config whose paths are all in a temp folder and whose
// sources are all a dead local address (HTTP) or a missing local path (Git).
func writeConfig(t *testing.T) (cfgPath, dir string) {
	t.Helper()
	dir = t.TempDir()
	cfgPath = filepath.Join(dir, "pipeline.yaml")
	missingRepo := filepath.Join(dir, "no-such-repo")
	body := strings.Join([]string{
		"cache_dir: " + filepath.Join(dir, "cache"),
		"out_dir: " + filepath.Join(dir, "feed"),
		"db_path: " + filepath.Join(dir, "state", "pipeline.db"),
		"signing_key: " + filepath.Join(dir, "keys", "feed.key"),
		"osv_ecosystems: [npm]",
		"sources:",
		"  osv: " + deadURL + "/osv",
		"  cve_list_releases_api: " + deadURL + "/releases",
		"  kev: " + deadURL + "/kev.json",
		"  epss: " + deadURL + "/epss.csv.gz",
		"  sofa_macos: " + deadURL + "/macos.json",
		"  sofa_safari: " + deadURL + "/safari.json",
		"  homebrew_git: " + missingRepo,
		"  node_security_git: " + missingRepo,
		"  node_dist_index: " + deadURL + "/index.json",
		"  eol: " + deadURL + "/eol",
		"  nvd: " + deadURL + "/nvd",
		"  chrome_releases: " + deadURL + "/chromerel.xml",
		"  github_api: " + deadURL + "/github",
	}, "\n") + "\n"
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfgPath, dir
}

func TestMappingCandidatesWithoutBaseline(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "pipeline.yaml")
	if err := os.WriteFile(cfg, []byte("cache_dir: "+filepath.Join(dir, "cache")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	if code := mappingCandidates(cfg, "chrome", &out, &errw); code != 1 {
		t.Fatalf("exit code %d", code)
	}
	if want := "no cached CVE baseline; run a full cvelist sync first\n"; errw.String() != want || out.Len() != 0 {
		t.Fatalf("stderr %q stdout %q", errw.String(), out.String())
	}
}

func TestMappingCandidatesNeedsQuery(t *testing.T) {
	var out, errw bytes.Buffer
	if code := mappingCandidates("x.yaml", "", &out, &errw); code != 64 {
		t.Fatalf("exit code %d", code)
	}
}

func TestUsageErrors(t *testing.T) {
	cfg, _ := writeConfig(t)
	for _, args := range [][]string{
		nil,
		{"bogus"},
		{"run", "--no-such-flag"},
		{"serve", "--nice=3"},
		{"run", "--config", cfg, "--nice=0", "--only", "kev,nope"},
		{"mapping-candidates", "--config", cfg},
	} {
		var out, errw bytes.Buffer
		if code := dispatch(args, &out, &errw); code != 64 {
			t.Errorf("dispatch(%q) = %d, want 64; stderr %q", args, code, errw.String())
		}
	}
}

func TestHelpExitsZero(t *testing.T) {
	var out, errw bytes.Buffer
	if code := dispatch([]string{"run", "-h"}, &out, &errw); code != 0 {
		t.Fatalf("run -h = %d, want 0", code)
	}
	if !strings.Contains(errw.String(), "-nice") {
		t.Fatalf("help output %q does not list the flags", errw.String())
	}
}

func TestRunAlreadyRunning(t *testing.T) {
	cfg, dir := writeConfig(t)
	dbPath := filepath.Join(dir, "state", "pipeline.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
		t.Fatal(err)
	}
	release, err := lock.Acquire(dbPath + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	var out, errw bytes.Buffer
	if code := dispatch([]string{"run", "--config", cfg, "--nice=0"}, &out, &errw); code != 3 {
		t.Fatalf("exit code %d, want 3; stderr %q", code, errw.String())
	}
	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store file: %v, want it not created", err)
	}
}

func TestRunWithoutSigningKey(t *testing.T) {
	cfg, dir := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"run", "--config", cfg, "--nice=0"}, &out, &errw); code != 1 {
		t.Fatalf("exit code %d, want 1; stderr %q", code, errw.String())
	}
	if !strings.Contains(errw.String(), "signing key") {
		t.Errorf("stderr %q does not name the signing key", errw.String())
	}
	if fi, err := os.Stat(filepath.Join(dir, "state")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("DB folder: %v, %v; want it created with mode 0700", fi, err)
	}
}

func TestKeygen(t *testing.T) {
	cfg, dir := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("exit code %d; stderr %q", code, errw.String())
	}
	for _, name := range []string{"feed.key", "feed.key.pub"} {
		if _, err := os.Stat(filepath.Join(dir, "keys", name)); err != nil {
			t.Error(err)
		}
	}
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 1 {
		t.Fatalf("second keygen exit code %d, want 1 (no overwrite)", code)
	}
}

func TestServeLoopbackDefault(t *testing.T) {
	var f cmdFlags
	set := newFlagSet("serve", &f, &bytes.Buffer{})
	if err := set.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if f.addr != "127.0.0.1:8787" {
		t.Fatalf("default serve address %q, want 127.0.0.1:8787", f.addr)
	}
}

func TestRunFlagDefaults(t *testing.T) {
	var f cmdFlags
	set := newFlagSet("run", &f, &bytes.Buffer{})
	if err := set.Parse([]string{"--only", " kev, epss ,,"}); err != nil {
		t.Fatal(err)
	}
	if f.nice != 10 || f.full || f.acceptDrops || f.config != "pipeline.yaml" || f.timeout != 3*time.Hour {
		t.Fatalf("flags = %+v", f)
	}
	if got := splitOnly(f.only); len(got) != 2 || got[0] != "kev" || got[1] != "epss" {
		t.Fatalf("splitOnly = %q", got)
	}
}

// TestRunPartialFailureExitCode covers the CLI half of the partial failure
// case: pipeline.TestRunPartialFailure shows a failed KEV fetch gives a report
// with Errors["kev"] and no error; the CLI maps that report to exit code 2.
func TestRunPartialFailureExitCode(t *testing.T) {
	ok := pipeline.Report{Stats: map[string]source.Stats{"kev": {}}, Errors: map[string]error{}}
	partial := pipeline.Report{Stats: map[string]source.Stats{"kev": {}}, Errors: map[string]error{"kev": errors.New("status 500")}}
	cases := []struct {
		name string
		rep  pipeline.Report
		err  error
		want int
	}{
		{"success", ok, nil, 0},
		{"source failed", partial, nil, 2},
		{"fatal", partial, errors.New("open store: disk full"), 1},
		{"unknown source", pipeline.Report{}, pipeline.ErrUnknownSource, 64},
		{"shard drop", partial, &publish.DropError{Drops: []publish.Drop{{Shard: "npm", Was: 150, Now: 20}}}, 4},
		{"upload failed", pipeline.Report{UploadErr: errors.New("PUT: status 500")}, nil, 5},
		{"upload failed and a source failed gives 5", pipeline.Report{Errors: partial.Errors, UploadErr: errors.New("PUT: status 500")}, nil, 5},
		{"upload drop refusal gives 4", pipeline.Report{UploadErr: &publish.DropError{}}, &publish.DropError{}, 4},
		{"bucket ahead before the run gives 6", pipeline.Report{}, fmt.Errorf("%w: this run would be seq 35", upload.ErrBucketAhead), 6},
		{"bucket ahead after a local publish gives 6", pipeline.Report{UploadErr: fmt.Errorf("%w: seq 35", upload.ErrBucketAhead)}, nil, 6},
		{"bucket ahead beats a failed source", pipeline.Report{Errors: partial.Errors, UploadErr: fmt.Errorf("%w: seq 35", upload.ErrBucketAhead)}, nil, 6},
		{"fatal error beats a failed upload", pipeline.Report{UploadErr: errors.New("PUT: status 500")}, errors.New("disk full"), 1},
	}
	for _, c := range cases {
		if got := exitCode(c.rep, c.err); got != c.want {
			t.Errorf("%s: exitCode = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestUploadFlagDefaults(t *testing.T) {
	var f cmdFlags
	set := newFlagSet("upload", &f, &bytes.Buffer{})
	if err := set.Parse(nil); err != nil {
		t.Fatal(err)
	}
	if f.timeout != time.Hour || f.acceptDrops || f.check {
		t.Fatalf("flags = %+v, want a 1h timeout and no other flag", f)
	}
}

func TestPrintSummary(t *testing.T) {
	rep := pipeline.Report{
		Stats:  map[string]source.Stats{"kev": {Warnings: 1}, "signals": {Puts: 2, Deletes: 1}},
		Errors: map[string]error{"kev": errors.New("status 500")},
	}
	rep.Manifest.Seq = 7
	var out bytes.Buffer
	printSummary(&out, []string{"mapping", "kev", "signals"}, rep)
	want := "kev puts=0 deletes=0 warnings=1 error: status 500\nsignals puts=2 deletes=1 warnings=0\nmanifest seq=7\n"
	if out.String() != want {
		t.Fatalf("summary:\n%s\nwant:\n%s", out.String(), want)
	}
}

// Every source URL of the test config is local, so a test run cannot reach
// the network.
func TestTestConfigHasNoNetworkURL(t *testing.T) {
	cfgPath, _ := writeConfig(t)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	v := reflect.ValueOf(cfg.Sources)
	for i := range v.NumField() {
		u := v.Field(i).String()
		if !strings.HasPrefix(u, deadURL) && !filepath.IsAbs(u) {
			t.Errorf("%s = %q is not a local address", v.Type().Field(i).Name, u)
		}
	}
}

// The run deadline ends the run: with --timeout 1ns it stops at once, exits 1
// and says why.
func TestRunTimeout(t *testing.T) {
	cfg, _ := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	errw.Reset()
	if code := dispatch([]string{"run", "--config", cfg, "--nice=0", "--timeout=1ns"}, &out, &errw); code != 1 {
		t.Fatalf("exit code %d, want 1; stderr %q", code, errw.String())
	}
	if !strings.Contains(errw.String(), "run deadline of 1ns passed") {
		t.Fatalf("stderr %q does not name the deadline", errw.String())
	}
}

// fieldsOf reads the key=value words of a line into a map; a word without
// "=" gets an empty value.
func fieldsOf(line string) map[string]string {
	out := map[string]string{}
	for _, w := range strings.Fields(line) {
		k, v, _ := strings.Cut(w, "=")
		out[k] = v
	}
	return out
}

func TestPrintSummaryShowsDurationsDownloadsAndWaits(t *testing.T) {
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rep := pipeline.Report{
		Stats:  map[string]source.Stats{"homebrew": {}, "nvd": {Warnings: 1}},
		Errors: map[string]error{"nvd": errors.New("status 429")},
		Sources: map[string]store.SourceRun{
			"homebrew": {Name: "homebrew", Duration: 400 * time.Millisecond, Requests: store.Unknown, Bytes: store.Unknown},
			"nvd": {Name: "nvd", Duration: 11*time.Minute + 2*time.Second, Requests: 120, Bytes: 12_300_000,
				LimiterWait: 90 * time.Second, LimiterBlocked: 30, RateLimitBackoff: 14 * time.Second,
				RateLimitStop: true, Skipped: 80},
		},
		Start: start, End: start.Add(12*time.Minute + 3*time.Second), PublishDuration: 2 * time.Second,
	}
	var out bytes.Buffer
	printSummary(&out, []string{"homebrew", "nvd"}, rep)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("summary has %d lines:\n%s", len(lines), out.String())
	}
	hb, nv, total := fieldsOf(lines[0]), fieldsOf(lines[1]), fieldsOf(lines[2])
	if hb["duration"] != "400ms" || hb["bytes"] != "unknown" || hb["requests"] != "unknown" {
		t.Errorf("homebrew line %q: want 400ms and unknown downloads", lines[0])
	}
	if _, ok := hb["limiter_wait"]; ok {
		t.Errorf("homebrew line %q shows a wait that did not happen", lines[0])
	}
	want := map[string]string{"duration": "11m2s", "bytes": "12.3MB", "requests": "120", "limiter_wait": "1m30s",
		"limiter_waits": "30", "rate_limit_backoff": "14s", "skipped": "80", "puts": "0", "warnings": "1"}
	for k, v := range want {
		if nv[k] != v {
			t.Errorf("nvd line %q: %s = %q, want %q", lines[1], k, nv[k], v)
		}
	}
	if _, ok := nv["rate_limit_stop"]; !ok || !strings.Contains(lines[1], "error: status 429") {
		t.Errorf("nvd line %q: want rate_limit_stop and the error", lines[1])
	}
	if !strings.HasPrefix(lines[2], "run duration=12m3s") || total["publish_duration"] != "2s" || total["bytes"] != "12.3MB" || total["requests"] != "120" {
		t.Errorf("total line %q", lines[2])
	}
}

func TestPrintSummaryTotalLineAlsoForAFailedRun(t *testing.T) {
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rep := pipeline.Report{Start: start, End: start.Add(2 * time.Second)}
	var out bytes.Buffer
	printSummary(&out, nil, rep)
	if !strings.HasPrefix(out.String(), "run duration=2s") {
		t.Fatalf("summary %q has no total line", out.String())
	}
}

func TestBytesAndDurationsShowInReadableUnits(t *testing.T) {
	for n, want := range map[int64]string{0: "0B", 999: "999B", 1500: "1.5KB", 12_300_000: "12.3MB", 2_500_000_000: "2.5GB"} {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{1499 * time.Microsecond: "1ms", 250 * time.Millisecond: "250ms", 1500 * time.Millisecond: "2s", 723 * time.Second: "12m3s"} {
		if got := roundDuration(d); got != want {
			t.Errorf("roundDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestRunsWithoutDatabaseMakesNoFile(t *testing.T) {
	cfg, dir := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"runs", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("exit code %d, want 0; stderr %q", code, errw.String())
	}
	if !strings.Contains(out.String(), "no runs recorded yet") {
		t.Fatalf("stdout %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "state")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state folder: %v, want nothing created", err)
	}
}

func TestRunsListsARunMadeByRun(t *testing.T) {
	cfg, _ := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"keygen", "--config", cfg}, &out, &errw); code != 0 {
		t.Fatalf("keygen: %d %s", code, errw.String())
	}
	// With a deadline of 1ns the run stops at once, but it still has a store.
	if code := dispatch([]string{"run", "--config", cfg, "--nice=0", "--timeout=1ns"}, &out, &errw); code != 1 {
		t.Fatalf("run exit code %d, want 1; stderr %q", code, errw.String())
	}
	out.Reset()
	errw.Reset()
	if code := dispatch([]string{"runs", "--config", cfg, "--sources"}, &out, &errw); code != 0 {
		t.Fatalf("runs exit code %d; stderr %q", code, errw.String())
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	words := strings.Fields(lines[0])
	if !slices.Contains(words, "stopped") || !slices.Contains(words, "incremental") {
		t.Fatalf("run line %q: want the result stopped and the kind incremental", lines[0])
	}
	f := fieldsOf(lines[0])
	if f["seq"] != "1" || f["failed_sources"] != "0" || f["duration"] == "" {
		t.Fatalf("run line %q: want seq=1, no failed source and a duration", lines[0])
	}
	if len(lines) < 3 || !strings.HasPrefix(lines[1], "  error: ") || !strings.HasPrefix(lines[2], "  ") {
		t.Fatalf("--sources output:\n%s\nwant the run error and indented source lines", out.String())
	}
	// Without --sources: one line per run.
	out.Reset()
	if code := dispatch([]string{"runs", "--config", cfg}, &out, &errw); code != 0 || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("runs = %d, output:\n%s", code, out.String())
	}
}

// A loss that withdrawals let through goes out with no check by the owner, so
// the summary, which the workflow shows on GitHub, names it (R785). The line
// is what the owner reads, so its text is the contract.
func TestPrintSummaryNamesEachLossThatWithdrawalsExcuse(t *testing.T) {
	rep := pipeline.Report{Stats: map[string]source.Stats{},
		Excused: []publish.Excused{{Shard: "debian-11", Was: 2643, Now: 1530, Withdrawn: 1050}}}
	rep.Manifest.Seq = 7
	var out bytes.Buffer
	printSummary(&out, nil, rep)
	if want := "manifest seq=7\naccepted: shard debian-11 lost 1113 records, 1050 withdrawn upstream\n"; out.String() != want {
		t.Errorf("summary %q, want %q", out.String(), want)
	}
}

func TestPrintSummaryShowsTheUploadLine(t *testing.T) {
	st := upload.Stats{Files: 4, Bytes: 12_300_000, Deleted: 1}
	base := pipeline.Report{Stats: map[string]source.Stats{}, Upload: st, UploadDuration: 3 * time.Second, UploadRan: true}
	base.Manifest.Seq = 7

	var out bytes.Buffer
	printSummary(&out, nil, base)
	if want := "manifest seq=7\nupload files=4 bytes=12.3MB deleted=1 duration=3s\n"; out.String() != want {
		t.Errorf("summary %q, want %q", out.String(), want)
	}

	failed := base
	failed.UploadErr = errors.New("PUT manifest.json: status 500")
	out.Reset()
	printSummary(&out, nil, failed)
	if want := "manifest seq=7\nupload error: PUT manifest.json: status 500\n"; out.String() != want {
		t.Errorf("summary %q, want %q", out.String(), want)
	}

	refused := base
	refused.UploadErr = &publish.DropError{}
	refused.Drops = []publish.Drop{{Shard: "npm", Was: 150, Now: 20}}
	out.Reset()
	printSummary(&out, nil, refused)
	if strings.Contains(out.String(), "upload") || !strings.Contains(out.String(), "refused: shard npm has 20 records") {
		t.Errorf("summary %q: want the refused line and no upload line", out.String())
	}

	// A publish-only run says that the upload is still to do, so the
	// workflow summary never reads as a feed that went out.
	later := pipeline.Report{Stats: map[string]source.Stats{}, UploadLater: true}
	later.Manifest.Seq = 7
	out.Reset()
	printSummary(&out, nil, later)
	if want := "manifest seq=7\nupload left to a later step: run flare-pipeline upload\n"; out.String() != want {
		t.Errorf("summary %q, want %q", out.String(), want)
	}

	out.Reset()
	printSummary(&out, nil, pipeline.Report{Stats: map[string]source.Stats{}})
	if out.Len() != 0 {
		t.Errorf("summary %q: want nothing when the upload did not run", out.String())
	}
}

// With the upload off, --publish-only would leave an upload that no step
// does, so it is a usage error, refused before any folder or lock is made.
func TestRunPublishOnlyWithTheUploadOffIsAUsageError(t *testing.T) {
	cfg, dir := writeConfig(t)
	var out, errw bytes.Buffer
	if code := dispatch([]string{"run", "--config", cfg, "--nice=0", "--publish-only"}, &out, &errw); code != exitUsage {
		t.Fatalf("exit code %d, want %d; stderr %q", code, exitUsage, errw.String())
	}
	for _, p := range []string{"state", "feed"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a refused run: %v", p, err)
		}
	}
}

func TestRunsShowsTheUploadFields(t *testing.T) {
	cfg, dir := writeConfig(t)
	db := filepath.Join(dir, "state", "pipeline.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rec := func(result string, up store.UploadRun, offset time.Duration) store.RunRecord {
		return store.RunRecord{Start: start.Add(offset), End: start.Add(offset + time.Minute), Seq: 1, Result: result, Upload: up}
	}
	for _, r := range []store.RunRecord{
		rec(store.ResultPublished, store.UploadRun{}, 0), // a run of an older build
		rec(store.ResultPublished, store.UploadRun{Duration: time.Second, Files: 4, Bytes: 12_300_000, Deleted: 2}, time.Hour),
		rec(store.ResultNotUploaded, store.UploadRun{Duration: time.Second, Error: "PUT manifest.json: status 500"}, 2*time.Hour),
	} {
		if r.Result == store.ResultNotUploaded {
			// A source failed too: the run still counts it.
			r.Sources = []store.SourceRun{{Name: "kev", Error: "status 500"}}
		}
		if err := st.RecordRun(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	if code := dispatch([]string{"runs", "--config", cfg, "--sources"}, &out, &errw); code != 0 {
		t.Fatalf("exit code %d; stderr %q", code, errw.String())
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	// Newest first: not_uploaded, its upload error line and source line,
	// published with an upload, published by an older build.
	if len(lines) != 5 {
		t.Fatalf("output:\n%s\nwant 5 lines", out.String())
	}
	if fieldsOf(lines[0])["failed_sources"] != "1" {
		t.Errorf("line %q: want the failed source counted", lines[0])
	}
	if !strings.Contains(lines[0], " not_uploaded ") || strings.Contains(lines[0], "upload_files=") == false {
		t.Errorf("line %q: want not_uploaded with upload fields", lines[0])
	}
	if lines[1] != "  upload error: PUT manifest.json: status 500" {
		t.Errorf("line %q: want the upload error", lines[1])
	}
	f := fieldsOf(lines[3])
	if f["upload_files"] != "4" || f["upload_bytes"] != "12.3MB" || f["upload_deleted"] != "2" {
		t.Errorf("line %q: want the upload counts", lines[3])
	}
	if strings.Contains(lines[4], "upload_") {
		t.Errorf("line %q: a run of an older build shows no upload fields", lines[4])
	}
}
