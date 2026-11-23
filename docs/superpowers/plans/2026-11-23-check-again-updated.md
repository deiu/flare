# Check again "Updated" result: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** After an app update, the card and the check result say "Updated to <version>", list the flaws that may still be open, and keep the card's one-tap Ignore.

**Architecture:** The engine gives each thing its version and remembers a version change in the stored thing row (`updated_from`, `updated_at`). Each flaw of a thing says whether it is `not_sure`. The app reads these fields and draws one "updated" box on the card and in the "partly" and "not fixed" check results.

**Tech Stack:** Go (engine), Swift 6 and SwiftUI with Swift Testing (app).

**Spec:** `docs/superpowers/specs/2026-11-23-check-again-updated-design.md`

## Global Constraints

- JSON names, exact: `version`, `updated_from`, `updated_at` on a thing; `not_sure` on a flaw of `flaw_list`. All `omitempty`. `updated_at` is RFC 3339, like every other time of the output.
- Words, exact: "Updated to <version> <ago>" (`<ago>` from `checkedAgo`); "<n> flaw(s) may still be open:"; "1 flaw is still open:"; "<n> flaws are still open:"; with fixes: "<fixed> of <of> flaw(s) fixed. <still> may still be open:" or "<still> is/are still open:".
- Flare never hides a flaw by itself (convention `hide-only-on-evidence`). No change to the matcher, the tiers or the feed.
- Every word of a check result lives in `CheckWords` (`app/Sources/FlareKit/Present/CheckResult.swift`).
- Conventions to open before writing: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `hide-only-on-evidence.md`, `docs-in-simple-english.md`, `one-change-at-a-time.md`.
- Root `AGENTS.md` landmines apply: never run the installed app, `make install`, or an engine scan against the real database or the real feed.
- Verification: `go vet ./... && go test -race ./...`, `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.

## Review Focus

- A thing with findings of two versions (two copies of one app, or an app and its engine): no `version`, so no update box. Test in Task 1.
- A stored row from an older engine with no `version`: no `updated_from`, no crash. Test in Task 2.
- A second update (A to B, then B to C): `updated_from` is B and `updated_at` is the second scan. Test in Task 2.
- A dry scan (no save) gives the same fields as a saving scan but writes nothing. Test in Task 2.
- A thing with `updated_at` but an empty flaw list (old output): the box shows its headline only, from `flaws`. Test in Task 3.

---

### Task 1: Thing version and flaw doubt (`internal/things`, `internal/match`, `internal/inventory`, `internal/engine`)

**Files:**
- Modify: `internal/inventory/inventory.go` (struct `AppInfo`: add `HostVersion string \`json:"host_version,omitempty"\``, with a comment that says why)
- Modify: `internal/match/resolve.go:205` (set `HostVersion` to the host app's own component version where `HostProduct` is set)
- Modify: `internal/engine/engine.go` (`componentID`: leave `HostVersion` out, as `AppStore` is left out, so the stored matches of an older build stay valid)
- Test: `internal/match/` (the resolve test file beside `resolve.go`) and `internal/engine/` (a `componentID` test, if one exists, else in `things_test.go`)
- Modify: `internal/things/things.go` (struct `Thing`, `makeThing`)
- Modify: `internal/things/flaws.go` (struct `Flaw`, `flawList`)
- Test: `internal/things/things_test.go`, `internal/things/flaws_test.go`
- Docs: `internal/things/AGENTS.md` (one line under "Rules that are not plain in the code"), `internal/inventory/AGENTS.md` and `internal/match/AGENTS.md` if they describe `AppInfo` or the engine component

**Interfaces:**
- Produces: `Thing.Version string \`json:"version,omitempty"\``, `Thing.UpdatedFrom string \`json:"updated_from,omitempty"\``, `Thing.UpdatedAt *time.Time \`json:"updated_at,omitempty"\`` (Task 1 adds the three fields; only `Version` is set here). `Flaw.NotSure bool \`json:"not_sure,omitempty"\``. `func thingVersion(kind string, fs []finding.Finding) string`.

- [ ] **Step 1: Write the failing tests**

In `things_test.go`:
- `TestAnAppThingHasTheVersionOfItsFindings`: two findings of `cursor` 3.31.15 at `/Applications/Cursor.app`; `BuildAt(...)[0].Version == "3.31.15"`.
- `TestAThingWithTwoVersionsHasNoVersion`: one app thing whose findings have component versions 1.0 and 2.0; `Version == ""`.
- `TestAnEngineFindingGivesTheVersionOfItsApp`: a thing of only findings with `Component.App.HostProduct` set and `HostVersion` "1.17.3b" (component version "160.0.1"); `Version == "1.17.3b"`. With one own finding of the app at "1.17.3b" added, still "1.17.3b". An engine finding with an empty `HostVersion` (stored by an older build) makes `Version == ""`.
- `TestARepoThingHasNoVersion`: a repo thing of one npm finding; `Version == ""`.

In the resolve test: `TestTheEngineComponentOfAnAppCarriesTheAppVersion`: resolving a host browser app at "1.17.3b" with a Gecko engine "160.0.1" gives an engine component with `HostVersion == "1.17.3b"`.

In the engine test: `TestHostVersionIsNotPartOfTheComponentID`: two components that differ only in `HostVersion` have the same `componentID`.

In `flaws_test.go`:
- `TestAFlawIsNotSureOnlyWhenNoFindingOfItIsCertain`: flaw A has one `certain` and one `not_sure` finding; flaw B has only `not_sure`. `A.NotSure == false`, `B.NotSure == true`.

- [ ] **Step 2: Run the tests and see them fail**

Run: `go test ./internal/things/ ./internal/match/ ./internal/engine/ -run "Version|NotSure|HostVersion"`
Expected: FAIL (fields do not exist).

- [ ] **Step 3: Implement**

`thingVersion`: return "" for kinds `repo`, `docker`, `docker_entry`, `image`. Else take for each finding its own version: `Component.App.HostVersion` when `HostProduct` is set, else `Component.Version`. Return it when every finding gives the same non-empty version (and the own findings share one `Component.Name`), else "". `makeThing` sets `t.Version`. `flawList` sets `NotSure` true when the first finding of the flaw is not certain and clears it when any later finding is certain (use the confidence constant of `internal/finding`).

- [ ] **Step 4: Run the tests and see them pass, break each new test once, then run the package**

Run: `go test ./internal/things/ ./internal/match/ ./internal/engine/`
Expected: PASS.

- [ ] **Step 5: Update `internal/things/AGENTS.md`, run the Go layer, commit**

Run: `go vet ./... && go test -race ./...`. A golden or fixture test that prints the thing JSON may now show `version` or `not_sure`: check each diff by hand before any `-update`.
Commit: `Give each thing its version and each flaw its doubt`.

### Task 2: Remember a version change (`internal/engine`)

**Files:**
- Modify: `internal/engine/things.go` (`thingStep`, the loop over `built`)
- Test: `internal/engine/things_test.go`
- Docs: `internal/engine/AGENTS.md` (one line under "What a scan may write")

**Interfaces:**
- Consumes: `Thing.Version`, `Thing.UpdatedFrom`, `Thing.UpdatedAt` from Task 1.
- Produces: `func carryUpdate(t *things.Thing, storedBody []byte, now time.Time)` in `internal/engine/things.go`.

- [ ] **Step 1: Write the failing tests**

In `internal/engine/things_test.go`, with the helpers of `TestARemovedAppIsDoneAfterACheckedScan` (two saving scans of a fake app; change the Info.plist version between them):
- `TestAThingWhoseVersionChangedSaysFromWhichVersionAndWhen`: scan 1 sees 1.0, scan 2 sees 2.0 with the same flaw. The thing of scan 2 has `UpdatedFrom == "1.0"` and `UpdatedAt` equal to the time of scan 2.
- `TestTheUpdateStaysWhileTheVersionStays`: a scan 3 at 2.0 keeps `UpdatedFrom == "1.0"` and the time of scan 2.
- `TestASecondUpdateReplacesTheFirst`: scan 3 at 3.0 gives `UpdatedFrom == "2.0"` and the time of scan 3.
- `TestAStoredThingWithNoVersionGivesNoUpdate`: a stored row whose body has no `version`; the next scan gives `UpdatedFrom == ""` and `UpdatedAt == nil`.
- `TestADryScanShowsTheUpdateButDoesNotStoreIt`: after scan 1 (saving) at 1.0, a dry scan at 2.0 shows `UpdatedFrom == "1.0"`; the stored row still has version 1.0.

For a pure unit test, `carryUpdate` may also be tested on its own; keep only the tests that prove a different case.

- [ ] **Step 2: Run the tests and see them fail**

Run: `go test ./internal/engine/ -run 'Update|Version'`
Expected: FAIL.

- [ ] **Step 3: Implement `carryUpdate`**

Unmarshal `storedBody` into a `things.Thing`; on an error do nothing. When both versions are non-empty and differ: `UpdatedFrom = old.Version`, `UpdatedAt = &now`. When they are equal: copy `old.UpdatedFrom` and `old.UpdatedAt`. In `thingStep`, call it for each built thing that `stored` has, before `json.Marshal(t)`, so the stored body holds the fields.

- [ ] **Step 4: Run the tests and see them pass, break each new test once**

Run: `go test ./internal/engine/`
Expected: PASS.

- [ ] **Step 5: Update `internal/engine/AGENTS.md`, run the Go layer, commit**

Run: `go vet ./... && go test -race ./...`
Commit: `Remember when the version of a thing changes`.

### Task 3: App model, words and outcome logic (`app/Sources/FlareKit`)

**Files:**
- Modify: `app/Sources/FlareKit/Model/ScanOutput.swift` (`Thing`, `Flaw`)
- Modify: `app/Sources/FlareKit/Present/CheckResult.swift` (`CheckWords`, new helpers)
- Test: `app/Tests/FlareKitTests/CheckResultTests.swift`

**Interfaces:**
- Consumes: the JSON of Tasks 1 and 2.
- Produces:
  - `Thing.version: String` (`""` when absent), `Thing.updatedFrom: String`, `Thing.updatedAt: Date?`; `Flaw.notSure: Bool` (false when absent). Use `decodeIfPresent`, so older output still decodes.
  - `public struct UpdateNote: Equatable, Sendable { public let title: String; public let headline: String }`.
  - `public func updateNote(_ thing: Thing, outcome: CheckOutcome?, now: Date) -> UpdateNote?`: nil unless `thing.updatedAt != nil` and `thing.version` is not empty, and `outcome` is nil, `.notFixed` or `.partly`. `title` is `CheckWords.updated(version:ago:)` with `checkedAgo(updatedAt, now:)`. `headline` is `CheckWords.openAfterUpdate(fixed:of:still:sure:)`: for nil and `.notFixed`, `fixed` 0 and `still` the flaw count (`flawList.count`, else `flaws`); for `.partly`, its numbers. `sure` is true only when the flaw list is not empty and no listed flaw is `notSure`.
  - `CheckWords.updated(version: String, ago: String) -> String` and `CheckWords.openAfterUpdate(fixed: Int, of: Int, still: Int, sure: Bool) -> String`.

- [ ] **Step 1: Write the failing tests**

- `anUpdatedThingDecodesItsVersionAndTime`: a thing JSON with the three fields and a flaw with `"not_sure": true` decodes them; one without them gives `""`, `""`, nil, false.
- `theUpdateWordsSayWhatTheSpecSays`: `updated(version: "3.31.15", ago: "12 min ago") == "Updated to 3.31.15 12 min ago"`; `openAfterUpdate(fixed: 0, of: 2, still: 2, sure: false) == "2 flaws may still be open:"`; `(0, 1, 1, true) == "1 flaw is still open:"`; `(0, 2, 2, true) == "2 flaws are still open:"`; `(1, 3, 2, false) == "1 of 3 flaws fixed. 2 may still be open:"`; `(1, 1, 1, true)` names "1 of 1 flaw fixed." (the singular rule of `partly`).
- `anUpdateNoteShowsOnlyForAnUpdatedThingThatStillHasFlaws`: a table: no `updatedAt` gives nil; `updatedAt` with an empty `version` gives nil; outcome `.fixed`, `.leftList` or `.couldNotCheck` gives nil; nil outcome and `.notFixed` give a note with `fixed` 0; `.partly(fixed: 1, of: 3, still: [...])` gives the "1 of 3" headline.
- `anUpdateNoteIsSureOnlyWhenNoFlawIsNotSure`: one `notSure` flaw among sure flaws gives "may still be open"; an empty flaw list with `flaws: 2` gives "2 flaws may still be open:".

- [ ] **Step 2: Run and see them fail**

Run: `(cd app && swift test --filter CheckResultTests)`
Expected: FAIL (no such members).

- [ ] **Step 3: Implement the fields, the words and `updateNote`**

- [ ] **Step 4: Run and see them pass, break each new test once**

Run: `(cd app && swift test --filter CheckResultTests)`
Expected: PASS.

- [ ] **Step 5: Run the Swift layer and commit**

Run: `(cd app && swift test)`
Commit: `Read the update of a thing and word what stays open`.

### Task 4: The update box on the card and in the check result (`app/Sources/FlareKit/Views`)

**Files:**
- Modify: `app/Sources/FlareKit/Views/CheckViews.swift` (`CheckResultView`, a new `UpdatedBox`)
- Modify: `app/Sources/FlareKit/Views/NextUpCard.swift` (`body`, a `now: Date` property with default `Date()`)
- Test: `app/Tests/FlareKitTests/RenderTests.swift`
- Docs: `app/AGENTS.md` (`Check/` and `Views/` lines), `docs/DECISIONS.md` (the owner decision of 2026-11-23: updated box, one-tap Ignore, no auto hide), `docs/superpowers/rulings.md` (R758 for the "my call" items of the spec)

**Interfaces:**
- Consumes: `updateNote(_:outcome:now:)`, `UpdateNote`, `flawsStillThere` (existing), `StillThereBox` (existing, as the model for the list).
- Produces: `struct UpdatedBox: View { let note: UpdateNote; let flaws: [Flaw]; let remaining: Int; let sure: Bool }`.

- [ ] **Step 1: Write the failing render tests**

In `theCardDrawsEachCheckResult`, add a thing with `version`, `updated_from` and `updated_at` (extend `checkOutput` or add a fixture builder), and render:
- `card-updated` (no check state): the image is taller than the same card without `updated_at`, because the box shows.
- `check-updated-not-fixed` and `check-updated-partly`: they render at popover size.

- [ ] **Step 2: Run and see them fail**

Run: `(cd app && swift test --filter RenderTests)`
Expected: FAIL (the height test).

- [ ] **Step 3: Implement**

`UpdatedBox`: a line with a check mark glyph and `note.title` in the fixed color of `FixedLine`, then `note.headline` and the flaw rows and "and N more" as `StillThereBox` draws them. The box uses the urgent color only when `sure`, else a muted fill (builder's choice within `Theme`). `CheckResultView`: for `.partly` and `.notFixed`, when `updateNote(thing, outcome:, now:)` is not nil, draw `UpdatedBox`, else the box of today. `NextUpCard`: when `check` is nil and `updateNote(words, outcome: nil, now:)` is not nil, draw `UpdatedBox` where the check result goes. The card buttons stay as today (Ignore is the one tap).

- [ ] **Step 4: Run and see them pass; look at the PNGs in the temporary folder**

Run: `(cd app && swift test --filter RenderTests)`
Expected: PASS. Open `card-updated.png` and check the box against the spec sketch.

- [ ] **Step 5: Docs, all layers, commit**

Run: `go vet ./... && go test -race ./...`, `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`.
Commit: `Show the update of a thing on its card and in the check result`.
