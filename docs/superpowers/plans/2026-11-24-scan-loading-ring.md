# Scan loading ring Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the small system spinner of the app with one accent ring, and turn the ring in the first-scan block while the scan runs.

**Architecture:** One SwiftUI view, `ScanRing`, drawn with shapes in `app/Sources/FlareKit/Views/ScanRing.swift`. `IconButton` and `ScanNowButton` draw it where they draw `ProgressView` today. The first-scan `MessageBlock` gets an optional busy state, decided by one pure function.

**Tech Stack:** Swift, SwiftUI (macOS), Swift Testing.

**Spec:** `docs/superpowers/specs/2026-11-24-scan-loading-ring-design.md`

## Global Constraints

- Colors only from `Theme`: track `Theme.softFill`, arc `Theme.accent`, so the ring follows Light and Dark mode.
- Ring in a button: about 13 points, line about 2 points. Ring in the 36 point tile: about 18 points, line about 2.5 points. Arc about a quarter of the circle, round ends, one turn in about 0.8 seconds, linear, forever.
- Reduce motion: the header arrow and "Check again" keep today's look (still glyph plus words, `CheckAgainLook`, R674). The Health tab ring stands still. The first-scan tile keeps the still magnifying glass.
- No `ProgressView` remains in `app/Sources/FlareKit/Views/`.
- Button sizes do not change: the header arrow stays 28 points while a scan runs (R713, R238).
- The ruling of this change is R784 (the last ruling is R783).

## Review Focus

- A ring that keeps turning after the scan ends: the ring exists only while the work runs, as the spinner did (see the comments in `IconButton` and `ScanNowButton`).
- The first-scan block after a failed scan: the text says "could not finish", so the tile must not turn, also while a retry runs (`footerError != nil`).
- The light popover: the arc must show on `Theme.surface` in light mode (render test in both schemes).
- The header width: the ring must not move the time words or the gear (`header-scanning` render).
- The animation in an `ImageRenderer` picture: a render must draw a ring, not an empty square (the old system spinner drew nothing there).

### Task 1: ScanRing, in the buttons and the first-scan block

**Files:**
- Create: `app/Sources/FlareKit/Views/ScanRing.swift`
- Modify: `app/Sources/FlareKit/Views/Buttons.swift` (`IconButton`, about line 250)
- Modify: `app/Sources/FlareKit/Views/PopoverView.swift` (`ScanNowButton`, about line 1015; the `.firstScan` case, about line 550; `firstScanMessage` stays)
- Modify: `app/Sources/FlareKit/Views/AllClearView.swift` (`MessageBlock`)
- Test: `app/Tests/FlareKitTests/RenderTests.swift`, and the table test beside the tests of `firstScanMessage` (find them with `grep -rn firstScanMessage app/Tests`)

**Interfaces:**
- Produces: `struct ScanRing: View { var size: CGFloat = 13; var lineWidth: CGFloat = 2; var turning = true }`
- Produces: `func firstScanTileTurns(_ screen: Screen, reduceMotion: Bool) -> Bool` in `PopoverView.swift`, next to `firstScanMessage`.
- Produces: `MessageBlock` gets `var busy = false`; when true the tile draws `ScanRing(size: 18, lineWidth: 2.5)` in place of the symbol.

- [ ] **Step 1: Write the failing table test** `theFirstScanTileTurnsOnlyWhileTheScanRuns`, one row per branch:
  - scanning, no footer error, Reduce motion off: `true`
  - scanning, no footer error, Reduce motion on: `false`
  - scanning, footer error set: `false`
  - not scanning, no footer error: `false`

- [ ] **Step 2: Run it and see it fail** (does not compile: `firstScanTileTurns` is missing).
  Run: `(cd app && swift test --filter theFirstScanTileTurnsOnlyWhileTheScanRuns)`

- [ ] **Step 3: Implement** `ScanRing` (a `Circle` stroke track and a trimmed `Circle` arc that rotates with `.rotationEffect` and a `repeatForever` linear animation started in `onAppear`, or a `TimelineView(.animation)`; pick the one that draws a ring in `ImageRenderer`). With `turning == false` the arc stands still. VoiceOver skips the ring (`accessibilityHidden`), because the buttons already say "Scanning". Implement `firstScanTileTurns` and `MessageBlock.busy`, and pass `busy: firstScanTileTurns(presenter.screen, reduceMotion: reduceMotion)` in the `.firstScan` case (read `\.accessibilityReduceMotion` in the view that holds the case).
  - `IconButton`: `ScanRing()` in place of `ProgressView().controlSize(.small)`; keep its comments true.
  - `ScanNowButton`: `ScanRing(turning: !reduceMotion)` in place of the `ProgressView`, inside the same 16 point frame.

- [ ] **Step 4: Run the test and see it pass.** Break the test once (swap one row) to prove it fails, then restore (`docs/conventions/prove-each-new-test.md`).

- [ ] **Step 5: Render checks.** Add one render test `theFirstScanBlockShowsTheRing`, in dark and light (as the test at `RenderTests.swift:137` takes both schemes): a `Presenter` in state `.firstScan` with `scanStarted()`, rendered as `first-scan-scanning-<scheme>`. Run the whole render suite; `header-scanning` still passes. Look at the PNGs of `first-scan-scanning-dark`, `first-scan-scanning-light` and `header-scanning` (the test prints their paths) and check that a ring shows.

- [ ] **Step 6: Docs.** Make true every line this change makes false:
  - `docs/superpowers/rulings.md`: add a section "### The scan ring (2026-11-24)" with Ruling R784 (owner request of 2026-11-24, "Can we have a nice loading widget instead of the current one", option A of the mockups; it changes the 2026-11-17 decision that used the system spinner): what, where, Reduce motion, reason, cost if wrong.
  - `docs/DECISIONS.md` section 3: one line for the owner decision of 2026-11-24, which says that it changes the decision of 2026-11-17 (system spinner).
  - `docs/QA.md`: the steps that say "spinner" (about lines 226, 244, 670, 904, 1041 to 1043, 1091) say "ring"; add one owner check of the first-scan block ring and of the light appearance.
  - `app/AGENTS.md`, the Views section, if it names the spinner or the files.

- [ ] **Step 7: Verify.**
  Run: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`. All pass.
