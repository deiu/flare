# Two-Part Panel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The menu bar panel becomes one fixed panel of 780 by 580 points with two parts: the list of updates on the left (304 points), and the fix of the selected update on the right. Later stages move the Health tab into the panel, give Settings, the welcome window and the drag helper the new look, add "Keep open in a window", and draw new homepage pictures.

**Architecture:** Every decision is a rule in `Present/` with a table test, as today. The new views live in a new folder `app/Sources/FlareKit/Panel/`, which `FlareApp.swift` does not reach until the switch task. The old popover stays wired and works until that switch, and one delete task after it removes the old views and their tests. Every commit is an app that works and can be released.

**Tech stack:** Swift 6.1+ (strict concurrency), SwiftUI, AppKit, Swift Testing. macOS 15 and later. The package must still build with Swift 6.1 and 6.2 (owner, 2026-11-09).

**Sources (there is no spec document; owner, 2026-11-28):**
- The prototype `docs/design/ui/mockups-2026-11-28/` (`index.html`, `app.js`, `style.css`, `data.js`) and its pictures in `shots/`. A state is named by its `#` name of `route()` in `app.js` (`#repo`, `#docker`, `#status`, and so on); the picture of a state is `shots/<scheme>-<name>.png`.
- The inventory `docs/design/ui/mockups-2026-11-28/inventory.md`: Part A (render names), Part B (43 states the prototype does not show), Part C (the rules and their fate), Part D (what the prototype invents), Part E (the wiring).
- `docs/DECISIONS.md` section 3, the entry of 2026-11-28: the owner's "Go" and the eight changes.

## Decisions

Marks: **owner** is one of the eight changes of the "Go". **my call** is a decision of the main session. **builder** is a small decision of this plan. The main session recorded the my call and builder decisions as the rulings R796 to R806 in `docs/superpowers/rulings.md` (R807 to R811 came with the reviews of Tasks 3 to 6); each ruling names the M and B numbers that it holds.

Owner (the "Go" of 2026-11-28):
- O1. The route stack, "Back" and the "Details" button go. The pane shows the steps and the commands of the fix.
- O2. The "Do this first" card and its pager go. The first Urgent update is selected when the panel opens, and its pane has the label "Do this first" (`cardLabel(tab: .urgent, index: 0)`).
- O3. The Health tab leaves Settings and becomes the status view of the panel (stage 2).
- O4. The time of the last scan moves from the header to the status line at the bottom of the list.
- O5. A ready update is an "Update" button in the header, in every state.
- O6. The ignore note is a small note with "Undo" above the action bar.
- O7. Only the headings of a threat have a color: "Used in real attacks" and "Malicious package" (red), "Critical flaw" (apricot).
- O8. "Keep open in a window" (stage 3).

My calls:
- M1. Build order: step 0, the thin slice, the other panel tasks, one switch, one delete; then stages 2, 3 and 4. Builders work one after the other.
- M2. Docker group: no "Ignore" for the group (`showsIgnore`, the engine refuses it). Ignore is on one entry, as today.
- M3. The progress line shows only with news (`showsProgress`), as today.
- M4. Groups: `wholeListGroups` order and titles, with the "Not sure" group. Only the headings of a threat have a color (O7): the three that the owner named, and "Critical flaw in a dev dependency", which is a critical flaw heading and is apricot today (B6; R802 says that this reads O7 more widely).
- M5. The Ignored list goes back to the updates when its last row leaves, as today (owner, 2026-11-18).
- M6. Each tab keeps its own selected row (R543).
- M7. Return presses the main button of the action bar, any one. This is the one point where the prototype wins over today (today Return never opens an app or Claude).
- M8. Docker group: the main entry is open at first, one entry open at a time (R697).
- M9. Plan folders: one open at a time. After 6 folders, a row "Show N more folders" (new, view only).
- M10. A row is the icon, the name and `shortEffort`. The pane title is `rowTitle`, the subtitle `detailSubtitle`; no new words.
- M11. "Fixed lately" in the all clear state lists `ScanOutput.done` with only the data that exists. No "Next scan" row. The status view shows what the Health tab shows today. An Ignored row keeps today's second line. "N lower" comes from `countChips(_:lower: true)`. Search is new: a rule in `Present/` over the name and the place of the updates of all tabs, with no regard to case.
- M12. `PanelModel` in `Present/` replaces `PopoverRouter` at the switch, with its three entry points `show(thing:)`, `show(tab:)` and `openHealth()`.
- M13. When the selected update leaves the list, the model looks at who chose the selection. A selection that the model chose (the first row of a tab, or the row after one that left) moves with no words to the row at the same place, else the last. A selection that the person chose (a click, a key, "Next", a notification click) keeps the gone result of R734 in the pane, with no row selected, until the person presses "Next" (the row at the same place, else the last) or selects a row. So R734, the owner's design of 2026-11-17, stays whole: a person who pastes the command in a terminal and opens the panel again sees "Fixed". R533 (2a), the keep rule of the card's stepper, goes with the pager (O2); its test `aPreviousThingThatIsNotInTheListGivesTheFirst` dies with it.
- M14. A close and a new open keep the selection (the panel closes when the person pastes in a terminal).
- M15. A notification click on a Docker entry selects the group row and opens that entry. A click on an update that is gone shows `goneResult` in the pane with no row selected.
- M16. A held result after "Check again" comes from `CheckController.held`; the row stays at its place with a mark. `CheckController` rules do not change.
- M17. The bottom line: `bottomMessage` keeps its order. The ignore note is drawn above the action bar (O6). The status zone at the bottom of the list shows the first other message with its button, in a box that grows with the sentence; with no message, a lamp, the verdict words and the `checkedAgo` words. A late scan uses the warm color. A running scan shows today's scan words. `mainView` means: the list shows the updates, not the Ignored list. In stage 1 a click on the status line opens the Health tab of Settings, as "Learn more" does today.
- M18. An open Docker entry shows its commands, steps and flaws in place, with "Ignore" and "Check again" for that entry.
- M19. Flaws: the first 5, then "Show all N flaws" in place. This replaces the flaws route.
- M20. Panel size 780 by 580, list 304. On a small screen: height is the lesser of 580 and the room under the icon minus 8, never under 420; width is the lesser of 780 and the visible width minus 8. The fit of the panel to its content goes; `onPanelLeave` stays.
- M21. States with no list (first scan, first scan failed, engine missing, engine needs an update, all clear, an empty tab) fill the pane with today's words.
- M22. Keys: up and down, Return, 1 2 3, `/` and Cmd-F, Cmd-I, Cmd-K, Cmd-Z, Cmd-R, Cmd-comma, Cmd-Q, Escape (first the search, then the Ignored list or the status view, then the panel closes as today). They are a tested key map in `Present/`.
- M23. Look: the tokens of `style.css` (both schemes) sit beside the old `Theme` until stage 2. The system font with named weights (520 to 560 is medium, 600 to 650 is semibold). SF Symbols (`Views/Glyphs.swift`) and the real app icons (`Views/ThingIcon.swift`); no Lucide glyph.
- M24. Tests: new render test files per component, render names with the prefix `panel-`, drawn at the panel size in both schemes. Rules that move keep their tests. The app never runs a command of a thing: it only opens and copies.

Builder (small decisions of this plan):
- B1. Step 0 is two tasks (0a rules, 0b shared views and panel helpers), because one would be too large for one run.
- B2. The new tokens are `PanelTheme` in `Panel/PanelTheme.swift`. In stage 2, after the old `Theme` goes, a separate commit renames `PanelTheme` to `Theme` (one-change-at-a-time).
- B3. `PanelView` takes the init parameters of `PopoverView`, with `model: PanelModel` in place of `router`, so the switch swaps one type.
- B4. The main button of an app, macOS or Safari keeps the short fixed words of the card (`CardOpenWords`, with the name of the app in its tooltip and its spoken label), because the owner chose them on 2026-11-18 (R736: a long app name on the button was the concern). `CardOpenWords` and the case `CardEndButton.open(CardOpenWords, OpenTarget)` stay as they are.
- B5. The pane has one "Copy prompt": in the action bar (the main button, or the menu of "Open in Claude"). **This changes a rule that the owner approved:** R666 (2026-11-12) put "Copy prompt" under the fix of the detail view. That second button goes, because it copies the same text (`cardPrompt` and `fixPrompt` agree) and the action bar is the one place for actions.
- B6. The reason box takes the tone of its heading: red for exploited and malicious, apricot for critical and for `critical_dev` ("Critical flaw in a dev dependency" is a critical flaw heading, and it is apricot today; main session, my call), calm for every other code and for a thing in doubt.
- B7. Height: when the room under the icon is less than 428 points, the panel is 420 points high, its top stays 4 points under the icon, and its bottom may go under the Dock. Nothing covers the menu bar.
- B8. The status zone with a notice (engine missing) or `needsUpdate` shows a red lamp and "Flare needs attention" (`HealthVerdict.attention`), because `bottomMessage` gives nil there.
- B9. While the search field has the focus, only up, down, Return and Escape act; 1 2 3, `/`, Cmd-I, Cmd-K and Cmd-Z leave the key to the field.
- B10. Search results show one list with the tab names as headings (Urgent, High, Low), no color. The Docker group row matches when the group or one of its shown entries matches. The search has its own selection; Escape goes back to the tab and its selection.
- B11. Cmd-I is off when the Docker group is selected (no Ignore for the group, M2); Ignore of an entry is its own button. Cmd-K on the group checks its main entry, as the group card does today.
- B12. The no-code row ("Flare checks no code yet." with "Add folders…") sits at the end of the list column, above the status zone, in the things state and the all clear state.
- B13. Rows of the Ignored list are not selectable; the pane keeps the selection of the shown tab.
- B14. With no action bar (all clear, first scan), the ignore note sits at the bottom of the pane in the same small note.
- B15. `dockerAdvisoryStep` names "Details", which goes (O1). Its words become "Read the advisory of the flaw below: it says which version fixes the flaw.", because the flaws of an open entry show in place (M18).
- B16. The more menu holds "Settings…" (Cmd-comma), "Ignored updates", "Update to Flare <version>…" (only with a ready update, as the gear item today) and "Quit Flare" (Cmd-Q). "Keep open in a window" comes in stage 3.
- B17. Between the delete task and stage 4, `writeTheSiteImages` writes only `site/images/agent.png`. The committed homepage pictures stay as they are, so the homepage shows the old interface until stage 4.
- B18. The status line words are "<verdict words>. Checked <checkedAgo>", for example "Flare is working. Checked 2 min ago". "Checked" is today's header word.

