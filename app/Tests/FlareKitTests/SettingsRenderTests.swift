import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests of the Settings window (app stages 3 and 4 plan, Tasks 14
// to 18). As in RenderTests.swift, they write PNG files for a person to read
// next to board D, and assert only sizes. The window's controls are native
// (the time picker), and ImageRenderer draws a native control as a
// placeholder, so these tests draw through an NSHostingView that sits in no
// window: AppKit draws it, and no window opens on the screen.

private let settingsRenders = renderFolder()

/// renderSettings draws `view` in a hosting view of its own size, writes it
/// to `name`.png and gives the size of the view in points. The scheme is
/// dark unless the test names another (R706); the hosting view gets its
/// appearance too, so the native controls follow it and not this Mac.
@MainActor
private func renderSettings(_ view: some View, name: String, scheme: ColorScheme = .dark) throws -> CGSize {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds), "\(name) did not render")
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return hosting.bounds.size
}

// The General tab is a grouped form (R699) with the switch "Notifications"
// and the macOS state under it (R669), the stored summary time, the switch
// "Scan when something changes", start at login and the setting
// "Appearance". The macOS line is quiet when macOS allows Flare's
// notifications and is a row with its button when it does not; with the
// switch off it does not show, and the summary picker is off. The login
// rows show the row or the line of each login state that needs one (Task
// 15); one is a register that failed outside the Applications folder
// (ruling R245). The time is 18:30, so the PNG shows whether the picker
// keeps the hour and the minute. The last row has the switch "Scan when
// something changes" off.
@MainActor
@Test(arguments: [
    (NotifyPermission.allowed, true, LoginState.off, false, false, "settings-general"),
    (.denied, true, .off, false, false, "settings-general-macos-denied"),
    (.notAsked, true, .off, false, false, "settings-general-macos-not-asked"),
    (.denied, false, .off, false, false, "settings-general-notifications-off"),
    (.allowed, true, .on, false, false, "settings-general-login-on"),
    (.allowed, true, .needsApproval, false, false, "settings-general-login-needs-approval"),
    (.allowed, true, .off, true, false, "settings-general-login-outside-applications"),
    (.allowed, true, .off, false, true, "settings-general-scan-on-change-off"),
] as [(NotifyPermission, Bool, LoginState, Bool, Bool, String)])
func theGeneralTabRenders(
    permission: NotifyPermission, notifications: Bool, login: LoginState, failedOutside: Bool, scanOff: Bool,
    name: String
) async throws {
    let (size, drawn) = try await renderGeneralTab(
        permission: permission, notifications: notifications, login: login, failedOutside: failedOutside,
        scanOff: scanOff, name: name)
    #expect(size.width == settingsWidth)
    // The form scrolls only so that a window that does not follow the tab
    // cuts no row (R296); in every state its rows must fit under the cap of
    // the window (R738), so the window shows them all. A tab whose rows are
    // taller is held at the cap, so the tab must be below it. The switch
    // "Notifications", the summary row, the scan switch, the login switch
    // and the appearance row each take at least 24 points.
    #expect(drawn >= 5 * 24)
    #expect(size.height < settingsMaxHeight, "\(name): the tab is \(size.height) points high")
}

/// renderGeneralTab draws the General tab with the given states and gives
/// its size and how far down its rows are drawn.
@MainActor
private func renderGeneralTab(
    permission: NotifyPermission, notifications: Bool, login: LoginState = .off, failedOutside: Bool = false,
    scanOff: Bool = false, scheme: ColorScheme = .dark, name: String
) async throws -> (size: CGSize, drawn: CGFloat) {
    let tab = try await generalPane(
        permission: permission, notifications: notifications, login: login, failedOutside: failedOutside,
        scanOff: scanOff)
    let hosting = NSHostingView(rootView: tab.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try bitmap(of: hosting, name: name)
    return (hosting.bounds.size, drawnHeight(rep, of: hosting))
}

/// generalPane makes the General tab with the given states, with the
/// accent that the Settings window gives its switches (R690).
@MainActor
private func generalPane(
    permission: NotifyPermission, notifications: Bool, login: LoginState = .off, failedOutside: Bool = false,
    scanOff: Bool = false
) async throws -> some View {
    let store = DictStore()
    EventScanSetting.set(!scanOff, in: store)
    NotificationSetting.set(notifications, in: store)
    SummaryTime(hour: 18, minute: 30).save(to: store)
    let teller = Teller(notifier: FakeNotifier(permission), store: store, clock: TestClock())
    await teller.refreshPermission()
    let control = FakeLoginControl(login)
    let model = LoginModel(control: control, app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    if failedOutside {
        control.failLeaving = login
        model.set(true)
    }
    return GeneralTab(store: store, teller: teller, login: model, notificationsButton: { _ in }, timeChanged: {})
        .tint(Theme.accent)
}

// The macOS state shows only while the switch "Notifications" is on (R669):
// a quiet line when macOS allows Flare's notifications, and a row with the
// button when macOS does not show them or has not asked yet. The tab keeps
// no hidden copies of its tallest state, which a form would draw as empty
// rows (R699, which changes the one height of R669): with the switch off
// the tab is shorter, and the row with its button is taller than the quiet
// line.
@MainActor
@Test func theGeneralTabShowsTheMacOSLineOnlyWhileTheSwitchIsOn() async throws {
    func height(_ permission: NotifyPermission, _ on: Bool) async throws -> CGFloat {
        let name = "settings-general-row-\(permission)-\(on ? "on" : "off")"
        return try await renderGeneralTab(permission: permission, notifications: on, name: name).size.height
    }
    let allowed = try await height(.allowed, true)
    #expect(try await height(.denied, true) > allowed)
    #expect(try await height(.notAsked, true) > allowed)
    #expect(try await height(.denied, false) < allowed - 10)
}

// Each tab is a grouped form (R699), so a window that gives the General tab
// less than its height cuts nothing: the form scrolls. The tab is drawn in
// both appearances, with the macOS row.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralTabIsAGroupedForm(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let size = try await renderGeneralTab(
        permission: .denied, notifications: true, scheme: scheme, name: "settings-general-form-\(suffix)").size
    #expect(size.width == settingsWidth)
    #expect(size.height > 100)
    let host = NSHostingView(
        rootView: try await generalPane(permission: .denied, notifications: true).environment(\.colorScheme, scheme))
    host.sizingOptions = []
    // A scroll view scrolls only in a window; the window is never shown.
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: 150), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = host
    defer { window.contentView = nil }
    for _ in 0..<20 {
        host.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let scroll = try #require(firstScroll(in: host), "the cut tab does not scroll")
    let document = try #require(scroll.documentView)
    #expect(document.frame.height > scroll.contentView.bounds.height + 50)
}

// The gear of the Settings window sits in the popover header (Task 14). The
// header must still hold "Checked" and the age next to the "Scan now" arrow
// at the ages that a person sees most, with a scan at least once a day:
// minutes, a few hours, and the longest words, 23 hours (owner, stage 1
// polish). A person reads the PNG files for the word; the test asserts the
// size.
@MainActor
@Test(arguments: [(2_700.0, "header-45-min"), (10_800.0, "header-3-hours"), (82_800.0, "header-23-hours")] as [(Double, String)])
func theHeaderKeepsCheckedNextToTheGear(age: Double, name: String) throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(age)
    presenter.apply(.output(output), now: now)
    let view = PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {})
    let size = try renderSettings(view.frame(width: popoverWidth), name: name)
    #expect(size.width == popoverWidth)
}

