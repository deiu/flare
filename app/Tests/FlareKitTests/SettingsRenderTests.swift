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

// The General tab is a grouped form (R699) with the switch "Send
// notifications" (R669), the stored summary time, the switch "Scan when
// something changes" and start at login. The macOS state is a row with its
// button only when macOS does not show Flare's notifications or has not
// asked; with the switch off it does not show, and the summary picker is
// off. The login rows show the row or the line of each login state that
// needs one (Task 15); one is a register that failed outside the
// Applications folder (ruling R245). The time is 18:30, so the PNG shows
// whether the picker keeps the hour and the minute. The last row has the
// switch "Scan when something changes" off.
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
    let size = try await renderGeneralTab(
        permission: permission, notifications: notifications, login: login, failedOutside: failedOutside,
        scanOff: scanOff, name: name)
    #expect(size.width == settingsWidth)
    // The notifications row, the summary row, the login row and the scan
    // row, each at least 44 points.
    #expect(size.height >= 4 * 44)
}

/// renderGeneralTab draws the General tab with the given states and gives
/// its size.
@MainActor
private func renderGeneralTab(
    permission: NotifyPermission, notifications: Bool, login: LoginState = .off, failedOutside: Bool = false,
    scanOff: Bool = false, scheme: ColorScheme = .dark, name: String
) async throws -> CGSize {
    let tab = try await generalPane(
        permission: permission, notifications: notifications, login: login, failedOutside: failedOutside,
        scanOff: scanOff)
    return try renderSettings(tab, name: name, scheme: scheme)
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

// The macOS state of notifications is a row of the form only when there is
// a problem (R669, R699): macOS does not show Flare's notifications, or has
// not asked yet. With the switch off, or with macOS allowing them, the row
// is not there.
@MainActor
@Test func theGeneralTabShowsTheMacOSRowOnlyWithAProblem() async throws {
    func height(_ permission: NotifyPermission, _ on: Bool) async throws -> CGFloat {
        let name = "settings-general-row-\(permission)-\(on ? "on" : "off")"
        return try await renderGeneralTab(permission: permission, notifications: on, name: name).height
    }
    let allowed = try await height(.allowed, true)
    #expect(try await height(.denied, true) > allowed + 20)
    #expect(try await height(.notAsked, true) > allowed + 20)
    #expect(abs(try await height(.denied, false) - allowed) < 1)
}

// Each pane is a grouped form (R699), so a window that gives the General
// pane less than its height cuts nothing: the form scrolls. The pane is
// drawn in both appearances, with the macOS row.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGeneralTabIsAGroupedForm(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let size = try await renderGeneralTab(
        permission: .denied, notifications: true, scheme: scheme, name: "settings-general-form-\(suffix)")
    #expect(size.width == settingsWidth)
    #expect(size.height > 100)
    let host = NSHostingView(
        rootView: try await generalPane(permission: .denied, notifications: true).environment(\.colorScheme, scheme))
    host.sizingOptions = []
    // A scroll view scrolls only in a window; the window is never shown.
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: 150), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.contentView = host
    for _ in 0..<20 {
        host.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    let scroll = try #require(firstScroll(in: host), "the cut pane does not scroll")
    let document = try #require(scroll.documentView)
    #expect(document.frame.height > scroll.contentView.bounds.height + 50)
}

// Code Folders with no folder shows the standard empty view with "Add
// Folder…" (R699), and a list with a folder shows the rows and the plus and
// minus. Before its first read ends the pane does not show the empty view:
// an empty list says nothing yet, and the main button would offer to add
// folders that the person may have already; a read that failed says nothing
// either. The pane takes the height of its content: seven folders make it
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
// With twelve folders and the refused change the pane reaches its cap, and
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
    #expect(after.end > 100, "the pane did not reach its cap: \(after.end)")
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

// The gear of the Settings window sits in the popover header (Task 14). The
// header must still hold "Checked" and the age next to "Scan now" at the
// ages that a person sees most, with a scan at least once a day: minutes, a
// few hours, and the longest words, 23 hours (owner, stage 1 polish). A person
// reads the PNG files for the word; the test asserts the size.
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

