# UI Redesign Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Scale:** 15 tasks, in the 10 build steps of the proposal (section 7). Task 0 is step 0; Tasks 1 and 2 are step 1 (the keys of step 1 move to Task 3, because they need the gear menu and the routes); Task 3 is step 2; Task 4 is step 3; Task 5 is step 4; Task 6 is step 5; Tasks 7 to 10 are step 6; Task 11 is step 7; Task 12 is step 8; Task 13 is step 9 (only when the owner wants it); Task 14 is the docs. Two tasks touch Go: Task 8 (`agent setup --format json`) and Task 11 (the notification words). Run it subagent-driven: one implementer per task, a review after each task, one review of the whole change before the owner's check (`docs/QA.md` section 4ah, which Task 14 writes).

**Goal:** the approved redesign of the Flare app: one job for each view, one accent for one job, red only for a real attack, a fact once in a view, long views folded, and the look and keys of a Mac app.

**Architecture:** the app keeps its model (things, tabs, one card first) and its engine output. Each view change rests on a pure function that the tests pin (the reason color, the bottom line, the keys, the folds, the Health verdict, the notification look), and the views draw what those functions give. The render tests are how a change is seen: each task ends with renders of the views it changed, and the reviewer looks at the PNG files next to the mockups.

**Tech Stack:** Swift 6.1 and SwiftUI (macOS 15 and later), Swift Testing; Go for the two engine changes.

**Spec:** `docs/design/ui/2026-11-16-redesign-proposal.md` (approved by the owner on 2026-11-16 with every owner decision that its section 6 changes). It is the authority; read it with this plan. Also read the audit `docs/design/ui/2026-11-16-ux-audit.md`, open the mockups `docs/design/ui/mockups-2026-11-16/` (each task names its page) and the renders in `mockups-2026-11-16/before/`. The Check again design `docs/superpowers/specs/2026-11-16-check-again-design.md` and rulings R671 to R675 stay in force.

**Precondition:** the plan was checked against `main` at `d0f3be9`. At that time release Task 1 had open changes in `AGENTS.md`, `scripts/build-app.sh`, `scripts/app-plist.sh`, `scripts/app-version.sh` and `scripts/appplist_test.go`. Two plans change app files: release Tasks 2 and 3 (`docs/superpowers/plans/2026-11-16-releases.md`: `PopoverView.swift`, `AboutTab.swift`, `SettingsView.swift`, `FlareApp.swift`, `RenderTests.swift`, `SettingsRenderTests.swift`) and the Docker pull advice plan (`DockerWords.swift`, `RowWords.swift`, the engine texts). Run this plan after them, or rebase each task on their commits. The tree must have no open change in a file that a task commits before that task starts.

## Global Constraints

- Read `AGENTS.md` (the `app/` row, the landmines, the verification) and every file in `docs/conventions/` before you write code, tests or docs. Each task names the conventions that it touches most.
- Never run the installed app, `build/Flare.app`, `make install` or `make notarize`. No test reads the owner's engine database or calls the network. Swift tests use the fakes of `TestSupport.swift` (`ScriptedRunner`, `TestClock`, `Gate`, `FakeSettingsRunner`, `fake-engine.sh`).
- Kept by the owner (proposal section 2): things, tabs Urgent, High and Low with counts and the red dot, one card first, the four card buttons in their order ("Details" with tooltip "View finding", the icons "Ignore" (`eye.slash`) and "Check again" (`arrow.clockwise`), "Copy prompt" at the right), the button as wide as its words and 28 points high, reasons as words with no glyph in rows, short effort words in rows, "Then" with 3 rows and one link, Ignore with "Undo" for 5 seconds and "Show again", the five Check again results and their words except "Next thing", the time of the last scan next to "Scan now", the data age warning and "Learn more", the pinned top of the detail view, "How to fix" before "What this fixes", "Flare never runs a command." under the fix, "Copy prompt" in every detail view except the Docker group, the description of an app in the top, each flaw's ID and link, the Docker sections of mockup A (R569), the Settings parts the owner chose, R69, the dark look and the colors of `Theme.swift`, the menu bar glyph and its orange dot.
- Anti-goals (proposal 1): the main view never shows a tier name, "KEV" or "CVE" (the Check again box is the one exception); the app never runs a command; nothing leaves the Mac; a change of look never hides a finding: a folded part is one click away and its row says how much it holds (`hide-only-on-evidence.md`).
- No change to the engine's JSON output, except the two engine needs of proposal section 7 (Tasks 8 and 11). `SchemaVersion` stays 4.
- Text: four styles only (proposal 4.1): Title 15 semibold; Body 13 regular, 13 medium for the name of a row; Small 12 regular, 12 medium in a button, monospaced for a command; Caption 11 regular, 11 semibold for a section name. The system font always. No text in capitals. Tabular figures for numbers in a column.
- Color: no new color. Text uses `text`, `soft`, `muted` and `quiet` only; `faint` is for dots and lines, never for words. Lavender fill is the one main action of a view; lavender text is a link that moves the person; every button that acts is neutral. Warm red only for "Exploited" and "Malicious"; "Critical" (and "Critical (deps)") apricot; every other reason plain; green only for "fixed" and "healthy".
- Buttons: main (lavender fill, at most one in a view), neutral (soft fill), plain (words only). 28 points high; 24 inside a row or a command block. An icon button is 28 by 28 points with a tooltip and the same words for VoiceOver.
- Motion: a view that opens slides in over 150 ms; with Reduce motion on it fades. A fold grows in place; with Reduce motion on it changes with no animation. Nothing turns with Reduce motion on.
- The word "thing" never reaches the person (proposal 4.6). "Details" means only the detail view.
- Exact words of the proposal and the mockups are in each task. Every other word is a builder choice and is marked so.
- No new test sleeps for real (`unit-tests-do-not-sleep.md`); each new test is seen to fail once (`prove-each-new-test.md`); tests assert outcomes, and exact words only where the proposal fixes them (`tests-check-meaning-not-words.md`). A render test asserts only that the picture exists and has a sensible size, as today.
- Verification before each commit, all three: `go vet ./... && go test -race ./...`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, `(cd app && swift test)`. Each task that changes a view also runs `(cd app && swift test --filter 'RenderTests|TellRenderTests|SettingsRenderTests')` and the implementer looks at the new PNG files next to the mockup page of the task.
- Each task is one commit on `main`: `git add <exact files>`, a plain English sentence as the message, no `Co-Authored-By` line and no AI attribution. Do not push.
- Rulings R690 to R705 (below) are this plan's. Task 14 writes them to `docs/superpowers/rulings.md`; until then cite them in comments by number. Test names state behaviour, never a ruling number.

## Review Focus

1. **A message that matters hidden by one that lasts.** "Notifications are off" or a ready update can last for months; it must never take the one bottom line from a scan error or old data, and the Undo note must give the line back after 5 seconds. Test: Task 3, `bottomLineShowsTheMostSeriousMessage`.
2. **A fold that hides a threat.** A step that holds a malicious package, the note to rotate secrets, or an exploited Docker entry must be in view when its view opens. Tests: Task 6, `thePlanOpensItsFirstStepAndAMaliciousNoteStaysOpen`; Task 5, `theGroupOpensItsFirstEntry`.
3. **A key that fires in the wrong place.** Return and ⌘C act only on the main view with a card, Esc only with a view to go back to, ⌘R not while a scan runs or with a notice, ⌘C not while text is selected. Test: Task 3, `eachKeyWorksOnlyWhereItCan`.
4. **A held check card after the step control moves.** The arrows on the top line of a held card must let it go as the row under the buttons did (R674), and the arrow keys still step. Test: Task 12, `stepControlOfAHeldCardLetsItGo`, and the existing held card tests unchanged.
5. **A Settings pane as a grouped form on macOS 15.** A `Form` scrolls by itself; the window must still open at the pane's height and not as a strip (R662, R676). Test: Task 7, `eachSettingsPaneGivesItsFullHeightToAZeroOffer`, for each of the five panes.

## Rulings this plan makes (Task 14 writes them)