// The Code folders tab (Task 16): two folders, no folder with its line, and
// a change that the engine refused, with the reason and the terminal command
// (ruling R189). The model reads the fake engine before the draw, so the PNG
// shows the list and not the state before the read.
// The worktree switch shows off in the first three and on in the fourth
// (R660), each with its help line. In the last, a switch change that the
// engine refused shows its reason under the switch, in sight, below a list
// of seven folders that scrolls.
@MainActor
@Test(arguments: [
    (["/Users/me/dev", "/Users/me/Documents/Projects"], false, false, false, "settings-folders"),
    ([], false, false, false, "settings-folders-none"),
    (["/Users/me/dev"], true, false, false, "settings-folders-refused"),
    (["/Users/me/dev"], false, true, false, "settings-folders-worktrees-on"),
    ((1...7).map { "/Users/me/dev/project-\($0)" }, false, false, true, "settings-folders-worktrees-refused"),
] as [([String], Bool, Bool, Bool, String)])
func theFoldersTabRenders(stored: [String], refused: Bool, worktrees: Bool, switchRefused: Bool, name: String)
    async throws
{
    let runner = FakeSettingsRunner(stored: stored)
    runner.scanWorktrees = worktrees
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/work", directoryHint: .isDirectory)]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    await model.load()
    if refused {
        runner.setResult = .refused("this build of Flare is not signed")
        await model.add()
    }
    if switchRefused {
        runner.worktreesResult = .refused("this build of Flare is not signed")
        await model.setWorktrees(true)
    }
    let size = try renderSettings(FoldersTab(model: model), name: name)
    #expect(size.width == settingsWidth)
}

