import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests of the welcome window (welcome design, sections 5 and 6).
// As the other render tests, they write PNG files for a person to read and
// assert only sizes. The pages hold a scroll view, which ImageRenderer
// draws as a placeholder or not at all, so these tests draw
// through a hosting view in a window that never shows, as `renderInWindow`
// of RenderTests.swift does. The switches are drawn with Theme, so they look
// the same in that window, which is never key, as in a key window.

private let welcomeRenders = renderFolder()

/// renderWelcome draws `view` in a window of its own size, writes it to
/// `name`.png and gives the size of the view in points. The hosting view
/// gets the appearance of `scheme`, so the views follow it and not this Mac
/// (R706). The loop gives the scroll view and the rows turns to lay
/// themselves out before the picture is taken.
@MainActor
private func renderWelcome(_ view: some View, name: String, scheme: ColorScheme) async throws -> CGSize {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    hosting.sizingOptions = [.intrinsicContentSize]
    let window = NSWindow(
        contentRect: NSRect(origin: .zero, size: hosting.fittingSize), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.contentView = hosting
    for _ in 0..<10 {
        hosting.layoutSubtreeIfNeeded()
        window.setContentSize(hosting.fittingSize)
        await Task.yield()
    }
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds), "\(name) did not render")
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = welcomeRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return hosting.bounds.size
}

/// masterIcon is the committed app icon, so the welcome page of the render
/// shows the icon that the app bundle has. A test runs from no bundle, where
/// the view finds no icon of its own.
private func masterIcon(packageFile: String = #filePath) -> NSImage? {
    let app = URL(fileURLWithPath: packageFile)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
    return NSImage(contentsOf: app.appending(path: "Resources/AppIcon-1024.png"))
}

/// welcomeAt makes a welcome model over the fakes of the settings tests and
/// walks it to `page` with the model's own calls. The paths are under the
/// real home folder, so the rows show `~` as they do in the app. The code
/// page has two suggestions and a chosen folder under Documents, which gets
/// the line of macOS's question. `outsideApplications` puts the app on a
/// disk image, and `foldersFail` makes the engine refuse the folders, so the
/// done page shows its "Open Settings". `agent` is the agent access that
/// the engine reports, read before the render as the page reads it; with
/// `.problem` every read of the engine fails with a long line, so the page
/// shows a problem under the switch; with `.waiting` the switch was turned
/// on and its change waits for `idle`, as for a running scan.
@MainActor
private func welcomeAt(
    _ page: WelcomePage, outsideApplications: Bool, foldersFail: Bool, agent state: AgentShown = .off,
    idle: Gate? = nil
) async -> WelcomeModel {
    let home = URL(filePath: NSHomeDirectory())
    let runner = FakeSettingsRunner(stored: [])
    runner.access = state == .on
    if foldersFail { runner.setResult = .refused("this build of Flare is not signed") }
    if state == .waiting { runner.agentResult = .locked }
    let agent = AgentModel(runner: runner, confirmer: FakeConfirmer(state == .waiting))
    if state == .problem {
        runner.readError = .failed("flare-engine settings: open the engine database: unable to open database file")
    }
    await agent.load()
    let picker = FakeFolderPicker([home.appending(path: "Documents/work", directoryHint: .isDirectory)])
    let folders = FoldersModel(runner: runner, picker: picker, scanNow: {})
    let teller = Teller(notifier: FakeNotifier(.notAsked), clock: TestClock())
    await teller.refreshPermission()
    let app = outsideApplications ? "/Volumes/Flare/Flare.app" : "/Applications/Flare.app"
    let login = LoginModel(
        control: FakeLoginControl(.off), app: URL(filePath: app),
        applicationFolders: [URL(filePath: "/Applications")])
    let suggestions = [
        FolderSuggestion(path: home.appending(path: "dev").path, repoCount: 42),
        FolderSuggestion(path: home.appending(path: "Projects").path, repoCount: 0),
    ]
    let model = WelcomeModel(
        findSuggestions: { suggestions }, home: home, picker: picker, folders: folders, teller: teller, login: login,
        agent: agent, waitForIdle: { await idle?.wait() })
    if page == .welcome { return model }
    model.skip()
    await model.waitForPage()
    await model.chooseFolder()
    if page == .code { return model }
    // The done page shows the end of the save, so the walk presses
    // "Continue" on the code page and waits for the save.
    await model.next()
    await model.waitForSave()
    if page == .notifications { return model }
    model.skip()
    if page == .login { return model }
    model.skip()
    return model
}

