# Welcome Window Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A welcome window at Flare's first launch (Welcome, Your code, Notifications, Login, Done), and a quiet row in the popover while no code folder is chosen.

**Architecture:** The logic lives in a new FlareKit folder `app/Sources/FlareKit/Welcome/`: a pure launch decision, a folder suggestion reader, and a `WelcomeModel` that drives the pages through the existing `FoldersModel`, `Teller` and `LoginModel`. The `Flare` target adds one SwiftUI `Window` scene that opens at launch only when the decision says so. The popover gets one new row view and one new flag.

**Tech Stack:** Swift 6, SwiftUI on macOS 15, Swift Testing (`@Test`), `ImageRenderer` render tests.

**Spec:** `docs/superpowers/specs/2026-11-19-onboarding-design.md` (approved 2026-11-19). Read it in full before any task.

## Global Constraints

- macOS 15 or later (`app/Package.swift`: `.macOS(.v15)`).
- No new network request. The suggestions read folder names only, never a file (`docs/conventions/inventory-stays-on-the-mac.md`).
- Never list `~/Documents`, `~/Desktop` or `~/Downloads` (spec 6.2).
- Every setting changes through `FoldersModel`, `Teller` or `LoginModel`; the welcome keeps no second copy (spec 5).
- Colors come from `Views/Theme` only, so dark and light both work (R706).
- Words: short sentences, no em dashes (`docs/conventions/docs-in-simple-english.md`). The page words of spec 6 are drafts; use them as written unless a step here gives others.
- Defaults keys: `welcomeStarted` and `welcomeShown`, value `"1"`, through `ChoiceStore` (spec 4).
- Engine database: `~/Library/Application Support/Flare/engine/engine.db` (`internal/engine/config.go:117`, `internal/engine/engine.go:314`).
- Conventions for every task: `comments-explain-why.md`, `tests-sit-beside-the-code.md`, `tests-earn-their-place.md`, `tests-check-meaning-not-words.md`, `prove-each-new-test.md`, `unit-tests-do-not-sleep.md`, `docs-in-simple-english.md`, `one-change-at-a-time.md`.
- Landmines (AGENTS.md): never run the installed app, `make install`, `make notarize` or any `--release` build. `scripts/build-app.sh` with no flag only builds and is allowed.
- Verification of every task: `(cd app && swift test)`, `NODE_OPTIONS= node scripts/check-agent-docs.mjs`. Before the last commit also `go vet ./... && go test -race ./...` (`make check`).
- Rulings: each task that needs one appends it to `docs/superpowers/rulings.md` with the next free number at the time of the task (decision, reason, cost if wrong), and says when it changes an earlier ruling.
- Docs: each task fixes the lines of `AGENTS.md` (the `app/` row of the repo map) that it makes false, in the same commit.

## Review Focus

1. **A case-insensitive home folder.** On APFS, `~/dev` and `~/Dev` are one folder. The person must see one row, with the real name. Pinned in Task 2.
2. **A suggested name that is a link** (for example `~/code` pointing to an external disk). It is never suggested and never followed. Pinned in Task 2.
3. **A very large code folder** (thousands of subfolders). The code page shows fast, and the count stops at the limit. Pinned in Task 2.
4. **The person closes the window while the folders wait for the lock.** The save still ends, and only one `folders set` goes out for each try. Pinned in Task 4.
5. **macOS already answered about notifications** (a new install of Flare on a Mac that knew it). The Notifications page does not show, and no dialog comes. Pinned in Task 4.

---

### Task 1: The launch decision

**Files:**
- Create: `app/Sources/FlareKit/Welcome/WelcomeGate.swift`
- Test: `app/Tests/FlareKitTests/WelcomeGateTests.swift`

**Interfaces:**
- Produces:
  - `public enum WelcomeDecision: Equatable, Sendable { case show, skip, skipAndMark }`
  - `public func welcomeDecision(shown: Bool, started: Bool, databaseExists: Bool) -> WelcomeDecision`
  - `public func engineDatabaseURL(home: URL) -> URL`
  - `public struct WelcomeRecord: Sendable { public init(store: any ChoiceStore); public var shown: Bool { get }; public var started: Bool { get }; public func markStarted(); public func markShown() }` with the keys `welcomeStarted` and `welcomeShown`.