// Code Folders with no folder shows the standard empty view with "Add
// Folder…" (R699), and a list with a folder shows the rows and the plus and
// minus. Before its first read ends the tab does not show the empty view:
// an empty list says nothing yet, and the main button would offer to add
// folders that the person may have already; a read that failed says nothing
// either. The tab takes the height of its content: seven folders make it
// taller than two.
@MainActor
@Test func theFoldersTabShowsTheEmptyView() async throws {
    func model(_ stored: [String], read: Bool, fails: Bool = false) async -> FoldersModel {
        let runner = FakeSettingsRunner(stored: stored)
        if fails { runner.readError = .locked }
        let model = FoldersModel(
            runner: runner, picker: FakeFolderPicker([]),
            engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
        if read { await model.load() }
        return model
    }
    #expect(FoldersTab.content(of: await model([], read: true)) == .empty)
    #expect(FoldersTab.content(of: await model(["/Users/me/dev"], read: true)) == .list)
    #expect(FoldersTab.content(of: await model([], read: false)) == .list)
    #expect(FoldersTab.content(of: await model([], read: true, fails: true)) == .list)
    // One layout pass: the tab's own read has not ended.
    _ = try renderSettings(
        FoldersTab(model: await model([], read: false)).tint(Theme.accent), name: "settings-folders-unread")
    let none = try await renderFoldersTab(stored: [], name: "settings-folders-empty")
    let two = try await renderFoldersTab(
        stored: ["/Users/me/dev", "/Users/me/Documents/Projects"], name: "settings-folders-two")
    let seven = try await renderFoldersTab(
        stored: (1...7).map { "/Users/me/dev/project-\($0)" }, name: "settings-folders-seven")
    #expect(none.width == settingsWidth)
    #expect(seven.height > two.height + 100)
}

// A folder row is a button, so the keyboard (with keyboard navigation on)
// and VoiceOver can select it and the minus can remove it with no mouse
// (R699); a tap gesture alone cannot be reached without a pointer. SwiftUI
// gives a test process no accessibility tree to press, so the test reads
// the kind of view that the row is.
@MainActor
@Test func aFolderRowIsAButtonThatTheKeyboardCanReach() {
    let row = FolderRow(folder: "/Users/me/dev", selected: false, select: {})
    #expect(String(describing: type(of: row.body)).contains("Button<"), "\(type(of: row.body))")
}

// A problem of the worktree switch shows under the switch, in sight (R660).
// With twelve folders and the refused change the tab reaches its cap, and
// the problem is below the edge of the window, so the form scrolls to it.
@MainActor
@Test func theFoldersTabScrollsAProblemOfTheSwitchIntoView() async throws {
    let runner = FakeSettingsRunner(stored: (1...12).map { "/Users/me/dev/project-\($0)" })
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    let window = settingsWindow(FoldersTab(model: model), restored: 60)
    /// The offset of the form's scroll, and the offset of its end.
    func offset() async throws -> (now: CGFloat, end: CGFloat) {
        for _ in 0..<50 {
            window.layoutIfNeeded()
            await Task.yield()
        }
        let host = try #require(window.contentView)
        let scroll = try #require(firstScroll(in: host))
        let end = (scroll.documentView?.frame.height ?? 0) - scroll.contentView.bounds.height
        return (scroll.contentView.bounds.origin.y, end)
    }
    let before = try await offset()
    runner.worktreesResult = .refused("this build of Flare is not signed")
    await model.setWorktrees(true)
    let after = try await offset()
    #expect(abs(before.now) < 1, "the form did not start at its top: \(before.now)")
    // The problem is the last row, so in view means scrolled to the end, less
    // the bottom margin of the form (20 points), which may stay below the
    // edge.
    #expect(after.end > 100, "the tab did not reach its cap: \(after.end)")
    #expect(after.now >= after.end - 25, "the form did not scroll to the problem: \(after.now) of \(after.end)")
}

/// renderFoldersTab draws the Code Folders tab after a read of `stored`.
@MainActor
private func renderFoldersTab(stored: [String], name: String) async throws -> CGSize {
    let model = FoldersModel(
        runner: FakeSettingsRunner(stored: stored), picker: FakeFolderPicker([]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    await model.load()
    return try renderSettings(FoldersTab(model: model).tint(Theme.accent), name: name)
}

/// settingsWindow hosts `view` as the SwiftUI Settings window does on macOS
/// 15: the window reads only its content's minimum and maximum sizes and
/// takes no ideal size, so a frame that macOS restores stays when it is
/// within them (R676, from a probe app on macOS 15.5). The window starts
/// with the short frame `restored` and is never shown.
@MainActor
private func settingsWindow(_ view: some View, restored: CGFloat) -> NSWindow {
    let controller = NSHostingController(rootView: view.environment(\.colorScheme, .dark))
    controller.sizingOptions = [.minSize, .maxSize]
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: restored),
        styleMask: [.titled, .closable], backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.contentViewController = controller
    return window
}

/// agentTab makes the Agent Access tab with its model read: the fake engine
/// has the setups of the fixture, and Claude Desktop is there unless
/// `desktop` is false.
@MainActor
private func agentTab(
    on: Bool, refused: Bool = false, desktop: Bool = true, choice: AgentChoice? = nil
) async -> (AgentTab, AgentModel, FakeSettingsRunner) {
    let runner = FakeSettingsRunner(stored: [])
    runner.access = on
    runner.accessSince = on ? fakeEnableTime : nil
    runner.setup = .success(exampleAgentSetup)
    let model = AgentModel(
        runner: runner, confirmer: FakeConfirmer(true),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"),
        claudeDesktop: desktop
            ? FakeClaudeDesktop(file: URL(filePath: "/x/Flare.mcpb"), app: URL(filePath: "/x/Claude.app")) : nil)
    await model.load()
    if let choice { model.choice = choice }
    if refused {
        runner.agentResult = .refused("this build of Flare is not signed")
        await model.turnOn()
    }
    return (AgentTab(model: model), model, runner)
}

// The Agent Access tab shows one agent at a time (R700): access on with
// Claude Code chosen, access on with Claude Desktop chosen, the two other
// agents, access off, and an enable that the engine refused, with the
// reason and the terminal command (ruling R189). Each is drawn in both
// appearances, and a person reads the PNGs next to mockup 6.3.
@MainActor
@Test(arguments: [
    (true, false, AgentChoice.claudeCode, "settings-agent-on"),
    (true, false, .claudeDesktop, "settings-agent-desktop"),
    (true, false, .cursor, "settings-agent-cursor"),
    (true, false, .codex, "settings-agent-codex"),
    (false, false, .claudeCode, "settings-agent-off"),
    (false, true, .claudeCode, "settings-agent-refused"),
] as [(Bool, Bool, AgentChoice, String)])
func theAgentTabShowsOneAgent(on: Bool, refused: Bool, choice: AgentChoice, name: String) async throws {
    let (tab, _, _) = await agentTab(on: on, refused: refused, choice: choice)
    let size = try renderSettings(tab.tint(Theme.accent), name: name)
    _ = try renderSettings(tab.tint(Theme.accent), name: "\(name)-light", scheme: .light)
    #expect(size.width == settingsWidth)
    // The switch row, and the picker with the setup below it.
    #expect(size.height >= 3 * 44)
    // The groups keep the margin of the form at the right too: a row wider
    // than the window, as the segments of "Connect an agent" were, runs its
    // group past the right edge, where the form draws it cut.
    let hosting = NSHostingView(rootView: tab.tint(Theme.accent).environment(\.colorScheme, .dark))
    hosting.appearance = NSAppearance(named: .darkAqua)
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let right = drawnRight(try bitmap(of: hosting, name: "\(name)-margin"), of: hosting)
    #expect(right <= settingsWidth - 10, "\(name): the groups are drawn up to \(right) points")
}

// The Agent access tab was once cut off at the bottom until a second tab
// switch (owner report, R296): the window took the height of the tab before
// the tab had read the engine. The Agent access and Code folders tabs read
// the engine after they show, and the person's actions add lines to them.
// The General tab reads the login state when it shows, and its login rows
// add the row "Open Login Items" for an approval that macOS waits for.
// Each tab is as tall as its content (R738), so it grows then, and on macOS
// 15 the window follows it (R676). A window that does not follow must still
// cut nothing: each tab is one grouped form (R699), which scrolls in what
// the window gives, down to the bottom of the window. Each row shows the tab
// in a window of its height while the read of the fake engine waits
// (General: with the login off), then lets the read end, makes the change,
// and draws the tab in the same window.
@MainActor
@Test(arguments: [
    ("general", false, "settings-general-grows-needs-approval"),
    ("agent", false, "settings-agent-grows"),
    ("agent", true, "settings-agent-grows-refused"),
    ("folders", false, "settings-folders-grows"),
    ("folders", true, "settings-folders-grows-refused"),
] as [(String, Bool, String)])
func aSettingsTabScrollsWhenItGrowsInAWindowThatDoesNotGrow(tab: String, refused: Bool, name: String) async throws {
    let runner = FakeSettingsRunner(stored: (1...7).map { "/Users/me/dev/project-\($0)" })
    runner.setup = .success(exampleAgentSetup)
    // The tab reads the engine when it shows; the read waits here, so the
    // first height is the one before the read.
    let read = Gate()
    runner.readGate = read
    let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
    let agent = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
    let folders = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/new", directoryHint: .isDirectory)]),
        engine: engine, scanNow: {})
    let store = DictStore()
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let control = FakeLoginControl(.off)
    let login = LoginModel(control: control, app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let view =
        switch tab {
        case "general":
            AnyView(GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}))
        case "agent": AnyView(AgentTab(model: agent))
        default: AnyView(FoldersTab(model: folders))
        }
    let host = NSHostingView(rootView: view.environment(\.colorScheme, .dark))
    host.appearance = NSAppearance(named: .darkAqua)
    let window = hiddenWindow(host)
    defer { window.contentView = nil }
    for _ in 0..<20 {
        host.layoutSubtreeIfNeeded()
        host.frame.size = host.fittingSize
        await Task.yield()
    }
    let before = host.frame.height
    // From here the hosting view does not size its window, so the window
    // keeps its height when the tab grows.
    host.sizingOptions = []

    read.open()
    if tab == "general" {
        // The person asked for start at login in System Settings, and macOS
        // waits for the approval; the tab reads it again.
        control.state = .needsApproval
        login.refresh()
    } else if tab == "agent" {
        await eventually("the tab reads the setups") { agent.setup != nil }
        if refused {
            runner.agentResult = .refused("this build of Flare is not signed")
            await agent.turnOn()
        }
    } else {
        await eventually("the tab reads the folders") { !folders.folders.isEmpty }
        if refused {
            runner.setResult = .refused("this build of Flare is not signed")
            await folders.add()
        }
    }
    for _ in 0..<20 {
        host.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    _ = try bitmap(of: host, name: name)
    #expect(host.frame.height == before)
    // The tab asks for more than the window gives, and never more than the
    // cap, so the window with its toolbar fits the 800 point high screen of
    // a 13 inch Mac.
    let wanted = NSHostingController(rootView: view.environment(\.colorScheme, .dark)).view.fittingSize.height
    #expect(wanted > before, "\(name): the tab did not grow")
    #expect(wanted <= settingsMaxHeight + 0.5, "\(name): the tab asks for \(wanted) points")
    // The form takes the whole window: its content is taller than what it
    // shows, so the rest can be reached, and it ends at the bottom of the
    // window, so no row is cut below it.
    let scroll = try #require(firstScroll(in: host), "\(name): nothing scrolls")
    let content = try #require(scroll.documentView).frame.height
    #expect(content > scroll.contentView.bounds.height + 0.5, "\(name): the content does not scroll")
    let frame = host.convert(scroll.bounds, from: scroll)
    let below = host.isFlipped ? host.bounds.maxY - frame.maxY : frame.minY - host.bounds.minY
    #expect(abs(below) <= 0.5, "\(name): the scroll ends \(below) points above the bottom")
}

// The Sources tab (ruling R420): the NVD notice, the line about the full
// notice and the list of sources, which scrolls. A person reads the PNG for
// the words; the test asserts the size. The list is taller than the cap, so
// the tab must scroll and stay on the 800 point high screen of a 13 inch Mac
// with the window's toolbar.
@MainActor
@Test func theSourcesTabRenders() throws {
    let size = try renderSettings(SourcesTab(), name: "settings-sources")
    #expect(size.width == settingsWidth)
    #expect(size.height <= 650)
}

// The About tab (owner request of 2026-11-11): the name, the version and the
// contact link. The test runs in no app bundle, so it passes the committed
// master of the app icon and a fixed version, and the PNG shows the tab as
// the installed app draws it.
@MainActor
@Test func theAboutTabRenders() throws {
    let master = URL(filePath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "Resources/AppIcon-1024.png")
    let icon = try #require(NSImage(contentsOf: master))
    let size = try renderSettings(AboutTab(icon: icon, version: "Version 0.1.0 (412)"), name: "settings-about")
    #expect(size.width == settingsWidth)
    #expect(size.height <= 650)
}

// With the update keys (a release build) the About tab has the update rows
// under the version (R678); the render above has no model and no rows (a
// local build, R677). The tab is as tall as its rows (R738), so the rows
// make it taller, and a button that cannot check is dimmed, so its picture
// differs from the normal one.
@MainActor
@Test func theAboutTabDrawsTheUpdateControls() throws {
    final class Driver: UpdateDriving {
        var automaticallyChecks = true
        var canCheck: Bool
        init(canCheck: Bool) { self.canCheck = canCheck }
        func checkForUpdates() {}
        func probe() {}
    }
    func tab(_ driver: Driver?) -> some View {
        AboutTab(icon: NSImage(), version: "Version 0.1.0 (412)", update: UpdateModel(driver: driver))
            .tint(Theme.accent)
    }
    let size = try renderSettings(tab(Driver(canCheck: true)), name: "settings-about-updates")
    _ = try renderSettings(tab(Driver(canCheck: true)), name: "settings-about-updates-light", scheme: .light)
    _ = try renderSettings(tab(Driver(canCheck: false)), name: "settings-about-updates-busy")
    let plain = try renderSettings(tab(nil), name: "settings-about-updates-none")
    #expect(size.width == settingsWidth && plain.width == settingsWidth)
    #expect(size.height > plain.height)
    let normal = try Data(contentsOf: settingsRenders.appending(path: "settings-about-updates.png"))
    let busy = try Data(contentsOf: settingsRenders.appending(path: "settings-about-updates-busy.png"))
    #expect(busy != normal)
}

/// renderMeasured draws `view` as renderSettings does, after the view had
/// turns to lay out its scroll, and gives its size and the height of the
/// content of its first scroll. The Health tab is as tall as its page up to
/// the cap of the window (R738) and scrolls in it, so what the page shows is
/// read from the height of its content. The hosting view sits in no window.
@MainActor
private func renderMeasured(_ view: some View, name: String) async throws -> (size: CGSize, content: CGFloat) {
    let drawn = try await renderMeasuredImage(view, name: name)
    return (drawn.size, try #require(drawn.content, "\(name) has no scroll"))
}

/// renderMeasuredImage is renderMeasured in the scheme `scheme`, and gives
/// the picture too. The content height is nil for a view with no scroll.
@MainActor
private func renderMeasuredImage(
    _ view: some View, name: String, scheme: ColorScheme = .dark
) async throws -> (size: CGSize, image: CGImage, content: CGFloat?) {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    let window = hiddenWindow(hosting)
    defer { window.contentView = nil }
    for _ in 0..<20 {
        hosting.layoutSubtreeIfNeeded()
        hosting.frame.size = hosting.fittingSize
        await Task.yield()
    }
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds), "\(name) did not render")
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    let content = firstScroll(in: hosting)?.documentView?.frame.height
    return (hosting.bounds.size, try #require(rep.cgImage), content)
}

// The Health tab (Task 18; rulings R196 and R701), with the app's "Scan Now"
// set:
// - a clean scan on fresh data, with the clear line under the verdict;
// - a clean scan on data 2 days old, with the yellow light (R309);
// - the fixture, a clean scan of golden layer 1 inputs on data 5 days old,
//   whose problem row says that the feed's publisher has made no newer feed
//   (R297);
// - the fixture after a scan that failed as a whole: its problem row, and a
//   data row that no longer blames the publisher (R297);
// - a scan with a failed part, a stale shard, error lines, 7 apps and a
//   reason code with no sentence ("Other reasons");
// - a scan with 30 error lines and 40 items, with both rows open, which is
//   taller than the cap of the window and scrolls in it (R380, R738);
// - the tab before the first output.
// And the causes of old data (R297), each a problem row:
// - a feed 6 days old after a scan 2 hours ago: the publisher;
// - the same with a stale shard, which adds its row;
// - a last scan 5 days ago, and a later scan that failed in the sync;
// - the same while a scan runs.
// And the feed times of a newer engine (R317, R318), with the feed line
// under "Vulnerability data":
// - a feed 2 days old from a host that expired 2 hours ago, read by a scan
//   2 hours ago: red, a warm age and the publisher's row;
// - a feed 6 days old that no sync has read for 5 days, in an output that a
//   scan without a sync saved 2 hours ago.
// And a scan that failed after an output on fresh data, light and dark.
// The fixture renders show "Feed: a folder on this Mac".
// The light of the verdict (R309) is green in the clean and long renders,
// yellow in a render on data 2 days old, and red in the other renders with
// an output.
// The paths are made up.
@MainActor
@Test(arguments: [
    ("clean", "settings-health-clear"),
    ("aging", "settings-health-aging"),
    ("fixture", "settings-health-old-data"),
    ("failed", "settings-health-scan-failed"),
    ("failed fresh", "settings-health-scan-failed-fresh-data"),
    ("problems", "settings-health-problems"),
    ("long", "settings-health-long"),
    ("none", "settings-health-no-scan"),
    ("publisher", "settings-health-feed-not-published"),
    ("publisher and parts", "settings-health-feed-and-parts"),
    ("no scan", "settings-health-no-recent-scan"),
    ("scanning", "settings-health-no-recent-scan-scanning"),
    ("expired", "settings-health-feed-expired"),
    ("not read", "settings-health-feed-not-read"),
])
func theHealthTabRenders(output: String, name: String) async throws {
    let (presenter, now) = try healthPresenter(output)
    let open: Set<HealthRow> = output == "long" ? [.problem("errors"), .notChecked("not_in_mapping")] : []
    let tab = HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation(), open: open)
        .environment(\.scanNow, ScanNowAction {})
    let (size, content) = try await renderMeasured(tab, name: name)
    #expect(size.width == settingsWidth)
    if output == "failed fresh" {
        // A failed scan on fresh data says "Flare needs attention" with
        // "Problems" (controller ruling of 2026-11-16 on R701), drawn light
        // too.
        _ = try await renderMeasuredImage(tab, name: "\(name)-light", scheme: .light)
    }
    // The verdict and the facts; and at least one more row, except before
    // an output. CGFloat makes the sum a size: Swift 6.1 infers an Int for
    // it and then cannot compare it with a CGFloat.
    #expect(content >= CGFloat(60 + (output == "none" ? 0 : 44)), "\(name): \(content)")
    if output == "long" {
        // The long page with its two rows open is taller than the cap of
        // the window, so it scrolls in it (R738, R380).
        #expect(content > settingsMaxHeight)
    }
    // Each cause of old data is a row of "Problems". The floors sit above
    // the clean page (200 points) by the group of one row, and a little
    // under the page that this test drew on 2026-11-18 (306 points for the
    // publisher and for the read, 322 with the expired feed's row and note,
    // 327 for a later scan that failed, with its own row, and 343 with the
    // stale shard's row as well), so a lost row fails.
    let floors: [String: CGFloat] = [
        "publisher": 300, "publisher and parts": 335, "no scan": 320, "scanning": 320, "expired": 315,
        "not read": 300,
    ]
    if let floor = floors[output] {
        #expect(content >= floor, "\(name): \(content)")
    }
}

