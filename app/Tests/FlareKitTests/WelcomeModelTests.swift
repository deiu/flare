import Foundation
import Testing

@testable import FlareKit

// The welcome model (welcome design, sections 6 and 7). Every setting goes
// through the real FoldersModel, Teller and LoginModel, with the fakes of
// the engine, the notification center and the login item under them, so a
// test sees what the welcome really sends.

private let home = URL(filePath: "/Users/me")

/// The parts of one welcome, so a test can reach each fake.
@MainActor
private struct Welcome {
    let model: WelcomeModel
    let runner: FakeSettingsRunner
    let picker: FakeFolderPicker
    let notifier: FakeNotifier
    let login: FakeLoginControl
    let confirmer: FakeConfirmer
}

/// makeWelcome makes a welcome with the real models over fakes. The teller
/// has not read the permission, as at the launch that shows the welcome:
/// the model reads it. `permissionGate` holds that read; `inApplications`
/// puts the app in or out of the Applications folder; `suggestionsGate`
/// holds the search for the suggestions.
@MainActor
private func makeWelcome(
    suggestions: [FolderSuggestion] = [], stored: [String] = [], gate: Gate? = nil,
    permission: NotifyPermission = .notAsked, permissionGate: Gate? = nil, inApplications: Bool = true,
    start: WelcomeStart = .welcome, suggestionsGate: Gate? = nil, waitForIdle: @escaping () async -> Void = {}
) async -> Welcome {
    let runner = FakeSettingsRunner(stored: stored, gate: gate)
    let picker = FakeFolderPicker()
    let folders = FoldersModel(runner: runner, picker: picker, scanNow: {})
    let notifier = FakeNotifier(permission)
    notifier.permissionGate = permissionGate
    // The teller's permission timer waits on a clock that never moves, so
    // only the fake's answer counts.
    let teller = Teller(notifier: notifier, clock: TestClock())
    let control = FakeLoginControl(.off)
    let app = inApplications ? "/Applications/Flare.app" : "/Volumes/Flare/Flare.app"
    let login = LoginModel(
        control: control, app: URL(filePath: app), applicationFolders: [URL(filePath: "/Applications")])
    // The agent model of the Settings tab, over the same fake engine, with
    // the fake dialog of AgentModelTests (R778).
    let confirmer = FakeConfirmer(true)
    let agent = AgentModel(runner: runner, confirmer: confirmer)
    let model = WelcomeModel(
        findSuggestions: {
            await suggestionsGate?.wait()
            return suggestions
        }, home: home, picker: picker, folders: folders, teller: teller, login: login, agent: agent,
        start: start, waitForIdle: waitForIdle)
    return Welcome(
        model: model, runner: runner, picker: picker, notifier: notifier, login: control, confirmer: confirmer)
}

/// folderURL makes the URL of a folder as the open panel gives it: a
/// directory URL, which ends in a slash.
private func folderURL(_ path: String) -> URL {
    URL(filePath: path, directoryHint: .isDirectory)
}

/// The idle waits that a save asked for.
@MainActor
private final class IdleWaits {
    var count = 0
}

// A folder that holds a repo is most likely the person's code; a folder of
// the same name with no repo shows, but the person must choose it (spec 6.2).
@MainActor
@Test func aSuggestionWithARepoIsSelectedAndOneWithNoneIsNot() async {
    let w = await makeWelcome(suggestions: [
        FolderSuggestion(path: "/Users/me/dev", repoCount: 3),
        FolderSuggestion(path: "/Users/me/code", repoCount: 0),
    ])
    await w.model.next()
    #expect(w.model.rows.map(\.path) == ["/Users/me/dev", "/Users/me/code"])
    #expect(w.model.rows.map(\.selected) == [true, false])
}

// The suggestions are found off the main thread, and the code page shows
// only once they are there. A selected row that came in while the page
// showed could be sent by a "Continue" that the person pressed before
// seeing it (R744).
@MainActor
@Test(arguments: [false, true])
func theCodePageShowsOnlyAfterTheSuggestionsAreFound(skip: Bool) async {
    let found = Gate()
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 3)], suggestionsGate: found)
    let press = Task {
        if skip { w.model.skip() } else { await w.model.next() }
    }
    await settle()
    #expect(w.model.page == .welcome)
    #expect(w.model.rows.isEmpty)
    found.open()
    await press.value
    await w.model.waitForPage()
    #expect(w.model.page == .code)
    #expect(w.model.rows.map(\.selected) == [true])
}