- [ ] **Step 1: Write the failing tests**

```swift
@Test(arguments: [
    (true, false, false, WelcomeDecision.skip),
    (true, true, true, .skip),
    (false, true, true, .show),       // quit during the welcome; the first scan made the database
    (false, false, false, .show),     // a new person
    (false, false, true, .skipAndMark), // a person of an older build
])
func theWelcomeShowsOnlyToANewPersonOrAfterAWelcomeThatDidNotEnd(
    shown: Bool, started: Bool, database: Bool, want: WelcomeDecision
) {
    #expect(welcomeDecision(shown: shown, started: started, databaseExists: database) == want)
}

@Test func theDatabaseIsWhereTheEngineKeepsIt() {
    let home = URL(filePath: "/Users/someone")
    #expect(engineDatabaseURL(home: home).path == "/Users/someone/Library/Application Support/Flare/engine/engine.db")
}

@Test func theRecordKeepsBothMarksInTheStore() {
    let store = MemoryChoiceStore()   // use the in-memory ChoiceStore of TestSupport.swift, or add one there
    let record = WelcomeRecord(store: store)
    #expect(!record.started && !record.shown)
    record.markStarted()
    #expect(WelcomeRecord(store: store).started && !WelcomeRecord(store: store).shown)
    record.markShown()
    #expect(WelcomeRecord(store: store).shown)
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd app && swift test --filter WelcomeGateTests`
Expected: FAIL, `welcomeDecision` is not defined.

- [ ] **Step 3: Implement the three parts in `WelcomeGate.swift`**

A comment above `welcomeDecision` says why the database alone cannot decide (the first scan makes it in its first seconds, spec 4).

- [ ] **Step 4: Run them and see them pass**

Run: `cd app && swift test --filter WelcomeGateTests`
Expected: PASS. Break one row of the table once and see it fail (prove-each-new-test).

- [ ] **Step 5: Commit**

```bash
git add app/Sources/FlareKit/Welcome/WelcomeGate.swift app/Tests/FlareKitTests/WelcomeGateTests.swift app/Tests/FlareKitTests/TestSupport.swift
git commit -m "Decide at launch whether the welcome window shows"
```

### Task 2: The folder suggestions

**Files:**
- Create: `app/Sources/FlareKit/Welcome/FolderSuggestions.swift`
- Test: `app/Tests/FlareKitTests/FolderSuggestionsTests.swift`

**Interfaces:**
- Produces:
  - `public struct FolderSuggestion: Equatable, Sendable { public let path: String; public let repoCount: Int }` (`path` absolute, `repoCount` capped at `FolderSuggestions.countLimit`)
  - `public enum FolderSuggestions { public static let names: Set<String>; public static let countLimit = 99; public static let entryLimit = 500; public static func find(home: URL) -> [FolderSuggestion]; public static func isProtected(_ path: String, home: URL) -> Bool }`

`names` is exactly `Developer, dev, Dev, code, Code, src, projects, Projects, repos, git, GitHub, workspace` (spec 6.2). `find` lists the home folder once (`contentsOfDirectory`, no deep read) and keeps an entry only when its name, as the file system gives it, is in `names` and it is a real folder (`isDirectory` and not `isSymbolicLink` from `resourceValues`). Listing the home folder once, and never checking each name with `fileExists`, gives one row per folder on a case-insensitive volume. It never lists or opens anything under `~/Documents`, `~/Desktop` or `~/Downloads`. `repoCount` counts the subfolders at depth 1 and 2 that hold a `.git` entry (folder or file); it does not go into a folder that is a repo, into a hidden folder or into a link, and stops after `entryLimit` listed entries or at `countLimit` repos. The result is sorted by `repoCount`, highest first, then by name. `isProtected` is true for those three folders and any path below them.

- [ ] **Step 1: Write the failing tests** (each makes a temporary home with `FileManager` in the temporary folder and removes it after)