// The appearance (R706): the General tab, with the setting "Appearance" set
// to the scheme of the draw, and the Health tab with a failed part, drawn
// light and dark. The light pictures must be light on the whole and the
// dark ones dark.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralAndHealthTabsFollowTheAppearance(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let store = DictStore()
    AppearanceSetting.set(scheme == .light ? .light : .dark, in: store)
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let general = try await renderMeasuredImage(
        GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}),
        name: "appearance-settings-general-\(suffix)", scheme: scheme)
    #expect(general.size.width == settingsWidth)
    #expect((meanLightness(general.image) > 0.5) == (scheme == .light))
    let (presenter, now) = try healthPresenter("problems")
    let health = try await renderMeasuredImage(
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "appearance-settings-health-\(suffix)", scheme: scheme)
    #expect(health.size.width == settingsWidth)
    #expect((meanLightness(health.image) > 0.5) == (scheme == .light))
}

// The rows of the Health tab open in place (R701): a problem row to its raw
// lines in a mono block, and a not checked row to its inputs with their
// places, drawn light and dark (R706). An open row adds its lines, so the
// page is taller than with every row closed.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theHealthTabOpensARowInPlace(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let (presenter, now) = try healthPresenter("problems")
    func tab(_ open: Set<HealthRow>) -> some View {
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation(), open: open)
            .environment(\.scanNow, ScanNowAction {})
    }
    let closed = try await renderMeasuredImage(tab([]), name: "settings-health-closed-\(suffix)", scheme: scheme)
    let open = try await renderMeasuredImage(
        tab([.problem("errors"), .notChecked("folder_not_found")]), name: "settings-health-open-\(suffix)",
        scheme: scheme)
    #expect(open.size.width == settingsWidth)
    let closedContent = try #require(closed.content)
    let openContent = try #require(open.content)
    #expect(openContent > closedContent, "\(closedContent) then \(openContent)")
    #expect((meanLightness(open.image) > 0.5) == (scheme == .light))
}

