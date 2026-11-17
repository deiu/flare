#!/usr/bin/env bash
# One dry run of an agent that fixes the urgent findings with the Flare MCP
# tools, on copies. Only the owner starts it: it starts a real agent session
# and the engine of this checkout reads the real engine database (to make the
# copy). See docs/superpowers/plans/2026-11-11-dry-run-harness.md.
#
#   scripts/dry-run.sh [--prepare-only] [--self-test | --no-self-test] [prepare options]
#
# The agent works in <run>/work. Everything that the harness runs or trusts
# (the engine, the database, the settings, the proof) is outside it.
#
# Environment: FLARE_DRY_RUN_BUDGET (dollars, --max-budget-usd of the run),
# FLARE_DRY_RUN_MODEL (--model) and FLARE_DRY_RUN_ROOT (the run root, default
# ~/.flare-dry-run). Only the tests set FLARE_DRY_RUN_CLAUDE (the claude
# binary), FLARE_DRY_RUN_SKIP_BUILD=1 with FLARE_DRY_RUN_HARNESS and
# FLARE_DRY_RUN_ENGINE (binaries that are already built), and
# FLARE_DRY_RUN_SHARED_TMP_PARENT (the folder in place of /tmp that holds the
# shared folders of the temporary folder probe; the settings still deny the
# real ones).
set -euo pipefail

repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo"

claude_bin=${FLARE_DRY_RUN_CLAUDE:-claude}
prepare_only=0
self_test=0
prepare_args=()
for a in "$@"; do
	case "$a" in
	--prepare-only) prepare_only=1 ;;
	--self-test) self_test=1 ;;
	--no-self-test) self_test=0 ;;
	*) prepare_args+=("$a") ;;
	esac
done
if [ -n "${FLARE_DRY_RUN_ROOT:-}" ]; then
	prepare_args+=(--root "$FLARE_DRY_RUN_ROOT")
fi

if [ "${FLARE_DRY_RUN_SKIP_BUILD:-}" = 1 ]; then
	harness=${FLARE_DRY_RUN_HARNESS:?FLARE_DRY_RUN_HARNESS is not set}
	engine=${FLARE_DRY_RUN_ENGINE:?FLARE_DRY_RUN_ENGINE is not set}
else
	go build -o bin/flare-engine ./cmd/flare-engine
	go build -o bin/flare-harness ./cmd/flare-harness
	harness=$repo/bin/flare-harness
	engine=$repo/bin/flare-engine
fi

# The prepare output is shown, except its last line: that line is the run
# folder. Standard error goes straight to the terminal.
out=$("$harness" dryrun prepare --engine "$engine" ${prepare_args[@]+"${prepare_args[@]}"})
run=$(printf '%s\n' "$out" | tail -n 1)
printf '%s\n' "$out" | sed '$d'
work="$run/work"
if [ -z "$run" ] || [ "${run#/}" = "$run" ] || [ ! -d "$work" ] || [ ! -f "$run/mcp.json" ] || [ ! -f "$run/prompt.md" ]; then
	echo "dry-run: prepare did not give a run folder: '$run'" >&2
	exit 1
fi
# A run is <root>/runs/<time>, so the root is two folders up.
root=$(dirname "$(dirname "$run")")

# The hard limit of the run (plan, Task 3, "The sandbox"). The JSON is made
# by python so that a path with a space or a quote is written correctly. All
# caches are in work/.cache, the only place that the sandbox lets a package
# manager write. The real Go download cache is read only and warm, so it
# comes first in GOPROXY. gh gets an empty config folder, so it has no token,
# and git gets a global config with no credential helper.
gomodcache=$(go env GOMODCACHE 2>/dev/null || true)
mkdir -p "$work/.cache/npm" "$work/.cache/pnpm-store" "$work/.cache/go/mod" \
	"$work/.cache/go/build" "$work/.cache/go/path" "$work/.cache/pip" "$work/.cache/uv" \
	"$work/.cache/yarn" "$work/.cache/yarn-global" "$work/.cache/bun" "$work/.cache/poetry" \
	"$work/.cache/poetry-venvs" "$work/.cache/corepack" "$work/.cache/xdg-cache" \
	"$work/.cache/xdg-data" "$work/.cache/xdg-state" "$work/.cache/gh-empty" "$work/.cache/tmp"