// "Continue" never waits for the engine (spec 7): the page moves at once,
// and the save of the selected rows ends later. A row that the person
// turned off is not sent, and one that the person turned on is.
@MainActor
@Test func continueOnTheCodePageMovesOnAtOnceAndSavesTheSelectedFolders() async {
    let gate = Gate()
    let w = await makeWelcome(
        suggestions: [
            FolderSuggestion(path: "/Users/me/dev", repoCount: 3),
            FolderSuggestion(path: "/Users/me/code", repoCount: 0),
            FolderSuggestion(path: "/Users/me/src", repoCount: 1),
        ], gate: gate)
    await w.model.next()
    #expect(w.model.page == .code)
    w.model.toggle("/Users/me/code")
    w.model.toggle("/Users/me/src")
    // The press runs in its own task, so a press that waits for the held
    // engine fails here and does not hang the test.
    Task { await w.model.next() }
    await eventually("the page moves on while the engine is held") { w.model.page == .notifications }
    #expect(w.model.folders == .saving)
    gate.open()
    await w.model.waitForSave()
    #expect(w.runner.sets == [["/Users/me/dev", "/Users/me/code"]])
    #expect(w.model.folders == .saved)
}

// With no selected row, "Continue" is "Skip" (spec 6.2): nothing is sent,
// and the done page says nothing about code.
@MainActor
@Test func continueWithNoSelectedRowSavesNothing() async {
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/code", repoCount: 0)])
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.model.page == .notifications)
    #expect(w.model.folders == WelcomeFolders.none)
    #expect(w.runner.sets.isEmpty)
}

// The first scan holds the engine lock (spec 7). A locked save waits for
// the engine to be idle and goes again; the person never sees the lock.
@MainActor
@Test func aLockedSaveIsSentAgainAfterTheEngineIsIdle() async {
    let idle = IdleWaits()
    var runner: FakeSettingsRunner?
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)]) {
        idle.count += 1
        // The running scan ends while the welcome waits.
        runner?.setResult = .done
    }
    runner = w.runner
    w.runner.setResult = .locked
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.runner.sets.count == 2)
    #expect(w.model.folders == .saved)
    #expect(idle.count == 1)
}

// The wait for an idle engine returns at once when a terminal holds the
// lock, so the tries have a bound: after 5 locks the save gives up, and
// the done page sends the person to Settings.
@MainActor
@Test func fiveLocksInARowGiveAFailedSave() async {
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)])
    w.runner.setResult = .locked
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.runner.sets.count == 5)
    #expect(w.model.folders == .failed)
}

// A second "Continue" with the same rows while their save waits for the
// engine sends nothing, so a refusal of R189 is never sent twice (R776).
// The held engine fixes the order: the second press comes while the first
// save waits.
@MainActor
@Test func aSecondPressWithTheSameRowsSendsARefusedSaveOnce() async {
    let engine = Gate()
    let w = await makeWelcome(
        suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)], gate: engine, permission: .allowed)
    w.runner.setResult = .refused("this build of Flare is not signed")
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .login)
    #expect(w.model.folders == .saving)
    w.model.back()
    await w.model.next()
    engine.open()
    await w.model.waitForSave()
    #expect(w.runner.sets.count == 1)
    #expect(w.model.folders == .failed)
}

// A refusal of R189 or a failed command is no lock: the save does not try
// again, and the done page sends the person to Settings.
@MainActor
@Test func aRefusedSaveFailsWithNoSecondTry() async {
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)])
    w.runner.setResult = .refused("this build of Flare is not signed")
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.runner.sets.count == 1)
    #expect(w.model.folders == .failed)
}

// Review Focus 4: the person closes the window while the save waits for
// the lock. The model owns the save, so the press that started it returns
// while the engine is held, the save ends after it, and the presses after
// it send nothing new.
@MainActor
@Test func theSaveRunsOnAfterThePressAndLaterPressesSendNothing() async {
    let gate = Gate()
    let w = await makeWelcome(
        suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)], gate: gate, permission: .allowed)
    await w.model.next()
    let press = Task { await w.model.next() }
    await eventually("the page moves on while the engine is held") { w.model.page == .login }
    await press.value
    await w.model.next()
    #expect(w.model.page == .done)
    #expect(w.model.folders == .saving)
    gate.open()
    await w.model.waitForSave()
    #expect(w.runner.sets == [["/Users/me/dev"]])
    #expect(w.model.folders == .saved)
}