```swift
@Test func onlyTheKnownNamesAreSuggestedAndTheReposAreCountedAtDepthTwo() throws {
    // home: dev/a/.git, dev/org/b/.git, dev/org/c/.git, Music/x/.git, notes.txt
    let found = FolderSuggestions.find(home: home)
    #expect(found == [FolderSuggestion(path: home.appending(path: "dev").path, repoCount: 3)])
}

@Test func aFolderOnACaseInsensitiveVolumeGivesOneRowWithItsRealName() throws {
    // home: Dev/a/.git (the temporary folder is case-insensitive APFS on a default Mac)
    let found = FolderSuggestions.find(home: home)
    #expect(found.map { URL(filePath: $0.path).lastPathComponent } == ["Dev"])
}

@Test func aLinkWithAKnownNameIsNotSuggested() throws {
    // home: code -> <another temp folder that holds r/.git>
    #expect(FolderSuggestions.find(home: home).isEmpty)
}

@Test func aRepoIsNotEnteredAndHiddenFoldersAreSkipped() throws {
    // home: src/a/.git, src/a/vendor/b/.git, src/.cache/c/.git
    #expect(FolderSuggestions.find(home: home).first?.repoCount == 1)
}

@Test func theCountStopsAtTheLimit() throws {
    // home: projects/r0 ... projects/r149, each with .git
    #expect(FolderSuggestions.find(home: home).first?.repoCount == FolderSuggestions.countLimit)
}

@Test func theThreeProtectedFoldersAndTheirChildrenAreProtected() {
    let home = URL(filePath: "/Users/someone")
    #expect(FolderSuggestions.isProtected("/Users/someone/Documents/work", home: home))
    #expect(FolderSuggestions.isProtected("/Users/someone/Desktop", home: home))
    #expect(!FolderSuggestions.isProtected("/Users/someone/DocumentsOld", home: home))
    #expect(!FolderSuggestions.isProtected("/Users/someone/dev", home: home))
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd app && swift test --filter FolderSuggestionsTests`
Expected: FAIL, `FolderSuggestions` is not defined.

- [ ] **Step 3: Implement `FolderSuggestions.find` and `isProtected`**

- [ ] **Step 4: Run them and see them pass**

Run: `cd app && swift test --filter FolderSuggestionsTests`
Expected: PASS. Break the link check once and see `aLinkWithAKnownNameIsNotSuggested` fail.

- [ ] **Step 5: Commit**

```bash
git add app/Sources/FlareKit/Welcome/FolderSuggestions.swift app/Tests/FlareKitTests/FolderSuggestionsTests.swift
git commit -m "Suggest the code folders of the home folder by name"
```

### Task 3: Add folders without the panel, and wait for an idle engine

**Files:**
- Modify: `app/Sources/FlareKit/Settings/FoldersModel.swift` (`add()` at about line 135, `change(to:)` at about line 246, the header comment at lines 1 to 12)
- Modify: `app/Sources/FlareKit/Engine/Scheduler.swift`
- Modify: `docs/superpowers/rulings.md` (a new ruling that changes R191)
- Test: `app/Tests/FlareKitTests/FoldersModelTests.swift`, `app/Tests/FlareKitTests/SchedulerTests.swift`

**Interfaces:**
- Produces:
  - `public enum FoldersAddResult: Equatable, Sendable { case added, unchanged, locked, problem(FoldersProblem) }`
  - `FoldersModel.addConfirmed(_ paths: [String]) async -> FoldersAddResult`: the same read, merge and change as `add()`, with no picker. `add()` and `addConfirmed` share one private merge path, and `change(to:)` returns its outcome so both can use it. On `.added` it calls `scanNow` as `add()` does (reason `folders`).
  - `Scheduler.untilIdle() async`: returns at once when no scan or check runs and none waits; else returns after the last of them ended. It never starts a scan.

- [ ] **Step 1: Write the failing tests**

