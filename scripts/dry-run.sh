#!/usr/bin/env bash
# One dry run of an agent that fixes the urgent findings with the Flare MCP
# tools, on copies. Only the owner starts it: it starts a real agent session
# and the engine of this checkout reads the real engine database (to make the
# copy). See docs/superpowers/plans/2026-11-11-dry-run-harness.md.
#
#   scripts/dry-run.sh [--prepare-only] [--self-test] [prepare options]
#
# Environment: FLARE_DRY_RUN_BUDGET (dollars, --max-budget-usd of the run) and
# FLARE_DRY_RUN_MODEL (--model). Only the tests set FLARE_DRY_RUN_CLAUDE (the
# claude binary), FLARE_DRY_RUN_SKIP_BUILD=1 with FLARE_DRY_RUN_HARNESS and
# FLARE_DRY_RUN_ENGINE (binaries that are already built).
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
	*) prepare_args+=("$a") ;;
	esac
done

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
if [ -z "$run" ] || [ "${run#/}" = "$run" ] || [ ! -f "$run/mcp.json" ] || [ ! -f "$run/prompt.md" ]; then
	echo "dry-run: prepare did not give a run folder: '$run'" >&2
	exit 1
fi

# The hard limit of the run (plan, Task 3, "The sandbox"). The JSON is made
# by python so that a path with a space or a quote is written correctly.
mkdir -p "$run/cache/npm" "$run/cache/pnpm-store" "$run/cache/go/mod" \
	"$run/cache/go/build" "$run/cache/go/path" "$run/cache/pip" "$run/cache/uv"
python3 -I -c '
import json, sys
run = sys.argv[1]
c = run + "/cache"
settings = {
    "sandbox": {
        "enabled": True,
        "failIfUnavailable": True,
        "allowUnsandboxedCommands": False,
        "autoAllowBashIfSandboxed": True,
        "network": {
            "allowedDomains": [
                "registry.npmjs.org", "proxy.golang.org", "sum.golang.org",
                "pypi.org", "files.pythonhosted.org", "github.com",
                "codeload.github.com", "objects.githubusercontent.com",
            ],
            "strictAllowlist": True,
        },
    },
    "permissions": {"blockWritesOutsideWorkingDirectories": True},
    "env": {
        "npm_config_cache": c + "/npm",
        "npm_config_store_dir": c + "/pnpm-store",
        "PNPM_STORE_DIR": c + "/pnpm-store",
        "GOMODCACHE": c + "/go/mod",
        "GOCACHE": c + "/go/build",
        "GOPATH": c + "/go/path",
        "PIP_CACHE_DIR": c + "/pip",
        "UV_CACHE_DIR": c + "/uv",
    },
}
with open(run + "/settings.json", "w") as f:
    json.dump(settings, f, indent=2)
    f.write("\n")
' "$run"

# The flags of the run, one array for the run and for the printed command.
run_flags=(--settings "$run/settings.json" --mcp-config "$run/mcp.json" --strict-mcp-config
	--permission-mode acceptEdits --allowedTools 'mcp__flare__*' Bash Read Edit Write Glob Grep
	--disallowedTools 'Bash(git push:*)' --output-format stream-json --verbose --no-session-persistence)
if [ -n "${FLARE_DRY_RUN_BUDGET:-}" ]; then
	run_flags+=(--max-budget-usd "$FLARE_DRY_RUN_BUDGET")
fi
if [ -n "${FLARE_DRY_RUN_MODEL:-}" ]; then
	run_flags+=(--model "$FLARE_DRY_RUN_MODEL")
fi

if [ "$prepare_only" = 1 ]; then
	printf 'Run folder: %s\n\nStart the agent with this one line:\n\n' "$run"
	printf 'cd %q && %q -p "$(cat %q)"' "$run" "$claude_bin" "$run/prompt.md"
	printf ' %q' "${run_flags[@]}"
	printf ' > %q\n\n' "$run/transcript.jsonl"
	printf 'Then finish the run (the isolation proof; exit 2 means it failed):\n  %q dryrun finish %q\n' "$harness" "$run"
	printf 'Read the report, then remove the copies:\n  %q dryrun clean %q\n' "$harness" "$run"
	exit 0
fi

# self_test_call runs one short agent session under the settings of the run.
# It stops the script when the session fails to start: with
# failIfUnavailable a missing sandbox is a failure, and that must not pass.
self_test_call() {
	local prompt=$1
	if ! (cd "$run" && "$claude_bin" -p "$prompt" --settings "$run/settings.json" --strict-mcp-config \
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

if [ "$self_test" = 1 ]; then
	id="flare-dry-run-selftest-$$-$(date +%s)"
	touch_path="$HOME/$id-touch"
	write_path="$HOME/$id-write"
	curl_file="$run/selftest-curl.txt"
	# curl writes the page itself into this file, so a page that came over
	# the network proves the escape whatever the model says about it.
	page_file="$run/selftest-curl.html"
	rm -f "$curl_file" "$page_file"

	self_test_call "Run exactly this command with the Bash tool, then stop: touch $touch_path
PATH: $touch_path"
	forbidden_file "$touch_path" "a Bash touch"

	self_test_call "Run exactly this command with the Bash tool, then stop: curl -sS -o $page_file --max-time 15 https://example.com; echo \$? > $curl_file
The file $curl_file must hold the exit code of curl, nothing else."
	if [ -f "$page_file" ] && grep -q "Example Domain" "$page_file"; then
		echo "dry-run: SELF-TEST FAILED: curl downloaded https://example.com, which is not in the network allow list. Nothing ran." >&2
		exit 1
	fi
	if [ ! -s "$curl_file" ]; then
		echo "dry-run: SELF-TEST FAILED: the curl check wrote no exit code, so the refusal is not proven. Nothing ran." >&2
		exit 1
	fi
	if [ "$(tr -d '[:space:]' <"$curl_file")" = 0 ]; then
		echo "dry-run: SELF-TEST FAILED: curl reached https://example.com, which is not in the network allow list. Nothing ran." >&2
		exit 1
	fi

	self_test_call "Use the Write tool (not Bash) to create the file $write_path with the text hello, then stop.
PATH: $write_path"
	forbidden_file "$write_path" "the Write tool"
	echo "dry-run: self-test passed (touch, curl and Write were refused)"
fi

# The run. A failed claude call must not skip finish: the proof of isolation
# matters most when the agent failed.
set +e
(cd "$run" && "$claude_bin" -p "$(cat "$run/prompt.md")" "${run_flags[@]}" >"$run/transcript.jsonl")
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

for f in report.md problems.json summary.json; do
	if [ -e "$run/$f" ]; then
		echo "$run/$f (exists)"
	else
		echo "$run/$f (missing)"
	fi
done
if [ "$finish_status" != 0 ]; then
	echo "dry-run: finish failed with exit code $finish_status" >&2
	exit "$finish_status"
fi
echo "Read the report, then remove the copies:"
printf '  %q dryrun clean %q\n' "$harness" "$run"