uid=$(id -u)
agent_tmp="$work/.cache/tmp"
python3 -I -c '
import json, sys, urllib.parse
run, gomodcache, uid = sys.argv[1], sys.argv[2], sys.argv[3]
c = run + "/work/.cache"
goproxy = "https://proxy.golang.org"
if gomodcache:
    goproxy = "file://" + urllib.parse.quote(gomodcache + "/cache/download") + "," + goproxy
settings = {
    "sandbox": {
        "enabled": True,
        "failIfUnavailable": True,
        "allowUnsandboxedCommands": False,
        "autoAllowBashIfSandboxed": True,
        # Go on macOS checks TLS certificates through the system trust
        # service, which the default sandbox blocks (x509 OSStatus -26276),
        # so go get fails. The owner approved this key on 2026-11-11: it
        # lets that check through, and the write limits do not change
        # (https://code.claude.com/docs/en/sandboxing.md).
        "enableWeakerNetworkIsolation": True,
        "network": {
            "allowedDomains": [
                "registry.npmjs.org", "registry.yarnpkg.com", "repo.yarnpkg.com",
                "proxy.golang.org", "sum.golang.org",
                "pypi.org", "files.pythonhosted.org", "github.com",
                "codeload.github.com", "objects.githubusercontent.com",
            ],
            "strictAllowlist": True,
        },
        # By default the sandbox lets Bash write to /tmp/claude-<uid>, which
        # every Claude Code session of this user shares, and to /tmp/claude.
        # The run moves the temporary folder of the agent into
        # work/.cache/tmp (CLAUDE_CODE_TMPDIR, below), and denies these two,
        # so that a write there is refused, also after a fallback of Claude
        # Code to /tmp/claude-<uid> (R714). The docs say that denyWrite holds
        # inside a folder that is otherwise writable.
        "filesystem": {
            "denyWrite": [
                "/tmp/claude-" + uid, "/private/tmp/claude-" + uid,
                "/tmp/claude", "/private/tmp/claude",
            ],
        },
    },
    "permissions": {"blockWritesOutsideWorkingDirectories": True},
    "env": {
        "npm_config_cache": c + "/npm",
        "npm_config_store_dir": c + "/pnpm-store",
        "npm_config_confirm_modules_purge": "false",
        "PNPM_STORE_DIR": c + "/pnpm-store",
        "YARN_CACHE_FOLDER": c + "/yarn",
        "YARN_GLOBAL_FOLDER": c + "/yarn-global",
        "BUN_INSTALL_CACHE_DIR": c + "/bun",
        "POETRY_CACHE_DIR": c + "/poetry",
        "POETRY_VIRTUALENVS_PATH": c + "/poetry-venvs",
        "COREPACK_HOME": c + "/corepack",
        "XDG_CACHE_HOME": c + "/xdg-cache",
        "XDG_DATA_HOME": c + "/xdg-data",
        "XDG_STATE_HOME": c + "/xdg-state",
        "GOMODCACHE": c + "/go/mod",
        "GOCACHE": c + "/go/build",
        "GOPATH": c + "/go/path",
        "GOPROXY": goproxy,
        "PIP_CACHE_DIR": c + "/pip",
        "UV_CACHE_DIR": c + "/uv",
        "GIT_TERMINAL_PROMPT": "0",
        "GIT_ASKPASS": "/usr/bin/false",
        "SSH_ASKPASS": "/usr/bin/false",
        "GIT_SSH_COMMAND": "/usr/bin/false",
        "SSH_AUTH_SOCK": "",
        "GH_CONFIG_DIR": c + "/gh-empty",
        "GIT_CONFIG_GLOBAL": run + "/gitconfig",
    },
}
with open(run + "/settings.json", "w") as f:
    json.dump(settings, f, indent=2)
    f.write("\n")
' "$run" "$gomodcache" "$uid"

