import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// Settings in the pane of the panel (ruling R838): the tab strip at the top
// of the pane, the selected tab under it in the room that is left, and the
// bar with "Done". Each picture is drawn at the size of the panel, in both
// schemes, to read next to the prototype's Settings window
// (`docs/design/ui/mockups-2026-11-28/index.html`) and `docs/DESIGN.md`.

/// SettingsRig is a panel with Settings open on a tab, with every tab and its
/// models read from a fake engine.
@MainActor
private struct SettingsRig {
    let model = PanelModel()
    let presenter: Presenter
    let now: Date
    let parts: SettingsParts
    let agent: AgentModel

    /// `agentAccess` turns agent access on in the fake engine, with the
    /// setup lines of the fixture, as the homepage picture shows the tab.
    init(tab: SettingsTab, agentAccess: Bool = false) async throws {
        (presenter, now) = try healthPresenter("clean")
        let store = DictStore()
        SummaryTime(hour: 18, minute: 30).save(to: store)
        let teller = Teller(notifier: FakeNotifier(.allowed), store: store, clock: TestClock())
        await teller.refreshPermission()
        let login = LoginModel(
            control: FakeLoginControl(.off), app: URL(filePath: "/tmp/build/Flare.app"), applicationFolders: [])
        let runner = FakeSettingsRunner(stored: ["/Users/me/dev", "/Users/me/Documents/Projects"])
        runner.setup = .success(agentAccess ? try agentSetupFixture() : exampleAgentSetup)
        if agentAccess {
            runner.access = true
            runner.accessSince = fakeEnableTime
        }
        let engine = URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine")
        let folders = FoldersModel(runner: runner, picker: FakeFolderPicker([]), engine: engine, scanNow: {})
        await folders.load()
        agent = AgentModel(runner: runner, confirmer: model.accessQuestion, engine: engine)
        await agent.load()
        parts = SettingsParts(
            store: store, teller: teller, login: login, folders: folders, agent: agent,
            notificationsButton: { _ in }, timeChanged: {}, scanOnChange: { _ in }, appearanceChanged: { _ in },
            update: nil)
        model.openSettings(tab: tab)
    }

    var view: PanelView {
        var view = PanelView(presenter: presenter, model: model, now: now, scanNow: {}, settings: parts)
        view.exists = { _ in true }
        return view
    }
}

/// siteAgentPanel is the panel with Settings open on Agent Access, with
/// access on and the setup of Claude Code, for the picture of the homepage
/// (`writeTheSiteImages`).
@MainActor
func siteAgentPanel() async throws -> PanelView {
    let rig = try await SettingsRig(tab: .agent, agentAccess: true)
    rig.agent.choice = .claudeCode
    return rig.view
}

/// The name of a tab in the names of the pictures.
private func pictureName(_ tab: SettingsTab) -> String {
    switch tab {
    case .general: "general"
    case .folders: "folders"
    case .agent: "agent"
    case .sources: "sources"
    case .about: "about"
    }
}

// The pane draws each of the five tabs under the strip, with "Done" in the
// bar, on the panel. Sources is taller than the pane, so it scrolls there and
// the bar stays.
@MainActor
@Test(arguments: [SettingsTab.general, .folders, .agent, .sources, .about])
func thePaneDrawsEachTabOfSettings(tab: SettingsTab) async throws {
    let rig = try await SettingsRig(tab: tab)
    try await renderPanel(rig.view, name: "settings-\(pictureName(tab))")
}

// The window of "Keep open in a window" gives the pane 540 points, and the
// narrowest panel that `panelSize` gives (692 points) gives it 388: the
// strip shows its names only there (`settingsStripShowsGlyphs`).
@MainActor
@Test func thePaneDrawsSettingsOnTheWindowAndOnANarrowPanel() async throws {
    let window = try await SettingsRig(tab: .general)
    try await renderPanel(
        window.view.environment(\.panelSurface, .window), name: "settings-general-window",
        size: PanelSurface.window.contentSize)
    let narrow = try await SettingsRig(tab: .general)
    try await renderPanel(narrow.view, name: "settings-general-narrow", size: CGSize(width: 692, height: 580))
}

// The question before agent access goes on shows in the Agent Access tab of
// the pane (R838, point 7), under the switch, with "Cancel" and "Turn On".
@MainActor
@Test func thePaneDrawsTheQuestionBeforeAgentAccessGoesOn() async throws {
    let rig = try await SettingsRig(tab: .agent)
    let turning = Task { await rig.agent.turnOn() }
    await eventually("the question shows") { rig.model.accessQuestion.asking }
    try await renderPanel(rig.view, name: "settings-agent-question")
    rig.model.accessQuestion.answer(false)
    await turning.value
}

