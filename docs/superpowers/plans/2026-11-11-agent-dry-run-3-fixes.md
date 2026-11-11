# Agent Dry Run 3 Fixes Implementation Plan

> **For agentic workers:** use superpowers:subagent-driven-development. Each task is one commit unless the task says otherwise.

**Goal:** fix the problems that the third agent dry run of 2026-11-11 found.

**Source:** after the third dry run the owner said "Let's fix/improve Flare based on your feedback". The report is private (it names repos of the owner's Mac) and stays out of the repo. Its twelve problems, here with public package names only:

- P1: in a repo with fast-xml-parser 4.5.3, `flare_actions` gives "Update fast-xml-parser to 4.5.5" (a critical flaw, `notify`), but `flare_repo_plan` puts the package only in the major step, to 5.7.0, with no command. An agent that follows the plan never fixes the critical flaw. Task 2.
- P2: the plan named lodash 4.18.0 and vite 6.4.4. Each of these versions has a flaw that the feed already had (lodash: introduced 4.17.23, fixed 4.18.1; vite: introduced 6.4.4, fixed 6.4.5). The agent had to update, scan and update again. Task 4.
- P3: in a pnpm project, the refresh command with many names (`pnpm update 'a' 'b' …`) did not move most indirect packages. The pnpm plan gives no `via` for an indirect package, so it cannot say that a parent pins a package to an exact version (`@playwright/test` 1.52.0 asks for `playwright` 1.52.0). Task 5.
- P4: the pnpm override snippet is YAML for `pnpm-workspace.yaml`. A project with no such file needs `pnpm.overrides` in `package.json`. Task 2.
- P5: the plan does not say which steps fix the urgent findings. A major step that moves zod 3 to 4 for a `list` finding broke the build; the urgent finding (uuid) was in the same step. Task 2.
- P6: "Flare cannot see which version of the parent allows it" often has a simple answer: `npm update '<parent>'` moved the held package three times (concurrently and shell-quote; the LangChain packages, whose new versions no longer depend on uuid; vitest pins `@vitest/mocker` to its own version, so the fix is vitest at the fixed version). Task 1.
- P7: `go get` raised the `go` line of `go.mod` from 1.25.0 to 1.26.0, and a Dockerfile of the repo still said `FROM golang:1.25`. The step says "Commit the updated lock file go.mod." (go.mod is not a lock file, and go.sum is not named). Task 1.
- P8: a repo whose urgent flaws were fixed left the list with no done row. Cause found (see "Facts"). Task 3.
- P9: in a repo with linked worktrees, the plan gives two agent worktrees before the main tree, with the same steps; a page holds 2 of 10 folders. Task 2.
- P10: every `flare_updates` page gives 13 to 15 old done rows (11 are old agent worktrees), and `when` and `kind` do not filter them. Task 6.
- P11: `/Users/<home>/.git` is a folder that git does not accept as a repo (it holds only `.gitignore`), and Flare takes it as the repo of a project below it. The step then says "Run this in dev/<…>/<project>." while the action `folder` is already that project. Task 1.
- P12: small words. "Run this in mobile." repeats `folder` in the MCP answers. "Upgrade to a supported major (11.1.1)" for uuid 10: the old major is not unsupported. Two actions with one command (fast-xml-parser 4.5.5 and 5.7.0 both `pnpm update -r 'fast-xml-parser'`). The macOS action has no steps. Tasks 1, 5 and 6.

**Not in this plan:** a live scan, the app on the owner's Mac, the pipeline, Docker, `make install`. The `complete: false` of a `flare_scan` from Claude Code ("Chrome: operation not permitted": the engine runs as a child of Claude Code, which has no access to Chrome's folder) is macOS privacy, not a Flare bug; Task 7 documents it.

## Facts that the plan uses