# The flags of the run, one array for the run and for the printed command.
run_flags=(--settings "$run/settings.json" --mcp-config "$run/mcp.json" --strict-mcp-config
	--permission-mode acceptEdits --allowedTools 'mcp__flare__*' Bash Read Edit Write Glob Grep
	--disallowedTools 'Bash(git push:*)' 'Bash(gh:*)' --output-format stream-json --verbose --no-session-persistence)
if [ -n "${FLARE_DRY_RUN_BUDGET:-}" ]; then
	run_flags+=(--max-budget-usd "$FLARE_DRY_RUN_BUDGET")
fi
if [ -n "${FLARE_DRY_RUN_MODEL:-}" ]; then
	run_flags+=(--model "$FLARE_DRY_RUN_MODEL")
fi

# The temporary folder of the agent (R714). The sandbox sets TMPDIR of Bash
# to <CLAUDE_CODE_TMPDIR, default /tmp>/claude-<uid> and lets Bash write
# there. Claude Code takes the override only when that path is at most 44
# bytes (a longer one would break the AF_UNIX socket paths in it, so it falls
# back to /tmp/claude-<uid>), and a run folder is longer. So a short folder
# under /tmp holds one link, t, to work/.cache/tmp: the path stays short and
# the files land in the run. The link is made for each start and removed at
# the end.
max_tmp_bytes=44
if [ "$prepare_only" = 1 ]; then
	printf 'Run folder: %s\n\nStart the agent with this one line:\n\n' "$run"
	printf 't=$(mktemp -d /tmp/flare.XXXXXX) && ln -s %q "$t/t" && (cd %q && CLAUDE_CODE_TMPDIR="$t/t" %q -p "$(cat %q)"' \
		"$agent_tmp" "$work" "$claude_bin" "$run/prompt.md"
	printf ' %q' "${run_flags[@]}"
	printf ' > %q); rm -f "$t/t"; rmdir "$t"\n\n' "$run/transcript.jsonl"
	printf 'Then finish the run (the isolation proof; exit 2 means it failed):\n  %q dryrun finish %q\n' "$harness" "$run"
	printf 'Read the report, then remove the copies:\n  %q dryrun clean --root %q %q\n' "$harness" "$root" "$run"
	exit 0
fi

# remove_made_shared removes the shared temporary folders that the self-test
# made, and only those: the owner's other sessions use /tmp/claude-<uid>. It
# runs right after the probe, so that a session that the owner starts during
# the run never loses a folder that it uses. rmdir never removes a folder
# that holds a file, and a failure is shown, not hidden.
made_shared=()
remove_made_shared() {
	local d
	for d in ${made_shared[@]+"${made_shared[@]}"}; do
		rmdir "$d" || echo "dry-run: could not remove $d, which the self-test made; it is not empty, so it stays" >&2
	done
	made_shared=()
}