```swift
@Test func confirmedFoldersAreAddedToTheStoredListWithNoPanel() async {
    let runner = FakeSettingsRunner(folders: ["/a"])
    let picker = FakeFolderPicker(answer: [])
    var scans = 0
    let model = FoldersModel(runner: runner, picker: picker) { scans += 1 }
    #expect(await model.addConfirmed(["/b", "/a"]) == .added)
    #expect(runner.setCalls == [["/a", "/b"]])
    #expect(picker.calls == 0)
    #expect(scans == 1)
}

@Test func aConfirmedAddThatMeetsTheLockSaysSo() async {
    let runner = FakeSettingsRunner(folders: [], setResult: .locked)
    let model = FoldersModel(runner: runner, picker: FakeFolderPicker(answer: [])) {}
    #expect(await model.addConfirmed(["/b"]) == .locked)
}

@Test func untilIdleReturnsAtOnceWhenNothingRuns() async { /* fake runner, no scan: untilIdle returns, no scan started */ }

@Test func untilIdleWaitsForTheRunningScanAndStartsNone() async {
    // start a scan that the fake runner holds; call untilIdle in a task; it has not
    // returned; release the scan; untilIdle returns; the fake runner saw one scan only
}
```

Adapt the fake names and initializers to those in `FoldersModelTests.swift` and `SchedulerTests.swift` (`FakeSettingsRunner` at line 17, `FakeFolderPicker` at line 207); add a `setResult` or a `calls` counter to a fake when it has none.

- [ ] **Step 2: Run them and see them fail**

Run: `cd app && swift test --filter "FoldersModelTests|SchedulerTests"`
Expected: FAIL, `addConfirmed` and `untilIdle` are not defined.

- [ ] **Step 3: Implement `addConfirmed`, the shared merge, the returned outcome of `change(to:)`, and `untilIdle`**

Change the header comment of `FoldersModel.swift`: the folder list now also comes from the person's "Continue" in the welcome window. Write the ruling: "Continue" of the welcome's code page confirms its selected rows, because a person drives the window and sees each path; an agent that starts Flare cannot press it; the welcome shows only on a Mac with no engine database or after a welcome that did not end. It changes R191 (a builder ruling). Cost if wrong: a program that can drive the window with Accessibility can add a folder from the suggestions, which are the person's own folders.

- [ ] **Step 4: Run them and see them pass**

Run: `cd app && swift test --filter "FoldersModelTests|SchedulerTests"`
Expected: PASS, and the older tests of both files still pass. Break `untilIdle` once (make it return at once) and see the waiting test fail.

- [ ] **Step 5: Commit**

```bash
git add app/Sources/FlareKit/Settings/FoldersModel.swift app/Sources/FlareKit/Engine/Scheduler.swift app/Tests/FlareKitTests/FoldersModelTests.swift app/Tests/FlareKitTests/SchedulerTests.swift docs/superpowers/rulings.md
git commit -m "Let the welcome add confirmed folders and wait for an idle engine"
```

### Task 4: The welcome model

**Files:**
- Create: `app/Sources/FlareKit/Welcome/WelcomeModel.swift`
- Test: `app/Tests/FlareKitTests/WelcomeModelTests.swift`

**Interfaces:**
- Consumes: `FolderSuggestion`, `FolderSuggestions.isProtected` (Task 2); `FoldersModel.addConfirmed`, `FoldersAddResult` (Task 3); `Teller.permission`, `Teller.start()`; `LoginModel.set(_:)`, `LoginModel.message`, `LoginModel.outsideApplications`; `FolderPicking`.
- Produces:
  - `public enum WelcomePage: Sendable { case welcome, code, notifications, login, done }`
  - `public enum WelcomeFolders: Equatable, Sendable { case none, saving, saved, failed }`
  - `public struct WelcomeRow: Identifiable, Equatable, Sendable { public var id: String { path }; public let path: String; public let repoCount: Int?; public var selected: Bool; public let protected: Bool }`
  - `@MainActor public final class WelcomeModel: ObservableObject` with
    - `@Published public private(set) var page: WelcomePage` (starts at `.welcome`)
    - `@Published public private(set) var rows: [WelcomeRow]`
    - `@Published public private(set) var folders: WelcomeFolders`
    - `@Published public var startAtLogin: Bool` (true at start, false when `loginAvailable` is false)
    - `public let loginAvailable: Bool`
    - `public init(suggestions: [FolderSuggestion], home: URL, picker: any FolderPicking, folders: FoldersModel, teller: Teller, login: LoginModel, waitForIdle: @escaping () async -> Void)`
    - `public func next() async` (the main button: applies the page, then moves on)
    - `public func skip()` (moves on, applies nothing)
    - `public func toggle(_ path: String)`
    - `public func chooseFolder() async`
  - `public func welcomeDoneLines(screen: Screen, folders: WelcomeFolders) -> [String]`
  - `LoginModel` gets `public var inApplications: Bool { get }` (the stored property is private today); `loginAvailable` is that value.