/// AgentShown is the state of the agent switch that a render draws.
enum AgentShown: String, CaseIterable, Sendable {
    case off, on, problem, waiting
}

/// expectFits draws `model` with the height of its content and checks that
/// the page and the buttons fit the fixed window. In the fixed frame a page
/// that is too tall is cut or hidden by the footer strip and the size still
/// matches, so only this draw can see it.
@MainActor
private func expectFits(_ model: WelcomeModel, presenter: Presenter, name: String, scheme: ColorScheme) async throws {
    var view = WelcomeView(model: model, presenter: presenter, openFlare: {}, openFolders: {}, icon: masterIcon())
    view.naturalHeight = true
    let size = try await renderWelcome(view, name: "\(name)-natural", scheme: scheme)
    print("welcome natural height: \(name) \(size.height)")
    #expect(size.height <= welcomeSize.height, "\(name) needs \(size.height) points")
}

// Each page fits the fixed window of spec 5 in both looks (R706), so no word
// is cut and the window never grows. The light run of the login page is
// outside the Applications folder, and the light run of the done page has
// folders that failed and a first scan that runs, so the longest forms of
// those pages are drawn; the dark run of the done page has a result.
@MainActor
@Test(arguments: [WelcomePage.welcome, .code, .notifications, .login, .done], [ColorScheme.dark, .light])
func theWelcomePagesDraw(page: WelcomePage, scheme: ColorScheme) async throws {
    let model = await welcomeAt(page, outsideApplications: scheme == .light, foldersFail: scheme == .light)
    #expect(model.page == page)
    let presenter = Presenter()
    if scheme == .dark {
        let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
        presenter.apply(.output(output), now: output.generated.addingTimeInterval(120))
    }
    let view = WelcomeView(
        model: model, presenter: presenter, openFlare: {}, openFolders: {}, icon: masterIcon())
    let size = try await renderWelcome(view, name: "welcome-\(page)-\(scheme)", scheme: scheme)
    #expect(size == welcomeSize)
    try await expectFits(model, presenter: presenter, name: "welcome-\(page)-\(scheme)", scheme: scheme)
}

// The done page with the agent switch off, on, waiting for a scan, and with
// a problem under it (R778), in its longest form: the first scan runs and the folders failed
// with "Open Settings". Each fits the window.
@MainActor
@Test(arguments: AgentShown.allCases, [ColorScheme.dark, .light])
func theDonePageDrawsWithTheAgentSwitch(state: AgentShown, scheme: ColorScheme) async throws {
    let idle = Gate()
    defer { idle.open() }
    let model = await welcomeAt(.done, outsideApplications: false, foldersFail: true, agent: state, idle: idle)
    if state == .waiting {
        Task { await model.setAgentAccess(true) }
        await eventually("the change waits for the scan") { model.agent?.waitingToTurn == true }
    }
    #expect(model.agent?.on == (state == .on))
    let presenter = Presenter()
    let name = "welcome-done-agent-\(state)-\(scheme)"
    let view = WelcomeView(model: model, presenter: presenter, openFlare: {}, openFolders: {}, icon: masterIcon())
    let size = try await renderWelcome(view, name: name, scheme: scheme)
    #expect(size == welcomeSize)
    try await expectFits(model, presenter: presenter, name: name, scheme: scheme)
    #expect((model.agent?.problem != nil) == (state == .problem))
}