/// healthPresenter gives a presenter that shows the case `output` of
/// theHealthTabRenders, and the time to draw it at.
@MainActor
private func healthPresenter(_ output: String) throws -> (Presenter, Date) {
    let presenter = Presenter()
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    var scan: ScanOutput?
    switch output {
    case "clean", "failed fresh":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z")
    case "aging":
        // Two days old at the time of the draw: not old by R263, so the
        // light is yellow and the age line is not warm.
        scan = try healthOutput(feed: "2026-11-02T14:00:00Z")
    case "fixture", "failed":
        scan = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    case "problems":
        scan = try healthProblemsOutput()
    case "long":
        scan = try healthOutput(feed: "2026-11-04T01:00:00Z", errors: 30, items: 40)
    case "expired":
        // Expired 2 hours before the draw, at 48 hours after the feed (the
        // default of R315), and read by the scan of the output.
        scan = try healthOutput(
            feed: "2026-11-02T12:00:00Z", expires: "2026-11-04T12:00:00Z", checked: "2026-11-04T12:00:00Z",
            source: "127.0.0.1:8787")
    case "not read":
        scan = try healthOutput(
            feed: "2026-10-29T06:00:00Z", checked: "2026-10-30T14:00:00Z", source: "feed.example.org")
    case "publisher", "publisher and parts", "no scan", "scanning":
        let stale = output == "publisher and parts" ? ["npm": "download failed: connection reset"] : [:]
        scan = try healthOutput(feed: "2026-10-29T06:00:00Z", stale: stale)
    default:
        break
    }
    if let scan {
        let hours: Double = output == "no scan" || output == "scanning" ? 120 : 2
        now = scan.generated.addingTimeInterval(hours * 3_600)
        presenter.apply(.output(scan), now: now)
    }
    if output == "failed" || output == "failed fresh" {
        presenter.apply(.failed("The scan stopped: the engine database is damaged."), now: now)
    }
    if output == "no scan" || output == "scanning" {
        presenter.apply(
            .failed("feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory"), now: now)
    }
    if output == "scanning" {
        presenter.scanStarted()
    }
    return (presenter, now)
}

// The bottom line of the popover has "Learn more" next to its words (Task
// 18; ruling R193). A failed scan with a long raw text says only "The last
// scan failed.", and the raw text is in the Health tab (R693).
@MainActor
@Test func theFooterKeepsLearnMoreNextToALongError() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(5 * 60)
    presenter.apply(.output(output), now: now)
    presenter.apply(
        .failed("The engine stopped with exit code 1: the feed signature does not match the key in the app."),
        now: now)
    let view = PopoverView(
        presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, settings: SettingsNavigation())
    let size = try renderSettings(view.frame(width: popoverWidth), name: "footer-learn-more-long-error")
    #expect(size.width == popoverWidth)
}

/// healthOutput is a scan with no things, on the feed time `feed`, with
/// `errors` error lines, `items` apps that the mapping does not know, the
/// stale shards `stale` and, when given, the end of the feed, its last read
/// and its source.
func healthOutput(
    feed: String, errors: Int = 0, items: Int = 0, stale: [String: String] = [:], expires: String? = nil,
    checked: String? = nil, source: String? = nil
) throws -> ScanOutput {
    var json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": feed, "things": [], "stale": stale,
        "errors": (0..<errors).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "not_checked": (0..<items).map {
            ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
             "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
        },
        "texts": ["not_in_mapping": "Flare does not know which vulnerability reports apply to this item."],
    ]
    // The engine leaves each of these out when it does not know it.
    for (key, value) in ["feed_expires": expires, "feed_checked": checked, "feed_source": source] {
        if let value {
            json[key] = value
        }
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// healthProblemsOutput is a scan with something in every part of the
/// Health tab. The feed is 5 days old, so the age turns warm.
private func healthProblemsOutput() throws -> ScanOutput {
    var notChecked: [[String: String]] = (1...7).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "not_in_mapping"]
    }
    notChecked.insert(
        ["kind": "lockfile", "name": "/Users/me/dev/old", "version": "", "location": "/Users/me/dev/old",
         "reason": "folder_not_found"], at: 2)
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-10-30T01:00:00Z",
        "things": [], "failed_areas": ["docker"], "stale": ["npm": "download failed: connection reset"],
        "errors": [
            "code: /Users/me/dev/shop/package-lock.json: unexpected end of JSON input",
            "docker: image \"web:latest\": manifest unknown",
        ],
        "not_checked": notChecked,
        "texts": [
            "not_in_mapping":
                "Flare does not know which vulnerability reports apply to this item, so it did not check it."
        ],
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

// A window that does not follow the Health tab (R296; on macOS 15 it
// follows, R676) keeps its height while the Health page grows. For example, the app first
// shows the saved output (`flare-engine last`), and an older engine saved
// it without the feed source, so the tab has no feed line (R317). A scan
// then gives an output with the feed source while the tab shows, which
// adds the feed line to the Last scan section (owner report: the feed line
// was cut in half, and the rule of "Not checked" ran through it). Each row
// draws the tab once, then changes the presenter and draws the tab again
// in the same view, as such a window does:
// - a tab with parts below the last scan, which gets the feed line;
// - a clear tab, which has no parts, and gets the feed line;
// - a tab with one part on old data, after a scan that failed in the sync
//   with a long error, which adds the footer error, a longer cause and "Scan
//   now".
// The whole page scrolls in the tab (R380). The tab shows the top of the
// page as a new tab of the same page draws it, so no line is squeezed or
// drawn over, and a scroll view ends at the bottom of the tab, so the
// lines below can be reached.
@MainActor
@Test(arguments: [
    ("feed line", "settings-health-grows-feed-line"),
    ("clear", "settings-health-grows-clear"),
    ("failed scan", "settings-health-grows-failed-scan"),
])
func theHealthTabScrollsWhenItGrowsInAWindowThatDoesNotGrow(change: String, name: String) async throws {
    let presenter = Presenter()
    let feed = change == "failed scan" ? "2026-10-29T06:00:00Z" : "2026-11-04T09:00:00Z"
    let items = change == "clear" ? 0 : change == "failed scan" ? 1 : 12
    let saved = try healthOutput(feed: feed, items: items)
    let now = saved.generated.addingTimeInterval(change == "failed scan" ? 120 * 3_600 : 5 * 60)
    presenter.apply(.output(saved), now: now)
    func tab() -> some View {
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {})
            .environment(\.colorScheme, .dark)
    }
    let window = NSHostingView(rootView: tab())
    let windowHolder = hiddenWindow(window)
    defer { windowHolder.contentView = nil }
    for _ in 0..<20 {
        window.layoutSubtreeIfNeeded()
        window.frame.size = window.fittingSize
        await Task.yield()
    }
    let before = try #require(firstScroll(in: window)?.documentView, "\(name): nothing scrolls").frame.height
    // From here the hosting view does not size its window, so the window
    // keeps its height when the page grows.
    window.sizingOptions = []

    if change == "failed scan" {
        presenter.apply(
            .failed(
                "feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory; "
                    + "read shard npm: open /Volumes/feed/shards/npm/0001.zst: no such file or directory; "
                    + "read shard PyPI: open /Volumes/feed/shards/PyPI/0001.zst: no such file or directory; "
                    + "read shard Go: open /Volumes/feed/shards/Go/0001.zst: no such file or directory"),
            now: now)
    } else {
        let scanned = try healthOutput(feed: feed, items: items, source: "127.0.0.1:9787")
        presenter.apply(.output(scanned), now: now)
    }
    for _ in 0..<20 {
        window.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let shown = try bitmap(of: window, name: name)

    // A new tab of the same page.
    let fresh = NSHostingView(rootView: tab())
    let freshHolder = hiddenWindow(fresh)
    defer { freshHolder.contentView = nil }
    for _ in 0..<20 {
        fresh.layoutSubtreeIfNeeded()
        fresh.frame.size = fresh.fittingSize
        await Task.yield()
    }
    let scroll = try #require(firstScroll(in: window), "\(name): nothing scrolls")
    let after = try #require(scroll.documentView).frame.height
    #expect(after > before, "\(name): the page did not grow")
    // The tab shows the top of the page as the new tab draws it, so no
    // line was squeezed or drawn over.
    let whole = try bitmap(of: fresh, name: "\(name)-fresh")
    #expect(differentRows(shown, whole) == 0, "\(name): the tab does not show the top of the page")
    // The rest can be reached: a scroll view ends at the bottom of the tab.
    let frame = window.convert(scroll.bounds, from: scroll)
    let bottom = window.isFlipped ? window.bounds.maxY - frame.maxY : frame.minY - window.bounds.minY
    #expect(abs(bottom) <= 0.5, "\(name): the scroll ends \(bottom) points above the bottom")
}