- **R690 (text and color; this changes the look of board D, the font Inter and the reason colors, and the owner decision of 2026-11-12 that a heading of the whole list has the color of its reason; the owner approved it with the proposal on 2026-11-16, section 6 points 3 and 6).** `Theme.font(size, weight)` is gone; every text takes `Theme.text(_ style: TextStyle)` with the four styles, and the system font. `ReasonColor.of` gives `urgent` for `exploited` and `malicious`, `apricot` for `critical` and `critical_dev`, and `soft` for every other code, `not_sure` and `may_be_behind` too. The detail view keeps `notSure` on the glyph of a doubt row only (builder). The Settings window takes `.tint(Theme.accent)`. Cost if wrong: one look change.
- **R691 (buttons, the shared row and the words; this changes the word "Next thing" of the Check again results, approved on 2026-11-16, section 6 point 10).** `FlareButtonStyle(.main|.neutral|.plain, size: .regular|.inRow)`; `ThingRowView` is the one row of "Then", the whole list and the empty tab; a copy shows "Copied" in its button for 2 seconds and adds no line; `CheckWords.nextThing` is "Next" and is the main button of the "Fixed" card; the gone view says "This is no longer on the list."; VoiceOver says "Flare, N urgent items" ("1 urgent item"); the Settings tabs are "Code Folders" and "Agent Access". Cost if wrong: words.
- **R692 (the header, the gear menu and the keys; this changes R132).** The power button leaves the header; the gear is a menu with "Settings…" (⌘,), "Scan Now" (⌘R) and "Quit Flare" (⌘Q). With a `notice` the menu has no "Scan Now". "Scan now" is plain (no fill, no glyph) and shows only in the main header. ⌘Q works in every view as before. The keys of proposal 4.4 are `PopoverCommand` (Task 3), except the arrows, which stay the shortcuts of the card's step buttons (R674). Cost if wrong: Quit is one click further away.
- **R693 (one bottom line; this changes R113, R198, R550 and the stage 3 rule that "Notifications are off" shows in every state; owner approval of section 6 point 7).** The popover has one line at the bottom, one message, from `bottomMessage(...)`, in this order: the Ignore note (5 seconds, every view), an error that stops scans (every view), old or outdated data (every view), a ready update (main view, release Task 2), "Notifications are off" (main view). A failed scan shows "The last scan failed." and its raw text moves to the Health tab (`Screen.footerErrorDetail`); "Learn more" opens Health at the part that the line names. The update is above "Notifications are off" because R678 makes the line the only sign of a scheduled update, and macOS can deny notifications for months (builder). Cost if wrong: a person with two problems sees one until the first is fixed; Health shows both.
- **R694 (tabs, progress line and the empty tab).** A tab with 0 things draws its title and count in `quiet`; the red dot stays. The progress line shows only when `fixed > 0` or `ignoredToday > 0`. An empty tab gives its ways out as `ThingRowView`-style rows ("High" with its count, "Ignored" with its count). Cost if wrong: a person misses "0 of 2 fixed".
- **R695 (the detail view top; this narrows the owner decision of 2026-11-12 that the detail view keeps its column of small glyphs, section 6 point 4; and changes R674 and the owner line of 2026-11-16 "at most 5" for the card only).** The top is the title, the line "reason · effort" of the card, the description, then the glyph column with one row per statement: the reason row with its glyph and sentence only and "Release notes" at its end, the not checked row, the doubt and evidence rows with their whole sentence. No effort row, no reason words on the reason row, no severity square on the icon. The path shows only when `detailShowsPath(thing)` (not an app in `/Applications`), and always in the tooltip of the icon. The open button is as wide as its words and 28 points high, with "Check again" in words next to it; while a check runs that button shows a spinner and "Checking…" in place. The card's red box lists the 3 most urgent flaws then "and N more, in Details". The box of the detail view sits in the pinned top (R532), so it keeps the cap of 5 of today and its "and N more" is a link that opens the flaw page, which lists them all (builder: a box of 60 flaws would push the top past the popover). "How to fix" leaves out the action title when it equals the header title. "Flare never runs a command." sits on the line of "Copy prompt". Cost if wrong: one statement less in the top; the effort is in the header line.
- **R696 (the flaw row).** A flaw is two lines: its title cut to one line (full title in the tooltip), then the level word, "Exploited" when it is, "Likely to be used soon" when it is, and the ID; then "fixed in <version>" only when it is not the version of the thing's title (builder: `flawFixedWords` returns nil then). The whole row opens `url`; a row with `attackURL` has the context menu item "Attack report". The count line becomes chips: the total, then exploited, likely, critical and high when each is above 0; the full flaw page adds "N lower" (medium, low and not rated). Cost if wrong: words.
- **R697 (the Docker group; this changes mockup A of 2026-11-10, section 6 point 2, and narrows R571).** One entry is open at a time; the view opens with the first entry of the first section open. A row is the title in full, a second line with the reason word and the context, and the short effort. The open entry shows its commands, its folder line, its steps, and "Details", the "Ignore" icon and the "Check again" icon. The images that Flare cannot check are one row that opens their list. The group card follows R544: its label is "Docker images" (after "Do this first" when it is the first Urgent thing), and the "1 of 6" of mockup 5.2 is the card's own step position of R704, so the line holds one count only (builder: a second count of entries next to the step position would read as two lists); it shows the first command, then one line "Then N more commands and M steps, in Details." (singulars: builder), and the bold count line moves to the top of the group view. `DockerWords` does not change in this plan. Cost if wrong: one click to see the command of the second entry.
- **R698 (the fix plan of a repo; section 6 point 8).** A step is one row (number, the engine's title, "N packages") until it opens; the first step of each folder is open and opening a step closes the other steps of that folder. A package is one line: name, versions, "dev" and "via <parent>", and the manifest line as a small link "line N". The notes of a `remove` step and the note `RotateNote` stay open; every other note and the override snippet fold under one row each (builder words: "More notes" and the override row of today). "Dependabot" moves into the editor menu as "Open Dependabot on GitHub". The closing line drops ", and press Scan now" (`planClosingWords`), as the MCP layer does (R657). Cost if wrong: a note one click away.
- **R699 (the Settings forms).** Every pane is a `Form` with `.formStyle(.grouped)`; `LabeledContent` for a label with a value; help text only where it adds a fact; the macOS state of notifications is a row only when there is a problem; Code Folders is a list with plus and minus under it and `ContentUnavailableView` with no folder; "Scan Git worktrees" is the next group of that pane. The window opens at the height of the pane (R676 holds for every pane). Cost if wrong: a pane opens as a strip on macOS 15, which QA 4ah checks.
- **R700 (Agent Access; engine need of proposal 7).** `flare-engine agent setup --format json` prints `{"claude_code": ..., "cursor": ..., "codex": ...}`, the three texts of `agent.Snippets`; the text form stays for a terminal. The pane has one switch with its state under it, a picker "Connect an agent" with "Claude Desktop", "Claude Code", "Cursor" and "Codex / ChatGPT", and shows only the setup of the chosen one; "Copy" copies only that. The first choice is Claude Desktop when its button can show, else Claude Code (builder). Cost if wrong: the person picks once more.
- **R701 (Health; open question 2 as the proposal's author called it).** A verdict first: the light of today (R309) and one sentence: "Flare needs attention" with the red light or at least one problem row, else "Flare is working". Then "Last scan", "Vulnerability data" and "Why the last scan ran" as label and value. Then "Problems": one row per kind (the data causes of `dataCauses`, a part that failed, the errors of the output, the last failed scan of `Screen.footerErrorDetail`), each opening to the raw lines of today. Then "Not checked": one row per reason with its sentence and count; a reason with no sentence shows "Other reasons" (builder); no code shows as text. "Copy the technical details" copies every raw line. Cost if wrong: a yellow light that says "Flare is working".
- **R702 (About with the sources; this changes the app part of R420).** Five tabs: General, Code Folders, Agent Access, Health, About. `SettingsTab.sources` is gone. About is a form: the icon, the name, the version line and the contact link; then the update group of release Task 2; then "Data sources": the first 3 sources, then a row "N more sources"; each source row opens to its license, credit line and address; the NVD sentence and the closing line of `SourcesTab` stay word for word and always in view. A source whose license needs its credit in view shows it open (`DataSource.creditInView`), as the implementer finds in `internal/publish/NOTICE.md`; the task report names each one. Cost if wrong: a license credit behind a click.
- **R703 (notifications; the words are the owner's yes of section 6 point 9 and close item 19 of `docs/DECISIONS.md` section 4).** Only an alert plays a sound. Every notification stays `active`: Flare does not use `passive` in this build, because no agent can see whether macOS 15 shows its banner, and the summary must stay in view (builder; the owner may ask for it after QA 4ah). While the popover's panel is open, a summary or a reminder goes to the list only, with no banner; an alert keeps its banner, because R180 records it as told (builder, the safe side). A click on "Flare cannot see" (the app's and the engine's, `flare:blind`) opens the Health tab. Words in the table of Task 11. Cost if wrong: a summary that lights the screen.
- **R704 (the card; section 6 points 1 and 5).** The step control is on the top line of the card, which reads "<label> · N of M" or "N of M": the label is "Do this first" for the first thing of the Urgent tab, "Docker images" for the group card, and "Do this first · Docker images," for the group as the first Urgent thing (mockup 5.2); then the two arrow buttons ("Previous", "Next" as tooltip and VoiceOver label), and the arrow keys as today; the label that repeats the tab is gone; the row under the buttons is gone. After "Copy" on the card, or after the open button of the detail view of that thing, the card shows "Check again" in words and folds "Copy prompt" to its icon, until a check of the thing ends or the thing leaves the output (`FixStarts`, kept for the life of the app). Cost if wrong: the row looks different after a copy.
- **R705 (the plan in a window; open question 3).** Only when the owner asks for it: "Open in a window" at the top of a plan with more than two steps or more than one folder opens a `Window` scene 560 points wide with every step open. Cost if wrong: none until built.

## Where the update line and the About controls go (for release Task 2)

- **Popover:** the ready update is the case `BottomMessage.update(version:)` of the one bottom line (R693), shown in the main view, after old data and before "Notifications are off". Its words are `UpdateWords.ready(version)` and its button `UpdateWords.update`; the button calls `UpdateModel.update()`. The gear menu also has "Update to Flare <version>…" while `ready` is set (builder, a second home).
- **About:** `AboutTab(icon:version:update:)` keeps the signature of release Task 2. The pane is a grouped form; the update controls ("Check for updates" and the switch "Check for updates automatically") are a group "Updates" right under the group with the version, and above "Data sources", only when `update?.isOn` is true.
- **If release Task 2 lands first:** Task 3 turns its `UpdateLine` into the `.update` case and removes the separate line; Task 10 moves its row into the "Updates" group. **If this plan lands first:** Task 3 already defines `.update(version:)` and the `update: String?` input of `bottomMessage` and `GearMenu` (nil until wired); release Task 2 only wires `UpdateModel.ready` into them and gives the words (`UpdateWords` exists only from release Task 2), and adds the "Updates" group to the About form, with no `UpdateLine` view.

## File map

| Task | Files (app paths under `app/`) |
|---|---|
| 0 | `Sources/FlareKit/Settings/AgentTab.swift`, `Views/DockerGroupView.swift`, `Views/ThingRow.swift`, `Views/CheckViews.swift`, `Tests/FlareKitTests/TestSupport.swift`, `RenderTests.swift`, `TellRenderTests.swift`, `SettingsRenderTests.swift`, `AgentModelTests.swift`, `CheckResultTests.swift` |
| 1 | `Views/Theme.swift`, every view file that calls `Theme.font`, `Views/Glyphs.swift`, `Views/ThenList.swift`, `Settings/SettingsView.swift`, `RowWordsTests.swift` |
| 2 | `Views/Buttons.swift` (new), `Views/ThingRow.swift`, `Views/ThenList.swift`, `Views/WholeListView.swift`, `Views/NextUpCard.swift`, `Views/PlanViews.swift`, `Views/RepoButtons.swift`, `Views/DetailView.swift`, `Views/MenuIcon.swift`, `Present/CheckResult.swift`, `Views/PopoverView.swift`, `Settings/SettingsView.swift`, tests |
| 3 | `Present/BottomLine.swift` (new), `Present/PopoverCommand.swift` (new), `Views/BottomLineView.swift` (new), `Views/PopoverView.swift`, `Views/TabBar.swift`, `Views/AllClearView.swift`, `Views/IgnoreNoteView.swift`, `Present/Presenter.swift`, `Present/Health.swift`, `Settings/HealthTab.swift`, `Present/Urgency.swift`, tests |
| 4 | `Views/DetailView.swift`, `Views/FlawViews.swift`, `Present/DetailWords.swift`, `Views/CheckViews.swift`, `Present/CheckResult.swift`, `Views/Glyphs.swift`, tests |
| 5 | `Views/DockerGroupView.swift`, `Present/CardSteps.swift`, `Views/NextUpCard.swift`, `Views/PopoverView.swift`, `Views/DetailView.swift`, tests |
| 6 | `Views/PlanViews.swift`, `Present/PlanFolds.swift` (new), `Views/RepoButtons.swift`, `Views/DetailView.swift`, tests |
| 7 | `Settings/SettingsView.swift`, `Settings/GeneralTab.swift`, `Settings/FoldersTab.swift`, `SettingsRenderTests.swift` |
| 8 | `internal/agent/setup.go`, `internal/agent/setup_test.go`, `cmd/flare-engine/agent.go`, `cmd/flare-engine/agent_test.go`, `Tests/FlareKitTests/Fixtures/agent-setup.json` (new), `Engine/EngineRunner.swift`, `Settings/AgentModel.swift`, `Settings/AgentTab.swift`, tests |
| 9 | `Present/Health.swift`, `Settings/HealthTab.swift`, `HealthTests.swift`, `SettingsRenderTests.swift` |
| 10 | `Settings/AboutTab.swift`, `Settings/SourcesTab.swift` (removed), `Settings/DataSources.swift`, `Settings/SettingsNavigation.swift`, `Settings/SettingsView.swift`, tests |
| 11 | `internal/finding/banner.go`, `internal/finding/blind.go`, `internal/finding/output.go`, `internal/finding/summary.go`, `internal/engine/summary.go`, their tests, `Tell/Notifier.swift`, `Tell/SystemNotifier.swift`, `Tell/AlertContent.swift`, `Present/PopoverRouter.swift`, `Sources/Flare/FlareApp.swift`, `Model/ScanOutput.swift`, tests |
| 12 | `Views/NextUpCard.swift`, `Check/FixStarts.swift` (new), `Views/CheckViews.swift`, `Views/PopoverView.swift`, `Views/DetailView.swift`, `Sources/Flare/FlareApp.swift`, tests |
| 13 | `Views/PlanWindow.swift` (new), `Sources/Flare/FlareApp.swift`, `Views/PlanViews.swift`, tests |
| 14 | `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md`, `docs/design/ui/README.md`, `site/images/*.png` |

### Task 0: Fixes that need no design

Model: Sonnet. Conventions: `tests-earn-their-place.md`, `prove-each-new-test.md`, `comments-explain-why.md`. Rulings: none new; R674 (the turning arrow).

**Files:** see the file map.

**Interfaces:**
- Produces:
  - `func agentStateLine(isOn: Bool, since: Date?) -> String` in `AgentTab.swift` (or `AgentModel`): off: "Your agent gets no data while access is off."; on: "Your agent can read what Flare found." when `since` is nil, else the "On since …" words that the switch row uses today (builder). The setup section shows it in place of the fixed line at `AgentTab.swift` line 138.
  - `struct CheckAgainLook: Equatable { let turns: Bool; let words: String? }` with `static func of(checking: Bool, reduceMotion: Bool) -> CheckAgainLook`: checking without Reduce motion turns and has no words; checking with Reduce motion does not turn and has the words "Checking…"; not checking neither. `CardIconButton` reads `@Environment(\.accessibilityReduceMotion)` and draws from it.
  - `func renderFolder(packageFile: String = #filePath) -> URL` in `TestSupport.swift`: `<temporary folder>/flare-app-renders-<first 8 hex of SHA-256 of the package folder path>`, made on first use. The three render test files use it in place of their own `renderedFolder`, so two worktrees never write to one folder.
- The three `faint` captions (`DockerGroupView.swift` lines 82 and 271, and the " · " text of `RowTitleText` at `ThingRow.swift` line 55) take `Theme.quiet`; a `faint` glyph (the `Chevron` at line 67) stays.

- [ ] **Step 1: Write the failing tests:** in `AgentModelTests.swift`, `theSetupLineFollowsTheAccess`, rows "off", "on with a time", "on with no time"; in `CheckResultTests.swift`, `checkAgainNeverTurnsWithReduceMotion`, rows "checking", "checking with Reduce motion" (no turn, words "Checking…"), "idle"; in `TestSupport.swift`'s own test file (`RenderTests.swift` top), `eachCheckoutHasItsOwnRenderFolder` (two package paths give two folders; one path gives one).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'AgentModelTests|CheckResultTests|eachCheckoutHasItsOwnRenderFolder')`. Expected: FAIL (undefined names).
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests and look at `settings-agent-on.png`, `docker-group-whole.png` and `card-buttons.png` in the new folder, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Fix the Agent Access line, the Check again arrow with Reduce motion, three faint captions and the render folder".

### Task 1: Text styles and reason colors

Model: Sonnet. Conventions: `one-change-at-a-time.md`, `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R690 (changes board D's font and pastel colors; changes the owner decision of 2026-11-12 on the headings), R545.

Mockup: `index.html` (the six rules), `1-popover.html` 1.2, `2-lists.html` 2.1.

**Interfaces:**
- Produces:
  - `enum TextStyle { case title, body, bodyMedium, small, smallMedium, code, caption, captionSemibold }` and `static func text(_ style: TextStyle) -> Font` in `Theme.swift`: 15 semibold; 13 regular; 13 medium; 12 regular; 12 medium; 12 monospaced (system mono, never JetBrains Mono); 11 regular; 11 semibold. `Theme.font(_:_:)`, `Theme.mono(_:)` and `hasInter` are removed, so the compiler finds every text that is not moved. `.monospacedDigit()` on every count in a column (tab counts, group counts, "N of M").
  - `ReasonColor.of(_ code: String) -> Color`: the rule of R690. `ReasonSign.color` uses it for `not_sure` too.
  - `SettingsView` body: `.tint(Theme.accent)`.
- Mapping (builder applies it to each call): a title of a card, detail view or header is Title; steps, rows, form labels and body sentences are Body (13, so most 12-point text grows); a row's name is Body medium; buttons are Small medium; the reason line, a command and the second facts are Small; section names are Caption semibold; second lines and help text are Caption. A glyph (`Image(systemName:)`) keeps its own `.system(size:)`.
- The card label is written as is, with no `.textCase(.uppercase)` and no kerning: "Do this first".

- [ ] **Step 1: Write the failing test** in `RowWordsTests.swift`: `onlyAnAttackIsRedAndOnlyCriticalIsApricot`, rows `exploited` and `malicious` (urgent), `critical` and `critical_dev` (apricot), `reachable`, `out_of_support`, `security_fix`, `may_be_behind`, `not_sure`, `unused`, `build_only`, `a_later_code` (soft). Compare with `Theme` values.
- [ ] **Step 2: Run** `(cd app && swift test --filter RowWordsTests)`. Expected: FAIL (three rows give pastel colors).
- [ ] **Step 3: Implement** `ReasonColor.of`, then `TextStyle` and the removal of `Theme.font`, then every call site by the mapping, then the tint.
- [ ] **Step 4: Run** the render tests; compare `card-middle`, `signs`, `list-urgent`, `detail-flaws` and `settings-general` with the mockup pages, then the three verification commands. Expected: PASS. Most text grows from 12 to 13 points, so the tests that pin a fit or a height can fail: `theHeaderHoldsItsLongestTimeWords` (R238), `PanelFitTests` and `CappedHeightTests`. When one fails because text grew, fix the layout, not the test, and name it in the task report.
- [ ] **Step 5: Commit**: "Use the system font in four styles and keep red for real attacks".

### Task 1b: A light appearance and the Appearance setting (owner request of 2026-11-16)

Model: Opus. Conventions: `comments-explain-why.md`, `tests-earn-their-place.md`, `prove-each-new-test.md`. Ruling: R706 (below). Runs after Task 1, because Task 1 sets the text styles and the reason colors that this task gives a light form.

The owner: "Add one more thing to the UI redesign: light/dark mode theme switch." Today every color of `Views/Theme.swift` is one fixed dark hex value, and `SettingsView` (and the popover) force `.preferredColorScheme(.dark)` (Board D, R193 era). This changes that owner decision of the dark-only app, at the owner's request.

- **R706 (appearance).** Owner request of 2026-11-16 with controller choices. Settings > General gets "Appearance" with three choices: "System", "Light", "Dark" (a segmented picker or a pop-up, as the grouped form of Task 7 shows other choices). The default is "System": the app follows macOS (my call: the standard for a Mac app; the owner can change the default). The choice is kept as `appearance` in the app's defaults, read at launch and applied at once to the popover, the detail views, the Settings window and every render test that names an appearance. Every color of `Theme` becomes a pair (dark, light) that resolves for the current appearance (`NSColor(name:dynamicProvider:)` wrapped as a SwiftUI `Color`), so no view code picks a color by appearance. The light palette keeps the meaning of each token (one accent for the main button, red only for an attack, the reason colors of Task 1) and passes WCAG AA contrast (4.5:1 for text, 3:1 for icons and borders) on its own surface; the dark palette does not change. Menu bar icon: unchanged (it is a template image). Notifications: unchanged (macOS draws them). Cost if wrong: words and colors, which the owner checks in QA 4ah.

**Files:**
- Modify: `app/Sources/FlareKit/Views/Theme.swift`, `app/Sources/FlareKit/Settings/SettingsView.swift` and `GeneralTab.swift` (the picker), the views that force `.preferredColorScheme(.dark)`, `app/Sources/Flare/FlareApp.swift` (apply the choice), the render tests.
- Create: `app/Sources/FlareKit/Settings/AppearanceSetting.swift` (the stored choice, as `NotificationSetting` keeps its switch), its tests.

- [ ] **Step 1: Write the failing tests.** `appearanceSettingDefaultsToSystemAndKeepsTheChoice` (a fresh store gives `.system`; each of the three choices reads back). `everyThemeColorHasALightAndADarkForm` (each token resolves to two different colors under `NSAppearance(named: .aqua)` and `.darkAqua`, except the tokens that are meant to stay equal, named in the test). `theLightPaletteMeetsTheContrastOfItsUse` (text tokens on `surface` and `cardFill` at 4.5:1 or more, icon and border tokens at 3:1 or more, computed from the resolved sRGB values). Render tests draw the main popover, a detail view, the Settings General tab and the Health tab in both appearances.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement** the color pairs, the setting, the picker and its application; remove the forced dark scheme. Task 7 later moves the picker into the grouped General form and keeps it.
- [ ] **Step 4: Run** the three verification commands; look at every render in both appearances. Expected: PASS.
- [ ] **Step 5: Commit**: "Add a light appearance and the Appearance setting".

### Task 2: Buttons, the shared row and the words

Model: Sonnet. Conventions: `tests-check-meaning-not-words.md`, `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R691 (changes "Next thing", section 6 point 10), R552, R543, R571.

Mockup: `1-popover.html` 1.2 and 1.4, `2-lists.html` 2.1.

**Interfaces:**
- Produces:
  - `struct FlareButtonStyle: ButtonStyle` in `Views/Buttons.swift`, `init(_ look: Look, size: Size = .regular)`, `enum Look { case main, neutral, plain }`, `enum Size { case regular, inRow }` (28 and 24 points high). `struct IconButton: View` (`symbol`, `help`, `action`; 28 by 28; `.help(help)` and `.accessibilityLabel(help)`); `CardIconButton` becomes a use of it.
  - Neutral in place of accent: "Copy", "Copy prompt", the icon buttons, "Undo", "Show again". Main: "Details", the open button of a detail view, "Next" of a fixed card. Plain: "Scan now" (Task 3 moves it).
  - `struct ThingRowView: View` in `ThingRow.swift`: `thing`, `group: ShownDockerGroup?`, `isCard: Bool = false`, `select`; one line of 32 points: icon 20, the name (Body medium, cut in the middle, one place only), the reason word (`SignLabel`) and the short effort in two fixed-width trailing columns (builder widths, measured on the longest words "Critical (deps)" and "Code change"), and a chevron. `ThenRow` and `WholeListRow` are replaced by it; the whole list loses its second line (R552 narrowed; the Docker group row keeps its count line under the name, because it is the summary of many entries).
  - `CopiedFlag(for: .seconds(2))` in every copy button; the button's words become "Copied" while on; `CopiedLine` and the words "Copied. Paste it into a terminal." and "Copied. Paste it into your agent." are gone.
  - Words: `CheckWords.nextThing` is renamed `CheckWords.next = "Next"`; `NextThingButton` draws the main look. `PopoverView.gone` says "This is no longer on the list.". `MenuIcon.accessibilityLabel` says "Flare, 1 urgent item" and "Flare, N urgent items". Settings tab labels "Code Folders" and "Agent Access".
- Existing tests that change: `CheckResultTests` line 194 (`CheckWords.next == "Next"`), `MenuIconTests` rows at lines 154 and 155.

- [ ] **Step 1: Change the two tests** above to the new words, and write `RenderTests.theRowLinesUpItsReasonAndEffort` (a "Then" list with "Exploited", "Critical (deps)" and "No support" rows and a long name).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'CheckResultTests|MenuIconTests|RenderTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests; look at `card-buttons`, `signs`, `list-urgent`, `check-partly`; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Give the app three button looks, one row for a thing and the words of the redesign".

### Task 3: The popover: header, gear menu, keys, tabs and one bottom line

Model: Opus. Conventions: `tests-earn-their-place.md`, `hide-only-on-evidence.md`, `comments-explain-why.md`. Rulings: R692 (changes R132), R693 (changes R113, R198, R550 and the stage 3 detail, section 6 point 7), R694, R193, R238, R548, R676.

Mockup: `1-popover.html` 1.2, 1.5 and 1.6; `2-lists.html` 2.2.

**Interfaces:**
- Consumes: `FlareButtonStyle`, `ThingRowView` (Task 2).
- Produces:
  - `public enum BottomMessage: Equatable { case ignored(IgnoreNote); case error(words: String, part: HealthPart); case data(words: String, part: HealthPart); case update(version: String); case notificationsOff(NotificationsOff) }` and `func bottomMessage(note: IgnoreNote?, screen: Screen, mainView: Bool, update: String?, notifications: MacNotificationsLine?, notice: Bool) -> BottomMessage?` in `Present/BottomLine.swift`: the order of R693; `.update` and `.notificationsOff` only with `mainView`; nothing but the note with `notice`.
  - `Screen.footerErrorDetail: String?`: `Presenter.apply(.failed(message))` sets `footerError` to `Presenter.scanFailedLine` ("The last scan failed.") and `footerErrorDetail` to `message`; every other footer error keeps its words and no detail. The Health tab shows `footerErrorDetail` where it shows `footerError` today. `footerPart` gives `.top` for an error as today.
  - `BottomLineView(message:undo:action:learnMore:)` in `Views/BottomLineView.swift`: one row of at least 40 points; it replaces `IgnoreNoteSlot`, `NotificationsOffLine` and `footer` in `PopoverView`. The note keeps its 5 seconds (R550); when it ends the status comes back, because the function runs again.
  - `public enum PopoverCommand: CaseIterable { case scanNow, settings, quit, openCard, copyCommand, back }` with `key: KeyEquivalent` and `modifiers: EventModifiers` (⌘R, ⌘,, ⌘Q, Return, ⌘C, Esc) and `func isEnabled(_ state: PopoverKeyState) -> Bool`, where `struct PopoverKeyState { route: Route?; hasCard: Bool; cardCopy: String?; scanning: Bool; notice: Bool; textSelected: Bool }`. Each key is a hidden button in `PopoverView` with `.keyboardShortcut` and `.disabled(!isEnabled)`, as the ⌘Q button is today. The arrow keys stay the shortcuts of the card's own step buttons, whose closure lets a held card go (R674); Task 12 moves those buttons, not the keys. Return and ⌘C act on the card that `mainCard(held:stepperCurrent:thing:)` gives, the held card first. `cardCopy` is `cardCopyText(cardLines(...))`, the copy text of the first `.command` line, and nil when the card has none or its check result ends it (`endsTheCard`). `textSelected` reads whether the key window's first responder is an `NSTextView` with a selection (builder).
  - Header: `ScanNowButton` takes the plain look with no glyph and keeps its two labels and width (R238); it shows only in the main header. `GearMenu(scanNow:settings:quit:update:notice:)`: a `Menu` with "Settings…", "Scan Now", "Quit Flare" and their shortcuts shown, and "Update to Flare <version>…" when `update` is set. The power button is gone.
  - `TabBar`: a tab with count 0 is `quiet`. `showsProgress(_ p: UrgentProgress) -> Bool` in `Urgency.swift`: `p.fixed > 0 || p.ignoredToday > 0`. `EmptyTabBlock` gives its way out to a tab and to the ignored list as two rows (title, count, chevron).
- Motion: `enum RouteMotion: Equatable { case slide, fade }` with `static func of(reduceMotion: Bool) -> RouteMotion`; `PopoverView` gives `.transition` from it to a pushed route, with `.easeOut(duration: 0.15)`.

- [ ] **Step 1: Write the failing tests:**
  - `BottomLineTests.swift` (new): `bottomLineShowsTheMostSeriousMessage`, rows: "the note wins over an error", "an error wins over old data", "old data wins over an update", "an update wins over notifications off", "notifications off only in the main view", "an update only in the main view", "a notice shows only the note", "nothing to say gives nil".
  - `PresenterTests.swift`: `aFailedScanSaysItInShortAndKeepsTheRawText` (`footerError == Presenter.scanFailedLine`, `footerErrorDetail == message`; a locked scan has no detail).
  - `PopoverCommandTests.swift` (new): `eachKeyHasItsCommand` (the table of proposal 4.4, the arrows aside) and `eachKeyWorksOnlyWhereItCan`, rows: "Esc needs a route", "Return and ⌘C need the main view and a card", "⌘C needs a command and copies nothing on a fixed card", "⌘C not while text is selected", "⌘R not while scanning or with a notice", "⌘, and ⌘Q always"; `theViewFadesWithReduceMotion` (`RouteMotion.of(reduceMotion: true) == .fade`).
  - `ViewRulesTests.swift`: `theProgressLineShowsOnlyWithNews`, rows "0 fixed and 0 ignored", "1 fixed", "1 ignored today".
  - `RenderTests.swift`: `theBottomLineDrawsEachMessage` (the five cases, and the error with a long raw text that no longer shows), `theHeaderHasOneGear`, `anEmptyTabGivesTwoRows`.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'BottomLineTests|PresenterTests|PopoverCommandTests|ViewRulesTests|RenderTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.** Keep `presentSettings(at:)` and `showHealth()` (R193, R676); the menu item "Settings…" calls `showSettings()`.
- [ ] **Step 4: Run** the render tests; compare `header-scanning`, `popover`, `notifications-off`, `footer-learn-more-long-error`, `tab-empty` with 1.2, 1.5, 1.6 and 2.2; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Give the popover one gear menu, its keys and one line at the bottom".

### Task 4: The detail view of an app, the flaw row and the cap of the check box

Model: Opus. Conventions: `hide-only-on-evidence.md`, `doubt-means-not-sure.md`, `tests-earn-their-place.md`. Rulings: R695 (narrows the owner decision of 2026-11-12, section 6 point 4; changes the cap of R674 and of the owner line of 2026-11-16 on the card), R696, R532, R666, R674.

Mockup: `3-detail.html` 3.1 to 3.4; `1-popover.html` 1.4.

**Interfaces:**
- Consumes: `ReasonSign`, `FlareButtonStyle`, `TextStyle`.
- Produces:
  - `DetailView` header: `ThingIcon` (no `ThingTile` square; tooltip has the path), the title, `DetailReasonLine(thing:)` (the card's "reason · effort" words, which `NextUpCard.reasonLine` uses too), the description; then the glyph column (`why`): the reason row (glyph and `sentence(reason.code)` only, with `WebLinkLabel("Release notes")` at its end), the not checked row, the detail row of `thing.detail` (evidence or doubt) with its whole sentence. The effort row is gone.
  - `func detailShowsPath(_ thing: Thing) -> Bool` in `DetailWords.swift`: false for an app whose path starts with `/Applications/` or `/System/Applications/`; true for every other kind and place.
  - `func howToFixTitle(_ action: Action, headerTitle: String) -> String?`: nil when they are equal.
  - `OpenButton` with the main look, as wide as its words, 28 points; `CheckAgainButton(words: true, ...)` next to it, which shows a spinner and "Checking…" in place while checking (Reduce motion: no spinner turn, words only).
  - `StillThereBox.cardShown = 3` and `StillThereBox.detailShown = 5`; `CheckWords.moreInDetails(_ count: Int) -> String` = "and \(count) more, in Details" for the card; in the detail view "and N more" (`CheckWords.more`) is a link that calls `showFlaws` (R695).
  - `func flawFixedWords(_ flaw: Flaw, thing: Thing) -> String?` (nil when the fixed version is the version of the title, R696) and `struct FlawRow` of two lines; `.contextMenu { Link("Attack report", ...) }` when `attackURL` is not empty.
  - `struct CountChip: Equatable { let words: String; let urgent: Bool }` and `func countChips(_ thing: Thing, lower: Bool) -> [CountChip]` replacing `countsLine`: "5 flaws", "1 used in real attacks", "1 likely soon", "1 critical", "2 high", and with `lower` "N lower".
- [ ] **Step 1: Write the failing tests:** `DetailWordsTests.swift`: `thePathShowsOnlyWhereItTellsCopiesApart` (rows: app in `/Applications`, app in `~/Applications`, runtime, repo, extension); `howToFixDropsATitleThatTheHeaderHas`; `aFlawShowsItsFixedVersionOnlyWhenItDiffers`; `theChipsCountOnlyWhatIsUrgent` (rows: five flaws of the mockup, the 60 flaws page with `lower`, an older thing with only `critical`, a thing whose counts are all 0). `CheckResultTests.swift`: `theCheckBoxCapsItsFlaws`, rows: "the card with 7 still there" (3 shown, "and 4 more, in Details"), "the detail view with 60 still there" (5 shown, the rest behind the link). `RenderTests.swift`: re-run `theDetailOfAnAppWithFlawsRenders`, `theDetailOfAHostBrowserRenders`, `theFullFlawListIsCappedAndNotEmpty`, `theDetailViewDrawsItsCheckButtonAndResult`, `theCardDrawsEachCheckResult` (no new names; they draw the new views).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'DetailWordsTests|CheckResultTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.** The doubt and evidence rows keep every statement (proposal 5.4, "Stays in full").
- [ ] **Step 4: Run** the render tests; compare `detail-flaws`, `detail-browser`, `detail-check-partly`, `flaw-list` and `check-partly` with 3.1 to 3.4 and 1.4; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Calm the detail view of an app and give a flaw two lines".

### Task 5: The Docker group and its card

Model: Opus. Conventions: `hide-only-on-evidence.md`, `tests-earn-their-place.md`, `one-change-at-a-time.md`. Rulings: R697 (changes mockup A of 2026-11-10, section 6 point 2; narrows R571), R544, R562, R569, R571, R674.

Mockup: `5-docker.html` 5.1 and 5.2. Do not edit `DockerWords.swift` (the Docker pull advice plan owns its words).

**Interfaces:**
- Consumes: `ThingRowView`, `IconButton`, `CheckController.check(_:shownAt:tab:group:after:)`.
- Produces:
  - `DockerGroupView` gets `@State private var open: Thing.ID?` with `static func firstOpen(_ group: ShownDockerGroup) -> Thing.ID?` (the first entry of the first section in R569 order), and `checkAgain: ((Thing) -> Void)?` and `check: (Thing.ID) -> CheckState?`. A click on a row opens it and closes the open one. The group's count line (`dockerRowLine`'s words) sits at the top of the view. The not checked images are one row "<N> images that Flare cannot check" (builder plural) that opens their list.
  - `DockerEntryRow` closed: title in full, second line reason word (`SignLabel`) and context, short effort; VoiceOver adds "collapsed" or "expanded". Open: commands with "Copy", the folder line, the steps, then "Details" (main), `IconButton` "Ignore", `IconButton` "Check again", and the `CheckResultView` of that entry under the buttons (builder). A check from the group view is `checks.check(entry, shownAt:, tab: nil, group: nil, after: { nil })`, as the detail view runs it.
  - `cardLines(_ thing: Thing, group: ShownDockerGroup?) -> [CardLine]` for a group: no `.summary`; the first command, then `.moreInDetails(commands: Int, steps: Int)` (a new case) with the words "Then N more command(s) and M step(s), in Details." (builder singulars).
  - The label of the group card is "Docker images" (after "Do this first" for the first Urgent thing, "Do this first · Docker images"); Task 12 adds the step position to the same line (R697, R704).
  - The detail view of a `docker_entry` gets the "Ignore" icon next to "Check again"; no open button, so no main button there.
- [ ] **Step 1: Write the failing tests:** `DockerWordsTests.swift` or `ViewRulesTests.swift`: `theGroupOpensItsFirstEntry` (rows: a group with Dockerfiles first; a group with only "Unused images"; a group whose first entry is ignored and pending); `theGroupCardFollowsTheStepCap` (two commands and one step give the first command and the line with 1 and 1; one command gives no line); `theGroupCardLabelNamesTheGroup` (rows: the group as the first Urgent thing; the group in the High tab). `RenderTests.swift`: `theDockerGroupRenders` and `theDockerGroupWithDockerOffRenders` draw the folded view; new `theDockerGroupDrawsAnOpenEntry` (the third entry open, "1 image that Flare cannot check" folded).
- [ ] **Step 2: Run** `(cd app && swift test --filter 'ViewRulesTests|DockerWordsTests|RenderTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests; compare `docker-group-whole`, `card-buttons-docker` and `docker-row` with 5.1 and 5.2; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Open one Docker entry at a time and cap the group card".

### Task 6: The fix plan of a repo, folded

Model: Opus. Conventions: `hide-only-on-evidence.md`, `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R698 (section 6 point 8), R544, R609, R611, R622, R654, R657, R666.

Mockup: `4-repo-plan.html` 4.1.

**Interfaces:**
- Produces, in `Present/PlanFolds.swift`:
  - `struct PlanStepFolds: Equatable` with `init(folders: [PlanFolder])` (the first step of each folder open), `func isOpen(folder: Int, step: Int) -> Bool` and `mutating func open(folder: Int, step: Int)` (closes the other steps of that folder; a second click on the open step closes it).
  - `func planNoteSplit(_ step: PlanStep) -> (open: [String], folded: [String])`: every note of a `remove` step, and `RotateNote` ("Rotate the secrets on this Mac, because install scripts can already have run.") in any step, is open; the rest is folded. A note is never lost: `open + folded` holds every note once, in order.
  - `func planClosingWords(_ closing: String) -> String`: "Then run your tests, commit X, and press Scan now." becomes "Then run your tests and commit X."; any other text is unchanged.
  - `func planPackageLine(_ p: PlanPackage) -> (versions: String, via: String?)` and the manifest link words "line N" (`manifestWords` gives the shorter form).
- `PlanStepView` closed: number, title, "N packages" ("1 package"); VoiceOver label "Step N, <title>, N packages, collapsed|expanded". `PlanPackageRow` is one line. The override snippet and the folded notes are one fold row each; a fold never holds another fold. "Show all N packages" stays inside an open step.
- `EditorButton` menu gets "Open Dependabot on GitHub" when `RepoActions` has a Dependabot URL; the "Dependabot" `SoftButton` is gone. The editor button is as wide as its words.
- [ ] **Step 1: Write the failing tests** in `PlanWorktreeTests.swift` or a new `PlanFoldsTests.swift`: `thePlanOpensItsFirstStepAndAMaliciousNoteStaysOpen` (rows: one folder of four steps; 24 folders, each with its first step open; opening step 3 closes step 1; a `remove` step whose notes stay open; a `refresh` step whose `RotateNote` stays open and other notes fold); `noNoteIsLostByAFold`; `theClosingLineLeavesOutScanNow` (rows: the engine's line, a line of another form); `theEditorMenuHoldsDependabot`. `RenderTests.swift`: `theDetailOfARepoWithAPlanRenders`, `theDetailOfAMonorepoFoldsItsFolders`, `aStepOf85PackagesIsCapped`, `theButtonsOfARepoRender` draw the folded plan; new `thePlanDrawsAnOpenThirdStep`.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'PlanFoldsTests|PlanWorktreeTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.** "Copy prompt" still copies the whole plan (`Copied.agentPrompt`).
- [ ] **Step 4: Run** the render tests; compare `repo-buttons` and the monorepo render with 4.1; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Fold the fix plan of a repo to one open step".

### Task 7: The Settings forms: General and Code Folders

Model: Opus. Conventions: `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R699, R669, R660, R193, R662, R676.

Mockup: `6-settings.html` 6.1 and 6.2.

**Interfaces:**
- Produces:
  - `GeneralTab` as a `Form` (`.formStyle(.grouped)`): group "Notifications": the switch "Send notifications" (the owner's switch of R669, as mockup 6.1 labels it), the row "macOS does not show Flare's notifications" with the button of `NotificationsOff` (only for `MacNotificationsLine.needed`), "Daily summary" with the time (disabled while the switch is off), and the footer "Flare interrupts only for a flaw that attackers use, or for a malicious package. The rest comes in the daily summary."; group "Scanning": "Scan when something changes" with "New vulnerability data, an app, a repo or Docker." and "Start Flare at login". No sentence that repeats a switch state.
  - `FoldersTab` as a `Form`: group "Folders that Flare checks" with the list and a plus and a minus under it (minus removes the selected folder), footer "Flare reads the lock files in these folders to check your dependencies."; with no folder `ContentUnavailableView("No code folders", systemImage: "folder", description: Text("Add the folders where you keep your projects."))` with the button "Add Folder…"; next group "Scan Git worktrees" with "Off: Flare scans the main checkout of each repo and lists its linked worktrees as not checked." (the On words are the builder's). `problemAtSwitch` (R660) and the unsigned build notice stay under their control.
  - The `SettingsView` frame keeps `settingsWidth`; each pane's height comes from its content (no fixed height).
- [ ] **Step 1: Write the failing tests** in `SettingsRenderTests.swift`: `eachSettingsPaneGivesItsFullHeightToAZeroOffer` (for General, Code Folders and the other panes that exist: the size of the pane offered a height of 0 equals its ideal height and is above 100 points, as `renderMeasured` measures; R676), and renders `theGeneralTabIsAGroupedForm`, `theGeneralTabShowsTheMacOSRowOnlyWithAProblem`, `theFoldersTabShowsTheEmptyView`.
- [ ] **Step 2: Run** `(cd app && swift test --filter SettingsRenderTests)`. Expected: FAIL.
- [ ] **Step 3: Implement.** If a grouped `Form` cannot meet the height test on macOS 15, keep the hand-made rows in the grouped look (a `VStack` of `GroupBox`-like sections) and say so in the task report; the test is the rule, not the `Form` type.
- [ ] **Step 4: Run** the render tests; compare `settings-general`, `settings-general-macos-denied`, `settings-folders` with 6.1 and 6.2; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Make the General and Code Folders panes standard grouped forms".

### Task 8: Agent Access, one agent at a time

Model: Sonnet. Conventions: `tests-earn-their-place.md` (a contract between two programs), `tests-sit-beside-the-code.md`, `comments-explain-why.md`. Rulings: R700, R189, R191.

Mockup: `6-settings.html` 6.3.

**Interfaces:**
- Produces (Go): `AgentSnippets` gets JSON tags `claude_code`, `cursor`, `codex`. `flare-engine agent setup --format json` prints `json.Marshal(agent.Snippets(path))` and a newline; `--format text` (the default) prints as today; another format is exit 64. Usage line: `agent <enable [--app]|disable|setup [--format text|json]>`.
- Produces (fixture): `app/Tests/FlareKitTests/Fixtures/agent-setup.json`, the JSON of `Snippets("/Applications/Flare.app/Contents/MacOS/flare-engine")`. The Go test compares its output with the file; the Swift test decodes it.
- Produces (app): `EngineRunner.agentSetup()` runs `agent setup --format json` and gives `Result<AgentSetup, …>`; `public struct AgentSetup: Decodable, Equatable { claudeCode, cursor, codex: String }`; `public enum AgentChoice: String, CaseIterable { case claudeDesktop, claudeCode, cursor, codex }` with titles "Claude Desktop", "Claude Code", "Cursor", "Codex / ChatGPT"; `AgentModel.setup: AgentSetup?` (in place of `setupLines`), `@Published var choice: AgentChoice`, `func setupText(_ choice: AgentChoice) -> String?` (nil for Claude Desktop) and the lead line of each ("Run this in a terminal:", "Add this to ~/.cursor/mcp.json:", "Add this to ~/.codex/config.toml:", builder for the last two). The control character check of today applies to each text.
- `AgentTab`: the switch "Let agents read what Flare found" with `agentStateLine` (Task 0) under it; group "Connect an agent" with a segmented picker, then the chosen setup with one "Copy", the ChatGPT words under Codex, and the Claude Desktop button and words "Flare installs as an extension of Claude Desktop." under Claude Desktop; footer "Flare does not edit the files of your agent.".
- `writeTheSiteImages` sets `runner.setup` to the fixture's value.
- [ ] **Step 1: Write the failing tests:** Go `cmd/flare-engine/agent_test.go`: `TestAgentSetupGivesEachAgentApartAsJSON` (output equals the fixture bytes; `--format yaml` exits 64). Swift `AgentModelTests.swift`: `theSetupDecodesEachAgent` (the fixture), `eachChoiceGivesOnlyItsOwnText` (rows per choice), `theFirstChoiceIsClaudeDesktopOnlyWhenItsButtonCanShow`. `SettingsRenderTests.swift`: `theAgentTabShowsOneAgent` (Claude Code chosen; Claude Desktop chosen).
- [ ] **Step 2: Run** `go test ./cmd/flare-engine/ -run AgentSetup` and `(cd app && swift test --filter 'AgentModelTests|SettingsRenderTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests; compare `settings-agent-on` with 6.3; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Show the setup of one agent at a time from the engine's JSON".

### Task 9: Health, a verdict first

Model: Opus. Conventions: `hide-only-on-evidence.md` (not checked never means safe), `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R701, R193, R297, R309, R380, R592, R676.

Mockup: `6-settings.html` 6.4.

**Interfaces:**
- Consumes: `Screen.footerErrorDetail` (Task 3).
- Produces, in `Present/Health.swift`:
  - `struct HealthVerdict: Equatable { let light: Freshness?; let words: String; let line: String? }` and `func healthVerdict(page: HealthPage, problems: [HealthProblem], laterScanGaveNoOutput: Bool, now: Date) -> HealthVerdict`: R701; `line` is "<N> problems. Flare can miss a recent flaw." ("1 problem.") when there are problems.
  - `enum HealthProblemKind: Equatable { case data(DataCause), partFailed(area: String), errors(count: Int), lastScanFailed }` and `struct HealthProblem: Equatable { let kind: HealthProblemKind; let words: String; let detail: [String] }`; `func healthProblems(page: HealthPage, screen: Screen, now: Date) -> [HealthProblem]`: one row per kind, in that order; `detail` holds the raw lines of today (the cause words, the error lines, `footerErrorDetail`).
  - `func notCheckedRows(page: HealthPage, sentence: (String) -> String?) -> [(reason: String, words: String, count: Int)]`: the sentence of each reason, else "Other reasons", never the code.
  - `func technicalDetails(page: HealthPage, screen: Screen, now: Date) -> String`: every raw line, for "Copy the technical details".
  - `HealthPart` keeps `.top`, `.failedAreas` (now the "Problems" group) and `.notChecked(reason:)`; `shownPart` and the scroll of R676 keep working.
- `HealthTab`: the verdict with "Scan Now", then "Last scan", "Vulnerability data" and "Why the last scan ran" as `LabeledContent`, then "Problems" (rows that open to a selectable monospaced block), then "Not checked" (rows with sentence and count that open to the inputs), then "Copy the technical details". Each row that opens says "collapsed" or "expanded" to VoiceOver (proposal 4.5).
- [ ] **Step 1: Write the failing tests** in `HealthTests.swift`: `theVerdictFollowsTheLightAndTheProblems` (rows: green and none; yellow and none; red; green with a failed part; no output); `eachProblemKindIsOneRow` (two failed areas give one row; errors and a failed last scan give two); `noReasonCodeShowsAsText` (a reason with no sentence gives "Other reasons"); `theTechnicalDetailsHoldEveryRawLine`. `SettingsRenderTests.swift`: `settings-health-problems` and `settings-health-long` draw the new page; `theHealthTabOpensAtItsPart` stays green.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'HealthTests|SettingsRenderTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests; compare with 6.4; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Start the Health page with a verdict and put the raw lines one click away".

### Task 10: About with the data sources

Model: Sonnet. Conventions: `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R702 (changes the app part of R420), R193.

Mockup: `6-settings.html` 6.5.

**Interfaces:**
- Produces: `SettingsTab` has `general, folders, agent, health, about` (no `sources`); `AboutTab(icon:version:update:)` (the `update` parameter exists only after release Task 2; before it, `AboutTab(icon:version:)`) as a grouped form: group 1 the icon, "Flare", the version line and the contact link; group "Updates" (release Task 2); group "Data sources": the first 3 entries of `DataSources`, then the row "<N> more sources" that shows the rest; each source row opens to its license, credit and address; the NVD sentence and the closing line of `SourcesTab` under the group, always in view. `DataSource.creditInView: Bool` for each source whose license needs it, set from the implementer's reading of `internal/publish/NOTICE.md`. `SourcesTab.swift` is removed; `notice_test.go` still reads the names in `DataSources.swift`.
- [ ] **Step 1: Write the failing tests:** `AboutTabTests.swift`: `theAboutPaneListsEverySourceOnce` (the shown three plus the folded rest equal `DataSources.all`); `aCreditThatMustShowIsOpen` (each source with `creditInView` shows its credit with no click). `SettingsRenderTests.swift`: `theAboutTabRenders` draws the new pane, folded and with one source open; the old Sources render goes.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'AboutTabTests|SettingsRenderTests')` and `go test ./internal/publish/ -run Notice`. Expected: FAIL for the Swift tests.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests; compare `settings-sources` with 6.5; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Put the data sources in the About pane and keep five Settings tabs".

### Task 11: Notifications: sound, levels, clicks and words

Model: Sonnet. Conventions: `tests-check-meaning-not-words.md` (the words are the owner's, so the tests pin them), `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R703 (section 6 point 9), R69, R180, R181, R182, R185, R186.

Mockup: `7-notifications.html` 7.1.

**Interfaces:**
- Produces (Go):
  - `BannerFor` with more than one alert: title "<N> problems need action now" (no period); the body stays.
  - `Blind`: title "No scan has finished for <N> days" or "No new security data for <N> days"; `Action` "Flare can miss new problems. The Health page says why.".
  - `finding.Summary.Top string \`json:"top,omitempty"\``: the action title of the most urgent open due item, from the same open list that counts `Open` (builder: its first item in the summary's rank order). `SummaryBanner` weekly: title "Weekly reminder: <N> problems are still open" ("1 problem is still open"), body "The most urgent: <Top>." when `Top` is set, else "".
  - Existing tests that change: `internal/finding/banner_test.go` (line 28), `internal/finding/blind_test.go` (lines 12, 13, 31, 32, 34), `internal/engine/summary_test.go` (lines 273, 276), `internal/engine/marks_test.go` (line 804), and the rows of `app/Tests/FlareKitTests/AlertContentTests.swift` that read the engine's words (lines 91 to 165). At `d0f3be9` no file of `testdata/golden/`, `app/Tests/FlareKitTests/Fixtures/`, `internal/harness` or `internal/agent` holds these words; search again before you start.
- Produces (app):
  - `public enum NotificationKind: Sendable { case alert, summary, health }` and `NotificationContent.kind`; `scanNotification` gives `.health` when its one alert has `vulnID == "flare:blind"`, else `.alert`; `summaryNotification` `.summary`; `blindNotification` `.health` with the engine's new words.
  - `public enum NotificationTarget: Equatable, Sendable { case main, thing(Thing.ID), health }`; `NotificationContent.target` (`.health` for `.health`); `Notifying.onOpen: (NotificationTarget) -> Void`. `SystemNotifier` stores the kind in `userInfo`. `FlareApp` opens the Settings window on Health for `.health` (through `PopoverRouter.openHealth()`, which the popover's view acts on with `presentSettings(at: .top)`, R193).
  - `struct NotificationLook: Equatable { let sound: Bool; let banner: Bool }` with `static func of(_ kind: NotificationKind, panelOpen: Bool) -> NotificationLook`: sound only for `.alert`; banner always, except `.summary` while `panelOpen`. `post` sets `sound` from it; `willPresent` gives `[.banner, .list]` plus `.sound` from it, or `[.list]` with no banner. No `interruptionLevel` other than the default `active`. `SystemNotifier.panelOpen` is set by the app from `onPanelLeave` and the popover's appear (builder).
- [ ] **Step 1: Write the failing tests:** Go: `TestBannerOfSeveralAlertsSaysNow`, `TestBlindWordsNameNoAppAndPointToHealth` (the two titles and the body), `TestTheWeeklyReminderNamesTheMostUrgent` (rows: with a top item; with none). Swift `AlertContentTests.swift`: `onlyAnAlertHasASound` (rows per kind, panel open and closed), `aBlindAlertOpensHealth` (the app's and the engine's `flare:blind` banner), and the rows that read the old words.
- [ ] **Step 2: Run** `go test ./internal/finding/ ./internal/engine/ -run 'Banner|Blind|Weekly|Summary'` and `(cd app && swift test --filter 'AlertContentTests|TellerTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `TellRenderTests`, then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Let only an alert make a sound and use the owner's words for the notifications".

### Task 12: The card: the step control at the top and Check again after a copy

Model: Opus. Conventions: `tests-earn-their-place.md`, `comments-explain-why.md`. Rulings: R704 (section 6 points 1 and 5), R543, R547, R571, R674.

Mockup: `1-popover.html` 1.2 to 1.4.

**Interfaces:**
- Consumes: `PopoverCommand.previous|next` (Task 3), `IconButton`, `CheckAgainLook`.
- Produces:
  - `NextUpCard` top line: `cardTopLabel(tab:index:isGroup:) -> String?` ("Do this first" for the first Urgent thing, "Docker images" for the group, "Do this first · Docker images" for the group as the first Urgent thing, else nil), then the position "N of M" (after ", " when there is a label) in `quiet` with tabular figures, and two `IconButton`s `chevron.left` "Previous" and `chevron.right` "Next", disabled at the ends. The stepper row under the buttons is gone; the arrow keys stay (`PopoverCommand`).
  - `@MainActor public final class FixStarts: ObservableObject` in `Check/FixStarts.swift`: `func started(_ id: Thing.ID)`, `func hasStarted(_ id: Thing.ID) -> Bool`, `func checkEnded(_ id: Thing.ID)`, `func keep(only ids: Set<Thing.ID>)` (after each output). The card's "Copy" and the detail view's open button call `started`. One instance for the life of the app, in `AppModel`.
  - `struct CardRowLook: Equatable { let checkAgainWords: Bool; let promptAsIcon: Bool }` with `static func of(started: Bool, checking: Bool) -> CardRowLook`: both true when started, also while checking; both false at rest.
  - `CardButtons` draws "Check again" in words (neutral) and "Copy prompt" as `IconButton("sparkles", help: "Copy prompt")` when the look says so.
- [ ] **Step 1: Write the failing tests:** `CheckControllerTests.swift` or a new `FixStartsTests.swift`: `aCopyMakesTheCardOfferCheckAgainInWords` (rows: at rest; after `started`; after `checkEnded`; after `keep(only:)` without the ID); `ViewRulesTests.swift`: `stepControlOfAHeldCardLetsItGo` (the step closure of `mainCardView` with a held fixed card: the held card goes and the stepper does not move; with a held partly fixed card that is the stepper's card: the stepper moves), `theCardLabelSaysOnlyWhatTheTabDoesNot` (rows: first Urgent, second Urgent, first High, the Docker group in High, the Docker group as the first Urgent thing). `RenderTests.swift`: `theCardDrawsItsStepControlOnTheTopLine`, `theCardAfterACopy`; `theHeldCardStaysWhenTheFixEmptiesItsTabOrTheList` and `theGroupCardKeepsItsCheckedEntryUntilNextThing` stay green.
- [ ] **Step 2: Run** `(cd app && swift test --filter 'FixStartsTests|ViewRulesTests|RenderTests|CheckControllerTests')`. Expected: FAIL.
- [ ] **Step 3: Implement.** Extract the step closure of `mainCardView` into `func stepHeldCard(held: HeldCard?, stepperCurrent: Thing.ID?) -> (dismiss: Bool, step: Bool)` so the test can call it. The arrow keys stay on the two step buttons. Update the `NextUpCard` call of `writeTheSiteImages` to the new init.
- [ ] **Step 4: Run** the render tests; compare `card-middle`, `card-buttons` and `check-partly` with 1.2 to 1.4; then the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Move the step control to the top of the card and offer Check again after a copy".

### Task 13: The plan in a window (only when the owner asks)

Model: Opus. Conventions: `comments-explain-why.md`, `tests-earn-their-place.md`. Rulings: R705 (open question 3).

Do not start this task until the owner says yes to open question 3 of the proposal. Task 14 asks it in QA 4ah.

**Interfaces:**
- Produces: `func offersPlanWindow(_ thing: Thing) -> Bool` (more than two steps in a folder, or more than one folder); a `Window("Fix plan", id: "plan")` scene in `FlareApp` that shows `PlanWindowView(thingID:)` 560 points wide, resizable, with every step open (`PlanStepFolds(allOpen: true)`); the button "Open in a window" at the top of the plan section calls `openWindow(id: "plan", value: thing.id)` after `NSApp.activate()` (R193).
- [ ] **Step 1: Write the failing tests:** `offersAWindowOnlyForALongPlan` (rows: one folder of two steps; three steps; two folders); render `thePlanWindowShowsEveryStepOpen`.
- [ ] **Step 2: Run** them. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** the render tests and the three verification commands. Expected: PASS.
- [ ] **Step 5: Commit**: "Let a long fix plan open in a window".

### Task 14: Docs

Model: Sonnet. Conventions: `docs-in-simple-english.md`. Rulings: R690 to R705.

**Files:** `docs/superpowers/rulings.md`, `docs/QA.md`, `docs/DECISIONS.md`, `AGENTS.md`, `TODO.md`, `docs/design/ui/README.md`, `site/images/*.png`.

- [ ] **Step 1: Rulings.** Add the section "UI redesign (2026-11-16)" with R690 to R705 as written in this plan and what the build changed (R705 only when Task 13 ran; else "not built, waits for the owner"). Each ruling that changes an owner decision or a ruling says so in those words (R690, R691, R692, R693, R695, R697, R698, R702, R703, R704).
- [ ] **Step 2: Decisions.** In `docs/DECISIONS.md` section 3, add "2026-11-16 (owner, "UI redesign approved")": the proposal is approved with every owner decision that its section 6 changes, then one line for each of points 1 to 10 (the step control on the top line, one Docker entry open, two heading colors, the narrower glyph column, Check again in words after a copy, the system font and two reason colors, "Notifications are off" only when nothing more serious shows, Dependabot in the editor menu, the four notification words, "Next" as the main button of "Fixed"), and the line "The card's red box lists 3 flaws, then 'and N more, in Details'; this changes the owner line of 2026-11-16 that said at most 5 (R695)." Close item 19 of section 4 with the banner words of R703.
- [ ] **Step 3: QA.** Add "## 4ah. UI redesign, please verify" after the last section, one numbered part per task that ran: the look (font, colors) on your Mac; the gear menu and each key of proposal 4.4; the bottom line with two problems; the dim tab and the progress line; the detail view of an app and of a host browser; the Docker group with one entry open; the folded plan of a monorepo; each Settings pane opens at its height on macOS 15 (R676); Agent Access with each choice; Health with problems; About with the sources (and that each credit you need is in view); notifications: an alert plays a sound, the daily summary does not, a summary while the popover is open shows no banner, a click on "No scan has finished" opens Health; whether you want the summary `passive` (R703); the step control and Check again in words after a copy; whether you want the plan in a window (open question 3, R705); VoiceOver reads "Flare, N urgent items" and the state of a folded step; Reduce motion: nothing turns and views fade. Add "and the UI redesign check in section 4ah" to the `docs/QA.md` bullet of `AGENTS.md`.
- [ ] **Step 4: Repo map and status.** `AGENTS.md`: the `app/` row (`TextStyle`, `FlareButtonStyle`, `ThingRowView`, `BottomMessage`, `PopoverCommand`, `GearMenu`, `PlanStepFolds`, `FixStarts`, `HealthVerdict`, `NotificationKind` and `NotificationLook`; the five Settings tabs; remove `SourcesTab`, "Previous, N of M, Next", the power button and Inter), the `cmd/flare-engine/` row (`agent setup --format json`), the `internal/finding/` row (`Summary.Top`). `docs/design/ui/README.md`: the row of the proposal says "Approved by the owner on 2026-11-16 and built" (it says "Not approved and not built" now), and the lines on Inter, the pastel reason labels, the card label, "Details" and "View finding" become true. `TODO.md`: the build state. Search the living docs for "Inter", "Next thing", "Previous", "Sources tab", "power button" and "Copied. Paste" and fix each claim that is no longer true (dated records stay).
- [ ] **Step 5: Site pictures.** Run `make site-images` (test data only; it writes `site/images/*.png`) and look at each picture.
- [ ] **Step 6: Run** `NODE_OPTIONS= node scripts/check-agent-docs.mjs`, then the other two verification commands. Expected: PASS.
- [ ] **Step 7: Commit** the docs and the pictures: "Write down the rulings and the owner's check of the UI redesign".