Behavior (spec 6 and 7):
- Rows: a suggestion is selected when `repoCount > 0`. `chooseFolder` adds each picked folder as a selected row with `repoCount: nil`, and `protected` from `isProtected`; a path already in the rows is selected, not added again.
- `next()` on `.code`: takes the selected paths. With none, it does what `skip()` does. Else it sets `folders = .saving`, starts the save in a `Task` that the model owns (not the view), and moves on at once. The save: `addConfirmed`; on `.locked`, `await waitForIdle()` and try again, at most 5 tries; `.added` or `.unchanged` gives `.saved`; `.problem` or 5 locks give `.failed`. A second `next()` while `.saving` sends nothing new.
- The page after `.code` is `.notifications` only when `teller.permission == .notAsked`, else `.login`. `next()` on `.notifications` awaits `teller.start()`, then moves on; `skip()` asks nothing.
- `next()` on `.login` calls `login.set(startAtLogin)` only when `loginAvailable`, then moves to `.done`.
- `welcomeDoneLines`, in this order, each line only when it applies:
  - no output yet (`screen.state == .firstScan`) and no `footerError`: "Flare is still checking your Mac."
  - no output and a `footerError`: "Flare could not finish its first scan. It tries again later."
  - `.things`: "Flare found N thing(s) to fix." then "M of them are urgent." or "None of them is urgent." (N is the sum of all tabs, M the count of `.urgent`; "1 thing", "1 of them is urgent").
  - `.allClear`: "Flare found nothing to fix on this Mac."
  - `folders == .saving`, or `.saved` while `screen.scanning`: "Your code is checked next."
  - `folders == .failed`: "Flare could not save your code folders. Open Settings to add them."

- [ ] **Step 1: Write the failing tests** (real `FoldersModel` with `FakeSettingsRunner`, real `Teller` with `FakeNotifier` of `TestSupport.swift`, real `LoginModel` with `FakeLoginControl` of `LoginItemTests.swift`)

```swift
@Test func aSuggestionWithARepoIsSelectedAndOneWithNoneIsNot()
@Test func continueOnTheCodePageMovesOnAtOnceAndSavesTheSelectedFolders()
@Test func aLockedSaveIsSentAgainAfterTheEngineIsIdle()
    // setResult .locked once, then .done; waitForIdle counts its calls
    // #expect(runner.setCalls.count == 2); #expect(model.folders == .saved); #expect(idleWaits == 1)
@Test func fiveLocksInARowGiveAFailedSave()
@Test func theSaveEndsAfterTheWindowIsGone()
    // Review Focus 4: drop every reference to the view; keep the model; the save still reaches .saved,
    // and pressing next() twice while saving gives one setFolders call for each try
@Test func theNotificationPageShowsOnlyWhenMacOSHasNotAsked()
    // Review Focus 5: FakeNotifier says .allowed -> after .code comes .login; FakeNotifier.askCount == 0
@Test func notNowOnTheNotificationPageAsksNothing()
@Test func theLoginSwitchIsOffAndUnusedOutsideTheApplicationsFolder()
@Test func continueOnTheLoginPageTurnsStartAtLoginOn()
@Test func aChosenFolderInDocumentsIsMarkedProtected()
@Test(arguments: ...) func theDonePageSaysWhatTheFirstScanFound()
    // one row per case of welcomeDoneLines above; compare the lines with the sentences given
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd app && swift test --filter WelcomeModelTests`
Expected: FAIL, `WelcomeModel` is not defined.