// Review Focus 5: when macOS already answered, the notification page does
// not show and no dialog comes; only a Mac that was never asked sees it.
@MainActor
@Test(arguments: [
    (NotifyPermission.notAsked, WelcomePage.notifications),
    (.allowed, .login),
    (.denied, .login),
])
func theNotificationPageShowsOnlyWhenMacOSHasNotAsked(permission: NotifyPermission, want: WelcomePage) async {
    for skipCode in [false, true] {
        let w = await makeWelcome(permission: permission)
        await w.model.next()
        if skipCode { w.model.skip() } else { await w.model.next() }
        await w.model.waitForPage()
        #expect(w.model.page == want, "skip: \(skipCode)")
        #expect(w.notifier.asked == 0, "skip: \(skipCode)")
    }
}

// Until the model's read of the permission ends, the teller says
// `.notAsked` also on a Mac that answered. So the move from the code page
// waits for the read, and a Mac that said yes never sees the notification
// page. The save does not wait for the read. A second press while the page
// waits starts no second save, which would meet the first one and fail.
@MainActor
@Test(arguments: [false, true])
func theCodePageWaitsForThePermissionReadButTheSaveDoesNot(skip: Bool) async {
    let read = Gate()
    let engine = Gate()
    let w = await makeWelcome(
        suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)], gate: engine, permission: .allowed,
        permissionGate: read)
    await w.model.next()
    if skip {
        w.model.skip()
    } else {
        Task { await w.model.next() }
        Task { await w.model.next() }
        await settle()
        #expect(w.model.folders == .saving)
        engine.open()
        await eventually("the save ends while the read is held") { w.model.folders == .saved }
    }
    await settle()
    #expect(w.model.page == .code)
    read.open()
    await w.model.waitForPage()
    #expect(w.model.page == .login)
    #expect(w.notifier.asked == 0)
    #expect(w.runner.sets == (skip ? [] : [["/Users/me/dev"]]))
}

// "Turn On Notifications" asks macOS through the teller; "Not now" asks
// nothing (spec 6.3). Both go on to the login page.
@MainActor
@Test(arguments: [true, false])
func notNowOnTheNotificationPageAsksNothing(turnOn: Bool) async {
    let w = await makeWelcome()
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .notifications)
    if turnOn { await w.model.next() } else { w.model.skip() }
    #expect(w.model.page == .login)
    #expect(w.notifier.asked == (turnOn ? 1 : 0))
}

// Outside the Applications folder macOS refuses a login item, so the
// switch is off and "Continue" registers nothing (spec 6.4).
@MainActor
@Test func theLoginSwitchIsOffAndUnusedOutsideTheApplicationsFolder() async {
    let w = await makeWelcome(permission: .allowed, inApplications: false)
    #expect(!w.model.loginAvailable)
    #expect(!w.model.startAtLogin)
    w.model.startAtLogin = true
    await w.model.next()
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .done)
    #expect(w.login.registered == 0)
}

// The switch is on by default (owner), and "Continue" applies it; a switch
// that the person turned off registers nothing. "Skip" applies nothing.
@MainActor
@Test(arguments: [
    ("on", true, false, 1),
    ("turned off", false, false, 0),
    ("skipped", true, true, 0),
] as [(String, Bool, Bool, Int)])
func continueOnTheLoginPageTurnsStartAtLoginOn(name: String, on: Bool, skip: Bool, registered: Int) async {
    let w = await makeWelcome(permission: .allowed)
    #expect(w.model.startAtLogin, "\(name)")
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .login, "\(name)")
    w.model.startAtLogin = on
    if skip { w.model.skip() } else { await w.model.next() }
    #expect(w.model.page == .done, "\(name)")
    #expect(w.login.registered == registered, "\(name)")
}

// A welcome that ended on the disk image could not turn on start at login,
// so a later launch from Applications shows only the Login page and Done
// (R747). The page dots count those two pages, and "Continue" applies the
// switch as on the full welcome.
@MainActor
@Test func aLoginOnlyWelcomeStartsAtTheLoginPageAndAppliesTheSwitch() async {
    let w = await makeWelcome(start: .login)
    #expect(w.model.page == .login)
    #expect(w.model.pages == [.login, .done])
    #expect(w.model.startAtLogin)
    await w.model.next()
    #expect(w.model.page == .done)
    #expect(w.login.registered == 1)
    #expect(w.runner.sets.isEmpty)
    #expect(w.notifier.asked == 0)
}