## Rules for every builder

- Read `AGENTS.md` (root) and `app/AGENTS.md` in full before you start. The landmines apply: never run the app, never run `make install`, never open a built app, never run `flare-engine` against the real database, never start a service.
- Read each convention file that the task names. "The base three" are `docs/conventions/comments-explain-why.md`, `docs/conventions/one-change-at-a-time.md` and `docs/conventions/docs-in-simple-english.md`; every task names them. "The test set" is `docs/conventions/tests-sit-beside-the-code.md`, `docs/conventions/tests-earn-their-place.md`, `docs/conventions/tests-check-meaning-not-words.md`, `docs/conventions/prove-each-new-test.md` and `docs/conventions/unit-tests-do-not-sleep.md`.
- Reuse the rule that exists. Each task names the functions in `Present/`, `Check/`, `Ignore/` and `Places/` that it calls. Never write a rule a second time in a view. A new rule goes in `Present/` with a table test; a view holds no decision.
- The app runs no command of a thing. It only opens (`Places/Opener.swift`, `openTarget`) and copies (`Copied`, `dockerCopyText`, `planCopyLines`). Test data names generic things only, because PNG names and fixtures go into Git (`docs/conventions/inventory-stays-on-the-mac.md`).
- Render tests: use `renderPanel` of `PanelTestSupport.swift` (Task 1). It draws at the panel size, in both schemes, and writes `panel-<name>.png` and `panel-<name>-light.png` to `renderFolder()`. Read every PNG that your task renders with the Read tool, compare it with the prototype picture that the task names, and report the differences that you did not fix, with their reason.
- Never commit. The main session reviews each task and commits it with no AI attribution line.
- Verification of every task, all from the repo root:
  - `(cd app && swift test)`. It also compiles the executable target `Flare` (inventory Part E5), so a change that breaks `FlareApp.swift` fails here.
  - `NODE_OPTIONS= node scripts/check-agent-docs.mjs`
  - `go vet ./... && go test -race ./...` (the Go code does not change; it is still the gate).
- A task that adds or changes a file under `app/Sources/FlareKit/` updates the matching section of `app/AGENTS.md` in the same change. Task 1 adds the section `### Panel/: the two-part panel`.

## File structure (stage 1)

New sources, all under `app/Sources/FlareKit/`:
- `Panel/PanelTheme.swift` (tokens, type, sizes), `Panel/PanelView.swift` (the root), `Panel/ListColumn.swift`, `Panel/UpdateRow.swift`, `Panel/IgnoredList.swift`, `Panel/Pane.swift`, `Panel/PaneHeader.swift`, `Panel/ReasonBox.swift`, `Panel/FixSection.swift`, `Panel/CommandBox.swift` (the one command box of the panel, Task 3; Tasks 5 and 6 use it, and `CodeBlock` stays for Settings until stage 2), `Panel/FlawList.swift`, `Panel/ActionBar.swift`, `Panel/CheckBanner.swift`, `Panel/GonePane.swift`, `Panel/SmallNote.swift`, `Panel/PlanPane.swift`, `Panel/DockerPane.swift`, `Panel/ListHeader.swift`, `Panel/StatusZone.swift`, `Panel/CalmPane.swift`, `Panel/SearchField.swift`, `Panel/KeyButtons.swift`.
- `Present/PanelModel.swift`, `Present/PanelRows.swift`, `Present/StatusLine.swift`, `Present/PanelCommand.swift`, `Present/PanelSearch.swift`, plus the files of step 0.

New tests under `app/Tests/FlareKitTests/`: `PanelTestSupport.swift`, `PanelModelTests.swift`, `PanelRowsTests.swift`, `StatusLineTests.swift`, `PanelCommandTests.swift`, `PanelSearchTests.swift`, and the render files `PanelShellRenderTests.swift`, `PanelListRenderTests.swift`, `PanelPaneRenderTests.swift`, `PanelPlanRenderTests.swift`, `PanelDockerRenderTests.swift`, `PanelStatusRenderTests.swift`. `RenderTests.swift` does not grow.

Where each state of inventory Part B goes:

| Rows | Task |
|---|---|
| 1, 2, 3 (notice, needs update, first scan words), 4 to 11 (status zone messages, late scan) | 7 |
| 12 (failed ignore), 18 to 21 (gone, could not check, held, flaws that remain), 38 (no main button) | 4 |
| 13 (no code), 26 (ignored rows, pending rows), 40 (empty tab links) | 2 (40 also 7) |
| 14 (doubt) | 2 (group), 3 (pane) |
| 15, 16, 22, 27, 31, 36, 37 (pane parts) | 3 |
| 28 to 35 (repo plan) | 5 |
| 9 (group view), 23, 24, 25, and the advisory step of 35 | 6 (24 also 9, the notification click) |
| 17, 41 (not checked lists, stale shards, error lines) | 11 (stage 2) |
| 43 (drag helper) | 15 (stage 2) |
| 39 (put aside until tomorrow), 42 (notification data) | no view; the rules of `Presenter.screen(for:pending:now:)` and `Tell/AlertContent.swift` do not change |

## Stage 1: the panel

### Task 0a: Move the rules out of view files that die

**Goal:** Every rule that the new panel, `Present/`, `Settings/` or `Places/` needs, and that lives in a `Views/` file that the delete task removes, moves to `Present/` with no change of behavior (inventory, fact 1 and fact 2 of Part C). A refactor commit, nothing else.

**Files and targets:**

| Rule (today) | From | To |
|---|---|---|
| `checkedAgo`, `firstScanMessage`, `firstScanTileTurns` | `Views/PopoverView.swift` | new `Present/ScanWords.swift` |
| `rowTitle`, `containsWord`, `detailSubtitle` | `Views/ThingRow.swift`, `Views/DetailView.swift` | `Present/RowWords.swift` |
| `DetailView.showsPlan`, `DetailView.otherActions(of:)` | `Views/DetailView.swift` | new `Present/FixPrompt.swift` as free functions `showsPlan(_:)` and `otherActions(of:)` |
| `copiesFixPrompt`, `fixPromptActions(of:)`, `fixPrompt(for:)`, the copy rule of `ActionBlock.copyText` (as `actionCopyText(_:)`) | `Views/DetailView.swift` | `Present/FixPrompt.swift` |
| `RepoPlace`, `RepoActions`, `openPlanFolder`, `repoPlace`, `repoActions`, `editorOpen`, `takesClaudeLink`, `ClaudeLinkPlace`, `claudeAgentFolder`, `claudeLinkPlace`, `claudeLinkFolder`, `claudeCodeOpen`, `ClaudePress`, `claudeCardPress`, `editorMenuName`, `planCopyLines` | `Views/RepoButtons.swift` | new `Present/RepoLinks.swift` |
| `PlanFolding`, `planStartFolder`, `planFolderWords`, `planHeadingWords`, `planStepVoiceOverLabel` | `Views/PlanViews.swift` | `Present/PlanFolds.swift` |
| `DockerGroupView.shownOpen`, `DockerGroupView.lostResult` | `Views/DockerGroupView.swift` | `Present/DockerRows.swift` as `dockerShownOpen(_:in:)` and `dockerLostResult(checked:in:state:)` |
| `CheckAgainLook`, `flawsStillThere`, the `CheckState` extension, `shownCheck`, `offersCardActions` | `Views/CheckViews.swift` | `Present/CheckResult.swift` |
| `allClearWords` | `Views/AllClearView.swift` | `Present/ScanWords.swift` |
| `showsNoCodeRow` (public) | `Views/NoCodeFoldersRow.swift` | `Present/ScanWords.swift` |
| `LevelSquare.word` (the level words, "Not rated") | `Views/FlawViews.swift` | `Present/DetailWords.swift` as `levelWords(_:)` |
| `BottomLineView.lineLimit` (R550: a failed Ignore shows its whole reason) | `Views/BottomLineView.swift` | `Present/BottomLine.swift` as `messageLineLimit(_:)` |

- Update every call site, in the old views too, so the old popover still draws the same. No forwarder stays behind, so `aFailedIgnoreShowsItsWholeReason` in `BottomLineTests.swift` calls `messageLineLimit` in this task.
- Move each rule's tests from `ViewRulesTests.swift` (rows 2 to 11, 13 to 18, 24 to 26, 37, 38, 45 and 46 of inventory C1) to the test file of the target (`RowWordsTests`, `PlanFoldsTests`, `CheckResultTests`, `DockerWordsTests`, a new `ScanWordsTests.swift`, a new `FixPromptTests.swift`, a new `RepoLinksTests.swift`). Test bodies change only in the name of a moved symbol.
- Fix the comments that name the old place: `Places/Opener.swift` (lines that name `fixPromptActions`, `claudeAgentFolder`, `takesClaudeLink`, `claudeCodeOpen`, `claudeCardPress`), `Present/CardSteps.swift`, `Settings/ClaudeDesktop.swift` (line 58, `editorOpen`).

**Must not touch:** any view's drawing, any word, `FlareApp.swift` (it calls `showsNoCodeRow`, which keeps its name). No new test: a move adds none.