/// hiddenWindow puts `view` in a window as wide as the Settings window and
/// as tall as its cap, and gives the window, which the caller keeps while it
/// uses the view. A scroll view lays out its content only in a window, so
/// the height of the content can be read. The window is never shown.
@MainActor
private func hiddenWindow(_ view: NSView) -> NSWindow {
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: settingsMaxHeight), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = view
    return window
}

/// bitmap draws `view` at its size, writes it to `name`.png and gives the
/// drawing.
@MainActor
private func bitmap(of view: NSView, name: String) throws -> NSBitmapImageRep {
    let rep = try #require(view.bitmapImageRepForCachingDisplay(in: view.bounds), "\(name) did not render")
    view.cacheDisplay(in: view.bounds, to: rep)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = settingsRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return rep
}

/// differentRows counts the rows of pixels of `top` that differ from the
/// same rows at the top of `whole`. Row 0 is the top in both. A channel
/// that differs by a few steps is the same: the edge of the "Scan now"
/// button is drawn one step apart in two hosting views.
private func differentRows(_ top: NSBitmapImageRep, _ whole: NSBitmapImageRep) -> Int {
    guard top.pixelsWide == whole.pixelsWide, top.bytesPerRow == whole.bytesPerRow,
          top.pixelsHigh <= whole.pixelsHigh, let a = top.bitmapData, let b = whole.bitmapData
    else { return Int.max }
    return (0..<top.pixelsHigh).filter { row in
        (0..<top.bytesPerRow).contains { abs(Int(a[row * top.bytesPerRow + $0]) - Int(b[row * whole.bytesPerRow + $0])) > 4 }
    }.count
}

/// drawnHeight gives how far down `rep`, the drawing of `view`, has
/// anything other than the background, in points from the top. The
/// background is the color of the bottom left pixel; a channel that differs
/// by a few steps is the same, as in differentRows.
@MainActor
private func drawnHeight(_ rep: NSBitmapImageRep, of view: NSView) -> CGFloat {
    guard let data = rep.bitmapData, rep.pixelsHigh > 0, view.bounds.height > 0 else { return 0 }
    let last = (rep.pixelsHigh - 1) * rep.bytesPerRow
    let pixel = rep.bitsPerPixel / 8
    let background = (0..<pixel).map { data[last + $0] }
    let row = (0..<rep.pixelsHigh).last { row in
        (0..<rep.pixelsWide * pixel).contains {
            abs(Int(data[row * rep.bytesPerRow + $0]) - Int(background[$0 % pixel])) > 4
        }
    }
    return CGFloat((row ?? -1) + 1) * view.bounds.height / CGFloat(rep.pixelsHigh)
}

/// drawnTop gives where `rep`, the drawing of `view`, first has anything
/// other than the background, in points from the top. The background is
/// found as in drawnHeight.
@MainActor
private func drawnTop(_ rep: NSBitmapImageRep, of view: NSView) -> CGFloat {
    guard let data = rep.bitmapData, rep.pixelsHigh > 0, view.bounds.height > 0 else { return 0 }
    let last = (rep.pixelsHigh - 1) * rep.bytesPerRow
    let pixel = rep.bitsPerPixel / 8
    let background = (0..<pixel).map { data[last + $0] }
    let row = (0..<rep.pixelsHigh).first { row in
        (0..<rep.pixelsWide * pixel).contains {
            abs(Int(data[row * rep.bytesPerRow + $0]) - Int(background[$0 % pixel])) > 4
        }
    }
    return CGFloat(row ?? rep.pixelsHigh) * view.bounds.height / CGFloat(rep.pixelsHigh)
}

/// drawnRight gives where `rep`, the drawing of `view`, last has anything
/// other than the background, in points from the left. The background is
/// found as in drawnHeight.
@MainActor
private func drawnRight(_ rep: NSBitmapImageRep, of view: NSView) -> CGFloat {
    guard let data = rep.bitmapData, rep.pixelsWide > 0, view.bounds.width > 0 else { return 0 }
    let last = (rep.pixelsHigh - 1) * rep.bytesPerRow
    let pixel = rep.bitsPerPixel / 8
    let background = (0..<pixel).map { data[last + $0] }
    let column = (0..<rep.pixelsWide).last { column in
        (0..<rep.pixelsHigh).contains { row in
            (0..<pixel).contains {
                abs(Int(data[row * rep.bytesPerRow + column * pixel + $0]) - Int(background[$0])) > 4
            }
        }
    }
    return CGFloat((column ?? -1) + 1) * view.bounds.width / CGFloat(rep.pixelsWide)
}

/// firstScroll gives the first scroll view in `view`.
@MainActor
private func firstScroll(in view: NSView) -> NSScrollView? {
    if let scroll = view as? NSScrollView { return scroll }
    return view.subviews.lazy.compactMap { firstScroll(in: $0) }.first
}

