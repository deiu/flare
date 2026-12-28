import AppKit
import Foundation
import SwiftUI
import Testing
import os

@testable import FlareKit

// The render tests of the Settings tabs (app stages 3 and 4 plan, Tasks 14
// to 18), each tab alone at the width of the pane of the panel (R838). As in
// RenderTests.swift, they write PNG files for a person to read, and assert
// only sizes.
// The time field holds a native picker and each tab a native scroll view, and
// ImageRenderer draws a native control as a placeholder, so these tests draw
// through an NSHostingView that sits in no window: AppKit draws it, and no
// window opens on the screen. PanelSettingsRenderTests draws the tabs in the
// whole panel.

private let settingsRenders = renderFolder()

/// The width of the pane of the menu bar panel, which every tab takes here.
private let paneWidth = PanelSurface.menuBar.widestPane

/// renderSettings draws `view` in a hosting view of its own size, writes it
/// to `name`.png and gives the size of the view in points. The scheme is
/// dark unless the test names another (R706); the hosting view gets its
/// appearance too, so the native controls follow it and not this Mac.
@MainActor
private func renderSettings(_ view: some View, name: String, scheme: ColorScheme = .dark) throws -> CGSize {
    let hosting = NSHostingView(rootView: view.frame(width: paneWidth).environment(\.colorScheme, scheme))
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

// The General tab is a form of groups (R699) with the switch "Notifications"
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
    #expect(size.width == paneWidth)
    // The switch "Notifications", the summary row, the scan switch, the
    // login switch and the appearance row each take at least 24 points.
    #expect(drawn >= 5 * 24)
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
    let hosting = NSHostingView(rootView: tab.frame(width: paneWidth).environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try bitmap(of: hosting, name: name)
    return (hosting.bounds.size, drawnHeight(rep, of: hosting))
}

/// generalPane makes the General tab with the given states, with the
/// accent that the pane gives what macOS still draws (R690).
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

// Each tab is a form of groups in a scroll (R699), so a pane that gives the
// General tab less than its height cuts nothing: the form scrolls. The tab
// is drawn in both appearances, with the macOS row.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralTabScrollsInAShorterPane(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let size = try await renderGeneralTab(
        permission: .denied, notifications: true, scheme: scheme, name: "settings-general-form-\(suffix)").size
    #expect(size.width == paneWidth)
    #expect(size.height > 100)
    let host = NSHostingView(
        rootView: try await generalPane(permission: .denied, notifications: true).environment(\.colorScheme, scheme))
    host.sizingOptions = []
    // A scroll view scrolls only in a window; the window is never shown.
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: paneWidth, height: 150), styleMask: [.borderless],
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
    #expect(size.width == paneWidth)
}

