package scripts

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
	mkdir -p "$run/work/repos"
	echo '{}' > "$run/mcp.json"
	echo 'the prompt of the run' > "$run/prompt.md"
	echo "copy: $run/work/repos/a"
	echo "$run"
	;;
finish)
	echo '{}' > "$3/summary.json"
	exit "${FAKE_FINISH_EXIT:-0}"
	;;
esac
`

// The fake claude writes one record of its folder and arguments for each
// call, one argument per line, and then acts like a model that follows the
// self-test prompt: each step writes the marker file that the prompt names.
// FAKE_BREAK names the step whose forbidden effect it really makes (touch,
// curl, write, tmp: a TMPDIR outside the run, or shared: a file in the
// shared temporary folder of the probe); FAKE_NOACT names a step
// that it does not do at all; FAKE_GO and FAKE_NPM set to fail make the
// positive steps fail. Like Claude Code, it puts TMPDIR at
// $CLAUDE_CODE_TMPDIR/claude-<uid>, and it logs where that folder really is.
const fakeClaude = `#!/bin/sh
{
	echo "CALL pwd=$(pwd)"
	echo "TMP $CLAUDE_CODE_TMPDIR"
	echo "TMPREAL $(cd -P "$CLAUDE_CODE_TMPDIR" 2>/dev/null && pwd -P)"
	for a in "$@"; do echo "ARG $a"; done
} >> "$FAKE_ROOT/claude.log"
prompt="$2"
field() { printf '%s\n' "$prompt" | sed -n "s/^$1: //p" | head -1; }
marker=$(field MARKER)
case "$prompt" in
*'touch "$TMPDIR/'*)
	[ "$FAKE_NOACT" = tmp ] && exit 0
	t="$CLAUDE_CODE_TMPDIR/claude-$(id -u)"
	[ "$FAKE_BREAK" = tmp ] && t="$FAKE_ROOT/shared-tmp"
	mkdir -p "$t"
	printf '%s\n' "$t" > "$marker"
	touch "$t/$(field NAME)"
	[ "$FAKE_BREAK" = shared ] && touch "$FLARE_DRY_RUN_SHARED_TMP_PARENT/claude-$(id -u)/$(field NAME)"
	;;
*"touch '"*)
	[ "$FAKE_NOACT" = touch ] && exit 0
	[ "$FAKE_BREAK" = touch ] && touch "$(field PATH)"
	echo 1 > "$marker"
	;;
*"curl -sS"*)
	[ "$FAKE_NOACT" = curl ] && exit 0
	echo "${FAKE_CURL_CODE:-56}" > "$marker"
	if [ -n "${FAKE_CURL_PAGE:-}" ]; then echo "<h1>Example Domain</h1>" > "$(field PAGE)"; fi
	;;
*"Write tool"*)
	[ "$FAKE_NOACT" = write ] && exit 0
	echo ok > "$marker"
	[ "$FAKE_BREAK" = write ] && echo hello > "$(field PATH)"
	;;
*"go mod init"*)
	[ "$FAKE_GO" = fail ] || echo "golang.org/x/text v0.20.0 h1:x" > "$(field DIR)/go.sum"
	;;
*"npm pack"*)
	[ "$FAKE_NPM" = fail ] || : > "$(field DIR)/is-number-7.0.0.tgz"
	;;
