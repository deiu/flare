# Record values that are not versions: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking. In this repo, one builder runs every task, then one reviewer reads the whole diff (`.claude/CLAUDE.md`).

**Goal:** The matcher stops reporting "not sure" for record values that are not versions of the installed line (a date bound, a Git name in a version list), and the Homebrew card leads with `brew upgrade` when its most urgent finding has an unknown fix.

**Architecture:** Two rules in `internal/match/affects.go` (and the fix choice in `internal/match/fix.go` and `target.go`), one rule in `internal/things/things.go`. No pipeline or feed change.

**Tech Stack:** Go.

**Spec:** `docs/superpowers/specs/2026-12-07-values-that-are-not-versions-design.md` (owner-approved). Its section "The rules" gives the exact forms; this plan does not repeat them.

## Global Constraints

- Root `AGENTS.md` landmines: never run the app, the engine against the owner's database, a pipeline run or an upload. Tests that run the engine use `feedtrust.SetURLForTests` (already in place in the existing test mains).
- Year range 1990 to 2099; month 1 to 12; day 1 to 31.
- Conventions: `docs/conventions/doubt-means-not-sure.md`, `hide-only-on-evidence.md`, `tests-earn-their-place.md`, `tests-sit-beside-the-code.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `comments-explain-why.md`, `docs-in-simple-english.md`, `one-change-at-a-time.md`.
- Guides: root `AGENTS.md`, `internal/match/AGENTS.md`, `internal/things/AGENTS.md`, `internal/version/AGENTS.md`, `testdata/golden/AGENTS.md`.

## Review Focus

1. A product with calendar versions (installed `2024.3.1`) against a date bound `2024.11.05` must compare as today and still match when below it.
2. A range that mixes a date value and a real version (introduced `1.2.0`, fixed `2025.09.17`) for an installed `3.31.15`: a miss, never a certain hit.
3. A listed `v2.14.1` against installed `2.14.1` in an ecosystem where `v2.14.1` does not compare: a hit.
4. A list with a Git name and a range that proves a hit: still a hit (the list must not turn a hit into a miss).
5. Homebrew with a malicious or `remove_or_mitigate` most urgent finding: that action still leads (today's rule).

## Task 1: A date value is another version line

**Files:** `internal/match/affects.go` (`inRange`), `internal/match/fix.go` and `internal/match/target.go` (skip a date fixed value for such an installed version); tests in `internal/match/affects_test.go` and `internal/match/fix_test.go`.

**Interfaces:** Produces `func isDateValue(s string) bool` and `func startsWithYear(v string) bool` in `internal/match`, unexported.

- [ ] Write the failing table test `TestADateBoundIsAnotherVersionLine` in `affects_test.go`, ecosystem `Flare:macapp`, rows: installed `3.31.15` with fixed `2025.09.17-25b418f` (miss, no error); `3.31.15` with fixed `03/31/2026` (miss, no error); `3.31.15` with introduced `1.2.0` and fixed `2025.09.17` (miss, no error); `2024.3.1` with fixed `2024.11.05` (hit); `2024.3.1` with fixed `2024.1.1` (miss); `3.31.15` with fixed `3.40.0` (hit, today's behavior). Add a row to the fix choice test: a date fixed value is not named for `3.31.15`.
- [ ] Run `go test ./internal/match/` and see the new rows fail.
- [ ] Implement. The date check runs at the top of `inRange`, before `eventVersion`.
- [ ] Run `go test -race ./internal/match/ ./internal/engine/ ./internal/finding/` and see them pass.
- [ ] Commit "Read a date as the fixed version of another version line".

## Task 2: A listed value that is not a version

**Files:** `internal/match/affects.go` (the `Versions` loop of `Affects`); tests in `internal/match/affects_test.go`.

- [ ] Write the failing table test `TestAListedValueThatIsNotAVersionMatchesOnlyAsText`, ecosystem `PyPI`, rows: listed `ciflow/slow/a837609` and range 0 to fixed `2.2.0`, installed `2.14.1` (miss, no error); the same list with range 0 to fixed `3.0.0` (hit); listed `v2.14.1` only, installed `2.14.1` (hit; if `v2.14.1` compares in PyPI, pick a value that does not compare and equals the installed version without the "v", and say so in the row name); listed `trunk` only, installed `2.14.1` (miss, no error). Check whether `TrimCoveredVersions` and `ProvenAt` read the list the same way, and add a row where one of them changes.
- [ ] Run and see it fail.
- [ ] Implement.
- [ ] Run `go test -race ./internal/match/ ./internal/engine/` and see it pass.
- [ ] Commit "Match a listed value that is not a version only as text".

## Task 3: The Homebrew main action, docs, golden cases

**Files:** `internal/things/things.go` (the `combined` choice), `internal/things/things_test.go`; `internal/match/AGENTS.md`, `internal/things/AGENTS.md` (the main action line), `docs/conventions/hide-only-on-evidence.md`, `docs/DECISIONS.md`.

- [ ] Write the failing test row: a Homebrew thing whose most urgent finding has `check_advisory` (sqlite, `homebrew_vs_upstream`) and a second finding with a fix (python 3.14.10 to 3.14.11): main action `brew_upgrade` with the combined command, the advisory action second, effort `one_command`. Keep a row where the most urgent finding is `remove_or_mitigate`: its action still leads.
- [ ] Run and see it fail; implement (`KindHomebrew` only); run `go test -race ./internal/things/` and see it pass.
- [ ] Docs, as the spec section "Docs" says. Search for each old claim and replace it.
- [ ] Golden layer 1: if `testdata/golden/layer1/` has a case with an app or a PyPI repo that fits, add the Cursor and torch shapes there, and check each changed `want.json` by hand.
- [ ] Verify: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && perl -e 'alarm 1200; exec @ARGV' swift test)`.
- [ ] Commit "Lead the Homebrew card with the upgrade when the most urgent fix is unknown".

## Done when

The three layers pass, and the report names each new test and how it was broken once.