// The Code folders tab (Task 16): two folders with the second selected, as
// mockup 6.2 draws it, no folder with the empty view, and a change that the
// engine refused, with the reason and the terminal command (ruling R189).
// The model reads the fake engine before the draw, so the PNG shows the list
// and not the state before the read.
// The worktree switch shows off in the first three and on in the fourth
// (R660), each with its help line. In the last, a switch change that the
// engine refused shows its reason under the switch, below a list of seven
// folders, and the pane reaches its cap, so the form scrolls.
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
    let tab = FoldersTab(model: model, selected: stored.count == 2 ? stored[1] : nil).tint(Theme.accent)
    let size = try renderSettings(tab, name: name)
    // The light appearance too (R706), for the selection fill, the glyphs
    // and the main button of the empty view.
    _ = try renderSettings(tab, name: "\(name)-light", scheme: .light)
    #expect(size.width == settingsWidth)
    // The add row, and a row or the line for no folder, each at least 44
    // points.
    #expect(size.height >= 2 * 44)
}

/// agentTab makes the Agent Access tab with its models read: the fake engine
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

// The Agent Access tab shows one agent at a time (R700): access on with Claude
// Code chosen, access on with Claude Desktop chosen, the three other agents,
// access off, and an enable that the engine refused, with the reason and the
// terminal command (ruling R189). Each is drawn in both appearances, and a
// person reads the PNGs next to mockup 6.3.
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
    window.contentViewController = controller
    window.setContentSize(NSSize(width: settingsWidth, height: restored))
    return window
}

/// PaneHeights are the heights that measured gives, in points.
private struct PaneHeights {
    /// The height that the pane asks for in a host of its own.
    var ideal: CGFloat = 0
    /// The pane's answer to an offer of 0 points, the question for its
    /// minimum size, in that host.
    var zero: CGFloat = 0
    /// The height of the window's content.
    var window: CGFloat = 0
    /// How much of the first scroll in the window is out of sight: the
    /// height of its document less its visible height, 0 with no scroll.
    var hidden: CGFloat = 0
}

/// measured lays `view` out in a host of its own and in a settingsWindow
/// with the short frame of 60 points, and gives their heights before and
/// after `act`. A tab reads its model when it shows, so `act` runs after
/// the first layout passes, and that read cannot undo it.
@MainActor
private func measured(_ view: some View, act: () async -> Void = {}) async -> (before: PaneHeights, after: PaneHeights) {
    let controller = NSHostingController(rootView: view.environment(\.colorScheme, .dark))
    let hosting = controller.view
    let window = settingsWindow(view, restored: 60)
    func heights() async -> PaneHeights {
        for _ in 0..<20 {
            hosting.frame.size = hosting.fittingSize
            hosting.layoutSubtreeIfNeeded()
            window.layoutIfNeeded()
            await Task.yield()
        }
        return PaneHeights(
            ideal: hosting.fittingSize.height,
            zero: controller.sizeThatFits(in: CGSize(width: settingsWidth, height: 0)).height,
            window: window.contentLayoutRect.height,
            hidden: window.contentView.flatMap(firstScroll).map {
                ($0.documentView?.frame.height ?? 0) - $0.contentView.bounds.height
            } ?? 0)
    }
    let before = await heights()
    await act()
    return (before, await heights())
}

/// SettingsPane is a pane of eachSettingsPaneGivesItsFullHeightToAZeroOffer
/// with its models read, and the action that brings it to its state.
@MainActor
private struct SettingsPane {
    let view: AnyView
    var act: () async -> Void = {}

