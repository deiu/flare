import AppKit
import SwiftUI
import Testing
import os

@testable import FlareKit

// "Keep open in a window" (O8, R827): the one hosting view of the content
// moves from the panel into the window and back with its view state, and the
// close of the window runs the leave once before the content goes back to
// the menu bar. No test shows the window: the front acts through a fake
// system that never activates the test process and never orders a window in,
// and the menu bar controller has no status item and no panel.

/// Trigger is the press of a test: each bump changes the `@State` of the
/// probe.
@MainActor
private final class Trigger: ObservableObject {
    @Published var bumps = 0
}

/// Seen is what the probe drew last: its `@State` count and its surface.
@MainActor
private final class Seen {
    var count = -1
    var surface: PanelSurface?
}

/// Probe is a content with view state, as the panel's scroll places, open
/// folders and search are view state. A new view identity would start the
/// count again at 0.
private struct Probe: View {
    @ObservedObject var trigger: Trigger
    let seen: Seen
    @State private var count = 0
    @Environment(\.panelSurface) private var surface

    var body: some View {
        seen.count = count
        seen.surface = surface
        return Text("\(count)")
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .onChange(of: trigger.bumps) { count += 1 }
    }
}

/// turns lays the view out and gives the queued tasks their turns, with no
/// sleep.
@MainActor
private func turns(_ view: NSView) async {
    for _ in 0..<100 {
        view.layoutSubtreeIfNeeded()
        await Task.yield()
    }
}

/// testWindow is a titled window as the window of "Keep open in a window",
/// never shown.
@MainActor
private func testWindow() -> NSWindow {
    NSWindow(
        contentRect: NSRect(origin: .zero, size: PanelSurface.window.contentSize),
        styleMask: [.titled, .closable, .miniaturizable], backing: .buffered, defer: false)
}

// The content moves from the panel to the window and back by the
// controller's own lend and take back. The view state stays on each move,
// because both surfaces have one view type and only the surface value and
// the corner radius change; the content reads the surface that holds it.
// The lend never makes a second hosting view.
@MainActor
@Test func theContentKeepsItsViewStateWhenItMovesBetweenThePanelAndTheWindow() async throws {
    let trigger = Trigger()
    let seen = Seen()
    let menuBar = MenuBarController()
    menuBar.setContent(Probe(trigger: trigger, seen: seen))
    let panel = NSPanel(
        contentRect: NSRect(origin: .zero, size: Theme.panelSize), styleMask: [.borderless], backing: .buffered,
        defer: false)
    let window = testWindow()

    let host = menuBar.lendContent()
    window.contentView = host
    await turns(host)
    #expect(menuBar.isLent)
    #expect(seen.surface == .window)
    trigger.bumps += 1
    await turns(host)
    #expect(seen.count == 1)

    window.contentView = NSView()
    menuBar.takeBackContent()
    panel.contentView = host
    await turns(host)
    #expect(!menuBar.isLent)
    #expect(seen.surface == .menuBar)
    #expect(seen.count == 1, "the move to the panel lost the view state")
    trigger.bumps += 1
    await turns(host)
    #expect(seen.count == 2)

    panel.contentView = NSView()
    let again = menuBar.lendContent()
    #expect(again === host, "the lend made a second hosting view")
    window.contentView = again
    await turns(host)
    #expect(seen.surface == .window)
    #expect(seen.count == 2, "the move to the window lost the view state")
}

// A new content while the window holds the hosting view (the app gives its
// content again) stays on the window surface, and the way back gives it the
// menu bar surface. A second probe draws the new content, so a draw of the
// old one cannot pass the check.
@MainActor
@Test func aNewContentWhileLentKeepsTheWindowSurface() async throws {
    let trigger = Trigger()
    let menuBar = MenuBarController()
    menuBar.setContent(Probe(trigger: trigger, seen: Seen()))
    let window = testWindow()
    let host = menuBar.lendContent()
    window.contentView = host
    await turns(host)

    let seen = Seen()
    menuBar.setContent(Probe(trigger: trigger, seen: seen))
    await turns(host)
    #expect(seen.surface == .window)

    window.contentView = NSView()
    menuBar.takeBackContent()
    let panel = NSPanel(
        contentRect: NSRect(origin: .zero, size: Theme.panelSize), styleMask: [.borderless], backing: .buffered,
        defer: false)
    panel.contentView = host
    seen.surface = nil
    await turns(host)
    #expect(seen.surface == .menuBar)
}

