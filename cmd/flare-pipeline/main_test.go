package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/lock"
	"github.com/deiu/flare/internal/pipeline"
	"github.com/deiu/flare/internal/source"
)

// writeConfig writes a config whose paths are all in a temp folder.
func writeConfig(t *testing.T) (cfgPath, dir string) {
	t.Helper()
	dir = t.TempDir()
	cfgPath = filepath.Join(dir, "pipeline.yaml")
	body := strings.Join([]string{
		"cache_dir: " + filepath.Join(dir, "cache"),
		"out_dir: " + filepath.Join(dir, "feed"),
		"db_path: " + filepath.Join(dir, "state", "pipeline.db"),
		"signing_key: " + filepath.Join(dir, "keys", "feed.key"),
		"osv_ecosystems: [npm]",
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
	if f.nice != 10 || f.full || f.config != "pipeline.yaml" {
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
	}
	for _, c := range cases {
		if got := exitCode(c.rep, c.err); got != c.want {
			t.Errorf("%s: exitCode = %d, want %d", c.name, got, c.want)
		}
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