**Conventions:** the base three, `one-change-at-a-time` most of all.

**Done when:** `rg -n "func (checkedAgo|rowTitle|copiesFixPrompt|claudeLinkPlace|shownCheck)" app/Sources/FlareKit/Views` finds nothing, and the three gates pass. The old render PNG files are the same as before the task (spot check `popover.png`, `detail-flaws.png`, `repo-plan.png`).

### Task 0b: Move the shared views and the panel helpers

**Goal:** The view pieces that `Settings/`, `Welcome/`, `MenuBar/` and the new panel use, and the two helpers in `Present/PopoverRouter.swift`, move to files that survive. A refactor commit.

| Piece | From | To |
|---|---|---|
| `CodeBlock` (with `isLong`), `CopyButton`, `ShowMoreButton`, `CopiedFlag` | `Views/PlanViews.swift`, `Views/RepoButtons.swift` | new `Views/Controls.swift` |
| `ScanNowButton` | `Views/PopoverView.swift` | `Views/Controls.swift` |
| `ChipFlow` (the flow layout of the chips) | `Views/FlawViews.swift` | `Views/Controls.swift` |
| `onPanelLeave` and its private observer and finder | `Views/PanelFit.swift` | new `MenuBar/PanelLeave.swift` |
| `waitForPanel` | `Present/PopoverRouter.swift` | new `MenuBar/WaitForPanel.swift` |
| `DockerViewState` | `Present/PopoverRouter.swift` | `Present/DockerRows.swift` |

- Move `theHealthOpenWaitsForThePanel` from `PopoverRouterTests.swift` to a new `WaitForPanelTests.swift`. This test does not die in stage 2: `MenuBarController` (pending show and retry) still calls `waitForPanel`. Inventory C2 says it dies; that line is wrong.
- Move `thePopoverLetsGoWhenItsPanelLeaves` from `PanelFitTests.swift` to a new `PanelLeaveTests.swift`.
- Move `aLongCommandShowsFourLines` (the rule `CodeBlock.isLong`, row 9 of inventory C1) from `ViewRulesTests.swift` to a new `ControlsTests.swift`. Task 0a left it, because `CodeBlock` moves in this task.
- Fix the comments of `MenuBarController.swift` that name `fitsPanelToContent` only if this task makes them false (it does not; the switch does).

**Must not touch:** behavior, words, `FlareApp.swift`.

**Done when:** `Views/PanelFit.swift` holds only the fit; `Present/PopoverRouter.swift` holds only `PopoverRouter` and `Route`; the three gates pass.

**Conventions:** the base three; the test set only for the two moved tests (no new test).

### Task 1: The thin slice

**Goal:** One look at the new panel before the other tasks start: the tokens, the selection model, the fixed shell, the rows of the shown tab and the pane of one app, drawn in both schemes at 780 by 580. The main session compares the PNG files with `shots/dark.png` and `shots/light.png` and says go or change.

**Files:**
- `Panel/PanelTheme.swift`: an enum `PanelTheme` with one color pair for each token of `style.css` (`ink0` to `ink3`, `well`, `line`, `line2`, `hover`, `soft`, `softHi`, `t1` to `t4`, `accent`, `accentHi`, `onAccent`, `accentTint`, `accentLine`, `ember`, `attack`, `attackTint`, `attackLine`, `critical`, `criticalTint`, `criticalLine`, `calmTint`, `ok`, `okTint`, `okLine`, `aging`, `agingTint`), dark from `:root`, light from `.scheme-light`. Make the private `pair` of `Views/Theme.swift` internal so both enums use it, or copy its six lines; builder's choice. A `tokens` list like `Theme.tokens`. Fonts: `PanelTheme.font(_:)` with the sizes of `style.css` (13 body, 12.5 small, 11.5 caption, 15 wordmark, 17 pane title, 12 mono) and named weights only (M23). Sizes: `panelWidth = 780`, `panelHeight = 580`, `panelMinHeight = 420`, `listWidth = 304`, and for stage 3 `windowWidth = 860`, `windowHeight = 606`, `windowListWidth = 320`.
- `Present/PanelModel.swift`: `@MainActor public final class PanelModel: ObservableObject`. In this task only the selection part:
  - `@Published private(set) var selected: [UrgencyTab: Thing.ID]`.
  - `func settle(rows: [UrgencyTab: [Thing.ID]])`: called with the shown row order of each tab at each new screen and at each open. Per tab: a selection that is still listed stays; no selection gives the first row (O2 at the first open), marked as the model's choice; a selection of the model that left gives the row at its old index in the previous rows, else the last; a selection of the person that left becomes `gone[tab]` (the ID and its old index) with no selected row (M13); an empty tab gives nil. It keeps the previous rows for the next call. `moveOn(tab:)` (the "Next" of the gone result) selects the row at the old index, else the last, and clears `gone[tab]`.
  - `func select(_ id: Thing.ID, in tab: UrgencyTab)`: the person's choice; it clears `gone[tab]`.
  - The view calls `presenter.chooseTab` for a tab click, as today; the shown tab stays the presenter's (`shownTab`, R542).
- `Panel/PanelView.swift`: the root. Init parameters of `PopoverView` with `model: PanelModel` in place of `router` (B3); unused parameters are kept for later tasks. Layout: `HStack(spacing: 0)` of the list column (`listWidth`) and the pane, `frame(maxWidth: .infinity, maxHeight: .infinity)`, background `ink1`, list background `ink0` with a 1 point `line` at its right edge. Keep `onPanelLeave` and the `onEnter` duties of `PopoverView.body` (`panelOpen`, `findClaude`, `findDocker`, `chromeAccess?.panelShown`, `checks?.clear()` on leave), copied in full; they run only once the switch makes this view the root.
- `Panel/ListColumn.swift`: the header (mark and "Flare" wordmark only in this task), the three tabs with their counts (`presenter.screen.tabs`) and the dot of a non-empty Urgent tab, and the rows of the shown tab in engine order, in a `ScrollView` that fills the height.
- `Panel/UpdateRow.swift`: 36 points high, radius 8: the 24 point tile (`ThingIcon` with `iconSource`, else the glyph of `Glyph.of(kind:name:)` on a tile), the name (`Thing.name`, medium weight, one line, cut at the end), `shortEffort(thing.effort)` (caption, `t3`, never cut). The selected row has `accentTint`. A click selects.
- `Panel/Pane.swift`, `Panel/PaneHeader.swift`, `Panel/ReasonBox.swift`, `Panel/FixSection.swift`, `Panel/FlawList.swift`, `Panel/ActionBar.swift`: for one app thing only. Header: 44 point tile, the eyebrow only when the selected row is the first row of the Urgent tab, with the words of `cardLabel(tab: .urgent, index: 0)` (O2), the title from `rowTitle` (lead and title joined by a space when lead is not nil), the subtitle `detailSubtitle`. Reason box: `thing.reason.label`, `presenter.sentence(for:)`, the effort label, tone by `ReasonSign.of(thing).code` (B6; exploited, malicious red; critical apricot). "How to fix": `thing.action.steps` as numbered steps, as the detail view shows them today (`visibleSteps` was the filter of the old card; the pane is the detail view). Flaws: the heading "Fixes N flaws", `countChips(thing, lower: true)`, the first 5 rows (`levelWords`, `flawFixedWords`, ID in mono). Action bar (54 points): "Ignore" and "Check again" with words on the left, the main button from `cardEndButton(for:prompt:exists:claude:)` with `cardPromptThing` on the right, with a Return key sign. In this task the buttons draw only; Task 4 wires them.

**States:** the Urgent tab of a small output of 6 generic updates (one exploited app selected, so the eyebrow shows).

**Tests:**
- `PanelTestSupport.swift`: `renderPanel(_:name:size:)` draws through an `NSHostingView` in a borderless window that is never shown, at `size` (default 780 by 580), once with `.darkAqua` and the dark scheme, once with `.aqua` and the light scheme, at scale 2, and writes `panel-<name>.png` and `panel-<name>-light.png`. It asserts the image size and returns both images. A `HostedPanel` class keeps a `PanelView` in such a window for behavior tests (as `HostedPopover` does today) and gives the pixels of a named rectangle.
- `PanelShellRenderTests.swift`: `panel-slice`.
- `PanelModelTests.swift`, one table test `eachSettleKeepsOrMovesTheSelection`, rows: "the first settle selects the first row", "a selection that stays listed stays", "a selection of the model that left gives the row at its place", "a selection of the model that left from the end gives the last row", "a selection of the person that left becomes gone, with no selected row", "Next after a gone selection gives the row at its place", "a new selection clears the gone one", "an empty tab has no selection", "each tab keeps its own selection" (moves the rule of `eachTabKeepsItsOwnPlace`, R543), "a settle with the same rows changes nothing" (the open of M14).
- `ThemeTests.swift`: add `PanelTheme.tokens` to the check that every color has a light and a dark form (one more row source, no new test function).

**Compare with:** `shots/dark.png` and `shots/light.png`. Known differences to leave as they are and to report: no group headings (Task 2), no progress line (shows only with news, M3), no "Update", search or scan buttons and no status line (Task 7), SF Symbols in place of Lucide glyphs, flat glyph tiles in place of gradients, the title and subtitle words of `rowTitle` and `detailSubtitle` (M10), the flaw rows of the fixture data.

**Must not touch:** `FlareApp.swift`, any old view, `Theme` colors.

**Conventions:** the base three and the test set (see "Rules for every builder"), `inventory-stays-on-the-mac` (generic names in the test output).

### Task 2: The list column

**Goal:** Every state of the list column except the header buttons, the search and the status zone.

**Files:** `Present/PanelRows.swift` (new), `Present/PanelModel.swift`, `Panel/ListColumn.swift`, `Panel/UpdateRow.swift`, `Panel/IgnoredList.swift` (new).