// The strip fits each width of the pane with no cut name: 540 points on the
// window, 476 on the panel and 388 on the narrowest panel. The glyphs go only
// where the five tabs with glyphs do not fit. Each strip is laid out at its
// own width in a window that is never shown, at the window's scale.
@MainActor
@Test(arguments: [PanelSurface.window.widestPane, PanelSurface.menuBar.widestPane, 388] as [CGFloat])
func theStripFitsEachWidthOfThePane(width: CGFloat) {
    func needs(glyphs: Bool) -> CGFloat {
        let strip = SettingsTabStrip(
            items: settingsTabItems(selected: .general, folders: true, agent: true), glyphs: glyphs
        ) { _ in }
        let host = NSHostingView(rootView: strip.fixedSize().environment(\.colorScheme, .dark))
        let window = NSWindow(
            contentRect: NSRect(x: 0, y: 0, width: 800, height: 100), styleMask: [.borderless], backing: .buffered,
            defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil }
        return host.fittingSize.width
    }
    let glyphs = settingsStripShowsGlyphs(width: width)
    let full = needs(glyphs: true)
    print("strip: \(full) points with glyphs, \(needs(glyphs: false)) with names only")
    #expect(needs(glyphs: glyphs) <= width, "at \(width) the strip needs \(needs(glyphs: glyphs)) points")
    #expect(glyphs || full > width, "at \(width) the glyphs go, but the strip with glyphs needs only \(full)")
}

// A tab starts at its top at each open of Settings and at each tab change
// (R838, point 6). Sources is taller than the pane; the person scrolls it
// down, then closes Settings with "Done" and opens it again, and then goes
// to About and back. Each time the tab shows its top. An open of the panel
// is no open of Settings: Settings stays over a close of the panel with its
// scroll, as any view of the panel keeps its state.
@MainActor
@Test func aTabStartsAtItsTopAtEachOpenAndEachTabChange() async throws {
    let rig = try await SettingsRig(tab: .sources)
    let shown = await HostedPanel(rig.view)
    try scrollDown(shown)
    #expect(try !atTop(shown), "the tab did not scroll down")

    pressSettingsDone(model: rig.model)
    await shown.turns()
    pressSettingsItem(model: rig.model)
    await shown.turns()
    #expect(rig.model.settings?.tab == .sources)
    #expect(try atTop(shown), "after an open of Settings")

    try scrollDown(shown)
    pressSettingsTab(.about, model: rig.model)
    await shown.turns()
    pressSettingsTab(.sources, model: rig.model)
    await shown.turns()
    #expect(try atTop(shown), "after a tab change")
}

/// scrollDown scrolls the tab of the pane 200 points down, as the person's
/// scroll would.
@MainActor
private func scrollDown(_ shown: HostedPanel) throws {
    let scroll = try #require(paneScrollView(in: shown.hosting))
    let clip = scroll.contentView
    let document = try #require(scroll.documentView)
    let down: CGFloat = 200
    let y = document.isFlipped ? clip.bounds.minY + down : clip.bounds.minY - down
    clip.scroll(to: NSPoint(x: 0, y: y))
    scroll.reflectScrolledClipView(clip)
}

/// atTop says whether the tab of the pane shows its top: the clip starts at
/// the margin of the top fade (`scrollEdgeFade`), above the content.
@MainActor
private func atTop(_ shown: HostedPanel) throws -> Bool {
    let scroll = try #require(paneScrollView(in: shown.hosting))
    #expect(scroll.documentView?.isFlipped == true)
    return abs(scroll.contentView.bounds.minY + ScrollFade.topHeight) < 1
}

/// paneScrollView gives the scroll view of the pane: the tallest scroll view
/// right of the list column.
@MainActor
private func paneScrollView(in root: NSView) -> NSScrollView? {
    var found: [NSScrollView] = []
    var queue = [root]
    while let view = queue.popLast() {
        if let scroll = view as? NSScrollView { found.append(scroll) }
        queue.append(contentsOf: view.subviews)
    }
    return found.filter { root.convert($0.bounds, from: $0).minX >= Theme.listWidth - 1 }
        .max { $0.bounds.height < $1.bounds.height }
}
