# Dry Run 4 Fixes Implementation Plan

> **For agentic workers:** use superpowers:subagent-driven-development. Each task is one commit unless the task says otherwise. Tasks 1 to 4 run one after the other, because they share `internal/things`, `internal/finding` and `internal/agent`. Task 5 is in `scripts/` and `internal/dryrun` only and can run next to them.

**Goal:** fix the problems that the agent dry run of 2026-11-17 found.

**Source:** after the dry run of 2026-11-17 (`make dry-run`, one npm repo with one Today update) the owner said "fix all of them". The report is private (it names a repo of the owner's Mac) and stays out of the repo. Its problems, here with public package names only:

- P1: `flare_updates` gives the repo the effort "One command" and a `first_command` from plan step 1 (an `update` step of tier `list`). The plan has 2 steps with commands. The only Today finding (proxy-addr, critical, `notify`) is in plan step 2 (a `refresh` step). After the first command, npm still said "1 critical". Task 1.
- P2: the plan names "to" versions (vite 8.1.6, postcss 8.5.23), but `npm install 'x@y'` and `npm update 'a' 'b'` take the newest version in the range, here releases 1 to 6 days old. The repo has `cooldown: default-days: 14` in `.github/dependabot.yml`. Flare links the Dependabot page and says nothing of the cooldown. Task 2.
- P3: `flare_update` gives the action "Update vitest to 4.1.11" (`npm install 'vitest@4.1.11'`), while `flare_repo_plan` gives `npm install 'vitest@4.1.12'` (the lockstep lift of R645: vitest asks for exactly its own version of `@vitest/mocker`, and 4.1.11 of the mocker has two more flaws). An agent that follows the action list gets the weaker command. Task 2.
- P4: after the fix, `flare_status` went from 366 to 345 findings (21), while the done update had `finding_count` 19, and the actions from 34 to 23 (11) while the update had 12 actions. `flare_update` on the done ID gives `not_found`. `done_at` moved from the time of the first scan that saw the update done to the time of the next scan. Task 3.
- P5: the plan note says "Flare did not check vitest 4.1.12 for flaws of its own. If vitest 4.1.12 does not exist, use …", while the command installs 4.1.12. Flare has the records of vitest, so it can check the feed for 4.1.12. Task 2.
- P6: the plan gives `via` with one parent (`form-data` via `@types/supertest`; `qs` via `express`), while the lock file shows more (`supertest > superagent`, `express > body-parser`). Task 2.
- P7: every plan step has `"checks": []`, and the closing line says only "Then run your tests". The repo has `test` and `build` scripts in `package.json`. Task 2.
- P8: `flare_update` gives 12 actions for the repo: 11 per-package commands that repeat the 2 plan steps, each with the same "Commit the updated lock file" step. It is context cost, and the source of P3. Task 1.
- P9: three findings of vite have titles that start with "launch-editor:". launch-editor is not in the lock file: vite bundles it. Two of them are flaws on Windows only, `certain` on a Mac. Task 4.
- Harness: the run agent wrote four files to `$TMPDIR`, which the Claude Code sandbox sets to `/tmp/claude-501` and lets Bash write, outside the run folder. Task 5.

**Not in this plan:** a live scan, the app on the owner's Mac, the pipeline, Docker, `make install`. The 10 integration tests that failed with `listen EPERM` are the sandbox, which blocks a listening port; that is a limit of the run.

## Facts that the plan uses

- **P1.** `addCounts` (`internal/agent/tools.go`) takes `first_command` from the first step with a command, whatever its tier. The repo effort is set in `internal/things/things.go` (`EffortOneCommand`, around lines 845 to 881). The effort codes and their words are the owner's (board D, `effortLabels`); the app maps each code to short words in `app/Sources/FlareKit/Present/RowWords.swift` (`shortEffort`). Plan steps must keep their order: a refresh step can depend on the update step before it (R465, R645).
- **P3.** `liftLockstep` (`internal/things/plan.go`) raises the holder's target only in the plan. The action of the holder (`internal/finding`) keeps the own fix of the holder. The engine pass of R641 (`applyGoRequires`, `Target.NeededBy`) is the model of one target in every reader. The finding's own `fix_version` may stay 4.1.11; the action command must agree with the plan. The lifted version is not proven to exist, so the action keeps the fallback words of `LockstepNote`.
- **P5.** `match.ProvenAt` gives the records that affect one version with proof (R641). The lift can check the holder's records at the lifted version.
- **P2.** The engine sends no request to a registry, and "Commands are never data" (AGENTS.md landmines). A `--before=<date>` command failed in the run (`No matching version found for rolldown@~1.2.18 with a date before …`), and a date changes each day. So the cooldown is said in words only; a command change waits for the owner.
- **P4.** `things_done` rows are written with `INSERT` (`internal/edb/things.go`); find where the `done_at` of the output comes from before you change anything. A dry scan (`flare_scan`) computes the done list at now and writes nothing (R39, R70; the P8 fact of the plan of 2026-11-11), so a recording scan must be told apart from a dry one in the test.

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones this plan touches most: `doubt-means-not-sure.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`, `one-change-at-a-time.md`, `inventory-stays-on-the-mac.md`, `docs-in-simple-english.md`.
- Bug fixes start with a failing test that shows the bug.
- The engine output `schema` stays 4. Every change to the scan output JSON is additive: no field that the Swift app decodes changes its name or type, and no string value that the app switches on changes, except where a task says so and changes the app with it. A finding key and a thing ID do not change. Raise `cacheVersion` when stored matches or things change meaning.
- Tests build their own lock files and records. No text of the run folder (`~/.flare-dry-run/`) and no name or path of the owner's Mac goes into code, tests, rulings or commits. Public package names are fine.
- No test uses the network. Clocks are injected.
- Each ruling goes into `docs/superpowers/rulings.md` with its decision, reason and cost if wrong, with the numbers that the task gives. A ruling that changes a rule that the owner approved says so in those words, and gets an item in `docs/DECISIONS.md` section 4.
- Keep `AGENTS.md` true (the repo map rows of the packages you change) and run the three verification layers: `go vet ./... && go test -race ./...`, `(cd app && swift test)` when the app or its fixture changes, and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Do not commit. The controller reviews and commits.

## Task 1: the first command, the effort and the actions of a repo (P1, P8)

Rulings R715 to R717.

1. `first_command` of a repo in `flare_updates` names the step it comes from (`step`: its number in the plan, and `tier`), and the answer gives `urgent_step`: the first step that holds a package of the thing's highest tier, when it is not the step of `first_command`. Keep the plan order.
2. The effort of a repo whose plan has more than one command is not `one_command`. Use an existing effort code (prefer `update`, "Update, a few min"); do not add a code unless no existing one is true, and then add its words to the app's `shortEffort` with a test. This changes the effort rule of the things design, section 3.3: say so in the ruling and in `docs/DECISIONS.md` section 4.
3. `flare_update` of a repo with a plan gives the plan steps (the short form of `flare_repo_plan`: kind, tier, commands, the folder) in place of the per-package actions, and says how many actions it left out and that `flare_actions` with `update_id` gives them. The saved scan does not change: the app reads the actions itself.
4. Tests in `internal/agent` with a repo thing of two steps, the urgent finding in step 2.

## Task 2: the plan targets and words (P3, P5, P6, P7, P2)

Rulings R718 to R722.

1. P3: one target for a lifted holder. The action of the holder gives the lifted version and the `LockstepNote` fallback, the same as the plan step. Start with a failing test of a holder that pins a package to its own version, where the holder's own fix is lower than the held package's fix. Check `flare_actions`, `flare_update`, `flare_repo_plan` and the saved scan agree.
2. P5: before a lift, check the holder's records at the lifted version with `match.ProvenAt`. With no record that affects it, the note says that the feed has no flaw for that version, and that npm or pnpm stops with an error and changes nothing when the version does not exist. With a record, do not lift (or lift past it, as `MatchAll` does), and say so in the ruling.
3. P6: `via` names every parent that the lock file gives (npm requirers, pnpm snapshots), most direct first, at most 3, then "and N more". Check that the app decodes `via` as a string or list before you change its type; if the app reads it, keep `via` as it is and add `via_all`.
4. P7: a plan folder of an npm or pnpm project gets checks from its `package.json` `scripts`: `npm test` (or `pnpm test`) when `scripts.test` exists and is not npm's default "no test specified" script, and `npm run build` (or `pnpm run build`) when `scripts.build` exists. The command text is fixed; only the presence of the key comes from the file. Keep the "Commands are never data" landmine true and add these two commands to it.
5. P2: the note of every npm and pnpm update and refresh step says that the command takes the newest version in the range, which can be newer than the version the plan names. When the repo has a cooldown (`.github/dependabot.yml` `cooldown` `default-days`, or `semver-*-days` for npm; or `.npmrc` `before` or `min-release-age`), the note says the number of days and that the newest version can be younger than that. Read only these keys, with a size limit, and treat a file that does not parse as no cooldown. No command changes: the ruling says that a `--before` command waits for the owner (`docs/DECISIONS.md` section 4).

## Task 3: what a done update leaves behind (P4)

Rulings R723 to R725.

1. Find why `done_at` moves. A done row keeps the time of the first recording scan that saw the update leave. A dry scan still shows its own time (nothing is written), and the tool says that the time is not recorded yet.
2. `flare_update` on the ID of a done update gives the done row (`done_at`, `finding_count`, the name and place) in place of `not_found`.
3. `flare_scan` gives a short diff against the saved scan before it: for each update that left, its ID and finding count; and the counts of findings that left or came outside the updates (for example a hidden finding of the same repo, or an `image` finding). Counts and IDs only, no lists of keys.
4. Explain the 19 versus 21 in the test: a fix that also removes findings of tier `hidden` (which no update shows) must show in the "outside the updates" count.

## Task 4: bundled packages and flaws of another OS (P9)

Rulings R726 and R727.

1. A finding whose record title starts with `<name>:` where `<name>` is a valid npm name that is not the component, and that the lock file does not hold, gets a note "<component> holds <name> in its own files, so the lock file does not list it." Never change the title or the key.
2. A flaw that may be only on another OS gets a note and nothing else (controller decision, 2026-11-17). Look at the OSV records of the feed (`affected[].ecosystem_specific`, `database_specific`) for an OS field first; if one exists and says the flaw is not on macOS, say so in the ruling and stop: a change of confidence from such data waits for the owner. Else, when the summary names Windows (or Linux) and not macOS, the finding gets the note "The advisory names only Windows. Check whether the flaw affects macOS." The confidence, the tier and the alert do not change: a summary is written by a person, it is not evidence (`hide-only-on-evidence.md`), and a critical flaw that also hits macOS must not go quiet. Never for an image package (it runs Linux). The ruling says that this reads words, and adds an item to `docs/DECISIONS.md` section 4 that asks the owner whether such a flaw should go to `not_sure`.

## Task 5: the temporary folder of the dry run (harness)

Ruling R714.

1. The Claude Code sandbox sets `TMPDIR` for Bash to its own folder (`/tmp/claude-501` for this user) and lets Bash write there. Find, with the `claude-code-guide` agent or the Claude Code docs, how a settings file can set `TMPDIR` for the sandbox or deny writes to that folder. Prove which way works with a new probe of the self-test (`scripts/dry-run.sh --self-test`): a write to `"$TMPDIR/flare-probe"` must land inside the run folder or be refused. The probe and its check follow the five that exist.
2. Do not put the rule in `harness/dryrun/prompt.md`: the prompt names no past problem.
3. `scripts/dryrun_test.go` covers the new settings with the fake `claude`.
4. Update README section 3 ("A dry run of an agent") if what it says of the sandbox changes.