    init(_ name: String) async throws {
        let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
        func folders(_ stored: [String], refused: Bool = false) async -> (AnyView, () async -> Void) {
            let runner = FakeSettingsRunner(stored: stored)
            let model = FoldersModel(
                runner: runner,
                picker: FakeFolderPicker([URL(filePath: "/Users/me/new", directoryHint: .isDirectory)]),
                engine: engine, scanNow: {})
            await model.load()
            return (AnyView(FoldersTab(model: model)), {
                if refused {
                    runner.setResult = .refused("this build of Flare is not signed")
                    await model.add()
                }
            })
        }
        switch name {
        case "general": view = AnyView(try await generalPane(permission: .allowed, notifications: true))
        case "general-denied": view = AnyView(try await generalPane(permission: .denied, notifications: true))
        case "folders": (view, act) = await folders(["/Users/me/dev", "/Users/me/Documents/Projects"])
        case "folders-none": (view, act) = await folders([])
        case "folders-refused": (view, act) = await folders(["/Users/me/dev"], refused: true)
        case "folders-many": (view, act) = await folders((1...30).map { "/Users/me/dev/project-\($0)" })
        case "agent": view = AnyView(await agentTab(on: true, desktop: false).0)
        case "agent-desktop": view = AnyView(await agentTab(on: true).0)
        case "agent-refused":
            let (tab, model, runner) = await agentTab(on: false, desktop: false)
            view = AnyView(tab)
            act = {
                runner.agentResult = .refused("this build of Flare is not signed")
                model.choice = .cursor
                await model.turnOn()
            }
        case "health":
            let (presenter, now) = try healthPresenter("problems")
            view = AnyView(
                HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
                    .environment(\.scanNow, ScanNowAction {}))
        case "about-open":
            view = AnyView(AboutTab(icon: NSImage(), version: "Version 0.1.0 (412)", showAll: true))
        default: view = AnyView(AboutTab(icon: NSImage(), version: "Version 0.1.0 (412)"))
        }
    }
}

// Every pane of the Settings window gives its full height to an offer of 0
// points, the question for its minimum size, and a window with a short
// saved frame opens at that height (R676, R699). A grouped form scrolls by
// itself and on its own would answer 0, so on macOS 15 the window would keep
// the short frame and open as a strip. A form pane stays on the 800 point
// high screen of a 13 inch Mac with the window's toolbar, also with 30
// folders, and so does the Health form (R699), whose problems pane is under
// its cap and shows whole. The About pane lists 17 credited sources, each
// with its credit line, so it scrolls at its cap like many folders. The
// window may be one point taller than the
// pane: the empty view measured 402 points in its own host and 403 in the
// window.
@MainActor
@Test(arguments: [
    "general", "general-denied", "folders", "folders-none", "folders-refused", "folders-many", "agent",
    "agent-desktop", "agent-refused", "health",
    "about", "about-open",
])
func eachSettingsPaneGivesItsFullHeightToAZeroOffer(name: String) async throws {
    let pane = try await SettingsPane(name)
    let shown = await measured(pane.view, act: pane.act).after
    #expect(shown.ideal > 100, "\(name): \(shown.ideal)")
    let isForm = ["general", "folders", "agent", "health", "about"].contains { name.hasPrefix($0) }
    if isForm {
        #expect(shown.ideal <= 650, "\(name): \(shown.ideal)")
    }
    #expect(abs(shown.zero - shown.ideal) < 1, "\(name): \(shown.zero) for an offer of 0, \(shown.ideal) ideal")
    #expect(abs(shown.window - shown.ideal) <= 1, "\(name): the window has \(shown.window) points, the pane \(shown.ideal)")
    // A form under its cap shows whole in the window: nothing scrolls out of
    // sight.
    if isForm && name != "folders-many" && name != "about" && name != "about-open" {
        #expect(shown.hidden <= 1, "\(name): \(shown.hidden) points of the form are out of sight")
    }
}

