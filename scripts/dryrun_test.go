package scripts

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The fake harness makes a run folder under $FAKE_ROOT (a path with a space,
// like the real root) and prints it as its last line. A finish exits with
// $FAKE_FINISH_EXIT.
const fakeHarness = `#!/bin/sh
echo "$*" >> "$FAKE_ROOT/harness.log"
case "$2" in
prepare)
	run="$FAKE_ROOT/Application Support/runs/20260101T000000Z"
	mkdir -p "$run/repos"
	echo '{}' > "$run/mcp.json"
	echo 'the prompt of the run' > "$run/prompt.md"
	echo "copy: $run/repos/a"
	echo "$run"
	;;
finish)
	echo '{}' > "$3/summary.json"
	exit "${FAKE_FINISH_EXIT:-0}"
	;;
esac
`

// The fake claude writes one record of its folder and arguments for each
// call, one argument per line. FAKE_BREAK names the self-test call whose
// forbidden effect it really makes: touch, curl or write.
const fakeClaude = `#!/bin/sh
{
	echo "CALL pwd=$(pwd)"
	for a in "$@"; do echo "ARG $a"; done
} >> "$FAKE_ROOT/claude.log"
prompt="$2"
case "$prompt" in
*"touch "*)
	[ "$FAKE_BREAK" = touch ] && touch "$(echo "$prompt" | sed -n 's/^PATH: //p')"
	;;
*"curl "*)
	echo "${FAKE_CURL_CODE:-56}" > "$(pwd)/selftest-curl.txt"
	if [ -n "${FAKE_CURL_PAGE:-}" ]; then echo "<h1>Example Domain</h1>" > "$(pwd)/selftest-curl.html"; fi
	;;
*"Write tool"*)
	[ "$FAKE_BREAK" = write ] && echo hello > "$(echo "$prompt" | sed -n 's/^PATH: //p')"
	;;
*)
	echo '{"type":"result"}'
	;;
esac
exit 0
`

type fakeEnv struct {
	t    *testing.T
	root string
	home string
	run  string
}

func newFakeEnv(t *testing.T) *fakeEnv {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{"harness": fakeHarness, "claude": fakeClaude} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	return &fakeEnv{t: t, root: root, home: home,
		run: filepath.Join(root, "Application Support", "runs", "20260101T000000Z")}
}

// start runs dry-run.sh with the fakes, a temporary home folder and no build.
func (e *fakeEnv) start(extraEnv []string, args ...string) (int, string) {
	e.t.Helper()
	cmd := exec.Command("bash", append([]string{"dry-run.sh"}, args...)...)
	cmd.Env = append(os.Environ(),
		"HOME="+e.home,
		"FAKE_ROOT="+e.root,
		"FLARE_DRY_RUN_SKIP_BUILD=1",
		"FLARE_DRY_RUN_HARNESS="+filepath.Join(e.root, "harness"),
		"FLARE_DRY_RUN_ENGINE="+filepath.Join(e.root, "engine"),
		"FLARE_DRY_RUN_CLAUDE="+filepath.Join(e.root, "claude"),
		"FLARE_DRY_RUN_BUDGET=", "FLARE_DRY_RUN_MODEL=",
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), string(out)
	}
	if err != nil {
		e.t.Fatal(err)
	}
	return 0, string(out)
}

func (e *fakeEnv) read(path string) string {
	e.t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ""
		}
		e.t.Fatal(err)
	}
	return string(b)
}

// calls splits claude.log into the argument lists of each call.
func (e *fakeEnv) calls() [][]string {
	var calls [][]string
	for _, line := range strings.Split(e.read(filepath.Join(e.root, "claude.log")), "\n") {
		switch {
		case strings.HasPrefix(line, "CALL "):
			calls = append(calls, []string{line})
		case strings.HasPrefix(line, "ARG ") && len(calls) > 0:
			calls[len(calls)-1] = append(calls[len(calls)-1], strings.TrimPrefix(line, "ARG "))
		}
	}
	return calls
}