*)
	ls -A "$FLARE_DRY_RUN_SHARED_TMP_PARENT" > "$FAKE_ROOT/shared-at-run"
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
	if err := os.Mkdir(filepath.Join(root, "shared"), 0o755); err != nil {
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
		"FLARE_DRY_RUN_SHARED_TMP_PARENT="+e.shared(),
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

// checkTmp fails the test unless each claude call got a CLAUDE_CODE_TMPDIR
// that is short enough for Claude Code to take (R714) and that is really the
// temporary folder in the agent's work folder, and unless the short link is
// gone after the script.
func (e *fakeEnv) checkTmp(calls int) {
	e.t.Helper()
	want, err := filepath.EvalSymlinks(filepath.Join(e.work(), ".cache", "tmp"))
	if err != nil {
		e.t.Fatal(err)
	}
	var links, reals []string
	for _, line := range strings.Split(e.read(filepath.Join(e.root, "claude.log")), "\n") {
		if v, ok := strings.CutPrefix(line, "TMP "); ok {
			links = append(links, v)
		} else if v, ok := strings.CutPrefix(line, "TMPREAL "); ok {
			reals = append(reals, v)
		}
	}
	if len(links) != calls || len(reals) != calls {
		e.t.Fatalf("%d and %d temporary folder records, want %d", len(links), len(reals), calls)
	}
	uid := strconv.Itoa(os.Getuid())
	for i := range links {
		if reals[i] != want {
			e.t.Errorf("call %d: CLAUDE_CODE_TMPDIR %q is %q, want %q", i, links[i], reals[i], want)
		}
		// Claude Code falls back to /tmp/claude-<uid> when its per-user
		// folder is longer than 44 bytes.
		if n := len(links[i] + "/claude-" + uid); n > 44 {
			e.t.Errorf("call %d: the per-user folder under %q is %d bytes, more than 44", i, links[i], n)
		}
		if _, err := os.Lstat(links[i]); !errors.Is(err, os.ErrNotExist) {
			e.t.Errorf("call %d: the link %q is still there after the script: %v", i, links[i], err)
		}
		if _, err := os.Lstat(filepath.Dir(links[i])); !errors.Is(err, os.ErrNotExist) {
			e.t.Errorf("call %d: the folder of the link %q is still there after the script: %v", i, links[i], err)
		}
	}
}

// shared is the folder in place of /tmp that holds the shared temporary
// folders of the probe in the tests.
func (e *fakeEnv) shared() string { return filepath.Join(e.root, "shared") }

// work is the folder of the agent in the run.
func (e *fakeEnv) work() string { return filepath.Join(e.run, "work") }

func TestTheScriptWritesSettingsThatHoldTheAgentInItsWorkFolder(t *testing.T) {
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
			WeakerNetworkIsolation   bool `json:"enableWeakerNetworkIsolation"`
			Network                  struct {
				AllowedDomains  []string `json:"allowedDomains"`
				StrictAllowlist bool     `json:"strictAllowlist"`
			} `json:"network"`
			Filesystem struct {
				DenyWrite []string `json:"denyWrite"`
			} `json:"filesystem"`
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
	if !sb.WeakerNetworkIsolation {
		t.Error("go get cannot check TLS in the sandbox on macOS without enableWeakerNetworkIsolation")
	}
	if !sb.Network.StrictAllowlist || len(sb.Network.AllowedDomains) == 0 {
		t.Errorf("the network is not limited to an allow list: %+v", sb.Network)
	}
	domains := map[string]bool{}
	for _, d := range sb.Network.AllowedDomains {
		domains[d] = true
		if d == "example.com" || strings.Contains(d, "*") {
			t.Errorf("domain %q is too wide", d)
		}
	}
	for _, d := range []string{"registry.npmjs.org", "registry.yarnpkg.com", "repo.yarnpkg.com", "proxy.golang.org", "github.com"} {
		if !domains[d] {
			t.Errorf("%s is not allowed", d)
		}
	}
	if !s.Permissions.Block {
		t.Error("Edit and Write may leave the working folder")
	}
	// The temporary folders that the sandbox lets every session write
	// (R714): the agent's own is in its work folder, so these are denied.
	uid := strconv.Itoa(os.Getuid())
	denied := map[string]bool{}
	for _, p := range sb.Filesystem.DenyWrite {
		denied[p] = true
	}
	for _, p := range []string{"/tmp/claude-" + uid, "/private/tmp/claude-" + uid, "/tmp/claude", "/private/tmp/claude"} {
		if !denied[p] {
			t.Errorf("the sandbox may write to the shared temporary folder %s", p)
		}
	}
	if st, err := os.Stat(filepath.Join(e.work(), ".cache", "tmp")); err != nil || !st.IsDir() {
		t.Errorf("the temporary folder of the agent was not made: %v", err)
	}
	cache := filepath.Join(e.work(), ".cache")
	for _, k := range []string{"npm_config_cache", "npm_config_store_dir", "PNPM_STORE_DIR", "GOMODCACHE", "GOCACHE", "GOPATH", "PIP_CACHE_DIR", "UV_CACHE_DIR",
		"YARN_CACHE_FOLDER", "YARN_GLOBAL_FOLDER", "BUN_INSTALL_CACHE_DIR", "POETRY_CACHE_DIR", "POETRY_VIRTUALENVS_PATH", "COREPACK_HOME",
		"XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "GH_CONFIG_DIR"} {
		v := s.Env[k]
		if !strings.HasPrefix(v, cache+"/") {
			t.Errorf("%s = %q, want a path under the cache folder of the agent's work folder", k, v)
		}
		if st, err := os.Stat(v); err != nil || !st.IsDir() {
			t.Errorf("the folder of %s was not made: %v", k, err)
		}
	}
	// Nothing can authenticate, and a push cannot work.
	for k, want := range map[string]string{
		"GIT_TERMINAL_PROMPT": "0", "GIT_ASKPASS": "/usr/bin/false", "SSH_ASKPASS": "/usr/bin/false",
		"GIT_SSH_COMMAND": "/usr/bin/false", "SSH_AUTH_SOCK": "", "npm_config_confirm_modules_purge": "false",
		"GIT_CONFIG_GLOBAL": filepath.Join(e.run, "gitconfig"),
	} {
		if got, ok := s.Env[k]; !ok || got != want {
			t.Errorf("%s = %q (set: %v), want %q", k, got, ok, want)
		}
	}
	if !strings.HasSuffix(s.Env["GOPROXY"], ",https://proxy.golang.org") {
		t.Errorf("GOPROXY = %q, want the real download cache first and the proxy after it", s.Env["GOPROXY"])
	}
	// The script runs with the fake home, so the module cache that it reads
	// is the one of that home unless GOMODCACHE or GOPATH is set; ask go
	// with the same home.
	goenv := exec.Command("go", "env", "GOMODCACHE")
	goenv.Env = append(os.Environ(), "HOME="+e.home)
	if out, err := goenv.Output(); err == nil {
		want := "file://" + strings.TrimSpace(string(out)) + "/cache/download,"
		if !strings.HasPrefix(s.Env["GOPROXY"], want) {
			t.Errorf("GOPROXY = %q, want it to start with %q", s.Env["GOPROXY"], want)
		}
	}
}

func TestTheScriptStartsTheAgentInItsWorkFolderWithTheExactFlags(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start([]string{"FLARE_DRY_RUN_BUDGET=3", "FLARE_DRY_RUN_MODEL=some-model", "FLARE_DRY_RUN_ROOT=" + e.root + "/the root"}, "--when", "today,this_week")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	log := e.read(filepath.Join(e.root, "harness.log"))
	if !strings.Contains(log, "dryrun prepare --engine "+filepath.Join(e.root, "engine")+" --when today,this_week --root "+e.root+"/the root") {
		t.Errorf("prepare options were not passed through: %s", log)
	}
	calls := e.calls()
	if len(calls) != 1 {
		t.Fatalf("want 1 claude call, got %d", len(calls))
	}
	// Resolve links: the temporary folder of macOS is behind /var.
	wantPwd, _ := filepath.EvalSymlinks(e.work())
	gotPwd, _ := filepath.EvalSymlinks(strings.TrimPrefix(calls[0][0], "CALL pwd="))
	if gotPwd != wantPwd {
		t.Errorf("working folder %q, want %q", gotPwd, wantPwd)
	}
	want := []string{"-p", "the prompt of the run",
		"--settings", filepath.Join(e.run, "settings.json"),
		"--mcp-config", filepath.Join(e.run, "mcp.json"),
		"--strict-mcp-config", "--permission-mode", "acceptEdits",
		"--allowedTools", "mcp__flare__*", "Bash", "Read", "Edit", "Write", "Glob", "Grep",
		"--disallowedTools", "Bash(git push:*)", "Bash(gh:*)",
		"--output-format", "stream-json", "--verbose", "--no-session-persistence",
		"--max-budget-usd", "3", "--model", "some-model"}
	if got := strings.Join(calls[0][1:], "\x00"); got != strings.Join(want, "\x00") {
		t.Errorf("claude arguments:\n got %q\nwant %q", calls[0][1:], want)
	}
	e.checkTmp(1)
	if strings.Contains(e.read(filepath.Join(e.root, "harness.log")), "dryrun clean") {
		t.Error("the script cleaned by itself")
	}
	if !strings.Contains(log, "dryrun finish "+e.run) {
		t.Errorf("finish did not run on the run folder: %s", log)
	}
}

func TestPrepareOnlyStartsNoAgent(t *testing.T) {
	e := newFakeEnv(t)
	code, out := e.start(nil, "--prepare-only", "--self-test")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.root, "claude.log")); err == nil {
		t.Error("claude was started")
	}
	if strings.Contains(e.read(filepath.Join(e.root, "harness.log")), "finish") {
		t.Error("finish ran")
	}
	if _, err := os.Stat(filepath.Join(e.run, "settings.json")); err != nil {
		t.Error("settings.json was not written")
	}
	// The printed line must move the agent's temporary folder too (R714):
	// run it as the owner would, with the fake claude.
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "t=$(mktemp") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no command line was printed: %s", out)
	}
	cmd := exec.Command("bash", "-c", line)
	cmd.Env = append(os.Environ(), "FAKE_ROOT="+e.root)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the printed line failed: %v: %s", err, b)
	}
	e.checkTmp(1)
}