// On macOS 15 the Settings window follows its content's minimum and maximum
// after it shows (R676), so a form pane that grows after it shows makes the
// window grow, and nothing is cut: Code Folders after an add that the
// engine refused, with its command, Agent Access after an enable that the
// engine refused, and General when macOS stops showing Flare's notifications
// while the pane shows.
@MainActor
@Test(arguments: ["folders", "general", "agent", "agent-load"])
func theSettingsWindowFollowsAPaneThatGrows(pane: String) async throws {
    if pane == "agent-load" {
        // The R296 cut-off case: the window opens before the engine has
        // given the setup, and the setup arrives later.
        let runner = FakeSettingsRunner(stored: [])
        runner.access = true
        runner.accessSince = fakeEnableTime
        runner.setup = .success(exampleAgentSetup)
        // The tab reads the setup when it shows; the gate holds that read,
        // so the first measure is of the tab with no setup yet.
        let gate = Gate()
        runner.setupGate = gate
        let model = AgentModel(
            runner: runner, confirmer: FakeConfirmer(true),
            engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"))
        let (before, after) = await measured(AgentTab(model: model)) {
            gate.open()
            await eventually("the setup arrives") { model.setup != nil }
        }
        #expect(model.setup != nil)
        #expect(after.window > before.window + 20, "\(pane): \(before.window) then \(after.window)")
        #expect(abs(after.window - after.ideal) <= 1, "\(pane): the window has \(after.window) points, the pane \(after.ideal)")
        return
    }
    if pane == "agent" {
        // Agent Access after an enable that the engine refused: the problem
        // and its command join the form.
        let (tab, model, runner) = await agentTab(on: false, desktop: false)
        let (before, after) = await measured(tab) {
            runner.agentResult = .refused("this build of Flare is not signed")
            await model.turnOn()
        }
        #expect(after.window > before.window + 20, "\(pane): \(before.window) then \(after.window)")
        #expect(abs(after.window - after.ideal) <= 1, "\(pane): the window has \(after.window) points, the pane \(after.ideal)")
        return
    }
    let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/Documents/Projects", "/Users/me/work/api"])
    let folders = FoldersModel(
        runner: runner, picker: FakeFolderPicker([URL(filePath: "/Users/me/new", directoryHint: .isDirectory)]),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"), scanNow: {})
    let store = DictStore()
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, store: store, clock: TestClock())
    await teller.refreshPermission()
    let login = LoginModel(
        control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
    let view: AnyView =
        pane == "folders"
        ? AnyView(FoldersTab(model: folders))
        : AnyView(GeneralTab(store: store, teller: teller, login: login, notificationsButton: { _ in }, timeChanged: {}))
    let (before, after) = await measured(view) {
        if pane == "folders" {
            runner.setResult = .refused("this build of Flare is not signed")
            await folders.add()
        } else {
            notifier.current = .denied
            await teller.refreshPermission()
        }
    }
    #expect(after.window > before.window + 20, "\(pane): \(before.window) then \(after.window)")
    #expect(abs(after.window - after.ideal) <= 1, "\(pane): the window has \(after.window) points, the pane \(after.ideal)")
}

// The About pane (owner request of 2026-11-11, R702): the name, the version
// and the contact link, then the data sources with the first three and one
// row for the rest, and the NVD sentence and the closing line under them. The
// test runs in no app bundle, so it passes the committed master of the app
// icon and a fixed version. The PNG files show the pane folded and with every
// source listed and one folded source open, in both appearances; the test
// asserts the size.
@MainActor
@Test(arguments: [
    ("settings-about", false, nil as [String]?),
    ("settings-about-open", true, ["Alpine Security Database"]),
] as [(String, Bool, [String]?)])
func theAboutTabRenders(name: String, showAll: Bool, open: [String]?) throws {
    let master = URL(filePath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "Resources/AppIcon-1024.png")
    let icon = try #require(NSImage(contentsOf: master))
    func tab() -> some View {
        AboutTab(icon: icon, version: "Version 0.1.0 (412)", showAll: showAll, open: open.map(Set.init))
            .tint(Theme.accent)
    }
    let size = try renderSettings(tab(), name: name)
    _ = try renderSettings(tab(), name: "\(name)-light", scheme: .light)
    #expect(size.width == settingsWidth)
    #expect(size.height > 300)
}

// With the update keys (a release build) the About tab has the group
// "Updates" under the version; the existing render above has no model and
// no group (a local build, R677).
@MainActor
@Test(arguments: [true, false])
func theAboutTabDrawsTheUpdateControls(canCheck: Bool) throws {
    final class Driver: UpdateDriving {
        var automaticallyChecks = true
        var canCheck = true
        func checkForUpdates() {}
    }
    let driver = Driver()
    driver.canCheck = canCheck
    let name = canCheck ? "settings-about-updates" : "settings-about-updates-busy"
    func tab() -> some View {
        AboutTab(icon: NSImage(), version: "Version 0.1.0 (412)", update: UpdateModel(driver: driver))
            .tint(Theme.accent)
    }
    let size = try renderSettings(tab(), name: name)
    _ = try renderSettings(tab(), name: "\(name)-light", scheme: .light)
    let plain = try renderSettings(
        AboutTab(icon: NSImage(), version: "Version 0.1.0 (412)", update: UpdateModel(driver: nil)),
        name: "\(name)-none")
    // The pane is at its cap, so its height cannot show the group; the
    // pictures differ when it shows.
    #expect(size.width == settingsWidth && plain.width == settingsWidth)
    let shown = try Data(contentsOf: settingsRenders.appending(path: "\(name).png"))
    let none = try Data(contentsOf: settingsRenders.appending(path: "\(name)-none.png"))
    #expect(shown != none)
    // A button that cannot check is dimmed, so its picture differs from the
    // normal one.
    if !canCheck {
        let normal = try Data(contentsOf: settingsRenders.appending(path: "settings-about-updates.png"))
        #expect(shown != normal)
    }
}

/// renderMeasured draws `view` as renderSettings does, after the view had
/// turns to measure itself: the Health tab sets the cap of its scroll from
/// the measured height of its last scan section in a second pass, so one
/// layout would draw a long page shorter. The hosting view sits in no
/// window.
@MainActor
private func renderMeasured(_ view: some View, name: String) async throws -> CGSize {
    try await renderMeasuredImage(view, name: name).size
}

/// renderMeasuredImage is renderMeasured in the scheme `scheme`, and gives
/// the picture too.
@MainActor
private func renderMeasuredImage(
    _ view: some View, name: String, scheme: ColorScheme = .dark
) async throws -> (size: CGSize, image: CGImage) {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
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
// - a scan with 30 error lines and 40 items, with both rows open, which
//   scrolls at the cap of the pane (R380);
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
    let size = try await renderMeasured(tab, name: name)
    #expect(size.width == settingsWidth)
    if output == "failed fresh" {
        // A failed scan on fresh data says "Flare needs attention" with
        // "Problems" (controller ruling of 2026-11-16 on R701), drawn light
        // too.
        _ = try await renderMeasuredImage(tab, name: "\(name)-light", scheme: .light)
    }
    // The verdict and the facts; and at least one more row, except before
    // an output.
    // CGFloat makes the sum a size: Swift 6.1 infers an Int for it and then
    // cannot compare it with a CGFloat.
    #expect(size.height >= CGFloat(60 + (output == "none" ? 0 : 44)))
    if output == "long" {
        // The tab scrolls at the cap of the pane (R380, R699): more than
        // 500, which a scroll that never measured its content would not
        // reach, and much less than 30 open lines and 40 open rows.
        #expect(size.height >= 500)
        #expect(size.height <= 650)
    }
    // Each cause of old data is a row of "Problems". The floors sit above
    // the clean tab (210 points) by the group of one row, which is about 90
    // points, and a little under the tab drawn on 2026-11-16 (316 points for
    // the publisher and the read, 332 with the expired feed's line and note,
    // 337 for a later scan that failed, with its own row, and 353 with the
    // stale shard's row as well), so a lost row fails.
    let floors: [String: CGFloat] = [
        "publisher": 290, "publisher and parts": 340, "no scan": 320, "scanning": 320, "expired": 310,
        "not read": 290,
    ]
    if let floor = floors[output] {
        #expect(size.height >= floor, "\(name): \(size.height)")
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
// tab is taller than with every row closed, up to the cap of the pane
// (600 points), where it scrolls.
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
    #expect(open.size.height > closed.size.height, "\(closed.size.height) then \(open.size.height)")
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

// The Settings window takes the height of the Health tab when the tab
// shows, and does not grow when the tab grows later (ruling R296). For
// example, the app first shows the saved output (`flare-engine last`), and
// an older engine saved it without the feed source, so the tab has no feed
// line (R317). A scan then gives an output with the feed source while the
// tab shows, which adds the feed line to the Last scan section (owner
// report: the feed line was cut in half, and the rule of "Not checked" ran
// through it). Each row draws the tab once in a view of its own size, then
// changes the presenter and draws the tab again in a view of the same size,
// as the window does:
// - a tab with parts below the last scan, which gets the feed line;
// - a clear tab, which has no parts that can give up height, and gets the
//   feed line;
// - a tab with one part on old data, after a scan that failed in the sync
//   with a long error, which adds the footer error, a longer cause and "Scan
//   now": more height than the part has.
// The whole tab must scroll in the window (R380). The window shows the top
// of the tab as the same tab with all the room it needs draws it, so no
// line is squeezed or drawn over, and a scroll view ends at the bottom of
// the window, so the lines below can be reached.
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
    for _ in 0..<20 {
        window.layoutSubtreeIfNeeded()
        window.frame.size = window.fittingSize
        await Task.yield()
    }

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

    // The same tab with all the room it needs.
    let roomy = NSHostingView(rootView: tab())
    for _ in 0..<20 {
        roomy.layoutSubtreeIfNeeded()
        roomy.frame.size = roomy.fittingSize
        await Task.yield()
    }
    #expect(roomy.bounds.height > window.bounds.height, "\(name): the tab did not grow")
    // The window shows the top of the whole tab, as the roomy tab draws it,
    // so no line was squeezed or drawn over.
    let whole = try bitmap(of: roomy, name: "\(name)-roomy")
    #expect(differentRows(shown, whole) == 0, "\(name): the window does not show the top of the tab")
    // The rest can be reached: a scroll view ends at the bottom of the
    // window, where the tab is cut.
    let scroll = try #require(firstScroll(in: window), "\(name): nothing scrolls")
    let frame = window.convert(scroll.bounds, from: scroll)
    let bottom = window.isFlipped ? window.bounds.maxY - frame.maxY : frame.minY - window.bounds.minY
    #expect(abs(bottom) <= 0.5, "\(name): the scroll ends \(bottom) points above the bottom")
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
// a window of 300 points. "Part of the scan failed" names the failed part,
// whose row is under the verdict and its facts, also below the top of the
// window. The tab must scroll to the row once it appears and open it, and go
// back to the top when the navigation asks again while it shows.
@MainActor
@Test(arguments: ["docker", "failed area"])
func theHealthTabScrollsToThePartThatTheNavigationNames(part: String) async throws {
    var notChecked: [[String: String]] = (0..<12).map {
        ["kind": "app", "name": "com.example.tool\($0)", "version": "1.0",
         "location": "/Applications/Tool \($0).app", "reason": "reason_\($0)"]
    }
    if part == "docker" {
        notChecked.append(
            ["kind": "docker", "name": "Docker", "version": "", "location": "", "reason": "docker_not_running"])
    }
    let json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "feed_generated": "2026-11-04T09:00:00Z", "things": [],
        "not_checked": notChecked, "failed_areas": part == "docker" ? [] : ["code"],
        "errors": (0..<30).map { "code: /Users/me/dev/app\($0)/package-lock.json: unexpected end of JSON input" },
        "texts": Dictionary(uniqueKeysWithValues: (0..<12).map { ("reason_\($0)", "Flare could not check this, case \($0).") }),
    ]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(5 * 60)
    presenter.apply(.output(output), now: now)
    let want: HealthPart = part == "docker" ? .notChecked(reason: "docker_not_running") : .failedAreas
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
    let floor: CGFloat = part == "docker" ? 250 : 150
    #expect(atPart.contentView.bounds.origin.y > floor, "\(part): \(atPart.contentView.bounds.origin.y)")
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
    #expect(with.width == settingsWidth)
    // The reason line adds one line of 12 point text.
    #expect(with.height > without.height)
}