// The Health tab scrolls to the part that the navigation names when it
// shows, opens that row, and scrolls to its top for the gear (R676). The
// owner clicked the link next to "Docker was not running" and landed in
// another group of the not checked list. The Docker row is last, under the
// error row and 12 rows of other reasons, so it is out of view at the top of
// a window of 300 points, and so is the row of the Chrome data folder that
// Flare cannot read, which the Chrome note of the bottom line names (R712).
// "Part of the scan failed" names the failed part,
// whose row is under the verdict and its facts, also below the top of the
// window. A scan that failed sends the person to the top, where its row is
// under the verdict, and that row opens with the engine's words (review of
// R742). The tab must scroll to the row once it appears and open it, and go
// back to the top when the navigation asks again while it shows.
@MainActor
@Test(arguments: ["docker", "chrome", "failed area", "failed scan"])
func theHealthTabScrollsToThePartThatTheNavigationNames(part: String) async throws {
    var notChecked: [[String: String]] = (0..<12).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "reason_\($0)"]
    }
    if part == "docker" {
        notChecked.append(
            ["kind": "docker", "name": "Docker", "version": "", "location": "", "reason": "docker_not_running"])
    }
    if part == "chrome" {
        notChecked.append(
            ["kind": "browser_extension", "name": "Chrome", "version": "",
             "location": "/Users/me/Library/Application Support/Google/Chrome", "reason": "browser_data_not_readable"])
    }
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-11-04T09:00:00Z", "things": [],
        "not_checked": notChecked, "failed_areas": part == "failed area" ? ["code"] : [],
        "errors": (0..<30).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "texts": Dictionary(uniqueKeysWithValues: (0..<12).map { ("reason_\($0)", "Flare could not check this, case \($0).") }),
    ]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(5 * 60)
    presenter.apply(.output(output), now: now)
    if part == "failed scan" {
        presenter.apply(.failed("The scan stopped: the engine database is damaged."), now: now)
    }
    let want: HealthPart =
        switch part {
        case "docker": .notChecked(reason: "docker_not_running")
        case "chrome": .notChecked(reason: "browser_data_not_readable")
        case "failed scan": .top
        default: .failedAreas
        }
    // The link of the bottom line names the part; Docker off is its own
    // message there (controller ruling of 2026-11-16 on R693).
    let message = bottomMessage(
        note: nil, screen: presenter.screen, mainView: true, update: nil, notifications: .allowed, notice: false)
    let linked = try #require(message?.learnMorePart)
    #expect(linked == want)
    // Each window is kept until the end of the test: a host keeps no
    // reference to its window, and a scroll view scrolls only in a window.
    var windows: [NSWindow] = []
    func shown(_ navigation: SettingsNavigation) -> NSHostingView<some View> {
        let host = NSHostingView(
            rootView: HealthTab(presenter: presenter, now: { now }, navigation: navigation)
                .environment(\.colorScheme, .dark))
        host.sizingOptions = []
        // The window is never shown.
        let window = NSWindow(
            contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: 300), styleMask: [.borderless],
            backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        windows.append(window)
        return host
    }
    func scroll(in host: NSView) async throws -> NSScrollView {
        for _ in 0..<50 {
            host.layoutSubtreeIfNeeded()
            await Task.yield()
        }
        return try #require(firstScroll(in: host))
    }
    // The same tab opened from the gear, with every row closed.
    let closed = try await scroll(in: shown(SettingsNavigation(tab: .health)))
    let navigation = SettingsNavigation(tab: .health)
    navigation.healthPart = linked
    let host = shown(navigation)
    let atPart = try await scroll(in: host)
    if want == .top {
        #expect(abs(atPart.contentView.bounds.origin.y) < 1, "\(part): \(atPart.contentView.bounds.origin.y)")
    } else {
        let floor: CGFloat = part == "failed area" ? 150 : 250
        #expect(atPart.contentView.bounds.origin.y > floor, "\(part): \(atPart.contentView.bounds.origin.y)")
    }
    #expect(navigation.healthPart == nil, "the part was not used up")
    // The row of the part is open: the page is taller by its lines.
    let openHeight = try #require(atPart.documentView).frame.height
    let closedHeight = try #require(closed.documentView).frame.height
    #expect(openHeight > closedHeight + 10, "\(part): \(closedHeight) then \(openHeight)")
    navigation.healthPart = .top
    let atTop = try await scroll(in: host)
    #expect(abs(atTop.contentView.bounds.origin.y) < 1, "the tab did not scroll to its top")
}

// The Health tab names why the last scan ran, under "Checked" (R592). The
// record has the time of the scan shown, so the line shows.
@MainActor
@Test func theHealthTabRendersTheReasonOfTheLastScan() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let scan = try #require(presenter.output).generated
    let store = DictStore()
    ScanReasonRecord(generated: scan, reasons: [.feed, .code]).save(to: store)
    let with = try await renderMeasured(
        HealthTab(presenter: presenter, now: { now }, store: store, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "settings-health-reason")
    let without = try await renderMeasured(
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}),
        name: "settings-health-clear-no-reason")
    #expect(with.size.width == settingsWidth)
    // The reason line adds one line of 12 point text to the page.
    #expect(with.content > without.content)
}

/// ShownTab is what a window that sizes as the Settings window does gives a
/// tab: the height of its content, and, for a tab with a scroll, the height
/// of what the scroll holds and of the part of it that shows.
private struct ShownTab {
    let height: CGFloat
    let scroll: (content: CGFloat, shown: CGFloat)?
}

/// settingsWindowTabs shows each view of `tabs` in turn in one window that
/// sizes as the SwiftUI Settings window does on macOS 15, and gives what the
/// window shows after each. Its content's minimum and maximum sizes bound
/// the window, and the window takes no ideal size, so a frame that macOS
/// restores stays when it is within those bounds: a probe app with a real
/// Settings scene on macOS 15.5 showed this (R676). The window starts with
/// the frame `restored` and is never shown.
@MainActor
private func settingsWindowTabs(_ tabs: [AnyView], restored: CGFloat) async -> [ShownTab] {
    let controller = NSHostingController(rootView: AnyView(EmptyView()))
    controller.sizingOptions = [.minSize, .maxSize]
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: restored),
        styleMask: [.titled, .closable], backing: .buffered, defer: false)
    window.contentViewController = controller
    var shown: [ShownTab] = []
    for tab in tabs {
        controller.rootView = AnyView(tab.environment(\.colorScheme, .dark))
        if shown.isEmpty {
            window.setContentSize(NSSize(width: settingsWidth, height: restored))
        }
        for _ in 0..<20 {
            window.layoutIfNeeded()
            await Task.yield()
        }
        let scroll = firstScroll(in: controller.view).flatMap { scroll in
            scroll.documentView.map { (content: $0.frame.height, shown: scroll.contentView.bounds.height) }
        }
        shown.append(ShownTab(height: window.contentLayoutRect.height, scroll: scroll))
    }
    return shown
}