@MainActor
@Test func theFullWelcomeHasFivePages() async {
    let w = await makeWelcome()
    #expect(w.model.page == .welcome)
    #expect(w.model.pages == [.welcome, .code, .notifications, .login, .done])
}

// A chosen folder becomes a selected row with no repo count, and a folder
// under Documents, Desktop or Downloads is marked, because macOS asks the
// person before Flare reads it (spec 6.2). A folder that is a row already
// is selected and not shown twice.
@MainActor
@Test func aChosenFolderInDocumentsIsMarkedProtected() async {
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/code", repoCount: 0)])
    await w.model.next()
    w.picker.choice = [
        folderURL("/Users/me/Documents/work"), folderURL("/Users/me/play"), folderURL("/Users/me/code"),
    ]
    await w.model.chooseFolder()
    #expect(
        w.model.rows == [
            WelcomeRow(path: "/Users/me/code", repoCount: 0, selected: true, protected: false),
            WelcomeRow(path: "/Users/me/Documents/work", repoCount: nil, selected: true, protected: true),
            WelcomeRow(path: "/Users/me/play", repoCount: nil, selected: true, protected: false),
        ])
}

/// One case of the done page: the screen state, its counts and error, the
/// save of the folders, and the lines that the page says.
struct DoneCase: Sendable, CustomTestStringConvertible {
    let name: String
    var state: Screen.State = .firstScan
    var urgent = 0
    var others = 0
    var footerError: String?
    var scanning = false
    var folders: WelcomeFolders = .none
    let want: [String]
    /// The line of the row with "Open Settings", or nil for no such row.
    var failedRow: String?

    var testDescription: String { name }
}

// The done page says that the first scan runs, until it gives a result,
// and what happens to the code folders (spec 6.5 and 7). It never says what
// the first scan found: at that time only the Mac part has run, so a count
// misled (owner, 2026-11-24; R777). The sentences are the page's contract.
@MainActor
@Test(arguments: [
    DoneCase(
        name: "still scanning", scanning: true,
        want: ["Flare is still checking your Mac. Click the icon to see the results."]),
    DoneCase(
        name: "first scan failed", footerError: "The last scan failed.",
        want: ["Flare could not finish its first scan. It tries again later."]),
    DoneCase(name: "things, some urgent", state: .things, urgent: 2, others: 3, want: []),
    DoneCase(name: "all clear", state: .allClear, want: []),
    DoneCase(name: "unknown output", state: .needsUpdate, want: []),
    DoneCase(
        name: "folders saving", state: .things, urgent: 1, folders: .saving, want: ["Your code is checked next."]),
    DoneCase(
        name: "folders saved, scan runs", state: .allClear, scanning: true, folders: .saved,
        want: ["Your code is checked next."]),
    DoneCase(name: "folders saved, scan done", state: .allClear, folders: .saved, want: []),
    DoneCase(
        name: "folders failed", scanning: true, folders: .failed,
        want: ["Flare is still checking your Mac. Click the icon to see the results."],
        failedRow: "Flare could not save your code folders."),
])
func theDonePageSaysThatTheFirstScanRunsAndNeverItsCount(row: DoneCase) {
    var screen = Screen.initial
    screen.state = row.state
    screen.tabs[.urgent] = (0..<row.urgent).map { "urgent-\($0)" }
    screen.tabs[.high] = (0..<(row.others / 2)).map { "high-\($0)" }
    screen.tabs[.low] = (0..<(row.others - row.others / 2)).map { "low-\($0)" }
    screen.footerError = row.footerError
    screen.scanning = row.scanning
    #expect(welcomeDoneLines(screen: screen, folders: row.folders) == row.want)
    #expect(welcomeFoldersFailedRow(row.folders) == row.failedRow)
}