**Rules (in `Present/PanelRows.swift`, with table tests in `PanelRowsTests.swift`):**
- `panelGroups(tab:things:docker:held:press:state:)` gives the groups of a tab: `wholeListGroups(_:docker:)` over the tab's things, with the snapshot of the held thing put back when the new output no longer lists it and `drawsHeldCard` allows it (M16). The place comes from `PanelModel.press`, a `PanelPress` keyed by ID (the tab, the row that was selected, the ID that was checked, the place of the row); it applies only when the press is the one of this held result, and any other held result goes last in its group. `panelSelection(tab:selected:held:state:rows:)` gives the selected row: while a held result of the tab draws and has a row of its own (`held.id`, which is the new ID when the check found the thing under one), the held row is the selection, in the list and in the pane; else the model's selection (rule added in the review of Task 2).
- `headingTone(_ group: ReasonGroup) -> HeadingTone` (`.attack`, `.critical`, `.plain`): `.attack` for the codes exploited and malicious, `.critical` for critical and `critical_dev`, `.plain` for every other code, for `not_sure` and for an unknown code (O7, B6). It replaces the row colors of `ReasonColor` for the panel.
- The flat row order for the model's `settle` and for up and down is the order of the groups.

**States:**
- Group headings with counts (caption, semibold, `t3`, or `attack` and `critical` by `headingTone`). The "Not sure" group (Part B row 14). A group of an unknown code.
- The Docker group row: tile, "Docker images" (its `Thing.name`), the effort of its main entry. Signed by its main entry, as `wholeListGroups` does.
- The held row (Part B row 20): the name in `t3`, and in place of the effort a check glyph and "Fixed" in `ok` for `.fixed`, else the effort. It stays until `dismissHeld` (CheckController rules).
- The progress line under the tabs, only on Urgent and only when `showsProgress(presenter.progress)`: "N of M fixed" (and "· K ignored" as today) with a bar.
- An empty tab (Part B row 40): the list shows `UrgencyTab.emptyTitle`; the pane shows the same block with the row to `emptyTabLink(from:tabs:)` and the "Ignored · N" row (M21). Draw that pane block here, in `Panel/CalmPane.swift`.
- "Ignored N" at the end of the list (`presenter.ignoredCount`); a click shows the Ignored list.
- The Ignored list (Part B row 26): a back row "‹ Ignored N" at the top; rows from `ignoredRows(output:pending:tab: nil)` with today's second line (tab name, "by your agent"), and "Show again" (`IgnoreController.showAgain`, or the Undo of a pending row, as `showAgainAction` of `PopoverView` does). It goes back to the updates when its last row leaves (M5). Rows are not selectable (B13).
- The no-code row (Part B row 13, B12) at the end of the list, from the `noCodeFolders` parameter, with "Add folders…" opening the Folders tab through `settings.front.open` (copy `showFolders` of `PopoverView`).
- A click on a row: `checks?.dismissHeld()` when another row is selected (a step ends a held result), then `model.select`. A click on a row of another tab cannot happen (one tab shows). A tab click: `checks?.dismissHeld()`, `presenter.chooseTab`.
- The list scrolls the selected row into view when the selection changes (`ScrollViewReader`).

**PanelModel additions:** `mode` (`.updates`, `.ignored`), `showIgnored()`, `showUpdates()`, `leaveIgnoredWhenEmpty(rowsLeft:)`, `recordPress(tab:row:checked:)` and `release(tab:)`, which hands the selection of a tab to the model, so that a row that leaves after a press gives the row at its place and no gone result.

**Tests:**
- `PanelRowsTests.swift`: `theGroupsPutTheHeldThingBackAtItsPlace` (rows: fixed thing at index 2, held entry keeps the group row, held with no record goes last, no held changes nothing), `onlyTheThreatHeadingsHaveAColor` (rows: exploited, malicious, critical, critical_dev, reachable, not sure of an exploited thing, unknown code).
- `PanelModelTests.swift`: rows of `theIgnoredListGoesBackWhenItsLastRowLeaves` (moves `theIgnoredViewWithNoRowLeftGoesToTheMainView` and `theIgnoredViewWithRowsLeftStays`).
- `PanelListRenderTests.swift`: `panel-list-groups` (every heading tone, the Docker row, the "Not sure" group), `panel-list-long` (40 Low rows, the list scrolls inside the fixed height), `panel-list-held` (a fixed held row in place), `panel-list-progress`, `panel-list-empty-tab`, `panel-list-ignored` (agent row and pending row), `panel-list-no-code`, `panel-row-long` (a very long name is cut, the effort stays whole).