// The group of the excluded folders (R843) sits between the code folders
// and the switch, with its own plus and minus and its footer. With two
// excluded folders it shows their rows; with none it shows only the plus and
// the minus, so the pane keeps one main button. A refused change of the
// excluded folders shows its reason and terminal command at the end of their
// list. The last row draws the fit case of R660 with the new group: three
// folders, a refused folder change with its command, and the switch.
@MainActor
@Test(arguments: [
    (["/Users/me/dev/node-app/generated", "/Users/me/work/old-vendor"], false, false, "settings-folders-excluded"),
    ([], true, false, "settings-folders-excluded-refused"),
    ([], false, true, "settings-folders-fit"),
] as [([String], Bool, Bool, String)])
func theExcludedFoldersRender(excluded: [String], excludeRefused: Bool, folderRefused: Bool, name: String) async throws {
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/work", "/Users/me/Documents/Projects"])
    runner.excluded = excluded
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/dev/gen", directoryHint: .isDirectory)]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    await model.load()
    if excludeRefused {
        runner.excludeResult = .refused("this build of Flare is not signed")
        await model.addExcluded()
    }
    if folderRefused {
        runner.setResult = .refused("this build of Flare is not signed")
        _ = await model.addConfirmed(["/Users/me/new"])
    }
    let size = try renderSettings(FoldersTab(model: model).tint(Theme.accent), name: name)
    #expect(size.width == paneWidth)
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
    #expect(none.width == paneWidth)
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
// With twelve folders and the refused change the tab is taller than the
// pane, and the problem is below its edge, so the form scrolls to it.
@MainActor
@Test func theFoldersTabScrollsAProblemOfTheSwitchIntoView() async throws {
    let runner = FakeSettingsRunner(stored: (1...12).map { "/Users/me/dev/project-\($0)" })
    let model = FoldersModel(
        runner: runner, picker: FakeFolderPicker([]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    let window = paneWindow(FoldersTab(model: model), height: 300)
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
    // At its top the clip starts at the margin of the top fade, above the
    // content (`scrollEdgeFade`).
    #expect(abs(before.now + ScrollFade.topHeight) < 1, "the form did not start at its top: \(before.now)")
    // The problem is the last row, so in view means scrolled to the end, less
    // the bottom padding of the form (22 points), which may stay below the
    // edge.
    #expect(after.end > 100, "the tab is not taller than the pane: \(after.end)")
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

/// paneWindow hosts `view` at the width of the pane and `height` points
/// high, as the pane gives a tab its room, in a window that is never shown.
@MainActor
private func paneWindow(_ view: some View, height: CGFloat) -> NSWindow {
    let host = NSHostingView(rootView: view.environment(\.colorScheme, .dark))
    host.sizingOptions = []
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: paneWidth, height: height), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = host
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
            ? FakeClaudeDesktop(file: URL(filePath: "/x/Flare.mcpb"), app: URL(filePath: "/x/Claude.app")) : nil,
        grokBuild: FakeGrokBuild(app: URL(filePath: "/Applications/Grok Build.app")))
    await model.load()
    if let choice { model.choice = choice }
    if refused {
        runner.agentResult = .refused("this build of Flare is not signed")
        await model.turnOn()
    }
    return (AgentTab(model: model, question: PaneAccessQuestion()), model, runner)
}

// The Agent Access tab shows one agent at a time (R700): access on with
// Claude Code chosen, access on with Claude Desktop chosen, the other
// agents, access off, and an enable that the engine refused, with the
// reason and the terminal command (ruling R189). Each is drawn in both
// appearances, and a person reads the PNGs next to mockup 6.3.
@MainActor
@Test(arguments: [
    (true, false, AgentChoice.claudeCode, "settings-agent-on"),
    (true, false, .claudeDesktop, "settings-agent-desktop"),
    (true, false, .cursor, "settings-agent-cursor"),
    (true, false, .codex, "settings-agent-codex"),
    (true, false, .grokBuild, "settings-agent-grok-build"),
    (false, false, .claudeCode, "settings-agent-off"),
    (false, true, .claudeCode, "settings-agent-refused"),
] as [(Bool, Bool, AgentChoice, String)])
func theAgentTabShowsOneAgent(on: Bool, refused: Bool, choice: AgentChoice, name: String) async throws {
    let (tab, _, _) = await agentTab(on: on, refused: refused, choice: choice)
    let size = try renderSettings(tab.tint(Theme.accent), name: name)
    _ = try renderSettings(tab.tint(Theme.accent), name: "\(name)-light", scheme: .light)
    #expect(size.width == paneWidth)
    // The switch row, and the picker with the setup below it.
    #expect(size.height >= 3 * 44)
    // The groups keep the margin of the form at the right too: a row wider
    // than the pane, as the segments of "Connect an agent" were, runs its
    // group past the right edge, where the form draws it cut.
    let hosting = NSHostingView(
        rootView: tab.tint(Theme.accent).frame(width: paneWidth).environment(\.colorScheme, .dark))
    hosting.appearance = NSAppearance(named: .darkAqua)
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let right = drawnRight(try bitmap(of: hosting, name: "\(name)-margin"), of: hosting)
    #expect(right <= paneWidth - 10, "\(name): the groups are drawn up to \(right) points")
}

// While the question of "Turn on" waits, the agent switch is disabled
// (`AgentModel.busy`), so the tab draws a disabled switch that is off, in
// both appearances, for a person to read next to the enabled one. The dim
// itself is measured in `aDisabledSwitchIsDimmedOnce`.
@MainActor
@Test func theAgentTabDrawsItsSwitchDisabledWhileTheQuestionWaits() async throws {
    let dialog = Gate()
    defer { dialog.open() }
    let runner = FakeSettingsRunner(stored: [])
    runner.setup = .success(exampleAgentSetup)
    let model = AgentModel(
        runner: runner, confirmer: FakeConfirmer(false, gate: dialog),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"))
    await model.load()
    Task { await model.turnOn() }
    await eventually("the dialog shows") { model.busy }
    let tab = AgentTab(model: model, question: PaneAccessQuestion()).tint(Theme.accent)
    let size = try renderSettings(tab, name: "settings-agent-busy")
    _ = try renderSettings(tab, name: "settings-agent-busy-light", scheme: .light)
    #expect(size.width == paneWidth)
    #expect(model.busy && !model.on)
}

// With the update keys (a release build) the About tab has the update rows
// under the version (R678); the render above has no model and no rows (a
// local build, R677). The rows make the content of the tab taller, and a button that cannot check is dimmed, so its picture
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
    #expect(size.width == paneWidth && plain.width == paneWidth)
    #expect(size.height > plain.height)
    let normal = try Data(contentsOf: settingsRenders.appending(path: "settings-about-updates.png"))
    let busy = try Data(contentsOf: settingsRenders.appending(path: "settings-about-updates-busy.png"))
    #expect(busy != normal)
}

/// renderMeasuredImage draws `view` in the scheme `scheme`, after the view
/// had turns to lay out its scroll in a window that is never shown, writes
/// it to `name`.png, and gives its size in points and the picture.
@MainActor
private func renderMeasuredImage(
    _ view: some View, name: String, scheme: ColorScheme = .dark
) async throws -> (size: CGSize, image: CGImage) {
    let hosting = NSHostingView(rootView: view.frame(width: paneWidth).environment(\.colorScheme, scheme))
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
    return (hosting.bounds.size, try #require(rep.cgImage))
}

// The appearance (R706): the General tab, with the setting "Appearance" set
// to the scheme of the draw, and the Sources tab, a long form of words that
// scrolls, drawn light and dark. The light pictures must be light on the
// whole and the dark ones dark.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralAndSourcesTabsFollowTheAppearance(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let store = DictStore()
    AppearanceSetting.set(scheme == .light ? .light : .dark, in: store)
    let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let general = try await renderMeasuredImage(
        GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}),
        name: "appearance-settings-general-\(suffix)", scheme: scheme)
    #expect(general.size.width == paneWidth)
    #expect((meanLightness(general.image) > 0.5) == (scheme == .light))
    let sources = try await renderMeasuredImage(
        SourcesTab(), name: "appearance-settings-sources-\(suffix)", scheme: scheme)
    #expect(sources.size.width == paneWidth)
    #expect((meanLightness(sources.image) > 0.5) == (scheme == .light))
}