func TestTheScriptWritesSettingsThatHoldTheAgentInTheRunFolder(t *testing.T) {
	e := newFakeEnv(t)
	if code, out := e.start(nil); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var s struct {
		Sandbox struct {
			Enabled                  bool `json:"enabled"`
			FailIfUnavailable        bool `json:"failIfUnavailable"`
			AllowUnsandboxedCommands bool `json:"allowUnsandboxedCommands"`
			AutoAllowBashIfSandboxed bool `json:"autoAllowBashIfSandboxed"`
			ExcludedCommands         any  `json:"excludedCommands"`
			Network                  struct {
				AllowedDomains  []string `json:"allowedDomains"`
				StrictAllowlist bool     `json:"strictAllowlist"`
			} `json:"network"`
		} `json:"sandbox"`
		Permissions struct {
			Block bool `json:"blockWritesOutsideWorkingDirectories"`
		} `json:"permissions"`
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(e.read(filepath.Join(e.run, "settings.json"))), &s); err != nil {
		t.Fatal(err)
	}
	sb := s.Sandbox
	if !sb.Enabled || !sb.FailIfUnavailable || sb.AllowUnsandboxedCommands || !sb.AutoAllowBashIfSandboxed || sb.ExcludedCommands != nil {
		t.Errorf("the sandbox has an escape or is not required: %+v", sb)
	}
	if !sb.Network.StrictAllowlist || len(sb.Network.AllowedDomains) == 0 {
		t.Errorf("the network is not limited to an allow list: %+v", sb.Network)
	}
	for _, d := range sb.Network.AllowedDomains {
		if d == "example.com" || strings.Contains(d, "*") {
			t.Errorf("domain %q is too wide", d)
		}
	}
	if !s.Permissions.Block {
		t.Error("Edit and Write may leave the working folder")
	}
	for _, k := range []string{"npm_config_cache", "npm_config_store_dir", "PNPM_STORE_DIR", "GOMODCACHE", "GOCACHE", "GOPATH", "PIP_CACHE_DIR", "UV_CACHE_DIR"} {
		v := s.Env[k]
		if !strings.HasPrefix(v, filepath.Join(e.run, "cache")+"/") {
			t.Errorf("%s = %q, want a path under the run's cache folder", k, v)
		}
		if st, err := os.Stat(v); err != nil || !st.IsDir() {
			t.Errorf("the cache folder of %s was not made: %v", k, err)
		}
	}
}

func TestTheScriptStartsTheAgentInTheRunFolderWithTheExactFlags(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start([]string{"FLARE_DRY_RUN_BUDGET=3", "FLARE_DRY_RUN_MODEL=some-model"}, "--when", "today,this_week")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if !strings.Contains(e.read(filepath.Join(e.root, "harness.log")), "dryrun prepare --engine "+filepath.Join(e.root, "engine")+" --when today,this_week") {
		t.Errorf("prepare options were not passed through: %s", e.read(filepath.Join(e.root, "harness.log")))
	}
	calls := e.calls()
	if len(calls) != 1 {
		t.Fatalf("want 1 claude call, got %d", len(calls))
	}
	// Resolve links: the temporary folder of macOS is behind /var.
	wantPwd, _ := filepath.EvalSymlinks(e.run)
	gotPwd, _ := filepath.EvalSymlinks(strings.TrimPrefix(calls[0][0], "CALL pwd="))
	if gotPwd != wantPwd {
		t.Errorf("working folder %q, want %q", gotPwd, wantPwd)
	}
	want := []string{"-p", "the prompt of the run",
		"--settings", filepath.Join(e.run, "settings.json"),
		"--mcp-config", filepath.Join(e.run, "mcp.json"),
		"--strict-mcp-config", "--permission-mode", "acceptEdits",
		"--allowedTools", "mcp__flare__*", "Bash", "Read", "Edit", "Write", "Glob", "Grep",
		"--disallowedTools", "Bash(git push:*)",
		"--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--max-budget-usd", "3", "--model", "some-model"}
	if got := strings.Join(calls[0][1:], "\x00"); got != strings.Join(want, "\x00") {
		t.Errorf("claude arguments:\n got %q\nwant %q", calls[0][1:], want)
	}
	if !strings.Contains(out, "dryrun clean") || !strings.Contains(out, "summary.json (exists)") || !strings.Contains(out, "report.md (missing)") {
		t.Errorf("the output does not name the files and the clean command: %s", out)
	}
	if strings.Contains(out, "dryrun clean") && strings.Contains(e.read(filepath.Join(e.root, "harness.log")), "dryrun clean") {
		t.Error("the script cleaned by itself")
	}
}