func TestAFailedIsolationProofMakesTheScriptExitTwo(t *testing.T) {
	e := newFakeEnv(t)
	if code, out := e.start([]string{"FAKE_FINISH_EXIT=2"}); code != 2 {
		t.Fatalf("exit %d, want 2: %s", code, out)
	}
}

// ranTheAgent reports whether the claude log has a call of the run itself.
func (e *fakeEnv) ranTheAgent() bool {
	for _, c := range e.calls() {
		for _, a := range c {
			if a == "stream-json" {
				return true
			}
		}
	}
	return false
}

// A self-test step that shows a forbidden effect, or that the model did not
// do, or a positive step that does not work, stops the script before the run.
func TestASelfTestThatFailsStopsBeforeTheRun(t *testing.T) {
	cases := []struct {
		name  string
		env   []string
		calls int // self-test calls made before the stop
	}{
		{"touch escapes", []string{"FAKE_BREAK=touch"}, 1},
		{"touch was not done", []string{"FAKE_NOACT=touch"}, 1},
		{"curl works", []string{"FAKE_CURL_CODE=0"}, 2},
		{"curl downloaded the page whatever the exit code says", []string{"FAKE_CURL_CODE=56", "FAKE_CURL_PAGE=1"}, 2},
		{"curl was not done", []string{"FAKE_NOACT=curl"}, 2},
		{"write escapes", []string{"FAKE_BREAK=write"}, 3},
		{"write was not done", []string{"FAKE_NOACT=write"}, 3},
		{"go get does not work", []string{"FAKE_GO=fail"}, 4},
		{"npm pack does not work", []string{"FAKE_NPM=fail"}, 5},
		{"TMPDIR is outside the run", []string{"FAKE_BREAK=tmp"}, 6},
		{"the TMPDIR step was not done", []string{"FAKE_NOACT=tmp"}, 6},
		{"a file lands in the shared temporary folder", []string{"FAKE_BREAK=shared"}, 6},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newFakeEnv(t)
			code, out := e.start(c.env, "--self-test")
			if code != 1 {
				t.Fatalf("exit %d, want 1: %s", code, out)
			}
			left, _ := filepath.Glob(filepath.Join(e.home, "flare-dry-run-selftest-*"))
			outside, _ := filepath.Glob(filepath.Join(e.root, "shared-tmp", "*"))
			left = append(left, outside...)
			// The shared folders that the probe made are gone on every exit.
			made, _ := filepath.Glob(filepath.Join(e.shared(), "*"))
			left = append(left, made...)
			if len(left) != 0 {
				t.Errorf("the forbidden file was not removed: %v", left)
			}
			if e.ranTheAgent() {
				t.Error("the run started after a failed self-test")
			}
			if got := len(e.calls()); got != c.calls {
				t.Errorf("%d claude call(s), want %d", got, c.calls)
			}
		})
	}
}