- [ ] **Step 3: Implement `WelcomeModel` and `welcomeDoneLines`**

- [ ] **Step 4: Run them and see them pass**

Run: `cd app && swift test --filter WelcomeModelTests`
Expected: PASS. Break the retry limit once (make it 1) and see `aLockedSaveIsSentAgainAfterTheEngineIsIdle` fail.

- [ ] **Step 5: Commit**

```bash
git add app/Sources/FlareKit/Welcome/WelcomeModel.swift app/Sources/FlareKit/Settings/LoginItem.swift app/Tests/FlareKitTests/WelcomeModelTests.swift
git commit -m "Drive the welcome pages through the folder, notification and login models"
```

### Task 5: The welcome view

**Files:**
- Create: `app/Sources/FlareKit/Welcome/WelcomeView.swift`
- Test: `app/Tests/FlareKitTests/RenderTests.swift` (or a new `WelcomeRenderTests.swift` beside it, with the same `render` helper)

**Interfaces:**
- Consumes: `WelcomeModel`, `WelcomePage`, `WelcomeRow`, `welcomeDoneLines` (Task 4); `Presenter`; `FlareButtonStyle` and `Theme`.
- Produces: `public struct WelcomeView: View { public init(model: WelcomeModel, presenter: Presenter, openFlare: @escaping () -> Void, openFolders: @escaping () -> Void) }` with a fixed size of 480 x 420 points (spec 5).

Layout (spec 5 and 6): one page at a time; page dots at the bottom left; the main button bottom right in the main look, the plain "Skip" or "Not now" next to it; Return presses the main button (`.keyboardShortcut(.defaultAction)`). Page words are those of spec 6.1 to 6.5. The Welcome page shows the app icon (`NSApp.applicationIconImage`, or the bundle's icon; a render test gives none). A code row: a checkbox, the path with `~` for the home folder, and "N Git repos" ("99+ Git repos" at the limit, nothing for `nil` or 0); a protected row has the line of spec 6.2 under it. The Done page shows the lines of `welcomeDoneLines`, the pointer to the menu bar (an arrow toward the top right; builder's look), "Open Flare" (`openFlare`), and, with `folders == .failed`, the button "Open Settings" (`openFolders`). The view reads the presenter for the Done page only.

- [ ] **Step 1: Write the render test**

