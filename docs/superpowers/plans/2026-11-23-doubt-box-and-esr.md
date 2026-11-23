# The doubt box and ESR versions: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A check result never says in red that a doubtful flaw is not fixed, and Flare reads "ESR68.6" in a range as 68.6.

**Architecture:** The app widens the note of `updateNote` to a check result with doubtful flaws and no update (no title line). The engine strips an "ESR" prefix from a range event value in the one place that reads event values, and raises `cacheVersion`.

**Tech Stack:** Go (engine), Swift 6, SwiftUI, Swift Testing (app).

**Spec:** `docs/superpowers/specs/2026-11-23-doubt-box-and-esr-design.md`

## Global Constraints

- Words, exact: "<n> flaws may still be open:", "1 flaw may still be open:", "<fixed> of <of> flaws fixed. <n> may still be open:" (singular "flaw" when `of` is 1). The sure words stay: "None of the <n> flaws is fixed yet.", "The flaw is not fixed yet.", "<fixed> of <of> flaws fixed. <n> are still there:".
- The prefix is exactly "ESR" followed by a digit; any other value is read as today.
- Never hide a flaw by guess (convention `hide-only-on-evidence`); a value that still cannot be read stays `not_sure` (convention `doubt-means-not-sure`).
- Conventions to open: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `doubt-means-not-sure.md`, `hide-only-on-evidence.md`, `docs-in-simple-english.md`.
- Verification: `go vet ./... && go test -race ./...`, `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.

## Review Focus

- An ESR user (68.5) must stay affected; Firefox 160 must be proven out. Test in Task 1.
- A value such as "ESR" alone, "esr68.6" or "ESRx" stays not comparable. Test in Task 1.
- A doubtful result with no flaw list (old output) shows the grey box with its headline only. Test in Task 2.
- A result whose flaws are all sure keeps the red box and today's words. Test in Task 2.

---

### Task 1: Read "ESR<version>" (`internal/match`, `internal/engine`)

**Files:**
- Modify: `internal/match/affects.go` (`eventVersion`, and every other place that reads an event value for a compare or a fix; `fix.go` and `trim.go` if they read event fields directly)
- Modify: `internal/engine/engine.go` (`cacheVersion` 32 to 33, with a comment line that says why, like the comments above it)
- Test: `internal/match/affects_test.go` (or the test file beside the function you change)
- Docs: `internal/match/AGENTS.md` (one line)

**Interfaces:**
- Produces: `func eventValue(v string) string` in `internal/match` (unexported): returns `v` without a leading "ESR" when the next byte is a digit, else `v`.

- [ ] **Step 1: Write the failing tests**
  - `TestAnESRFixedValueIsReadAsItsVersion` (table, ecosystem of the Firefox engine component, ranges `[introduced 0, fixed 74]` and `[introduced 0, fixed ESR68.6]`): installed "160.0.1" gives not affected and no error; installed "68.5" gives affected and no error.
  - `TestAValueThatIsNotESRAndADigitStaysUnreadable`: a range `[introduced 0, fixed X]` with X in "ESR", "esr68.6", "ESRx" gives an error that wraps `version.ErrNotComparable` (as today).
  - If `fix.go` names the fixed version: `TestTheFixOfAnESRRangeHasNoPrefix`: an affected ESR copy at "68.5" gets fix "68.6".
- [ ] **Step 2: Run and see them fail**: `go test ./internal/match/ -run ESR`
- [ ] **Step 3: Implement `eventValue` and use it wherever an event value is read; raise `cacheVersion`.**
- [ ] **Step 4: Run, see them pass, break each new test once**: `go test ./internal/match/ ./internal/engine/`
- [ ] **Step 5: Docs, all Go and docs layers, commit**: `Read an ESR version in a range as its version`

### Task 2: The doubt box (`app/Sources/FlareKit`)

**Files:**
- Modify: `app/Sources/FlareKit/Present/CheckResult.swift` (`UpdateNote.title` becomes `String?`; `updateNote`; rename `CheckWords.openAfterUpdate` to `CheckWords.stillOpen`, same parameters)
- Modify: `app/Sources/FlareKit/Views/CheckViews.swift` (`UpdatedBox` draws the title line only when it is not nil)
- Test: `app/Tests/FlareKitTests/CheckResultTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`
- Docs: `app/AGENTS.md` (the `CheckResult.swift` and `CheckViews.swift` lines)

**Interfaces:**
- Consumes: `UpdateNote`, `updateNote(_:outcome:now:)`, `UpdatedBox(note:flaws:remaining:)` (today's code).
- Produces: `updateNote` also returns a note with `title == nil` and `sure == false` for outcome `.notFixed` or `.partly` of a thing with no update whose remaining flaws are not all sure. It returns nil for outcome nil with no update, and for every outcome when all remaining flaws are sure and there is no update.

- [ ] **Step 1: Write the failing tests**
  - `aDoubtfulResultWithNoUpdateGetsANoteWithNoTitle` (table): `.notFixed(count: 14)` with flaws that are `not_sure` gives `title == nil`, headline "14 flaws may still be open:", `sure == false`; `.partly(fixed: 2, of: 16, still: 14 IDs)` gives "2 of 16 flaws fixed. 14 may still be open:"; the same outcomes with all flaws sure give nil; outcome nil with no update gives nil; `.notFixed(count: 2)` with an empty flaw list and `flaws: 2` gives "2 flaws may still be open:".
  - Keep the existing update tests passing (title "Updated to …" with an update).
  - Render: `check-doubt-not-fixed` renders at popover size, and has fewer red pixels than `check-not-fixed` of the same thing with sure flaws (reuse `redPixels`).
- [ ] **Step 2: Run and see them fail**: `(cd app && swift test --filter "CheckResultTests|RenderTests")`
- [ ] **Step 3: Implement; `CheckResultView` already draws `UpdatedBox` when `updateNote` is not nil, so check that no other change is needed there.**
- [ ] **Step 4: Run, see them pass, break each new test once; look at `check-doubt-not-fixed.png`.**
- [ ] **Step 5: Docs, all three layers, commit**: `Show a check result of doubtful flaws in the grey box`
