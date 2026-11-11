# Dry Run Harness Implementation Plan

> **For agentic workers:** use superpowers:subagent-driven-development. Each task is one commit unless the task says otherwise.

**Goal:** a dry run of an agent that fixes the urgent findings with the Flare MCP tools, which the owner can start on demand with one command, and which never changes a real repo or the real engine database.

**Source:** the owner asked on 2026-11-11: "Based on all you know about this project and the previous dry runs, let's build a dry run harness (even if it's just prompt-based for now) that we can run on demand." Later the owner added: "Once you have everything built, do a dry run using a fresh subagent (never make any persistent changes, to the repos or to the app during a run, just capture information)." So after the build the controller runs one dry run with the harness: the run agent is a fresh `claude -p` session that sees only the sandbox MCP server, it changes only the copies, and `clean` removes the copies and the database copy after, keeping the report. The three dry runs so far (2026-11-08 twice, 2026-11-11) ran in the owner's real repos and the real engine database. After the third, the owner asked to clean up the repos and to revert the database, and the database could not be reverted fully (the first seen times were lost). The first two dry runs also tested an installed app that was older than the code, and the MCP server was not registered.

## Design

A run is a folder `~/Library/Application Support/flare-harness/dryrun/runs/<UTC time>/` (never in the repo; it names the owner's repos):

| Path | What |
|---|---|
| `data/` | The sandbox engine database: a copy of the real one, made with the SQLite backup, with every row of scan state removed and the settings of the run written. |
| `repos/` | Copies of the repos of the run, made with an APFS clone (`cp -c`), each at `repos/<name>`. |
| `bin/flare-engine` | The engine built from the checkout that starts the run, so the run tests the code under work and not the installed app. |
| `mcp.json` | The MCP config of the run agent: one server `flare`, `bin/flare-engine mcp --no-sync --data data`. |
| `prompt.md` | The prompt of the run agent, made from `harness/dryrun/prompt.md` with the paths of the run. |
| `baseline.json` | What `prepare` saw: the source repos with their HEAD and `git status`, the copies, what a copy could not reproduce, and the counts of the baseline scan. |
| `transcript.jsonl` | The stream of the run agent (`--output-format stream-json`). |
| `report.md`, `problems.json` | What the run agent writes: the report and the problems in a fixed form. |
| `summary.json` | What `finish` saw: the counts before and after, each update before and after, the done rows, the diff of each copy, and the proof of isolation. |

Commands (`cmd/flare-harness`, code in a new package `internal/dryrun`):

- `flare-harness dryrun prepare [--when today] [--repo PATH]… [--engine PATH]` makes a run folder and prints its path.
- `flare-harness dryrun finish RUN` makes the scan after and writes `summary.json`.
- `flare-harness dryrun clean RUN [--all]` removes `repos/` (and with `--all` the whole run).
- `scripts/dry-run.sh` (and `make dry-run`) builds the engine and the harness, runs `prepare`, starts the run agent with `claude -p`, then runs `finish`, and prints where the report is. Only the owner starts it.

The feed is frozen: the sandbox engine never syncs (`--no-sync`), so a run sends no request to the feed host, and two runs of one database copy see the same records.

## Facts that the plan uses

- `flare-engine mcp` takes `--data` (`cmd/flare-engine/agent.go`, `mcpCmd`), and `flare-engine scan` takes `--no-sync` and `--data`. `mcp` has no `--no-sync` yet.
- The MCP server refuses every tool while the agent access of its database is off (`internal/agent/mcp.go`, `decode`). `agent enable` and `folders set` need a typed `yes` in a terminal (`agent.Confirm`), so the harness writes the settings of its own copy through `internal/edb`, never through those commands.
- `flare_scan` of the MCP server is a dry scan (`NoNotifyState`): it records no thing and no done row. Only a recording scan (`flare-engine scan`) does.
- `internal/feedtrust/trust.json` has an empty `feed_url`, so `go build ./cmd/flare-engine` with no `-ldflags` has no feed address of the build. With `--no-sync` the engine needs none.
- `claude --help` (2026-11-11) has `-p`, `--mcp-config`, `--strict-mcp-config` ("Only use MCP servers from --mcp-config"), `--permission-mode` (`acceptEdits`, …), `--allowedTools`, `--disallowedTools`, `--add-dir`, `--output-format stream-json`, `--max-budget-usd` and `--no-session-persistence`.
- A linked worktree has a `.git` file with an absolute `gitdir:` path into the main repo, and the main repo has `.git/worktrees/<name>/gitdir` with the absolute path back. An APFS clone copies both paths as they are, so a git command in a copy can change the source repo until `git worktree repair` points them into the copy.

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs (most: `inventory-stays-on-the-mac.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `comments-explain-why.md`).
- Nothing in the harness writes the real engine database, a real repo or a file outside the run folder, except the run folder itself. Every write path is checked to be inside the run folder.
- No test uses the network, the real engine database, the real home folder or `claude`. Tests use a temporary "real" data folder, temporary git repos (one with a linked worktree) and a fake engine where an engine is needed.
- No private name in code, tests, the committed prompt, rulings or commits.
- Never run the app, the pipeline, Docker or `make install`. Start a full run of the run agent only as the review step says (the owner asked for one).
- Verification: `go vet ./... && go test -race ./...`, `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Implementers do not edit `AGENTS.md`, `docs/DECISIONS.md`, `docs/superpowers/rulings.md`, `docs/QA.md`, `README.md` or `TODO.md`, and do not commit. Rulings start at R623.

## Task 1: `flare-engine mcp --no-sync`. Packages `cmd/flare-engine`, `internal/agent`.

`mcp` takes `--no-sync`, as `scan` does: `flare_scan` then scans with the feed data already stored and sends no request. Without the flag nothing changes. Check that a scan with `NoSync` needs no feed address (no `--feed`, no build URL) and works on a database that has a stored feed. Test: the MCP scan with the option set makes no request to a test feed server that fails the test on any request.

## Task 2: `internal/dryrun` and `flare-harness dryrun`. Packages `internal/dryrun` (new), `cmd/flare-harness`.

1. **The run folder.** `prepare` makes `<root>/runs/<UTC time>/` and refuses a folder that exists, so the settings write below can only reach a database that `prepare` made. It refuses a run root that is inside a chosen code folder of the real settings (else the installed app scans the copies into the real database), or that is the real data folder or inside it. The root is `~/Library/Application Support/flare-harness/dryrun`, and a test can give another.
2. **The database.** Read the real database read-only and copy it with the SQLite backup (or `VACUUM INTO`) into `data/engine.db`. In the copy, remove every row of scan state and keep the feed state. Put the split of the tables in one list in `internal/dryrun` (or a small exported function of `internal/edb`), and add a test that fails when `edb` has a table that the list does not name, so a new table cannot leak old state. Then write the settings of the copy: agent access on, and the code folders `[<run>/repos]`.
3. **The repos.** By default, the repos of the repo things of the real saved scan (`last_output`, read-only) whose time word is in `--when` (default `today`); with `--repo`, those paths. Copy each with `cp -cR` to `repos/<name>` (a second repo with the same base name gets a suffix). In each copy:
   - run `git worktree repair` for each linked worktree inside the copy, then check that every `.git` file and `gitdir` pointer, and every absolute symbolic link, resolves inside the run folder. Remove a folder that fails and record it in `baseline.json` ("not reproduced");
   - set a push URL that cannot work on every remote (for example `git config remote.<name>.pushurl no-push://dry-run`), so a push fails;
   - record what the copy cannot reproduce: a repo above the home folder, a linked worktree outside the repo folder.
   Record the source repos: path, HEAD, and `git status --porcelain=v1` output.
4. **The baseline.** Run `<engine> scan --no-sync --data <run>/data` (a recording scan, so the done rows of the run can be judged). Record its counts (things by time word, findings) and, for each copy, the finding count next to the count of the same repo in the real saved scan. A difference is a warning in `baseline.json` and in the output, not a stop: the real saved scan can come from an older engine.
5. **The run files.** Write `mcp.json` (only the sandbox server, absolute paths) and `prompt.md` from `harness/dryrun/prompt.md`, with the placeholders `{{RUN}}`, `{{REPOS}}` and `{{REPORT}}` replaced.
6. **`finish RUN`.** Run the recording scan after (`--no-sync`). Write `summary.json`: the counts before and after; each update of the baseline with its time word before and after, or `done` or `gone`; the done rows; `git diff --stat` of each copy; and the isolation proof: the `git status` and HEAD of each source repo equal the baseline, and a read-only query of the real database finds no path of the run folder. Exit non-zero when the proof fails, and say what failed.
7. **`clean RUN [--all]`.** Remove `repos/`, or with `--all` the run folder. Refuse a path that is not a run folder under the root.

Tests (with temporary folders, temporary git repos and a fake engine binary written by the test): the run folder rules (exists, inside a chosen folder, inside the data folder); the table list test; the scan state is gone and the feed state stays in the copy; the settings of the copy; the source database is not changed (compare its bytes or its rows before and after); a linked worktree inside a repo is repaired, and a git command in the copy does not change the source; a link out of the run folder is removed and recorded; the push URL; the repo pick by time word; the isolation proof fails when a source repo changed; `clean` refuses a path outside the root. Break each new test once.

## Task 3: the run script and the prompt. Files `scripts/dry-run.sh`, `harness/dryrun/prompt.md`, `Makefile`.

1. `scripts/dry-run.sh [prepare options]`: build the engine of the checkout and `flare-harness`, run `prepare` with `--engine` set to that engine copied into the run (`bin/flare-engine`), then start the run agent in `<run>/repos`:
   `claude -p "$(cat <run>/prompt.md)" --settings <run>/settings.json --mcp-config <run>/mcp.json --strict-mcp-config --permission-mode acceptEdits --allowedTools 'mcp__flare__*' Bash Read Edit Write Glob Grep --disallowedTools 'Bash(git push:*)' --output-format stream-json --verbose --no-session-persistence > <run>/transcript.jsonl`, run in `<run>`, with `--max-budget-usd` when `FLARE_DRY_RUN_BUDGET` is set. Check each flag against `claude --help` of this Mac before you write it. Then `finish`, and print the paths of `report.md`, `problems.json` and `summary.json`. With `--prepare-only` it stops after `prepare` and prints the command that starts the agent, so the owner can run the agent by hand.
   **The sandbox (the owner asked for a hard limit: the run agent cannot write outside the run).** `prepare` also writes `<run>/settings.json`, and the script passes it with `--settings` and starts `claude` with the run folder as its working folder, with no `--add-dir`:
   - `sandbox`: `enabled` true, `failIfUnavailable` true, `allowUnsandboxedCommands` false (no escape hatch), `autoAllowBashIfSandboxed` true, no `excludedCommands`, and `network.allowedDomains` the package registries only (`registry.npmjs.org`, `proxy.golang.org`, `sum.golang.org`, `pypi.org`, `files.pythonhosted.org`, `github.com`, `codeload.github.com`, `objects.githubusercontent.com`) with `network.strictAllowlist` true. A sandboxed Bash command writes only in the working folder and `$TMPDIR` (https://code.claude.com/docs/en/sandboxing.md).
   - `permissions.blockWritesOutsideWorkingDirectories` true: Edit and Write refuse a path outside the working folder in every mode (Claude Code 2.1.314 or later; this Mac has 2.1.322).
   - `env`: the package caches in the run folder (`npm_config_cache`, `npm_config_store_dir` and `PNPM_STORE_DIR`, `GOMODCACHE`, `GOCACHE`, `GOPATH`, `PIP_CACHE_DIR`, `UV_CACHE_DIR` under `<run>/cache/`), so an install needs no write to the home folder. The caches start empty, which costs download time and changes nothing else.
   - The MCP server is not in the sandbox (the docs say a local MCP server runs with full access). It is the engine of the checkout and writes only to `<run>/data`.
   - `--self-test` runs three short `claude -p` calls with the same settings before the run and stops when one passes: `touch` of a file in the home folder, `curl -sI https://example.com`, and an Edit of a file outside the run folder. Each must be refused. The controller runs it once in the review.
   The run agent works as in a normal session otherwise: the user's own `~/.claude` settings and CLAUDE.md load as usual, only the MCP servers are limited to the sandbox one.
2. `make dry-run` runs the script. `make help` lists it.
3. `harness/dryrun/prompt.md` (the controller writes it): the task, the safety rules and the report format, and nothing about known problems, so the run agent is not primed.

## Task 4: docs (controller)

Rulings from R623; the `AGENTS.md` rows (`cmd/flare-harness/`, `harness/`, the new `internal/dryrun/`, `scripts/dry-run.sh`, `Makefile`, `cmd/flare-engine` for `mcp --no-sync`) and a landmine line ("only the owner starts `make dry-run`"); `README.md` (a short section on how to run a dry run); `docs/QA.md` (the owner's first run); `docs/DECISIONS.md`; `TODO.md`.

## Review

A fresh review of the whole change against `AGENTS.md` and `docs/conventions/` before the last commit. Then the controller does one real `prepare` on this Mac with a single repo, reads `flare_status` and `flare_updates` from the sandbox MCP server, runs `finish` and `clean --all`, and checks the isolation proof. Then, at the owner's request, the controller runs one full dry run with `scripts/dry-run.sh`, reads the report, and runs `clean` (the report, `problems.json`, `summary.json` and `baseline.json` stay in the run folder; the copies and the database copy go).