- **P1 cause.** `planRow.classify` (`internal/things/plan.go`) gives one row one step: the step of the highest fix. When that fix is in another major (`Fix.OtherMajor`), the row goes to the major step, and the in-major fix of another finding of the same package is lost.
- **P8 cause.** `thingStep` (`internal/engine/things.go`) sets `quiet[id]` for every hidden active finding by its thing ID, and a stored thing that leaves while `quiet[id]` is true gets no done row. The rule was meant for a thing whose own findings fell to hidden (`TestAThingWhoseFindingsFellToHiddenLeavesWithNoDone`), and that case is already caught by `present[key]`, because the keys are the same. It also catches a repo whose shown flaws were fixed while an unrelated hidden finding of the same repo stays. The failing test `TestARepoWhoseUrgentFlawIsFixedIsDoneWhileAHiddenFlawStays` is in `internal/engine/things_test.go`, not committed.
- **P8, by design.** A dry scan (`flare_scan`, `NoNotifyState`) computes the done list at now and writes nothing (R39, R70), so `done_at` moves at each dry scan. No change.
- **P11, the key.** The repo is part of the finding key, so `RepoOf` does not change: marks and notified rows would break. `GroupOf` already gives the project folder below the home for a repo at the home or above (R436). The step is relative to the repo; it must be relative to the group, as the plan folder already is (`PlanFolder.Relative`).
- **P2, where the records are.** `match.MatchAll` reads `db.RecordsFor(ecosystem, name)` for each component, and `matchChanged` (`internal/engine/engine.go`) stores the matches of a component; `ApplyShard` deletes the stored matches of a package whose records change. So a check of the fix target against every record of the package belongs in the match step and in its stored row.
- **P3 cause** (probe of 2026-11-11 with a public test project; pnpm source and issue https://github.com/pnpm/pnpm/issues/12103, fixed in pnpm 11.8.0 by https://github.com/pnpm/pnpm/pull/12105). With pnpm 10 and 11.0 to 11.7, `pnpm update a b c` updates every matching package at any depth only when no listed name is a direct dependency. When one listed name is direct (in `dependencies`, `devDependencies` or `optionalDependencies` of any importer of the lock file), pnpm keeps only the direct names and resolves again only their subtrees, so a named indirect package under another parent does not move. `--depth Infinity` does not help (it is the default). A name that is both direct and indirect moved both copies when it was named alone with other direct names. In a workspace on pnpm 10, `pnpm update x` at the root without `-r` moved nothing; `-r` worked (Flare already gives `-r` for a workspace).
- **P3, the pnpm lock file (lockfileVersion 9).** `importers.<path>.{dependencies,devDependencies,optionalDependencies}` give the direct names of each importer with `specifier` and `version`. `snapshots` has one key per instance, `name@version` with an optional peer suffix in parentheses (`react-dom@18.3.1(react@18.3.1)`), and lists its children as name and resolved version only. So the parent (`via`) of an indirect package is known from the lock file, but the parent's range is not: an exact pin (`@playwright/test` 1.52.0 asks for `playwright: 1.52.0`) looks the same as a range that resolved to that version. The range is in the parent's own `package.json`, under `node_modules/.pnpm/<name with / as +>@<version>/node_modules/<name>/package.json` when `node_modules` exists.
- The engine sends no request to a registry. So the parent update of P6 is a command to try first, never a promise, and the Go line of P7 is a note.

## Global constraints

- Read `AGENTS.md` and every file in `docs/conventions/` before you write code, tests or docs. The ones this plan touches most: `doubt-means-not-sure.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`, `tests-check-meaning-not-words.md`, `comments-explain-why.md`, `one-change-at-a-time.md`, `inventory-stays-on-the-mac.md`.
- The engine output `schema` stays 4. Every change to the scan output JSON is additive: no field that the Swift app decodes changes its name or type, and no string value that the app switches on changes. A finding key and a thing ID do not change.
- No name or path of the owner's Mac goes into code, tests, rulings or commits. Public package names are fine.
- No test uses the network. Clocks are injected.
- Never run the pipeline, the launchd job, Docker, the app or `make install`. Never call the real feed. Never write the real engine database.
- Bug fixing protocol: write the failing test first, see it fail, then fix.
- Verification before each commit: `go vet ./... && go test -race ./...`, `(cd app && swift test)` and `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
- Implementers do not edit `AGENTS.md`, `docs/DECISIONS.md`, `docs/superpowers/rulings.md`, `docs/QA.md` or `README.md`: they give the controller the doc lines and the rulings, and the controller writes them. They do not commit; the controller reviews and commits.
- Rulings start at R603.

## Waves

| Wave | Tasks | Packages |
|---|---|---|
| 1 (parallel) | 1, 3 | `internal/finding` (actions); `internal/engine` (things) |
| 2 (parallel) | 2, 6 | `internal/things` (plan), the app model if a field is shown; `internal/agent` |
| 3 | 4 | `internal/match`, `internal/finding`, `internal/engine` |
| 4 | 5 | `internal/inventory/lockfiles`, `internal/finding`, `internal/things` |
| 5 | 7 | docs, the app fixture |

## Task 1: the words and steps of an action (P6, P7, P11, P12). Package `internal/finding`.

1. **P11.** The "Run this in <folder>." step is built by one exported function, `finding.RunInStep(relative string) string`, which Task 6 calls too. It names the lock folder relative to `Location.Group` when the scan set a group, else relative to the repo, as `PlanFolder.Relative` does. A lock file at the root of its group gets no such step. `Action.Folder` stays the absolute folder. The finding key does not change.
2. **P12, the major title.** "Upgrade to a supported major (X)" becomes "Update <name> to X (a new major version)". The title of `remove_or_mitigate` with a fix in another major ("No fix in your major version: upgrade to a supported major, or remove X") becomes "No fix in your major version: update to a new major version, or remove X". Search the app (`app/Sources`), the fixtures and the docs for the old words and change each.
3. **P12, macOS and Safari.** An `update_os` action of macOS or Safari gets steps: open System Settings, General, Software Update; install the update; restart the Mac when it asks. The Command Line Tools action keeps its own steps. No command.
4. **P7.** The last step of a Go module fix says "Commit go.mod and go.sum." in place of "Commit the updated lock file go.mod.". A `go get` step gets the note: "go get can raise the go line of go.mod. If it does, raise the Go version of your Dockerfiles and CI to match." The note is in the action steps and in the Go plan step (`internal/things/plan.go`: one small change there, to the Go step notes only; Task 2 owns the rest of that file).
5. **P6, the held npm package (R179, R465).** When one package that is not the root holds the npm package (`DepFix.HeldBy` or the single requirer whose range does not allow the fix) and that holder is a direct dependency of the root, the note of the held package starts with "First try npm update '<holder>': a newer <holder> inside the range of package.json may allow the fix, or no longer need <name>." and then gives the override as today. When the holder asks for exactly its own version of the package (`@vitest/mocker` held at 4.1.11 by vitest 4.1.11, with the same version), the note says "<holder> asks for exactly <name> <installed>, the same version as itself; a release of <holder> at <fix> may bring <name> <fix>." The package still gets no command when its range does not allow the fix: the note is a thing to try, not a proven fix. A command is still never built from data that `safeForShell` refuses.

Tests: the step of a nested lock file under a home repo names the folder relative to the group; the new titles; the macOS steps; the Go commit step and note; the held npm package with a direct holder gets the first-try note, and with an indirect holder does not; the same-version note. Break each new test once.

## Task 2: the repo plan (P1, P4, P5, P9). Package `internal/things`.

1. **P1.** A package whose findings have fixes in its own major and in another major is in two steps: the update or refresh step to the highest fix of its own major (with its command, R148 and R179 as today), and the major step to the highest fix of the other majors. Each step lists only the findings that it fixes. The "one command" effort (R153) still counts only update and refresh steps. Check `plan_steps`, `first_command` and the agreement test of `flare_update` and `flare_actions` (Task 1 of plan 2026-11-08-agent-dry-run-2-fixes) still pass, and that the app's plan view shows a package in two steps (look at `app/Sources/FlareKit`).
2. **P4.** The pnpm override snippet goes into the file that the project has: `overrides:` in `pnpm-workspace.yaml` when the scan saw a pnpm workspace file in the folder of the lock file (the same fact that gives `pnpm update -r`), else `"pnpm": {"overrides": {…}}` in `package.json`. The step note names the file. This changes R150 for a pnpm project with no workspace file.
3. **P5.** Each `PlanPackage` gets `tier`, the most urgent tier of its findings in that step, and each `PlanStep` gets `tier`, the most urgent tier of its packages (JSON `tier`, additive; the values of `finding.Tier`). Steps keep their order (R466 and the design order). `flare_repo_plan` and the app can then tell a step with an urgent fix from one with none.
4. **P9.** The folders of the main working tree come before the folders of linked worktrees (a folder whose repo is not its group). A worktree folder whose steps (kinds, commands, packages and versions) equal those of the folder with the same `Relative` path in the main tree is folded into that folder: the main folder gets `same_in`, the absolute folders of the worktrees that need the same steps, and the worktree folder is not a folder of its own. A worktree folder with other steps stays a folder. Paging (R468) counts the folders after the fold.

Tests: the fast-xml-parser shape (4.5.3 installed, one finding fixed in 4.5.5, one fixed only in 5.7.0) gives a refresh step with 4.5.5 and its command and a major step with 5.7.0; the pnpm snippet in both forms; the tiers; the worktree order and fold, and a worktree with other steps stays. Break each new test once.

## Task 3: the done row of a repo with a hidden flaw (P8). Package `internal/engine`.

The failing test is already in `internal/engine/things_test.go`: `TestARepoWhoseUrgentFlawIsFixedIsDoneWhileAHiddenFlawStays`. Fix: a hidden finding blocks the done row of a stored thing only when its key is one of that thing's finding keys (the `present` check). Keep the `quiet` rule for marked findings, so a mark of the agent never makes a thing done. `TestAThingWhoseFindingsFellToHiddenLeavesWithNoDone`, `TestAThingTheAgentMarkedIsNeverDone` and `TestAThingWhoseIDChangedToItsGroupLeavesWithNoDone` must still pass. Change the doc comment of `thingStep`. This narrows the "hidden" exit of things design section 4, which the owner approved; the ruling says so.

## Task 4: a fix target with no known flaw (P2). Packages `internal/match`, `internal/finding`, `internal/engine`.

1. **The rule.** After `ChooseFix` gives a fix X in the same major line as the installed version, Flare checks X against every record of the package (the records that `RecordsFor` gives, with the matcher's own range check). When a record affects X with no doubt (`certain`), the target moves to the lowest fix that record gives above X in the same major line, and the check runs again on the new target, at most 10 times. If a record affects the target and gives no fix in the same line, or the walk does not end, the target stays the last clean step found, else X, and the finding names the records that the target still has. A fix in another major (`OtherMajor`) is checked the same way inside its own major. An unknown fix and no fix do not change.
2. **Where.** The check runs where the records are read, in the match step, and its result is kept in the stored match row, so that a reused match still has it; `ApplyShard` already deletes the stored matches of a package whose records change. Raise `cacheVersion` of `internal/engine/engine.go` and say why.
3. **What the finding says.** `Fix.Version` is the clean target, so the title, the command, the plan and the override snippet all use it. `Fix.Lowest` (JSON `lowest`, omitted when it equals `version`) holds X, the lowest version that fixes this flaw, and `Fix.StillHas` (JSON `still_has`, omitted when empty) holds the IDs of the records that the target still has when the walk could not clear them. When the target moved, one step says: "<name> X fixes this flaw, but X has <ID>; <target> has no known flaw of <name>." The group key (R453) uses the major line, which does not change.
4. This changes the rule of `ChooseFix` ("the lowest fixed version above the installed one"); the ruling says so.

Tests: lodash 4.17.21 with a record fixed in 4.18.0 and a record introduced 4.17.23 fixed 4.18.1 gives the target 4.18.1 with `lowest` 4.18.0; a chain of two moves; a record with no fix in the line keeps the last clean target and names the record; a `not_sure` hit does not move the target; a stored match row keeps the target. Break each new test once.

## Task 5: pnpm indirect packages (P3, P12 duplicate commands). Packages `internal/inventory/lockfiles`, `internal/finding`, `internal/things`.

1. **The scan.** For a pnpm lock file, the lock file scan records for each package copy its requirers from `snapshots` (the parent name and version, with the peer suffix cut; the root importers as the root), in the same `DepInfo` fields that npm uses, with no range when the lock file gives none. It also records, for the lock file, the names that are direct in any importer. When the parent's own `package.json` exists under `node_modules/.pnpm/…` (a read of a file on this Mac, never a request), the scan reads the range that the parent declares for the child; else the range stays unknown. Read only that one field, with the same size limits as the other reads.
2. **The command.** A pnpm refresh command never mixes names: the names that are direct in no importer go into one `pnpm update` command, and the names that are direct in some importer go into a second command. Every pnpm version runs both forms correctly. This changes R148 for pnpm.
3. **`via` and the held package.** The pnpm plan gives `via` for an indirect package, as the npm plan does. When the parent's range is known and allows no version at or above the fix, the package is held as in R179 (no command; the note names the parent and the override). When the range is unknown, the command stays, and the step note says that a parent can pin the package and the override is the way then.
4. **P12, duplicate commands.** An action of an indirect pnpm package whose fix is in another major than the installed one, and whose parent ranges are not all known to allow that major, gets no command: a refresh stays inside the parent's range, so it reaches the other major only when the parent allows it. Its note names the parent and the override. So two actions of one package never give the same command for two lines.

Tests: a pnpm lock file with a direct name and indirect names gives two commands, and with indirect names only gives one; a name direct in a second importer counts as direct; the requirers and the peer suffix; a parent `package.json` with an exact pin holds the package, and a missing `node_modules` keeps the command; an indirect package fixed only in another major gets no command. Use small lock files in `testdata`, with public package names. Break each new test once.

## Task 6: the MCP answers (P10, P12 "Run this in"). Package `internal/agent`.

1. **P10.** The done updates of `flare_updates` follow the same `when`, `place` and `kind` filters as the open updates. They come on the first page only; the other pages give `progress` and no `done`. This changes R468 ("done and progress on every page").
2. **P12.** In the MCP answers, an action that gives `folder` leaves out its first step when that step is the "Run this in <relative>." step of its own folder, because `folder` already says it. Compare with `finding.RunInStep` of the action's relative folder (Task 1), so the MCP layer does not match on free text.

Tests: a filter on `kind` or `when` leaves out the done rows of other kinds; page 2 has no `done`; an action with a folder has no "Run this in" step in the MCP answer, and the scan output still has it. Break each new test once.

## Task 7: docs and fixtures (controller)

The rulings R603 onward, with "this changes R…" notes on R150, R179, R465, R468, the `ChooseFix` rule and things design section 4; the rows of `internal/finding`, `internal/things`, `internal/match`, `internal/engine`, `internal/agent` and `internal/inventory/lockfiles` in `AGENTS.md`; `docs/DECISIONS.md` (the dry run row and the owner's checks); `docs/QA.md` a new section 4r with the owner's steps, which also says that a `flare_scan` from Claude Code is `complete: false` because Claude Code has no access to Chrome's folder; the app fixture with `scripts/app-fixture.sh` when the output changed; `TODO.md`.

## Review

A fresh review of the whole change against `AGENTS.md` and `docs/conventions/` before the last commit.

The final review found one bug (the fix target walk could stop on a version that a malicious record names) and some gaps (the done filter of a Docker entry, the pnpm note of unknown directness, the pnpm workspace fact, a folded worktree that the app did not show, wrong ruling numbers in comments, test words, stale comments, the base of the commit step, and a private repo name in a test comment). One fix wave fixed all of them; R614 is changed and R622 records the rest.