/// Brings counts the calls of `MenuBarController.bringWindow`.
@MainActor
private final class Brings {
    var count = 0
}

// While the window holds the content, a show from code brings the window and
// says that Flare shows, also with no status item: the window needs no place
// under the icon. After the way back, a show with no status item finds no
// panel and says so.
@MainActor
@Test func aShowWhileLentBringsTheWindowWithNoStatusItem() {
    let menuBar = MenuBarController()
    let brings = Brings()
    menuBar.bringWindow = { brings.count += 1 }
    _ = menuBar.lendContent()
    #expect(menuBar.show())
    #expect(brings.count == 1)

    menuBar.takeBackContent()
    #expect(!menuBar.show())
    #expect(brings.count == 1)
}

/// QuietFrontSystem is a `SettingsFrontSystem` that records the activation
/// changes and the brought windows, and does nothing else: no window is
/// ordered in, and the test process is never activated.
@MainActor
private final class QuietFrontSystem: SettingsFrontSystem {
    var regular: [Bool] = []
    var brought: [NSWindow] = []
    func setRegular(_ regular: Bool) -> Bool {
        self.regular.append(regular)
        return true
    }
    func activate() {}
    func isActive() -> Bool { true }
    func windows() -> [NSWindow] { [] }
    func bring(_ window: NSWindow) { brought.append(window) }
    func pause() async { await Task.yield() }
}

/// Leaves counts the leave duties of the content.
@MainActor
private final class Leaves {
    var count = 0
}

/// Opens counts the opens of the panel that "Back to the menu bar" asks for.
@MainActor
private final class Opens {
    var count = 0
}

/// WindowCase holds a window controller whose content counts its leaves.
/// `hasPlace` is the answer of the menu bar to "could the panel open now":
/// the controller of a test has no status item, so the real answer is
/// always no. Each open of the panel is counted, then runs the real show,
/// so a test still sees what that show finds.
@MainActor
private struct WindowCase {
    let menuBar = MenuBarController()
    let system = QuietFrontSystem()
    let leaves = Leaves()
    let opens = Opens()
    let controller: PanelWindowController

    init(autosaveName: String? = nil, hasPlace: Bool = true) {
        let leaves = self.leaves
        let opens = self.opens
        let menuBar = self.menuBar
        menuBar.setContent(Text("Content").onPanelLeave { leaves.count += 1 })
        controller = PanelWindowController(
            menuBar: menuBar, front: SettingsFront(system: system, log: Logger(OSLog.disabled)),
            autosaveName: autosaveName, panelHasPlace: { hasPlace },
            openPanel: {
                opens.count += 1
                _ = menuBar.show()
            })
    }
}

// The close of the window, as its red button, runs the leave of the content
// once, through the observer of `onPanelLeave` on willClose; then, one turn
// later, the content goes back to the menu bar and the Dock icon goes.
@MainActor
@Test func theCloseOfTheWindowRunsTheLeaveOnceAndGivesTheContentBack() async throws {
    let held = WindowCase()
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    let host = try #require(window.contentView)
    await turns(host)
    #expect(held.menuBar.isLent)
    #expect(held.controller.isShown)
    #expect(held.leaves.count == 0)

    held.controller.close()
    #expect(held.leaves.count == 1)
    #expect(!held.controller.isShown)
    await turns(host)
    #expect(!held.menuBar.isLent)
    #expect(host.window == nil, "the content stayed in the closed window")
    #expect(held.leaves.count == 1)
    #expect(held.system.regular == [true, false])
}

// A show in the turn between the close and the way back keeps the content in
// the window and holds it again, so the window does not show empty and the
// panel cannot open beside it.
@MainActor
@Test func aShowRightAfterTheCloseKeepsTheContentInTheWindow() async throws {
    let held = WindowCase()
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    let host = try #require(window.contentView)
    held.controller.close()
    held.controller.show()
    await turns(host)
    #expect(held.menuBar.isLent)
    #expect(held.controller.isShown)
    #expect(host.window === window)
    #expect(held.system.regular == [true, false, true])
}