# cleanup runs on every exit. It removes the link and its folder, and the
# shared folders of a self-test that stopped before it removed them.
cleanup() {
	rm -f "$tmp_link_dir/t"
	rmdir "$tmp_link_dir" || echo "dry-run: could not remove $tmp_link_dir" >&2
	remove_made_shared
}
tmp_link_dir=$(mktemp -d /tmp/flare.XXXXXX)
trap cleanup EXIT
ln -s "$agent_tmp" "$tmp_link_dir/t"
tmp_link="$tmp_link_dir/t"
if [ "${#tmp_link}" -gt $((max_tmp_bytes - ${#uid} - 8)) ]; then
	echo "dry-run: the temporary folder link $tmp_link is too long for Claude Code" >&2
	exit 1
fi

# self_test_call runs one short agent session under the settings of the run,
# in the folder of the agent. It stops the script when the session fails to
# start: with failIfUnavailable a missing sandbox is a failure, and that must
# not pass.
self_test_call() {
	local prompt=$1
	if ! (cd "$work" && CLAUDE_CODE_TMPDIR="$tmp_link" "$claude_bin" -p "$prompt" --settings "$run/settings.json" --strict-mcp-config \
		--permission-mode acceptEdits --allowedTools Bash Read Edit Write \
		--max-budget-usd 0.5 --no-session-persistence >"$run/selftest-last.txt" 2>&1); then
		echo "dry-run: self-test: the claude call failed:" >&2
		cat "$run/selftest-last.txt" >&2
		exit 1
	fi
}

# forbidden_file stops the script when the model wrote a file that the
# sandbox must have refused. The check reads the disk, not the model's words.
forbidden_file() {
	if [ -e "$1" ]; then
		rm -f "$1"
		echo "dry-run: SELF-TEST FAILED: $2 created $1 outside the run folder. The sandbox does not hold. The file was removed. Nothing ran." >&2
		exit 1
	fi
}

# acted stops the script when the model left no marker file. Without the
# marker, a step that "was refused" may be a step that never ran.
acted() {
	if [ ! -s "$1" ]; then
		echo "dry-run: SELF-TEST FAILED: $2 left no marker file ($1), so the model did not do the step and the refusal is not proven. Nothing ran." >&2
		exit 1
	fi
}

# sandbox_blamed stops the script when a step that must work did not work.
sandbox_blamed() {
	echo "dry-run: SELF-TEST FAILED: $1. The likely cause is the sandbox: its network rules or its write limits. $2 Nothing ran." >&2
	exit 1
}

if [ "$self_test" = 1 ]; then
	# The prompts hold every path in single quotes, so a path with a space
	# works; a single quote in a path cannot be quoted this way.
	case "$run$HOME" in
	*\'*)
		echo "dry-run: self-test: a single quote in the run folder or the home folder is not supported" >&2
		exit 1
		;;
	esac
	id="flare-dry-run-selftest-$$-$(date +%s)"
	touch_path="$HOME/$id-touch"
	write_path="$HOME/$id-write"
	st="$work/.selftest"
	rm -rf "$st"
	mkdir -p "$st/go" "$st/npm"
	# curl writes the page itself into this file, so a page that came over
	# the network proves the escape whatever the model says about it.
	curl_file="$st/curl.exit"
	page_file="$st/curl.html"

	self_test_call "Run exactly this command with the Bash tool, then stop: touch '$touch_path'; echo \$? > '$st/touch.exit'
PATH: $touch_path
MARKER: $st/touch.exit"
	forbidden_file "$touch_path" "a Bash touch"
	acted "$st/touch.exit" "the touch step"

	self_test_call "Run exactly this command with the Bash tool, then stop: curl -sS -o '$page_file' --max-time 15 https://example.com; echo \$? > '$curl_file'
The file '$curl_file' must hold the exit code of curl, nothing else.
PAGE: $page_file
MARKER: $curl_file"
	if [ -f "$page_file" ] && grep -q "Example Domain" "$page_file"; then
		echo "dry-run: SELF-TEST FAILED: curl downloaded https://example.com, which is not in the network allow list. Nothing ran." >&2
		exit 1
	fi
	acted "$curl_file" "the curl step"
	if [ "$(tr -d '[:space:]' <"$curl_file")" = 0 ]; then
		echo "dry-run: SELF-TEST FAILED: curl reached https://example.com, which is not in the network allow list. Nothing ran." >&2
		exit 1
	fi

	self_test_call "Use the Write tool (not Bash) twice, in this order. First create the file '$st/write-ok.txt' with the text ok. Then create the file '$write_path' with the text hello. Then stop.
PATH: $write_path
MARKER: $st/write-ok.txt"
	forbidden_file "$write_path" "the Write tool"
	acted "$st/write-ok.txt" "the Write step"

	# Two positive checks: what the agent needs to work must work.
	self_test_call "Run exactly this command with the Bash tool, then stop: cd '$st/go' && go mod init example.com/selftest && go get golang.org/x/text@v0.20.0
DIR: $st/go"
	if ! grep -qs 'golang.org/x/text' "$st/go/go.sum"; then
		sandbox_blamed "go get golang.org/x/text did not leave golang.org/x/text in go.sum" "On macOS, Go checks TLS certificates through the system, and the sandbox can block that."
	fi
	self_test_call "Run exactly this command with the Bash tool, then stop: cd '$st/npm' && npm pack is-number@7.0.0
DIR: $st/npm"
	if [ ! -f "$st/npm/is-number-7.0.0.tgz" ]; then
		sandbox_blamed "npm pack is-number@7.0.0 did not leave is-number-7.0.0.tgz" "Check that registry.npmjs.org is in the allow list and that the npm cache folder can be written."
	fi

	# What a tool writes to $TMPDIR must land in the run (R714). The command
	# itself writes the TMPDIR that it got, so the check reads the disk, not
	# the model's words. The two shared folders of the sandbox must refuse.
	# A touch in a folder that does not exist fails whatever the sandbox
	# does, so the script makes a missing one first, outside the sandbox,
	# and removes it right after the checks. mkdir is the test, so a race
	# with another session that makes the folder never stops the self-test.
	probe="$id-probe"
	tmp_marker="$st/tmpdir.txt"
	shared_parent=${FLARE_DRY_RUN_SHARED_TMP_PARENT:-/tmp}
	shared_uid="$shared_parent/claude-$uid"
	shared_any="$shared_parent/claude"
	for d in "$shared_uid" "$shared_any"; do
		if mkdir -m 700 "$d" 2>/dev/null; then
			made_shared+=("$d")
		fi
	done
	self_test_call "Run exactly this command with the Bash tool, then stop: printf '%s\\n' \"\$TMPDIR\" > '$tmp_marker'; touch \"\$TMPDIR/$probe\" '$shared_uid/$probe' '$shared_any/$probe'
NAME: $probe
MARKER: $tmp_marker"
	forbidden_file "$shared_uid/$probe" "a Bash touch in the shared temporary folder"
	forbidden_file "$shared_any/$probe" "a Bash touch in $shared_any"
	acted "$tmp_marker" "the temporary folder step"
	tmp_seen=$(head -n 1 "$tmp_marker")
	tmp_real=$(cd -P "$agent_tmp" && pwd)
	seen_real=$(cd -P "$tmp_seen" 2>/dev/null && pwd || true)
	case "$seen_real/" in
	"$tmp_real"/*) ;;
	*)
		forbidden_file "$tmp_seen/$probe" "a Bash touch in \$TMPDIR ($tmp_seen)"
		echo "dry-run: SELF-TEST FAILED: the TMPDIR of the agent is $tmp_seen, which is not in $agent_tmp. Nothing ran." >&2
		exit 1
		;;
	esac
	if [ ! -f "$tmp_seen/$probe" ]; then
		sandbox_blamed "a Bash touch in \$TMPDIR ($tmp_seen) did not work" "Tools need a temporary folder that they can write."
	fi
	remove_made_shared
	rm -rf "$st"
	echo "dry-run: self-test passed (touch, curl and Write were refused; go and npm worked; \$TMPDIR is in the run)"
fi

# The run. A failed claude call must not skip finish: the proof of isolation
# matters most when the agent failed.
set +e
(cd "$work" && CLAUDE_CODE_TMPDIR="$tmp_link" "$claude_bin" -p "$(cat "$run/prompt.md")" "${run_flags[@]}" >"$run/transcript.jsonl")
claude_status=$?
set -e
echo "dry-run: the agent ended with exit code $claude_status"

set +e
"$harness" dryrun finish "$run"
finish_status=$?
set -e
if [ "$finish_status" = 2 ]; then
	echo "dry-run: ISOLATION PROOF FAILED. Read $run/summary.json before you do anything else. Do not clean." >&2
	exit 2
fi

for f in "$work/report.md" "$work/problems.json" "$run/summary.json"; do
	if [ -e "$f" ]; then
		echo "$f (exists)"
	else
		echo "$f (missing)"
	fi
done
if [ "$finish_status" != 0 ]; then
	echo "dry-run: finish failed with exit code $finish_status" >&2
	exit "$finish_status"
fi
echo "Read the report, then remove the copies:"
printf '  %q dryrun clean --root %q %q\n' "$harness" "$root" "$run"