// "Back" goes to the page that showed before, on every page after the
// first, and undoes nothing (R776): the folders that "Continue" saved stay
// saved, the answer to macOS stays, and the login switch keeps its state.
// The Notifications page shows only when macOS has not asked, so "Back"
// from the Login page goes to the page that really showed.
@MainActor
@Test(arguments: [NotifyPermission.notAsked, .allowed])
func backGoesToThePageThatShowedBeforeAndUndoesNothing(permission: NotifyPermission) async {
    let w = await makeWelcome(suggestions: [FolderSuggestion(path: "/Users/me/dev", repoCount: 2)], permission: permission)
    #expect(!w.model.canGoBack)
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    if permission == .notAsked {
        #expect(w.model.page == .notifications)
        await w.model.next()
    }
    #expect(w.model.page == .login)
    w.model.startAtLogin = false
    await w.model.next()
    #expect(w.model.page == .done)
    var walked: [WelcomePage] = []
    while w.model.canGoBack {
        w.model.back()
        walked.append(w.model.page)
    }
    let want: [WelcomePage] =
        permission == .notAsked ? [.login, .notifications, .code, .welcome] : [.login, .code, .welcome]
    #expect(walked == want)
    #expect(w.runner.sets == [["/Users/me/dev"]])
    #expect(w.model.folders == .saved)
    #expect(w.model.rows.map(\.selected) == [true])
    #expect(w.notifier.asked == (permission == .notAsked ? 1 : 0))
    #expect(!w.model.startAtLogin)
    #expect(w.login.registered == 0)
}

// After "Back", each page moves on again, and a second "Continue" on the
// code page sends only a new choice: the same rows send nothing, and a row
// added after "Back" goes out (R776).
@MainActor
@Test func continueAfterBackMovesOnAgainAndSendsOnlyANewChoice() async {
    let w = await makeWelcome(
        suggestions: [
            FolderSuggestion(path: "/Users/me/dev", repoCount: 2), FolderSuggestion(path: "/Users/me/code", repoCount: 0),
        ], permission: .allowed)
    await w.model.next()
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.model.page == .login)
    w.model.back()
    w.model.back()
    #expect(w.model.page == .welcome)
    await w.model.next()
    #expect(w.model.page == .code)
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.model.page == .login)
    #expect(w.runner.sets == [["/Users/me/dev"]])
    w.model.back()
    w.model.toggle("/Users/me/code")
    await w.model.next()
    await w.model.waitForSave()
    #expect(w.runner.sets == [["/Users/me/dev"], ["/Users/me/dev", "/Users/me/code"]])
    #expect(w.model.folders == .saved)
}

// A row added after "Back" while the first save still waits for the engine
// goes out after that save, and never next to it (R776).
@MainActor
@Test func aNewChoiceWhileASaveRunsGoesOutAfterIt() async {
    let gate = Gate()
    let w = await makeWelcome(
        suggestions: [
            FolderSuggestion(path: "/Users/me/dev", repoCount: 2), FolderSuggestion(path: "/Users/me/code", repoCount: 0),
        ], gate: gate, permission: .allowed)
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .login)
    #expect(w.model.folders == .saving)
    w.model.back()
    w.model.toggle("/Users/me/code")
    await w.model.next()
    #expect(w.runner.sets.isEmpty)
    gate.open()
    await w.model.waitForSave()
    await eventually("the second save ends") { w.runner.sets.count == 2 && w.model.folders == .saved }
    #expect(w.runner.sets == [["/Users/me/dev"], ["/Users/me/dev", "/Users/me/code"]])
}

// A later "Continue" with no row, or "Skip", is the newest choice: the rows
// that waited for the running save do not go out after it (R776).
@MainActor
@Test(arguments: [false, true])
func anEmptyChoiceOrSkipDropsTheRowsThatWaited(skip: Bool) async {
    let gate = Gate()
    let w = await makeWelcome(
        suggestions: [
            FolderSuggestion(path: "/Users/me/dev", repoCount: 2), FolderSuggestion(path: "/Users/me/code", repoCount: 0),
        ], gate: gate, permission: .allowed)
    await w.model.next()
    await w.model.next()
    w.model.back()
    w.model.toggle("/Users/me/code")
    await w.model.next()
    w.model.back()
    if skip {
        w.model.skip()
    } else {
        w.model.toggle("/Users/me/dev")
        w.model.toggle("/Users/me/code")
        await w.model.next()
    }
    await w.model.waitForPage()
    gate.open()
    await w.model.waitForSave()
    await settle()
    #expect(w.runner.sets == [["/Users/me/dev"]])
}