// Each tab of the Settings window is as tall as its content, up to the cap,
// so the window fits each tab as a native settings window does (R738, owner
// request of 2026-11-18). Each tab shows in turn in one window, from a short
// and a tall restored frame: the Code folders and Agent access tabs before
// and after they read the engine and after a refused change, and the Health
// tab before the first scan, with a clear page and with a page longer than
// the cap. The window takes each tab's own height. A tab whose content fits
// under the cap shows all of it with no room left in its scroll, and a
// taller one is at the cap and scrolls. A new hosting view of each tab also
// asks for that height on its first layout pass, so a window that takes the
// ideal size of its content gets it too, and never a strip (R662).
@MainActor
@Test(arguments: [100.0, 900.0] as [CGFloat])
func theSettingsWindowTakesTheHeightOfEachTab(restored: CGFloat) async throws {
    let store = DictStore()
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/Documents/Projects"])
    runner.setup = .success(exampleAgentSetup)
    let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
    let picker = FakeFolderPicker([URL(filePath: "/Users/me/new", directoryHint: .isDirectory)])
    // The tabs before the read read the engine when they show, as the real
    // tab does; their reads wait until the end of the test.
    let read = Gate()
    defer { read.open() }
    func waiting() -> FakeSettingsRunner {
        let waiting = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/Documents/Projects"])
        waiting.setup = .success(exampleAgentSetup)
        waiting.readGate = read
        return waiting
    }
    let newFolders = FoldersModel(runner: waiting(), picker: picker, engine: engine, scanNow: {})
    let readFolders = FoldersModel(runner: runner, picker: picker, engine: engine, scanNow: {})
    await readFolders.load()
    let newAgent = AgentModel(runner: waiting(), confirmer: FakeConfirmer(true), engine: engine)
    let readAgent = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
    await readAgent.load()
    let refusing = FakeSettingsRunner(stored: ["/Users/me/dev"])
    refusing.setup = .success(exampleAgentSetup)
    refusing.setResult = .refused("this build of Flare is not signed")
    refusing.agentResult = .refused("this build of Flare is not signed")
    let refusedFolders = FoldersModel(runner: refusing, picker: picker, engine: engine, scanNow: {})
    await refusedFolders.load()
    await refusedFolders.add()
    let refusedAgent = AgentModel(runner: refusing, confirmer: FakeConfirmer(true), engine: engine)
    await refusedAgent.load()
    await refusedAgent.turnOn()
    func health(_ output: String) throws -> AnyView {
        let (presenter, now) = try healthPresenter(output)
        // The long page has its two rows open, so it is taller than the cap
        // (R701 folds the raw lines).
        let open: Set<HealthRow> = output == "long" ? [.problem("errors"), .notChecked("not_in_mapping")] : []
        // Each page is a view of its own, as the tab of the real window is
        // after a tab change, so the open rows of the long page are not the
        // state of the page before it.
        return AnyView(
            HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation(), open: open)
                .environment(\.scanNow, ScanNowAction {})
                .id(output))
    }
    let tabs: [(String, AnyView)] = [
        ("general", AnyView(GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}))),
        ("folders before the read", AnyView(FoldersTab(model: newFolders))),
        ("folders", AnyView(FoldersTab(model: readFolders))),
        ("folders refused", AnyView(FoldersTab(model: refusedFolders))),
        ("agent before the read", AnyView(AgentTab(model: newAgent))),
        ("agent", AnyView(AgentTab(model: readAgent))),
        ("agent refused", AnyView(AgentTab(model: refusedAgent))),
        ("health before the first scan", try health("none")),
        ("health clear", try health("clean")),
        ("health long", try health("long")),
        ("sources", AnyView(SourcesTab())),
        ("about", AnyView(AboutTab(icon: nil, version: "Version 0.1.0 (412)"))),
    ]
    let shown = await settingsWindowTabs(tabs.map(\.1), restored: restored)
    var heights: [String: CGFloat] = [:]
    for ((name, tab), seen) in zip(tabs, shown) {
        heights[name] = seen.height
        let first = NSHostingController(rootView: tab.environment(\.colorScheme, .dark)).view.fittingSize.height
        #expect(abs(seen.height - first) < 1, "\(name): the window has \(seen.height) points, the first pass asks for \(first)")
        #expect(seen.height <= settingsMaxHeight + 0.5, "\(name): the window has \(seen.height) points")
        if let scroll = seen.scroll {
            if seen.height < settingsMaxHeight - 0.5 {
                // The tab shrinks to its content: the scroll shows all of
                // it, with no room under it.
                #expect(abs(scroll.content - scroll.shown) < 1, "\(name): the scroll holds \(scroll.content) and shows \(scroll.shown)")
            } else {
                #expect(scroll.content > scroll.shown, "\(name): the tab is at the cap but does not scroll")
            }
        }
    }
    // The tabs differ: the short ones are under the cap, and the ones whose
    // content is taller are at it.
    let about = try #require(heights["about"])
    let general = try #require(heights["general"])
    #expect(about < general - 100, "about: \(about), general: \(general)")
    #expect(general < settingsMaxHeight - 100, "general: \(general)")
    // Agent Access shows the setup of one agent (R700), so it is under the
    // cap also after its read and after a refused change.
    for name in [
        "folders before the read", "folders", "folders refused", "agent before the read", "agent", "agent refused",
        "health before the first scan", "health clear",
    ] {
        let height = try #require(heights[name])
        #expect(height < settingsMaxHeight - 50, "\(name): \(height)")
    }
    for name in ["health long", "sources"] {
        let height = try #require(heights[name])
        #expect(abs(height - settingsMaxHeight) < 1, "\(name): \(height)")
    }
}

// The first group of every tab starts at the same place (R731), also in a
// window that is taller than the tab: a window that does not follow the tab
// (on macOS 15 it follows, R676; macOS 26 and later were not probed) must
// not center a short tab in it. Each tab is a grouped form (R699) whose
// first group has no header, so the group starts below the margin of the
// form, 20 points from the top. Each tab draws in a hosting view of the
// cap's height that does not size its window, and the first thing that
// each draws, the box of its first group, is at the same place.
@MainActor
@Test func aShortTabStartsAtTheTopOfATallerWindow() async throws {
    let store = DictStore()
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev"])
    runner.setup = .success(exampleAgentSetup)
    let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
    let folders = FoldersModel(runner: runner, picker: FakeFolderPicker([]), engine: engine, scanNow: {})
    await folders.load()
    let agent = AgentModel(runner: runner, confirmer: FakeConfirmer(true), engine: engine)
    await agent.load()
    let (presenter, now) = try healthPresenter("clean")
    let tabs: [(String, AnyView)] = [
        ("general", AnyView(GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}))),
        ("folders", AnyView(FoldersTab(model: folders))),
        ("agent", AnyView(AgentTab(model: agent))),
        ("sources", AnyView(SourcesTab())),
        ("health", AnyView(HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}))),
        ("about", AnyView(AboutTab(icon: nil, version: "Version 0.1.0 (412)"))),
    ]
    var tops: [CGFloat] = []
    for (name, tab) in tabs {
        let host = NSHostingView(rootView: tab.environment(\.colorScheme, .dark))
        host.appearance = NSAppearance(named: .darkAqua)
        host.sizingOptions = []
        let window = hiddenWindow(host)
        defer { window.contentView = nil }
        host.frame.size = NSSize(width: settingsWidth, height: settingsMaxHeight)
        for _ in 0..<20 {
            host.layoutSubtreeIfNeeded()
            await Task.yield()
        }
        let rep = try bitmap(of: host, name: "settings-top-\(name)")
        let top = drawnTop(rep, of: host)
        #expect(top >= 18 && top <= 24, "\(name): the first group is drawn at \(top) points")
        tops.append(top)
    }
    #expect(Set(tops).count == 1, "the first groups are drawn at \(tops)")
}

// The Health tab gets a new page while it shows, after a scan. Its height is
// its page's (R738), and on macOS 15 the window follows its minimum and
// maximum while it shows (R676), so the window takes the new height. The
// tab shows a clear page in a window that sizes as the Settings window
// does, then gets a page with problems, which is taller.
@MainActor
@Test func theSettingsWindowFollowsTheHealthTabWhenItsPageGrows() async throws {
    let (presenter, now) = try healthPresenter("clean")
    let (problems, _) = try healthPresenter("problems")
    let tab = AnyView(
        HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
            .environment(\.scanNow, ScanNowAction {}))
    let controller = NSHostingController(rootView: AnyView(tab.environment(\.colorScheme, .dark)))
    controller.sizingOptions = [.minSize, .maxSize]
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: 100),
        styleMask: [.titled, .closable], backing: .buffered, defer: false)
    window.contentViewController = controller
    func height() async -> CGFloat {
        for _ in 0..<20 {
            window.layoutIfNeeded()
            await Task.yield()
        }
        return window.contentLayoutRect.height
    }
    let clear = await height()
    presenter.apply(.output(try #require(problems.output)), now: now)
    let grown = await height()
    let wanted = NSHostingController(rootView: tab.environment(\.colorScheme, .dark)).view.fittingSize.height
    #expect(grown > clear + 44, "the window went from \(clear) to \(grown) points")
    #expect(abs(grown - min(wanted, settingsMaxHeight)) < 1, "the window has \(grown) points, the tab asks for \(wanted)")
}