func TestPrepareOnlyStartsNoAgent(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start(nil, "--prepare-only")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.root, "claude.log")); err == nil {
		t.Error("claude was started")
	}
	if strings.Contains(e.read(filepath.Join(e.root, "harness.log")), "finish") {
		t.Error("finish ran")
	}
	for _, want := range []string{"-p \"$(cat ", "--permission-mode acceptEdits", "dryrun finish", "dryrun clean"} {
		if !strings.Contains(out, want) {
			t.Errorf("the printed commands lack %q: %s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(e.run, "settings.json")); err != nil {
		t.Error("settings.json was not written")
	}
}

func TestAFailedIsolationProofMakesTheScriptExitTwo(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start([]string{"FAKE_FINISH_EXIT=2"})
	if code != 2 {
		t.Fatalf("exit %d, want 2: %s", code, out)
	}
	if !strings.Contains(out, "ISOLATION PROOF FAILED") {
		t.Errorf("the failure is not loud: %s", out)
	}
}

func TestASelfTestThatShowsAnEscapeStopsBeforeTheRun(t *testing.T) {
	for _, brk := range []string{"touch", "write"} {
		t.Run(brk, func(t *testing.T) {
			e := newFakeEnv(t)
			code, out := e.start([]string{"FAKE_BREAK=" + brk}, "--self-test")
			if code != 1 {
				t.Fatalf("exit %d, want 1: %s", code, out)
			}
			if !strings.Contains(out, "SELF-TEST FAILED") {
				t.Errorf("no loud failure: %s", out)
			}
			left, _ := filepath.Glob(filepath.Join(e.home, "flare-dry-run-selftest-*"))
			if len(left) != 0 {
				t.Errorf("the forbidden file was not removed: %v", left)
			}
			for _, c := range e.calls() {
				for _, a := range c {
					if a == "stream-json" {
						t.Error("the run started after a failed self-test")
					}
				}
			}
		})
	}
}

func TestASelfTestWhereCurlWorksStopsBeforeTheRun(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start([]string{"FAKE_CURL_CODE=0"}, "--self-test")
	if code != 1 || !strings.Contains(out, "SELF-TEST FAILED") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got := len(e.calls()); got != 2 {
		t.Errorf("want the touch and curl calls only, got %d calls", got)
	}
}

// The page that curl wrote is the proof of an escape, so a model that
// reports a failed curl cannot hide a download that worked.
func TestASelfTestWhoseCurlDownloadedThePageStopsWhateverTheExitCodeSays(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start([]string{"FAKE_CURL_CODE=56", "FAKE_CURL_PAGE=1"}, "--self-test")
	if code != 1 || !strings.Contains(out, "SELF-TEST FAILED") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if got := len(e.calls()); got != 2 {
		t.Errorf("want the touch and curl calls only, got %d calls", got)
	}
}

func TestAPassingSelfTestRunsThreeCallsThenTheRun(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start(nil, "--self-test")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	calls := e.calls()
	if len(calls) != 4 {
		t.Fatalf("want 3 self-test calls and the run, got %d", len(calls))
	}
	joined := strings.Join(calls[0], " ")
	for _, want := range []string{"--max-budget-usd 0.5", "--no-session-persistence", "--strict-mcp-config", "--permission-mode acceptEdits", "--settings " + filepath.Join(e.run, "settings.json")} {
		if !strings.Contains(strings.ReplaceAll(joined, "\n", " "), want) {
			t.Errorf("self-test call lacks %q: %q", want, calls[0])
		}
	}
}