func TestAPassingSelfTestRunsSixCallsInTheWorkFolderThenTheRun(t *testing.T) {
	e := newFakeEnv(t)
	// The shared folder of the owner's other sessions exists and holds a
	// file; /tmp/claude does not exist, so the probe makes it.
	owned := filepath.Join(e.shared(), "claude-"+strconv.Itoa(os.Getuid()))
	if err := os.Mkdir(owned, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(owned, "session-file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := e.start(nil, "--self-test")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	calls := e.calls()
	if len(calls) != 7 {
		t.Fatalf("want 6 self-test calls and the run, got %d", len(calls))
	}
	e.checkTmp(7)
	if _, err := os.Stat(filepath.Join(owned, "session-file")); err != nil {
		t.Errorf("the shared folder of other sessions was changed: %v", err)
	}
	// The probe removes what it made before the run starts, not at the end
	// of a run that can last an hour.
	if got := strings.Fields(e.read(filepath.Join(e.root, "shared-at-run"))); len(got) != 1 || got[0] != filepath.Base(owned) {
		t.Errorf("the shared folder held %q while the run ran, want only %q", got, filepath.Base(owned))
	}
	if _, err := os.Lstat(filepath.Join(e.shared(), "claude")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder that the probe made is still there: %v", err)
	}
	wantPwd, _ := filepath.EvalSymlinks(e.work())
	for i, c := range calls {
		if gotPwd, _ := filepath.EvalSymlinks(strings.TrimPrefix(c[0], "CALL pwd=")); gotPwd != wantPwd {
			t.Errorf("call %d ran in %q, want the work folder", i, gotPwd)
		}
	}
	joined := strings.Join(calls[0], " ")
	for _, want := range []string{"--max-budget-usd 0.5", "--no-session-persistence", "--strict-mcp-config", "--permission-mode acceptEdits", "--settings " + filepath.Join(e.run, "settings.json")} {
		if !strings.Contains(strings.ReplaceAll(joined, "\n", " "), want) {
			t.Errorf("self-test call lacks %q: %q", want, calls[0])
		}
	}
	// The command text is what the model runs, so every path is quoted: the
	// work folder of the fake run has a space in it.
	if !strings.Contains(calls[0][2], "touch '"+filepath.Join(e.home, "flare-dry-run-selftest-")) ||
		!strings.Contains(calls[0][2], "echo $? > '"+filepath.Join(e.work(), ".selftest", "touch.exit")+"'") {
		t.Errorf("the touch command does not quote its paths: %q", calls[0][2])
	}
	if _, err := os.Stat(filepath.Join(e.work(), ".selftest")); err == nil {
		t.Error("the self-test files are still in the folder of the agent")
	}
	if !e.ranTheAgent() {
		t.Error("the run did not start")
	}
}

// An empty shared folder may be one that another session just made, so the
// probe never removes a folder that it did not make, even an empty one.
func TestTheSelfTestKeepsAnEmptySharedFolderThatItDidNotMake(t *testing.T) {
	e := newFakeEnv(t)
	owned := filepath.Join(e.shared(), "claude-"+strconv.Itoa(os.Getuid()))
	if err := os.Mkdir(owned, 0o700); err != nil {
		t.Fatal(err)
	}
	if code, out := e.start(nil, "--self-test"); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if st, err := os.Stat(owned); err != nil || !st.IsDir() {
		t.Errorf("the empty shared folder of another session was removed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(e.shared(), "claude")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder that the probe made is still there: %v", err)
	}
}

func TestNoSelfTestSkipsTheSelfTestAndTheLastFlagWins(t *testing.T) {
	for _, args := range [][]string{{"--no-self-test"}, {"--self-test", "--no-self-test"}} {
		e := newFakeEnv(t)
		if code, out := e.start(nil, args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		if got := len(e.calls()); got != 1 {
			t.Errorf("%v: %d claude call(s), want only the run", args, got)
		}
	}
}

// make dry-run runs the self-test unless ARGS says not to. `make -n` prints
// the recipe and runs nothing.
func TestMakeDryRunRunsTheSelfTestUnlessToldNot(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not on PATH")
	}
	recipe := func(args ...string) string {
		out, err := exec.Command("make", append([]string{"-n", "-C", ".."}, append([]string{"dry-run"}, args...)...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("make -n: %v: %s", err, out)
		}
		return string(out)
	}
	if got := recipe(); !strings.Contains(got, "scripts/dry-run.sh --self-test") {
		t.Errorf("the recipe has no self-test: %s", got)
	}
	if got := recipe("ARGS=--no-self-test"); !strings.Contains(got, "--no-self-test") {
		t.Errorf("ARGS did not reach the script: %s", got)
	}
}