// "Back to the menu bar" with a place for the panel takes the content back
// into the panel before it closes the window, so the close runs no leave
// (the search, the status view, a held check result and the scroll places
// stay), the menu bar knows at once that the content is back, and the open
// of the panel one pause later finds the content there and does not bring
// the window again (R828, point 4). The Dock icon goes with the hold. The
// controller has no status item, so the open shows no panel: the test
// proves the order, not the panel on screen.
@MainActor
@Test func backToTheMenuBarRunsNoLeaveAndTheOpenFindsTheContentBack() async throws {
    let held = WindowCase()
    let brings = Brings()
    held.menuBar.bringWindow = { brings.count += 1 }
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    let host = try #require(window.contentView)
    await turns(host)

    let opened = try #require(held.controller.backToMenuBar())
    #expect(!held.menuBar.isLent)
    #expect(!held.controller.isShown)
    #expect(host.window == nil, "the content stayed in the closed window")
    #expect(held.leaves.count == 0)
    await opened.value
    await turns(host)
    #expect(held.opens.count == 1)
    #expect(held.leaves.count == 0)
    #expect(brings.count == 0, "the open of the panel found the content still in the window")
    #expect(!held.menuBar.isLent)
    #expect(held.system.regular == [true, false])
}

// "Back to the menu bar" while the panel has no place (a hidden menu bar) is
// the red button: the state that the item keeps would sit in a hidden
// panel, so the leave runs once, the hold ends, the content goes back one
// turn later, and no open of the panel is asked.
@MainActor
@Test func backToTheMenuBarWithNoPlaceForThePanelClosesAsTheRedButton() async throws {
    let held = WindowCase(hasPlace: false)
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    let host = try #require(window.contentView)
    await turns(host)

    #expect(held.controller.backToMenuBar() == nil, "it asked for an open of the panel")
    #expect(held.leaves.count == 1)
    #expect(!held.controller.isShown)
    await turns(host)
    #expect(!held.menuBar.isLent)
    #expect(host.window == nil, "the content stayed in the closed window")
    #expect(held.leaves.count == 1)
    #expect(held.opens.count == 0)
    #expect(held.system.regular == [true, false])
}

// The window's title bar has the ground of the list column (`ink0`) and keeps
// it under each appearance: the background is a dynamic color, so it
// follows a change of "Appearance" (NSApp.appearance) while the window shows.
@MainActor
@Test func theWindowGroundIsTheListGroundInEachAppearance() async throws {
    let held = WindowCase()
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    for (name, scheme) in [(NSAppearance.Name.aqua, ColorScheme.light), (.darkAqua, .dark)] {
        var ground: NSColor?
        NSAppearance(named: name)?.performAsCurrentDrawingAppearance {
            ground = window.backgroundColor.usingColorSpace(.sRGB)
        }
        let got = try #require(ground)
        let want = try rgba(Theme.ink0, scheme)
        let have = [got.redComponent, got.greenComponent, got.blueComponent].map(Double.init)
        for index in 0..<3 {
            #expect(abs(have[index] - want[index]) < 0.01, "\(name.rawValue)")
        }
    }
}

// A stored frame of another size gives the window its place, never its size:
// the content stays 860 by 576, because the line counts of the command boxes
// hold only at that width (`PanelSurface`). The place to expect is where
// AppKit itself restores the stored frame: with more than one display and
// separate Spaces, AppKit moves it to the screen of the person's focus while
// the tests run, which is not always `NSScreen.main` of the test.
@MainActor
@Test func aStoredFrameGivesThePlaceAndNotTheSize() async throws {
    let name = "FlareTestPanelWindow-\(UUID().uuidString)"
    defer { UserDefaults.standard.removeObject(forKey: "NSWindow Frame \(name)") }
    let other = testWindow()
    other.setFrame(NSRect(x: 120, y: 140, width: 500, height: 300), display: false)
    other.saveFrame(usingName: name)
    let restored = testWindow()
    try #require(restored.setFrameUsingName(name))
    let stored = restored.frame

    let held = WindowCase(autosaveName: name)
    held.controller.show()
    await turns(NSView())
    let window = try #require(held.system.brought.first)
    #expect(window.contentRect(forFrameRect: window.frame).size == PanelSurface.window.contentSize)
    #expect(window.frame.minX == stored.minX)
    #expect(window.frame.maxY == stored.maxY)
}