// After "Not now" during the macOS dialog and then "Back", the Notifications
// page is a new visit: the late answer of macOS does not move it (R776).
@MainActor
@Test func aLateAnswerOfMacOSDoesNotMoveThePageAfterBack() async {
    let w = await makeWelcome()
    await w.model.next()
    await w.model.next()
    #expect(w.model.page == .notifications)
    // The dialog shows while the teller's read of the permission waits.
    let dialog = Gate()
    w.notifier.permissionGate = dialog
    let press = Task { await w.model.next() }
    await settle()
    w.model.skip()
    #expect(w.model.page == .login)
    w.model.back()
    #expect(w.model.page == .notifications)
    dialog.open()
    await press.value
    #expect(w.model.page == .notifications)
}

// "Back" is off while the move from the code page waits for the read of
// the permission: a move that ended after it would put the person on a
// page that they left (R776). The save does not hold it.
@MainActor
@Test(arguments: [false, true])
func backIsOffWhileTheCodePageMoves(skip: Bool) async {
    let read = Gate()
    let w = await makeWelcome(permission: .allowed, permissionGate: read)
    await w.model.next()
    #expect(w.model.page == .code)
    #expect(w.model.canGoBack)
    let press = Task { if skip { w.model.skip() } else { await w.model.next() } }
    await eventually("the move waits") { w.model.moving }
    #expect(!w.model.canGoBack)
    w.model.back()
    #expect(w.model.page == .code)
    read.open()
    await press.value
    await w.model.waitForPage()
    #expect(w.model.page == .login)
    #expect(w.model.canGoBack)
}

// The welcome of the Login page only has two pages, and "Back" on Done goes
// to the Login page, where the switch keeps its state (R747, R776).
@MainActor
@Test func backOnALoginOnlyWelcomeGoesToTheLoginPage() async {
    let w = await makeWelcome(start: .login)
    #expect(!w.model.canGoBack)
    await w.model.next()
    #expect(w.model.page == .done)
    w.model.back()
    #expect(w.model.page == .login)
    #expect(w.model.startAtLogin)
    #expect(!w.model.canGoBack)
    #expect(w.login.registered == 1)
}

// The first scan holds the engine lock on most Macs while the welcome
// shows, so a locked change waits for an idle engine and goes again, and
// the dialog shows once, before the first try (R778). The person never
// sees "A scan is running" in the welcome.
// When a terminal or the Settings tab set the wanted state during the
// wait, the change stops with no second run, so the time of access of the
// other change stays.
@MainActor
@Test(arguments: [(true, false), (false, false), (true, true), (false, true)])
func aLockedAgentChangeWaitsForTheScanAndAsksOnce(wanted: Bool, setElsewhere: Bool) async {
    let idle = IdleWaits()
    var runner: FakeSettingsRunner?
    var waiting: Bool?
    var agent: AgentModel?
    let elsewhere = Date(timeIntervalSince1970: 1_700_000_000)
    let w = await makeWelcome(start: .login) {
        idle.count += 1
        waiting = agent?.waitingToTurn
        if setElsewhere {
            // A terminal changed the access while the scan ran; the engine
            // stays locked for this change.
            runner?.access = wanted
            runner?.accessSince = wanted ? elsewhere : nil
        } else {
            // The running scan ends while the welcome waits.
            runner?.agentResult = .done
        }
    }
    runner = w.runner
    agent = w.model.agent
    w.runner.access = !wanted
    w.runner.agentResult = .locked
    await w.model.setAgentAccess(wanted)
    #expect(w.runner.agentCalls == (setElsewhere ? [wanted] : [wanted, wanted]))
    if setElsewhere && wanted { #expect(w.model.agent?.since == elsewhere) }
    #expect(idle.count == 1)
    #expect(waiting == wanted)
    #expect(w.model.agent?.waitingToTurn == nil)
    #expect(w.model.agent?.on == wanted)
    #expect(w.model.agent?.problem == nil)
    #expect(w.confirmer.asks == (wanted ? 1 : 0))
}

// The wait has a bound, as the folder save: after 5 locks the change
// gives up and shows the lock, so the switch is never held for ever.
@MainActor
@Test func fiveLockedAgentChangesShowTheLock() async {
    let w = await makeWelcome(start: .login)
    w.runner.agentResult = .locked
    await w.model.setAgentAccess(true)
    #expect(w.runner.agentCalls == Array(repeating: true, count: 5))
    #expect(w.model.agent?.problem == .locked)
    #expect(w.model.agent?.on == false)
    #expect(w.confirmer.asks == 1)
}