**Compare with:** `shots/dark.png` (headings), `shots/dark-ignored.png` (#ignored), `shots/dark-fixed.png` (#fixed row). Known differences: the second line of an Ignored row (M11), no "Show again" on an empty list (M5), group order and the "Not sure" group (M4), "Ignored" at the end of the list in place of a link with a chevron icon is fine either way.

**Must not touch:** `wholeListGroups`, `ignoredRows`, `showsProgress`, `emptyTabLink`, `CheckController`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `doubt-means-not-sure` and `hide-only-on-evidence` (the "Not sure" group and the Ignored list show every thing that the screen holds; the panel hides nothing more).

### Task 3: The pane of one update

**Goal:** Every part of the pane of an update that is not a repo with a plan and not the Docker group. The pane scrolls as one; the action bar stays at the bottom.

**Files:** `Panel/Pane.swift`, `Panel/PaneHeader.swift`, `Panel/ReasonBox.swift`, `Panel/FixSection.swift`, `Panel/FlawList.swift`.

**States (Part B rows and Part A names):**
- Header: the tile of a thing in doubt is dashed (row 14); the description line `Thing.about` (row 31); the links "Release notes" (`releaseNotesLink(for:)`, row 30) and, for a repo with no plan, "Dependabot" (`Thing.dependabotURL`, row 29). Links open through `Opener`; no other link opens text of the feed.
- Above the reason box: `UpdatedBox` words from `updateNote(_:outcome:now:)` with no check (row 22; `card-updated`, `card-updated-not-sure`): "Updated to <version> <time>" and "N flaws are still open:" or, in doubt, "may still be open" in the muted look.
- Reason box: label, engine sentence (row 27), `Thing.detail`, the effort label, and "Not checked in the last scan" with `ScanOutput.texts[code]` when `Thing.notChecked` is set (row 16). The host browser note `Thing.note` and its effort "Check for an update" (row 15).
- "How to fix": numbered steps from `thing.action.steps` (as the detail view today), the commands of `thing.action` in `Panel/CommandBox.swift` (new: a `well` box with "Copy", copy only through `actionCopyText` or a copy text that the caller gives, 4 lines and "Show the full command" when `CodeBlock.isLong`), and "Flare never runs a command." under them. "Other fixes" from `otherActions(of:)` (row 36), each with its own steps and commands.
- Flaws (rows 37, M19): heading, chips `countChips(thing, lower: true)` (the "used in real attacks" chip in `attack`), the first 5 rows, then "Show all N flaws" that unfolds the rest in place (state in `PanelModel`, keyed by thing ID, cleared when the selection changes). A row: level square, title, the level word (`levelWords`), "Used in real attacks" in `attack` for an exploited flaw, "Malicious" for a malicious one, the ID in mono, `flawFixedWords` (whole or not at all, `flaw-row-*`), an arrow button that opens `Flaw.url`; context menu "Attack report" (`attackURL`) and "Copy ID".

**Tests:** `PanelPaneRenderTests.swift`: `panel-pane-app` (release notes, description, 3 steps), `panel-pane-browser` (host browser note, flaws with no fixed words), `panel-pane-tool` (reachable, a command, #tool), `panel-pane-not-checked`, `panel-pane-not-sure`, `panel-pane-updated`, `panel-pane-updated-not-sure`, `panel-pane-other-fixes` (Homebrew group and a runtime with another major version, `card-fixes-*`), `panel-pane-flaws-60` (first 5), `panel-pane-flaws-60-all` (unfolded; the pane scrolls), `panel-pane-flaw-malicious`. No new rule, so no rule test; if a builder needs one, it goes in `Present/` with a table test.

**Compare with:** `shots/dark.png`, `shots/dark-browser.png` (#browser), `shots/dark-tool.png` (#tool).

**Must not touch:** any word rule in `Present/DetailWords.swift` and `Present/CheckResult.swift`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `doubt-means-not-sure` (the doubt look of the tile and of the "may still be open" box).

### Task 4: The action bar, check results, gone results and the ignore note

**Goal:** The pane acts: Ignore, Undo, Check again, the main button and Next, with the result in the pane.

**Files:** `Panel/ActionBar.swift`, `Panel/CheckBanner.swift`, `Panel/GonePane.swift`, `Panel/SmallNote.swift`, `Panel/Pane.swift`, `Present/PanelModel.swift`.

**Rules reused:** `showsIgnore`, `offersCardActions`, `shownCheck`, `mainCard(held:stepperCurrent:thing:)` (the selection is the `stepperCurrent` argument), `cardTab`, `drawsHeldCard`, `cardEndButton`, `cardPromptThing`, `cardPrompt`, `claudeCardPress`, `openTarget(for:exists:)`, `goneResult(...)`, `CheckWords`, `updateNote`, `flawsStillThere`, `CheckAgainLook`, `messageLineLimit`, `IgnoreController.ignore`, `IgnoreController.undo` (as `PopoverView.undo`), `CheckController.check(_:shownAt:tab:group:after:)` with the shown tab (so the result is held), `dismissHeld`.

**States:**
- Action bar left: "Ignore" (only `showsIgnore`, an `ignore` controller and no `.fixed` result; Part B row 38 for none), "Check again" (only with `checks`), "Checking" with the ring while it runs (`check-checking`). Right: the main button (B4, B5): open (the words of `CardOpenWords`, the app name in the tooltip, `target.open()`), "Open in Claude" split button with "Copy prompt" in its menu (`claudeCardPress`, R760, R787), "Copy prompt" (`CopyLabel`, "Copied" for 2 seconds), nothing for `.none`. After `.fixed` or `.leftList` the main button is "Next" (`CheckWords.next`), which calls `dismissHeld`.
- "Check again" first calls `model.release(tab:)` and `model.recordPress(tab:row:checked:)` with the shown tab, the selected row and the ID that it checks. A click on any row and a tab change call `checks?.dismissHeld()`. "Next" calls `dismissHeld`; the selection is then the model's row at the place.
- Banners at the top of the pane (rows 19, 20, 21, 22): fixed ("Fixed. <name> has no known flaws now."), partly with the flaws that remain and "and N more", not fixed, doubt ("may still be open", muted), could not check (the 6 reasons of `CheckWords.couldNotCheck`), left the list, the updated forms. A fixed result shows no reason box and no fix, as `#fixed`.
- A held result above the all clear state and after the tab moved (`check-held-all-clear`, `check-held-tab-emptied`): the list keeps the held row (Task 2), and the pane shows the result.
- Gone results (row 18): `PanelModel.gone[tab]` of the shown tab (set by `settle` for a selection of the person that left, M13, and by the click of M15 in Task 9; here a test sets it) shows `goneResult(...)` with its words and button: Next (`moveOn(tab:)`: the row at the place of the gone item, else the last), Show again, Check again. No row is selected while it shows.
- The ignore note (O6, row 12): `SmallNote` above the action bar, "<name> ignored" with "Undo" for 5 seconds; a failed ignore in the attack tone with no Undo and no line limit (`messageLineLimit`). With no action bar it sits at the bottom of the pane (B14).
- After Ignore the row leaves, and the model selects the row at the same place with no gone result: the Ignore press calls `model.release(tab:)` before the output changes, because the small note with "Undo" already says what happened (M13).

**Tests:**
- `PanelPaneRenderTests.swift`: `panel-check-{checking,fixed,partly,not-fixed,doubt-not-fixed,could-not,left,updated-partly}`, `panel-held-all-clear`, `panel-held-tab-emptied`, `panel-gone-{fixed,ignored,no-proof}`, `panel-note-undo`, `panel-note-failed`, `panel-bar-{open,claude,copy,none}`.
- A behavior test with `HostedPanel`: `theNoteGoesAfterItsTime` (an Ignore shows the note in the rectangle above the action bar, `ManualSleep` wakes, the note goes; compare pixels before and after). It replaces `thePopoverGivesTheLineBackWhenTheNoteGoes`, which asserts a height that a fixed panel cannot change.
- `PanelModelTests.swift`: rows "a held fixed thing keeps its place until Next", "Next selects the row at the place of the held row", "after Ignore the row at the same place is selected".

**Compare with:** `shots/dark-fixed.png` (#fixed), `shots/dark-toast.png` (#toast). Known difference: the note is above the action bar, not a toast at the bottom center.

**Must not touch:** `CheckController`, `IgnoreController`, `goneResult`, `cardEndButton`, `claudeCardPress`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `inventory-stays-on-the-mac` (a prompt is copied or opened only on a press, never sent).

### Task 5: The repo plan

**Goal:** The pane of a repo with a fix plan (`showsPlan(_:)`), and the editor button.

**Files:** `Panel/PlanPane.swift` (new), `Panel/PaneHeader.swift`, `Panel/ActionBar.swift`, `Present/PlanFolds.swift` (only "Show N more folders").

**Rules reused:** `PlanFolding` and `planStartFolder` (one folder open, the most urgent first, M9), `PlanStepFolds`, `planNoteSplit`, `planClosingWords`, `planPackageLine`, `planStepCountWords`, `planFolderCountWords`, `planFolderHasRemove`, `planFoldedFolderWords`, `planFoldedNotesWords`, `planFolderWords`, `planHeadingWords`, `planVersionWords`, `manifestWords`, `planCopyLines`, `repoActions`, `repoPlace`, `editorOpen`, `editorMenuItems`, `editorMenuName`, `claudeCodeOpen`, `Copied.agentPrompt`, `CodeBlock`, `CopyButton`, `ShowMoreButton`.

**New rule:** `shownPlanFolders(count:open:limit:showAll:)` in `Present/PlanFolds.swift`: the first 6 folders, plus the open folder when it is later, plus "Show N more folders" (view only state). Table test `aLongPlanShowsSixFoldersAndTheOpenOne` in `PlanFoldsTests.swift`.

**States (rows 28 to 35):** folder rows with counts and "· remove"; the open folder's steps; a step with its command (4 lines and "Show the full command", `CodeBlock.isLong`), "To keep the cooldown of N days:" and its command, packages with "dev", "line N" links (open the file in the chosen editor at the line, plain text with no editor), "Release notes" of a major step, the override snippet with "Show the full snippet", notes that fold, "Optional check", `same_in` and `worktree_note`, the closing line. Header links: "Open in <Editor>" with the menu of other editors and "Open Dependabot on GitHub" (`EditorChooser`, loaded after the pane shows, as today), or the "Dependabot" link with no editor. The action bar main button is `cardEndButton` for the repo (Open in Claude with Copy prompt, R750).

**Tests:** `PanelPlanRenderTests.swift`: `panel-plan`, `panel-plan-step{2,3,4}`, `panel-plan-folded` (24 folders, "Show 18 more folders"), `panel-plan-long` (85 packages), `panel-plan-pip`, `panel-plan-editor`, `panel-plan-no-editor`. Move the click test `aFolderThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed` to a copy on `PlanPane` at the pane width in `PlanFoldsTests.swift` (the old one goes in the delete task).

**Compare with:** `shots/dark-repo.png`, `shots/light-repo.png` (#repo), `shots/dark-mono.png` (#mono). Known difference: only one folder open (M9).

**Must not touch:** the rules of `Present/PlanFolds.swift` other than the new one, `Present/RepoLinks.swift`, `EditorChooser`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set.

### Task 6: The Docker group

**Goal:** The pane of the Docker group, with entries that open in place.

**Files:** `Panel/DockerPane.swift` (new), `Present/PanelModel.swift`. The words of `dockerAdvisoryStep` change only in Task 9 (B15), because the old group view stays live until then.

**Rules reused:** `presenter.dockerGroup(_:)`, `ShownDockerGroup`, `dockerSections`, `dockerSummaryLine`, `dockerRowContext`, `dockerEntryNotes`, `dockerCommands(of:)`, `dockerCopyText`, `dockerEntrySteps`, `notCheckedRowWords`, `DockerGroup.keeping`, `dockerShownOpen`, `dockerLostResult`, `DockerViewState`, `ignoredRows` filtered to `docker_entry`, `CheckWords.imagesLeft`.

**PanelModel additions:** one `DockerViewState` for the group, set back to `DockerViewState()` (main entry open) when the group row is selected from another row (R697, M8; moves `nextToTheDockerGroupOpensItOnTheEntryOfItsCard`). `openEntry(_:)`.

**States (rows 9, 23, 24, 25, 35):** the summary line, the sections in the order of `dockerSections`, entry rows with their context lines, one entry open: its commands with "Copy" and "In <folder>", its steps, its flaws in place (first 5, "Show all N flaws", M18, M19), and its own "Ignore" and "Check again" (`checks.check` with `group:`). The row "N images that Flare cannot check" with the FROM line and its pull command. Docker off: the section "Docker is not running". Ignored entries with "Show again". The result of a check whose entry left, at the top (`dockerLostResult`). "No Docker entry is left to show" when every entry is ignored. The action bar: no Ignore (M2), "Check again" of the main entry, the main button of the main entry (`cardPromptThing`).

**Tests:** `PanelDockerRenderTests.swift`: `panel-docker`, `panel-docker-open` (third entry), `panel-docker-not-checked-open`, `panel-docker-fixed-at-top`, `panel-docker-advice-{move,files,wait,base-file,long}`, `panel-docker-main-far-down` (the open main entry scrolls into view), `panel-docker-off`, `panel-docker-ignored`, `panel-docker-none-left`. `PanelModelTests.swift`: row "selecting the group opens its main entry".

**Compare with:** `shots/dark-docker.png` (#docker). Known differences: no Ignore for the group (M2), the main entry open at first (M8).

**Must not touch:** `Present/DockerWords.swift`, `Present/DockerRows.swift`, `Present/ShownDockerGroup.swift`, `Present/CardSteps.swift`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `hide-only-on-evidence` (the images that Flare cannot check and Docker off stay in view).

### Task 7: Header, menus, status zone and the states with no list

**Goal:** The list header, the status zone at the bottom of the list, and every state with no list.

**Files:** `Present/StatusLine.swift` (new), `Panel/ListHeader.swift`, `Panel/StatusZone.swift`, `Panel/CalmPane.swift`, `Panel/ListColumn.swift`, `Panel/PanelView.swift`.

**New rule:** `statusLine(message:screen:notice:verdict:now:) -> StatusLine` in `Present/StatusLine.swift`, with the cases `.message(BottomMessage)`, `.scanning`, `.lamp(tone:words:)`. `message` is `bottomMessage(note: nil, screen:mainView:notifications:notice:docker:chrome:)`, with `mainView` true only when the list shows the updates (M17). `verdict` is `healthVerdict(...)` from `healthPage(presenter.output)` and `healthProblems(page:screen:now:)`. Rows of the table test `eachStateGivesItsStatusLine`: a message wins; a running scan with no message gives `.scanning` ("Scanning…"); a notice gives a red lamp and `HealthVerdict.attention` (B8); `needsUpdate` the same; a working verdict gives a green lamp and "Flare is working. Checked 2 min ago" (B18); a late scan (`screen.scanIsOverdue(now:)`) gives the warm tone; no last scan gives the verdict words alone.

**States:**
- Header (Part A `header-*`): the mark (lit when Urgent has things), "Flare", the "Update" pill with the tooltip "Flare <version> is available" (O5, `UpdateLine` words), the search button (Task 8 wires it), the scan button (`arrow.clockwise`, the ring while `screen.scanning`, off with a notice), the more menu (B16). With a notice (row 1): no search and no scan button.
- Status zone (rows 4 to 11): one line of 40 points for `.scanning` and `.lamp`; a box that grows with the sentence for a message, with its button under the sentence: "Learn more" opens the Health tab of Settings at the message's `HealthPart` (stage 1; copy `showHealth` of `PopoverView`), "Turn on" or "Allow" (`notificationsButton`), "Launch Docker" or "Starting Docker…" (`DockerStart`, `dockerLaunch.launch`), "Open Settings" or "Checking the Chrome extensions…" (`ChromeAccess`, `chromeAccess.openSettings`). A click on the lamp line opens the Health tab at `.top`.
- Health request: copy the `healthRequested` and `requestedTab` handlers of `PopoverView.body` onto `PanelView`, reading `PanelModel` (`openHealth()` sets `healthRequested`; `show(tab:)` sets `requestedTab`). Add those members to `PanelModel` now, with the rows of `aClickOnABlindAlertAsksForTheHealthPage` and `showTabClearsTheStackAndAsksForTheTab` moved into `PanelModelTests`.
- States with no list (M21; rows 1, 2, 3): the first scan (the list shows 5 dim rows, the pane the big ring and `firstScanMessage`; the ring turns only by `firstScanTileTurns`), a first scan that failed (the still tile and the "could not finish" words), the engine missing (the pane says the notice in the warning block), the engine needs an update ("Flare needs an update" and its line), all clear (`allClearWords(ignoredCount:noCodeFolders:)`; the list shows "Fixed lately" from `ScanOutput.done`: name and tile, and "Fixed <checkedAgo(doneAt)>" only when `doneAt` exists and `notRecorded` is false, M11; then "Ignored N"; then the no-code row).

**Tests:**
- `StatusLineTests.swift`: `eachStateGivesItsStatusLine` (rows above).
- `PanelStatusRenderTests.swift`: `panel-status-{working,late,scanning,data,error,failed-long,notifications-off,notifications-not-asked,docker-off,docker-launch,docker-starting,chrome,chrome-open-settings,chrome-checking,notice,needs-update}`, `panel-status-checked-{45-min,3-hours,23-hours}` (replaces `header-*`), `panel-first-scan`, `panel-first-scan-failed`, `panel-all-clear`, `panel-all-clear-ignored`, `panel-all-clear-no-code`, `panel-all-clear-fixed-lately`, `panel-update`, `panel-ignored-list-no-notifications-line` (the notifications message does not show while the Ignored list shows; replaces `a-view-opened-on-top`).
- Behavior with `HostedPanel`, replacing the old popover tests (the rules stay): `thePanelFollowsTheLookUpAndTheWait` (R761, as `thePopoverFollowsTheLookUpAndTheWait`, on the status zone rectangle) in `DockerLaunchTests.swift`, and `thePanelChecksOnItsNextShowAndFollowsTheCheck` (R766, R768) in `ChromeAccessCheckTests.swift`, with a `zoneAlone` helper that draws `StatusZone` alone in place of `lineAlone`.

**Compare with:** `shots/dark-first.png` (#first), `shots/dark-clear.png` (#clear), `shots/dark-menu.png` (#menu), `shots/dark-problem-status.png` (#problem, the box), `shots/dark.png` (status line). Known differences: all clear words (M21), "Fixed lately" with fewer rows and no "yesterday" (M11), no "Keep open in a window" item (stage 3), "Learn more" opens Settings in stage 1.

**Must not touch:** `bottomMessage` and its order, `Present/Health.swift`, `DockerLaunch`, `ChromeAccessCheck`, `SettingsFront`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `unit-tests-do-not-sleep` (the hosted tests use the test clock and `eventually`).

### Task 8: Keys and search

**Goal:** The key map and the search.

**Files:** `Present/PanelCommand.swift` (new), `Present/PanelSearch.swift` (new), `Present/PanelModel.swift`, `Panel/KeyButtons.swift`, `Panel/SearchField.swift`, `Panel/ListColumn.swift`, `Panel/ListHeader.swift`.

**Rules:**
- `PanelCommand` (public enum, `CaseIterable`): `up`, `down`, `mainButton`, `tab1`, `tab2`, `tab3`, `search`, `find` (Cmd-F), `ignore`, `checkAgain`, `undo`, `scanNow`, `settings`, `quit`, `escape`. Each has `key`, `modifiers` and `isEnabled(_ state: PanelKeyState)`. `PanelKeyState`: `hasRows`, `mainButton` (Bool), `canIgnore`, `canCheck`, `canUndo` (`ignore.note?.undo != nil`), `scanning`, `notice`, `searchShows`, `searchFocused`, `mode`. Rules: up and down need rows; Return needs a main button; 1 2 3, `/`, Cmd-I, Cmd-K and Cmd-Z are off while `searchFocused` (B9); `/` is off while the search shows (Cmd-F then focuses the field); Cmd-R is off while scanning and with a notice; Cmd-comma and Cmd-Q are always on; Escape is on when the search shows, or the mode is not `.updates`, and off otherwise, so `MenuPanel.cancelOperation` closes the panel as today.
- `panelSearch(_ query: String, tabs: [UrgencyTab: [Thing.ID]], thing:groups:) -> [(UrgencyTab, [Thing.ID])]`: a match is a case-insensitive substring of `Thing.name` or `Thing.location` of a shown update; the Docker group matches when the group or one of its shown entries matches (B10); tab order Urgent, High, Low, engine order inside a tab; an empty query gives nothing.

**States:** the search field under the header (30 points), the results with tab headings, "No update has this name" with "Flare searches the names of all N updates." when nothing matches (prototype words; new state, M11 allows search as new), the search selection (B10), Escape order (M22). The key buttons are hidden buttons, as `PopoverView.keyButtons` (`opacity(0)`, `frame(width: 0, height: 0)`, `accessibilityHidden`). Return, Cmd-I and Cmd-K call the same closures as the action bar.

**Tests:** `PanelCommandTests.swift`: `eachKeyHasItsCommand` (a row per key, the key and the modifiers are the contract), `eachKeyWorksOnlyWhereItCan` (a row per rule above). `PanelSearchTests.swift`: `theSearchFindsUpdatesByNameAndPlace` (rows: name, place, case, an entry finds the group, no match, empty query, tab order). Render `panel-search`, `panel-search-none`.

**Compare with:** `shots/dark-search.png` (#search).

**Must not touch:** `Present/PopoverCommand.swift` (the old popover keeps its keys until Task 10), `MenuBarController`, `FlareApp.swift`, any old view.

**Conventions:** the base three and the test set, `tests-check-meaning-not-words` (the key and the modifiers are the contract; the words of a hidden button are not).

### Task 9: The switch

**Goal:** The app shows the new panel. One commit.

**Files:**
- `app/Sources/Flare/FlareApp.swift`:
  - `let router = PopoverRouter()` becomes `let panel = PanelModel()`.
  - In `AppDelegate.notifier?.onOpen`: `router.show(thing:)`, `router.show(tab:)` and `router.openHealth()` become the same calls on `panel`.
  - `PopoverContent`: `PopoverView(presenter:router:...)` becomes `PanelView(presenter:model:...)` with the same arguments; `.fitsPanelToContent()` goes. `TimelineView`, `UpdateObserver`, `NoCodeObserver` and `.environment(\.iconSource, WorkspaceIcons())` stay.
  - Comments that name the popover's view, the fit or the header time.
- `Present/PanelModel.swift`: `show(thing:)` resolves at the next `settle`: a listed thing selects its row and asks for its tab (`requestedTab`); a Docker entry selects the group and opens the entry (M15); a thing that is not listed sets `gone` and selects no row (M15). `show(thing: nil)` shows the updates. Each clears the search and leaves the Ignored list. Rows in `PanelModelTests`: `aClickOnAThingSelectsItAndShowsItsTab` (moves `aClickOnAThingOpensItsDetail` and `aClickedRowMovesTheCardAndCountsAsAStep`), `aClickOnADockerEntrySelectsTheGroupAndOpensTheEntry`, `aClickOnAGoneThingShowsTheGoneResultWithNoRow`, `aClickWithNoThingShowsTheUpdates` (moves `aClickWithNoThingOpensTheMainView`), `aNewResultKeepsTheClickedThing` (moves `aNewFirstThingShowsWhenThePersonDidNotStep` and `aSteppedPositionStaysOnlyWhileTheThingIsInTheNewList`).
- `MenuBar/PanelPlace.swift`: new `panelSize(icon:screens:) -> CGSize?` (M20, B7): the screen of the icon as `panelOrigin` finds it; width `min(780, visibleFrame.width - 8)`; height `max(420, min(580, icon.minY - visibleFrame.minY - 8))`. `panelOrigin` keeps its rules; for a width wider than the visible frame minus 8 it cannot happen any more, because the width rule comes first. Rows in `PanelPlaceTests.swift` (`eachIconGivesItsPanelSize`): a 14 inch screen gives 780 by 580; a screen whose room under the icon is 500 gives 492 high; a room of 300 gives 420 (B7); a visible width of 700 gives 692 wide; an icon on no screen gives nil. Add rows to `eachIconGivesItsPanelPlace` for a 780 by 580 panel in the middle and near each edge, and the y rows of M20 with the height that `panelSize` gives: a room of 500 gives `y = visibleFrame.minY + 4`; a room of 300 gives a y under `visibleFrame.minY` (B7). The given decision put "the y rule" in `panelOrigin`; this plan puts the height in `panelSize` and keeps the y formula of `panelOrigin` (builder), because with that height the y is right in every case but B7.
- `MenuBar/MenuBarController.swift` `present()`: the size comes from `panelSize(icon:screens:)`, not from `host.fittingSize`; the host fills the panel (set `host.sizingOptions` so that it adds no size limits that fight the frame; builder's choice, with a comment). The comments at the lines that name `fitsPanelToContent` (about lines 75 and 299) and the `MenuPanel` comment on Escape (about line 441, "goes back from an open view") say the new rules. `topLeft(forWidth:)` does not change.
- `PanelView`: renders at 780 by 420 too: `panel-short` (the list and the pane scroll, the action bar and the status zone stay in view).
- `Present/CardSteps.swift`: the words of `dockerAdvisoryStep` (B15), and its test row in `ViewRulesTests.swift` (`theGroupViewDrawsTheStepsOfEachEntry`).

**Old code that stays until Task 10:** `PopoverView`, `PopoverRouter`, `Route`, `NextUpStepper`, `fitsPanelToContent`, `popoverWidth` and their tests still compile and pass. `FlareApp.swift` no longer names any of them.

**Docs:**
- `app/AGENTS.md`: `app/Sources/Flare/` (`PopoverContent` hosts `PanelView`, no fit), `Present/` (the `PanelModel` line in place of the router line, `StatusLine`, `PanelCommand`, `PanelSearch`, `PanelRows`), `MenuBar/` (`panelSize`, the size rule, Escape), `Panel/` (the full section), `Views/` (the old popover is not reached by the app and goes in the next task).
- `README.md` line 151: "the gear menu of the popover" becomes the more menu of the panel; line 166: "with the gear in the popover" becomes "with the more menu (…) of the panel"; line 173: "the popover shows" becomes "the panel shows". The six tabs stay until stage 2.
- `docs/QA.md`: a new section `4bt. The two-part panel, please verify` with the list at the end of this plan. Section 5 and section 4br are not rewritten.

**Must not touch:** `MenuBarState`, `SettingsFront`, `CheckController`, the open and close rules of `MenuBarController`.

**Conventions:** the base three and the test set.

### Task 10: The delete

**Goal:** Remove the old popover and the tests of rules that the approved changes remove. One commit. Every deleted test is named here with the change that removes its rule.

**Source files to delete:** `Views/AllClearView.swift`, `Views/BottomLineView.swift`, `Views/CheckViews.swift`, `Views/DetailView.swift`, `Views/DockerGroupView.swift`, `Views/FlawViews.swift`, `Views/NextUpCard.swift`, `Views/NoCodeFoldersRow.swift`, `Views/PanelFit.swift`, `Views/PlanViews.swift`, `Views/PopoverView.swift`, `Views/RepoButtons.swift`, `Views/TabBar.swift`, `Views/ThenList.swift`, `Views/ThingRow.swift`, `Views/UpdateLine.swift`, `Views/WholeListView.swift`, `Present/PopoverRouter.swift`, `Present/NextUpStepper.swift`, `Present/CardDetails.swift`, `Present/PopoverCommand.swift`.

**Members to delete:** `popoverWidth` (`Views/Theme.swift`); `CardWindow` (`Present/Urgency.swift`); `steppers`, `stepper(for:)`, `stepCard`, `showOnCard`, `cardWindow` and the stepper rebase in `apply` and `applySaved` (`Present/Presenter.swift`); `thenLinkWords`, `isDockerCard` (`Present/CardSteps.swift`); `ReasonColor` and `SeverityMarker` in `Views/Glyphs.swift` if no file uses them. Keep `cardEndButton`, `mainCard`, `cardTab`, `drawsHeldCard`.

**Members that change (O2):**
- `CardOpenWords` and `CardEndButton.open(CardOpenWords, OpenTarget)` stay (B4), and `theCardOpensTheAppInPlaceOfThePrompt` keeps all its rows.
- `cardLabel(tab:index:isGroup:)` becomes `cardLabel(tab:index:) -> String?`: "Do this first" for the first Urgent row, else nil (the tab name and the "Docker images" label went with the card). `theCardSaysDoThisFirstOnlyOnTheFirstUrgentThing` and `theCardLabelNamesTheDockerGroup` become one table with the nil rows. The pane calls it in place of the condition of Task 1.
- `PresenterTests.swift`, `anIgnoreKeepsTheTabTheScanStateAndTheCardPlace`: the card place lines (`stepCard`, `stepper(for:)`) go (O2); the tab and scan state lines stay. Task 4's `PanelModelTests` row "after Ignore the row at the same place is selected" holds the place rule now.

**Views that stay:** `Buttons.swift`, `Controls.swift`, `Glyphs.swift`, `MenuIcon.swift`, `MenuGlyphData.swift`, `ScanRing.swift`, `Theme.swift` (until stage 2), `ThingIcon.swift`.

**Every use of the four names in sources and tests (from a search on the tree of 2026-11-28):**
- `popoverWidth`: `Views/Theme.swift:18`; `RenderTests.swift` (8 uses), `SettingsRenderTests.swift` (4), `ChromeAccessCheckTests.swift` (2), `PlanFoldsTests.swift` (2), `CappedHeightTests.swift` (1), `DockerLaunchTests.swift` (1), `TellRenderTests.swift` (1).
- `PopoverView`: `Views/PopoverView.swift`, `Views/DetailView.swift:83` (`maxScrollHeight`), `FlareApp.swift` (gone after Task 9); tests `RenderTests.swift` (about 40), `SettingsRenderTests.swift:179, 777`, `TellRenderTests.swift:36`, `ChromeAccessCheckTests.swift:134, 136, 143`, `DockerLaunchTests.swift:272, 276, 300, 303`, `BottomLineTests.swift:232`, `CappedHeightTests.swift:64`.
- `PopoverRouter`: `Present/PopoverRouter.swift`, `FlareApp.swift:338` (gone after Task 9); tests `PopoverRouterTests.swift`, `PopoverCommandTests.swift:89`, `CappedHeightTests.swift:62`, `TellRenderTests.swift:37`, and the render and behavior tests above.
- `fitsPanelToContent`: `Views/PanelFit.swift`, `FlareApp.swift:123` (gone after Task 9), the comments of `MenuBarController.swift` (fixed in Task 9); tests `PanelFitTests.swift`.
- After the task, `rg -n "popoverWidth|PopoverView|PopoverRouter|fitsPanelToContent|NextUpStepper|CardWindow|Route\b" app` finds nothing but dated comments, which the builder rewrites.

**Test files to delete or trim, with the change that removes each rule:**

| Test | Change |
|---|---|
| `PanelFitTests.swift` (6 tests, after Task 0b moved the seventh) | M20, the fixed size: no fit of the panel to its content |
| `CappedHeightTests.swift` (1) | M20 and O1: no capped scroll, no route |
| `PopoverRouterTests.swift`: `nextFromAGoneItemDropsItsViewsAndOpensTheNextDetail`, `nextToTheViewUnderTheGoneItemDoesNotOpenItTwice`, `anotherViewOnTopStaysWhenNoIgnoredRowIsLeft` | O1, the route stack and Back. The other rows moved in Tasks 2, 6, 7 and 9; delete the file. |
| `PopoverCommandTests.swift`: `theViewFadesWithReduceMotion`, `onlyAViewThatOpensSlidesIn` | O1 (no route motion) |
| `PopoverCommandTests.swift`: `eachKeyHasItsCommand`, `eachKeyWorksOnlyWhereItCan` | replaced by `PanelCommandTests` (M22; `openCard` and `back` go with O1) |
| `NextUpStepperTests.swift`: `oneThingShowsNoButtons`, `noThingShowsNothing`, `stepsForwardToTheLastAndStopsThere`, `previousStopsAtTheFirst`, `theCardWindowHoldsTheThreeAfterTheCard`, `theCardWindowFollowsTheShownTabAndItsStep` | O2, the card and its pager (and "Then", which goes with the card) |
| `NextUpStepperTests.swift`: `aPreviousThingThatIsNotInTheListGivesTheFirst` | O2: the pager and its stepper go, and with them the keep rule R533 (2a); M13 is the rule of the list |
| `NextUpStepperTests.swift`: the other three | moved to `PanelModelTests` in Tasks 1 and 9 |
| `CardDetailsTests.swift` (5) | O2, the card's details block |
| `ViewRulesTests.swift`: `theLinkUnderThenCountsTheThingsAfterItsRows`, `theCardLabelNamesTheDockerGroup` | O2 (the card, "Then", the group card label) |
| `RowWordsTests.swift`: `theWordsOfARowFitWholeAndAnUnknownLabelIsCut` | M10, the row has no reason sign |
| `RowWordsTests.swift`: `onlyAnAttackIsRedAndOnlyCriticalIsApricot`, `aDoubtColorsOnlyTheGlyphOfTheReasonLine` | O7, replaced by `onlyTheThreatHeadingsHaveAColor` (Task 2) |
| `BottomLineTests.swift`: `thePopoverGivesTheLineBackWhenTheNoteGoes` | O6, replaced by `theNoteGoesAfterItsTime` (Task 4) |
| `DockerLaunchTests.swift`: `thePopoverFollowsTheLookUpAndTheWait`, `HostedPopover` | replaced in Task 7 (R761 stays) |
| `ChromeAccessCheckTests.swift`: `thePopoverChecksOnItsNextShowAndFollowsTheCheck`, `lineAlone` | replaced in Task 7 (R766, R768 stay) |
| `TellRenderTests.swift` (whole file, 10 names) | replaced by `panel-status-notifications-*` and `panel-ignored-list-no-notifications-line` (Task 7); `a-view-opened-on-top` goes with O1 |
| `SettingsRenderTests.swift`: `theHeaderKeepsCheckedNextToTheGear` (3 names) | O4, the time moves to the status line |
| `SettingsRenderTests.swift`: the test of `footer-learn-more-long-error` | M17, the message box grows (replaced by `panel-status-failed-long`) |
| `PlanFoldsTests.swift`: the old `aFolderThatOpensDoesNotTakeTheFoldsOfTheFolderThatClosed` with `FoldingPlan` and `FoldingWindow` on `PlanSection` | replaced in Task 5 |
| `RenderTests.swift`: every test that draws an old view (all names of inventory A1 except `icon-*`) | O1, O2 and M17; the panel renders of Tasks 1 to 9 replace them |

- `RenderTests.swift` keeps `eachCheckoutHasItsOwnRenderFolder`, the `icon-*` renders and `writeTheSiteImages`, which writes only `agent.png` until stage 4 (B17).

**Docs:**
- `app/AGENTS.md`: the `Views/` section names only the files that stay; the test line names the new render files; the `Present/` lines of `PopoverRouter.swift`, `CardDetails.swift` and `PopoverCommand.swift` go; the `Check/` line ("until Next, a step, a tab change") says "a row change" for "a step".
- `TODO.md`: section 1 (the popover redesign) and the lines that describe the card, "Then", the header time or the detail view get one line each: "Replaced by the two-part panel (plan 2026-11-28)."
- `docs/QA.md`: section 4bt names the render folder and the new render names. The step of the section that names `theDetailOfAMonorepoFoldsItsFolders` (about line 1191) gets "(test removed with the old popover; see `panel-plan-folded`)"; no other old section is rewritten.

**Must not touch:** `Settings/`, `Welcome/`, `Watch/`, `Theme` colors.

**Conventions:** the base three and the test set (`tests-earn-their-place`: a test whose rule stays is moved, never dropped).

### Stage 1 close

The main session runs the review pass of `AGENTS.md` ("Conventions") on the whole stage. The rulings R796 to R819 and item 72 of section 4 of `docs/DECISIONS.md` exist already; a decision that the build adds becomes a new ruling after R806, and item 72 names it.

## Stage 2: the status view and the new look

Shorter tasks; each follows the builder rules above.

- **Task 11. The status view.** New rule `statusViewRows(page:screen:reason:now:)` in `Present/Health.swift` from `healthVerdict`, `freshness`, `healthProblems`, `problemNote`, `notCheckedRows`, `feedLine`, `dataAgeValue`, `reasonWords` (`Engine/ScanReason.swift`), `offersScanNow`, `technicalDetails`. New `Panel/StatusPane.swift`: verdict with the light, the facts, "Problems" and "What Flare did not check" (Part B row 17, row 41) as rows that open to their raw lines, "Copy the technical details" and "Scan Now" (only `offersScanNow`) in the action bar. `PanelModel.mode` gets `.status`; the status line, "Learn more" (at its `HealthPart`) and `openHealth()` show it; Escape leaves it. Renders `panel-status-view-{clear,aging,old-data,scan-failed,scan-failed-fresh-data,problems,long,no-scan,feed-not-published,feed-and-parts,no-recent-scan,no-recent-scan-scanning,feed-expired,feed-not-read,open,reason,clear-no-reason}`. Compare with `shots/dark-status.png` and `shots/dark-problem-status.png`. Known difference: "Scan now" only when it can help, the "Notes" case and the light stay.
- **Task 12. The Health tab leaves Settings (O3).** `Settings/HealthTab.swift` goes; `SettingsNavigation` loses the Health tab and `healthPart`; five tabs stay. The healthRequested path in `PanelView` and the wait for Settings go (a blind alert shows the status view); `waitForPanel` stays for `MenuBarController`. Delete the `settings-health-*` renders, `settings-top-health` and `appearance-settings-health-*` (O3). `README.md` line 166 ("six tabs") and the Health bullet; `app/AGENTS.md` `Settings/` and `Tell/` (the click on "Flare cannot see"); `Present/` comments that name the Health tab.
  Note of 2026-11-30: Task 11 already removed `healthRequested`, `healthShown()` and the wait for Settings in `PanelView`, and moved `HealthRow` and `HealthProblemKind.rowKey` to `Present/Health.swift` (R818, point 9). The status view is a state of the pane, `PanelModel.status`, not a case of `PanelModel.mode` (R818, point 1). The body of the notification "Flare cannot see" names the Health page in the owner's words (R703); the owner chooses the new words (`docs/DECISIONS.md` section 4, item 72, point 22), and a commit of its own after Task 12 uses the proposal of that point, with a ruling, until the owner answers (R818, point 11).
- **Task 13. Settings in the new look.** Every Settings tab draws with `PanelTheme`; content and words do not change. `SettingsRenderTests` names stay; compare with the Settings window of `index.html`.
- **Task 14. The welcome window in the new look.** `Welcome/WelcomeView.swift` with `PanelTheme`; the five pages keep their content and `welcomeSize`. `WelcomeRenderTests` names stay.
- **Task 15. The drag helper in the new look.** `Watch/AccessHelperPanel.swift` with `PanelTheme` (Part B row 43). No render exists; add `panel-drag-helper` (the content view only, no panel).
- **Task 16. The old tokens go.** First every file that still names `Theme` moves to `PanelTheme`: at least `Views/Buttons.swift`, `Views/Controls.swift`, `Views/Glyphs.swift` (the tile colors) and `Views/ScanRing.swift`; `rg -n "\bTheme\." app/Sources` lists the rest. Then remove the old `Theme` and its rows of `ThemeTests`, and the `Buttons.swift` looks that no view uses. Then a separate commit renames `PanelTheme` to `Theme` (B2).

## Stage 3: Keep open in a window (O8)

- **Task 17. The window.** A `PanelWindowController` in `MenuBar/`: one titled `NSWindow` of 860 by 606 (list 320, `PanelTheme` sizes) with the same `PanelView` content and the same `PanelModel`. It gets its Dock icon through the hold path of `SettingsFront` (a new `holdPanelWindow(_:)` and its end, as `holdWelcome` and `endWelcome`, with rows in `SettingsFrontTests` on the fake system). The open and close rules of `MenuBarController` do not change. `CheckController.clear()` runs at the close of the window, because `onPanelLeave` sees only an `NSPanel`. Render `panel-window`.
- **Task 18. The menu item.** "Keep open in a window" in the more menu of the panel opens the window and closes the panel; in the window the item is "Back to the menu bar", which closes the window. Docs: `app/AGENTS.md` `MenuBar/` and `Settings/` (the front), `docs/QA.md` new section. Compare with the window form of the prototype ("Open as: Window").

## Stage 4: Homepage pictures (last, after the owner's QA)

**The owner parked this stage on 2026-11-28 ("Let's skip the homepage for now") and put it at the end of the list on 2026-11-29 ("Move the homepage pictures to the end of the list to pick it up then once everything is QAd and done").** Task 19 is the last task of the plan. It starts only when stages 1 to 3 are built and the owner has done the live checks of `docs/QA.md` for them and has no open point. Until then the committed homepage pictures stay as they are, so the homepage shows the old interface.

- **Task 19. New site pictures.** `writeTheSiteImages` draws `PanelView` states into `site/images/` (the Urgent tab with the first update, a repo plan, a fixed check), with `agent.png` as today. `site/index.html` gets the new sizes and alt texts that say what each picture shows; `scripts/make-share-image.py` cuts `share.png` from the new picture (run it only for this task, it runs `uv run --with`); `scripts/AGENTS.md` and `release/AGENTS.md` follow. The main session commits; it never pushes, because a push to `main` deploys `site/` (`AGENTS.md`, Cloudflare).

## For the owner: what the renders cannot show (first draft of "please verify")

1. Open the panel from the icon, from a notification click (one update, a Docker entry, a tab, "Flare cannot see") and from "Open Flare". The right row is selected; a Docker entry opens inside the Docker group; an update that is gone shows its result with no row selected.
2. Close and open again: the same row is selected on each tab. Change tabs: each tab keeps its own row.
3. On a small screen, or with a large Dock: the panel is never taller than the room under the icon, never under 420 points, and its top stays under the icon.
4. Keys: up and down move the selection and the list scrolls to it; Return presses the main button (also "Open in Claude" and "Open <app>"); 1 2 3; `/` and Cmd-F open the search with the focus in it; while you type, 1 2 3 and Cmd-Z go to the field; Cmd-I, Cmd-K, Cmd-Z after an Ignore; Cmd-R; Cmd-comma; Cmd-Q.
5. Escape: it closes the search, then the Ignored list, then the panel.
6. Focus: after a click on a row, the keys still act on the list; the search field shows its focus ring.
7. Scroll: a long list, a pane with 60 flaws, a repo with 24 folders and the Docker group; the action bar and the status zone stay in view.
8. Hover: rows, buttons and links show their hover fill; tooltips of the "Update" pill, the scan button and the main button.
9. The more menu and the menu of "Open in Claude": open one, then click outside. The panel closes as before (lost key with a menu open), and a click on the icon right after does not open it again by mistake.
10. Copy a command, paste it in a terminal (the panel closes), open the panel again: the same update is selected.
11. Text selection: the pane title, the steps and the commands can be selected and copied.
12. Ignore an update, then Undo within 5 seconds; let a note run out. Show again from the Ignored list until the list is empty: it goes back to the updates.
13. Check again on an app that you updated: the row stays with "Fixed" until Next.
14. Each message of the status zone, as it comes: old data, a failed scan, notifications off ("Turn on" or "Allow"), Docker off ("Launch Docker"), the Chrome note ("Open Settings", then the drag helper).
15. Light and dark appearance, and the "Appearance" setting.
16. VoiceOver reads a row (name and effort), the tabs with their counts, and the main button.