// The welcome of the Login page only (R747) fits the same window, and its
// dots count two pages.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theLoginOnlyWelcomeDraws(scheme: ColorScheme) async throws {
    let teller = Teller(notifier: FakeNotifier(.allowed), clock: TestClock())
    let picker = FakeFolderPicker()
    let model = WelcomeModel(
        findSuggestions: { [] }, home: URL(filePath: NSHomeDirectory()), picker: picker,
        folders: FoldersModel(runner: FakeSettingsRunner(stored: []), picker: picker, scanNow: {}), teller: teller,
        login: LoginModel(
            control: FakeLoginControl(.off), app: URL(filePath: "/Applications/Flare.app"),
            applicationFolders: [URL(filePath: "/Applications")]),
        start: .login, waitForIdle: {})
    let view = WelcomeView(
        model: model, presenter: Presenter(), openFlare: {}, openFolders: {}, icon: masterIcon())
    let size = try await renderWelcome(view, name: "welcome-login-only-\(scheme)", scheme: scheme)
    #expect(size == welcomeSize)
    try await expectFits(model, presenter: Presenter(), name: "welcome-login-only-\(scheme)", scheme: scheme)
}

// A code row counts the Git repos of a suggestion. A folder that the person
// chose was not counted, and a count of none says nothing, so neither row
// says "0 Git repos"; the count stops at the limit of the suggestions.
@Test(arguments: [
    (nil, nil), (0, nil), (1, "1 Git repo"), (7, "7 Git repos"),
    (FolderSuggestions.countLimit, "99+ Git repos"),
] as [(Int?, String?)])
func aCodeRowSaysHowManyGitReposItHolds(count: Int?, words: String?) {
    #expect(welcomeRepoWords(count) == words)
}

// The line under the agent switch of the done page (R778) says what the
// switch means, also that the agent sends what it reads to its AI
// provider, and with access on where an agent is connected; a wait for
// the scan or a problem takes its place, so the page keeps its height. The
// sentences are the page's contract.
@Test(arguments: [
    ("off", false, nil, nil,
     "With this on, an agent on this Mac, such as Claude, can read what Flare found and send it to its AI provider. You can change it in Settings."),
    ("on", true, nil, nil,
     "An agent on this Mac can read what Flare found and send it to its AI provider. To connect one, open Settings, Agent Access."),
    ("waits to turn on", false, true, nil,
     "Flare turns access on when the running scan ends. Your agent then sends what it reads to its AI provider."),
    ("waits to turn off", true, false, nil, "Flare turns access off when the running scan ends."),
    ("locked", false, nil, FoldersProblem.locked,
     "Flare could not read or change agent access here. Use the switch in Settings, Agent Access, which says why."),
    ("refused, with no engine text", false, nil,
     FoldersProblem.refused(reason: String(repeating: "a long reason ", count: 20), command: "flare-engine agent enable"),
     "Flare could not read or change agent access here. Use the switch in Settings, Agent Access, which says why."),
] as [(String, Bool, Bool?, FoldersProblem?, String)])
func theLineUnderTheAgentSwitchFollowsItsState(
    name: String, on: Bool, waiting: Bool?, problem: FoldersProblem?, want: String
) {
    #expect(welcomeAgentLine(on: on, waitingToTurn: waiting, problem: problem) == want, "\(name)")
}

// The press of the welcome page moves on in one turn, so its button is
// disabled too briefly to hold back the second click of a double click,
// which would land on the code page's "Continue" and confirm folders that
// the person has not seen (R744). The second click and a held Return are
// dropped; a first click and a first Return press.
@MainActor
@Test func theSecondClickOfADoubleClickAndAHeldReturnAreNoPress() throws {
    func click(_ count: Int) throws -> NSEvent {
        try #require(
            NSEvent.mouseEvent(
                with: .leftMouseUp, location: .zero, modifierFlags: [], timestamp: 0, windowNumber: 0,
                context: nil, eventNumber: 0, clickCount: count, pressure: 0))
    }
    func returnKey(repeated: Bool) throws -> NSEvent {
        try #require(
            NSEvent.keyEvent(
                with: .keyDown, location: .zero, modifierFlags: [], timestamp: 0, windowNumber: 0, context: nil,
                characters: "\r", charactersIgnoringModifiers: "\r", isARepeat: repeated, keyCode: 36))
    }
    #expect(!isRepeatedPress(nil))
    #expect(!isRepeatedPress(try click(1)))
    #expect(isRepeatedPress(try click(2)))
    #expect(isRepeatedPress(try click(3)))
    #expect(!isRepeatedPress(try returnKey(repeated: false)))
    #expect(isRepeatedPress(try returnKey(repeated: true)))
}