/// hiddenWindow puts `view` in a window as wide as the pane and as tall as
/// the panel, and gives the window, which the caller keeps while it uses the
/// view. A scroll view lays out its content only in a window, so the height
/// of the content can be read. The window is never shown.
@MainActor
private func hiddenWindow(_ view: NSView) -> NSWindow {
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: paneWidth, height: Theme.panelHeight), styleMask: [.borderless],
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

/// drawnHeight gives how far down `rep`, the drawing of `view`, has
/// anything other than the background, in points from the top. The
/// background is the color of the bottom left pixel; a channel that differs
/// by a few steps is the same.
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

// The first group of every tab starts at the same place (R731), also when
// the pane is taller than the tab: the form must not center a short tab.
// Each tab is a form of groups (R699) whose first group has no header, so
// the group starts below the padding of the form, 18 points from the top.
// Each tab draws in a hosting view of the panel's height that does not size
// its window, and the first thing that each draws, the box of its first
// group, is at the same place.
@MainActor
@Test func aShortTabStartsAtTheTopOfATallerPane() async throws {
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
    let tabs: [(String, AnyView)] = [
        ("general", AnyView(GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}))),
        ("folders", AnyView(FoldersTab(model: folders))),
        ("agent", AnyView(AgentTab(model: agent, question: PaneAccessQuestion()))),
        ("sources", AnyView(SourcesTab())),
        ("about", AnyView(AboutTab(icon: nil, version: "Version 0.1.0 (412)"))),
    ]
    var tops: [CGFloat] = []
    for (name, tab) in tabs {
        let host = NSHostingView(rootView: tab.environment(\.colorScheme, .dark))
        host.appearance = NSAppearance(named: .darkAqua)
        host.sizingOptions = []
        let window = hiddenWindow(host)
        defer { window.contentView = nil }
        host.frame.size = NSSize(width: paneWidth, height: Theme.panelHeight)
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

// The focus ring of a tab stays inside the pill of that tab, so it never
// covers the tab beside it, which is 2 points away. A tab takes the
// keyboard focus only with keyboard navigation on, which a test cannot turn
// on in a window that never shows, so the test draws the ring of a tab
// (`SettingsTabRing`, which the tab draws with the focus) over a pill of the
// selected tab's look, in both appearances, and compares the drawing with
// the same pill with no ring: no pixel outside the pill changes, and the
// ring is drawn.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theFocusRingOfATabStaysInsideTheTab(scheme: ColorScheme) async throws {
    let pill = CGRect(x: 10, y: 10, width: 90, height: 26)
    func draw(ring: Bool) async throws -> NSBitmapImageRep {
        let tab = RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.accentTint)
            .frame(width: pill.width, height: pill.height)
            .overlay { if ring { SettingsTabRing() } }
            .padding(pill.minX)
            .background(Theme.ink0)
        let host = NSHostingView(rootView: tab.environment(\.colorScheme, scheme))
        host.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
        let window = hiddenWindow(host)
        defer { window.contentView = nil }
        host.frame.size = NSSize(width: pill.width + 2 * pill.minX, height: pill.height + 2 * pill.minY)
        for _ in 0..<5 {
            host.layoutSubtreeIfNeeded()
            await Task.yield()
        }
        let rep = try #require(host.bitmapImageRepForCachingDisplay(in: host.bounds))
        host.cacheDisplay(in: host.bounds, to: rep)
        return rep
    }
    let plain = try await draw(ring: false)
    let ringed = try await draw(ring: true)
    let a = try #require(plain.bitmapData)
    let b = try #require(ringed.bitmapData)
    let scale = CGFloat(plain.pixelsWide) / (pill.width + 2 * pill.minX)
    let pixel = plain.bitsPerPixel / 8
    var outside = 0
    var inside = 0
    for row in 0..<plain.pixelsHigh {
        for column in 0..<plain.pixelsWide {
            let at = row * plain.bytesPerRow + column * pixel
            let changed = (0..<pixel).contains { abs(Int(a[at + $0]) - Int(b[at + $0])) > 4 }
            guard changed else { continue }
            let point = CGPoint(x: (CGFloat(column) + 0.5) / scale, y: (CGFloat(row) + 0.5) / scale)
            if pill.contains(point) { inside += 1 } else { outside += 1 }
        }
    }
    #expect(outside == 0, "the ring changes \(outside) pixels outside the tab")
    #expect(inside > 0, "the ring is not drawn")
}