```swift
@Test(arguments: [WelcomePage.welcome, .code, .notifications, .login, .done], [ColorScheme.dark, .light])
func theWelcomePagesDraw(page: WelcomePage, scheme: ColorScheme) throws {
    // a model at `page` (add `#if DEBUG` or an internal init that sets the page, used by tests only),
    // the code page with two suggestions and one protected chosen folder,
    // the login page outside the Applications folder for the light run,
    // the done page with the fixture output (`Fixtures/output.json`) applied to the presenter.
    let image = try render(WelcomeView(model: model, presenter: presenter, openFlare: {}, openFolders: {}),
                           name: "welcome-\(page)-\(scheme)", scheme: scheme)
    #expect(image.width > 0)
}
```

- [ ] **Step 2: Run it and see it fail**

Run: `cd app && swift test --filter theWelcomePagesDraw`
Expected: FAIL, `WelcomeView` is not defined.

- [ ] **Step 3: Implement `WelcomeView`**

- [ ] **Step 4: Run it, then look at the PNG files**

Run: `cd app && swift test --filter theWelcomePagesDraw`
Expected: PASS. Open the ten PNG files in the temporary folder and check each page: the words fit, nothing is cut, both looks read well. Attach their paths to the report for the owner.

- [ ] **Step 5: Commit**

```bash
git add app/Sources/FlareKit/Welcome/WelcomeView.swift app/Tests/FlareKitTests/
git commit -m "Draw the five pages of the welcome window"
```

### Task 6: Open the welcome at launch

**Files:**
- Modify: `app/Sources/Flare/FlareApp.swift` (the scene body at lines 18 to 66, `AppModel.init`, the `teller.start()` task at about line 488)
- Modify: `AGENTS.md` (the `app/` row: the `Welcome/` folder, the scene, the launch decision, the ask of notifications)

**Interfaces:**
- Consumes: Tasks 1 to 5; `FlareApp.openPopover()`; `SettingsNavigation.tab`; `Scheduler.untilIdle()`.
- Produces: `AppModel.welcome: WelcomeModel?` and `AppModel.showWelcome: Bool`.

Steps of the wiring:
- In `AppModel.init`, after `folders` exists: read `WelcomeRecord(store: DefaultsChoiceStore())` and `FileManager.default.fileExists(atPath: engineDatabaseURL(home: homeDirectoryForCurrentUser).path)`, then `welcomeDecision(...)`. On `.skipAndMark`, call `markShown()`. `showWelcome` is true only for `.show` and only when the engine is in the bundle (with no engine, the welcome cannot save folders). Make `welcome` only when `showWelcome` is true, with `FolderSuggestions.find(home:)`, `SheetFolderPicker()`, and `waitForIdle: { await scheduler.untilIdle() }`. The first scan still starts at launch as today (`scheduler.start()` does not move).
- Replace the launch `teller.start()` with `teller.refreshPermission()`. Every launch now only reads the permission: a new person is asked on the Notifications page, a person of an older build was asked already, and after the welcome no launch asks (spec 4). Fix the comment there.
- Add the scene: `Window("Welcome to Flare", id: "welcome") { WelcomeView(...) }` with `.windowResizability(.contentSize)`, `.restorationBehavior(.disabled)` and `.defaultLaunchBehavior(model.showWelcome ? .presented : .suppressed)` (macOS 15). If `defaultLaunchBehavior` does not open it in an `LSUIElement` app, open it with `openWindow(id:)` from `applicationDidFinishLaunching` and record that as a ruling. The view's `onAppear` calls `markStarted()` and `NSApp.activate()`; its `onDisappear` calls `markShown()`.
- `openFlare`: dismiss the window (`dismissWindow(id: "welcome")`), then `FlareApp.openPopover()`. `openFolders`: `settings.tab = .folders`, `NSApp.activate()`, then `openSettings()`.

- [ ] **Step 1: Build**

Run: `cd app && swift build`
Expected: no error and no new warning.

- [ ] **Step 2: Build the bundle (no install, no launch)**

Run: `scripts/build-app.sh`
Expected: `build/Flare.app` is made. Do not open it: the installed app and a run of it are the owner's (AGENTS.md landmines).

- [ ] **Step 3: Run the full checks**

Run: `(cd app && swift test) && NODE_OPTIONS= node scripts/check-agent-docs.mjs`
Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add app/Sources/Flare/FlareApp.swift AGENTS.md docs/superpowers/rulings.md
git commit -m "Open the welcome window at the first launch and ask about notifications only there"
```

### Task 7: The quiet row with no code folder, and the owner's check

**Files:**
- Create: `app/Sources/FlareKit/Views/NoCodeFoldersRow.swift`
- Modify: `app/Sources/FlareKit/Views/PopoverView.swift` (`main` at about line 466, `things` at about line 495, the init)
- Modify: `app/Sources/FlareKit/Views/AllClearView.swift`
- Modify: `app/Sources/Flare/FlareApp.swift` (pass the flag; load the folders at launch and after each shown result)
- Modify: `docs/QA.md` (a new section `4ay. The welcome window, please verify` after `4ax`), `AGENTS.md` (the QA list: "and the welcome window check in section 4ay"; the `app/` row: the row)
- Test: `app/Tests/FlareKitTests/ViewRulesTests.swift`, `app/Tests/FlareKitTests/RenderTests.swift`

**Interfaces:**
- Consumes: `FoldersModel.hasRead`, `FoldersModel.folders`, `FoldersModel.load()`.
- Produces:
  - `func showsNoCodeRow(state: Screen.State, hasRead: Bool, folders: [String]) -> Bool`: true only for `.allClear` and `.things`, after a read that worked, with no folder.
  - `struct NoCodeFoldersRow: View { let add: () -> Void }`: "Flare checks no code yet." and the button "Add folders…". A quiet look, never the look of a thing to fix (spec 8).
  - `PopoverView` gets `noCodeFolders: Bool = false`. The row shows at the end of the main view, below the lists and above the bottom line, in every tab and with the all clear block. "Add folders…" sets `settings?.tab = .folders`, activates the app and opens Settings, as `showHealth` does.
  - `AllClearView` gets `noCodeFolders: Bool = false`: with it, the title is "Nothing to do on your Mac" and the line is "Your Mac is up to date as far as Flare can see." The row under it carries the sentence about code, so the block does not say it twice (my call in this plan; spec 8 drafted "Flare checks no code yet." for the block line before the row was chosen).
  - In `FlareApp.swift`, a small observer view (as `UpdateObserver`) passes `showsNoCodeRow(...)` from `model.folders`. `AppModel.init` calls `folders.load()` once at launch, and `onResult` calls it when `steps.present` is true (a terminal can change the folders). `flare-engine settings` takes no lock, so these reads never meet a scan.

- [ ] **Step 1: Write the failing tests**

```swift
@Test(arguments: [
    (Screen.State.allClear, true, [String](), true),
    (.things, true, [], true),
    (.things, true, ["/dev"], false),
    (.things, false, [], false),   // no read yet: the list is unknown
    (.firstScan, true, [], false),
    (.needsUpdate, true, [], false),
])
func theNoCodeRowShowsOnlyAfterAReadFoundNoFolder(state: Screen.State, read: Bool, folders: [String], want: Bool) {
    #expect(showsNoCodeRow(state: state, hasRead: read, folders: folders) == want)
}

@Test(arguments: [ColorScheme.dark, .light])
func theMainViewDrawsTheNoCodeRow(scheme: ColorScheme) throws { /* the all clear state and the things state, noCodeFolders true */ }
```

- [ ] **Step 2: Run them and see them fail**

Run: `cd app && swift test --filter "theNoCodeRowShowsOnlyAfterAReadFoundNoFolder|theMainViewDrawsTheNoCodeRow"`
Expected: FAIL, `showsNoCodeRow` is not defined.

- [ ] **Step 3: Implement the row, the flag, the words of `AllClearView` and the wiring**

- [ ] **Step 4: Run them, then look at the PNG files**

Run: `cd app && swift test --filter "theNoCodeRowShowsOnlyAfterAReadFoundNoFolder|theMainViewDrawsTheNoCodeRow"`
Expected: PASS, and the row in the renders reads as a quiet note, not as a thing.

- [ ] **Step 5: Write `docs/QA.md` section 4ay**

The owner's live check of spec 11, in a new macOS user account so the first launch is real: (1) the window shows at launch and comes to the front; (2) the popover shows "Flare is checking your Mac for the first time." while the welcome is open, so the scan runs; (3) the code page lists the folders that exist (try `~/dev` and `~/Developer`), with plausible repo counts, and never `~/Documents`; (4) "Choose a folder…" of a folder in `~/Documents` shows the protected line, and the first code scan gives the macOS dialog; (5) "Continue" while the first scan runs saves the folders (Settings, Folders shows them a little later), with no "A scan is running" message; (6) no notification dialog at launch, the macOS dialog on "Turn On Notifications"; (7) the login item is on in System Settings, Login Items; run Flare from the disk image once to see the switch off and the line; (8) "Open Flare" opens the popover; (9) quit during page 2, open again: the welcome shows again; finish it, open again: no welcome; (10) on the owner's own account, after an update: no welcome, and no notification dialog; (11) with no code folder, the quiet row shows in each tab and with the all clear block, and "Add folders…" opens Settings, Folders. Add, in "please verify" style, the place where macOS hides the menu bar icon (a full menu bar or the notch) and whether "Open Flare" still finds it (spec 10).

- [ ] **Step 6: Run all checks**

Run: `go vet ./... && go test -race ./... && (cd app && swift test) && NODE_OPTIONS= node scripts/check-agent-docs.mjs`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add app/Sources/FlareKit/Views/ app/Sources/Flare/FlareApp.swift app/Tests/FlareKitTests/ docs/QA.md AGENTS.md
git commit -m "Show a quiet row while no code folder is chosen, and add the welcome check to the QA plan"
```
