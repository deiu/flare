import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// onPanelLeave tells a view that its panel stopped being key or closes.
// The helpers make a test panel whose hosting view does not size it, as the
// panel of the app.

/// Rows is the content of the test panel: a number of rows that the test
/// changes, as a scan changes the things of the panel.
@MainActor
private final class Rows: ObservableObject {
    @Published var count: Int
    init(_ count: Int) { self.count = count }
}

/// RowsView is a view of `rows.count` rows of 24 points.
private struct RowsView: View {
    @ObservedObject var rows: Rows

    var body: some View {
        VStack(spacing: 0) {
            ForEach(0..<rows.count, id: \.self) { index in
                Text("Row \(index)").frame(height: 24)
            }
        }
        .frame(width: 360)
    }
}

/// hostedPanel puts `view` in a window of `kind` whose hosting view does
/// not size the window. The window is never shown.
@MainActor
private func hostedPanel(
    _ view: some View, kind: NSWindow.Type, height: CGFloat, style: NSWindow.StyleMask = [.borderless]
) -> (NSWindow, NSView) {
    let hosting = NSHostingView(rootView: view)
    hosting.sizingOptions = []
    let window = kind.init(
        contentRect: NSRect(x: 100, y: 200, width: 360, height: height), styleMask: style,
        backing: .buffered, defer: false)
    window.contentView = hosting
    return (window, hosting)
}

/// turns gives the queued tasks their turns, with layout, and no sleep.
@MainActor
private func turns(_ hosting: NSView) async {
    for _ in 0..<200 {
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
}

// The panel lets go of a held check result when it stops being key or
// closes. onDisappear is not used, because the panel keeps its views between
// opens (FlareApp). No unit test makes the real panel, so the window
// notifications are posted on a panel that hosts the view.
@MainActor
@Test(arguments: [NSWindow.didResignKeyNotification, NSWindow.willCloseNotification])
func thePopoverLetsGoWhenItsPanelLeaves(name: Notification.Name) async throws {
    var calls = 0
    let (panel, hosting) = hostedPanel(
        RowsView(rows: Rows(2)).onPanelLeave { calls += 1 }, kind: NSPanel.self, height: 900)
    await turns(hosting)
    #expect(calls == 0)
    NotificationCenter.default.post(name: name, object: panel)
    #expect(calls == 1)
    // Another window's notification is not this panel's.
    let other = NSPanel(
        contentRect: NSRect(x: 0, y: 0, width: 10, height: 10), styleMask: [.borderless], backing: .buffered, defer: false)
    NotificationCenter.default.post(name: name, object: other)
    #expect(calls == 1)
}

// The one rule of what an event of the window does on each surface
// (`panelDuties`). The panel leaves when it resigns key, because it closes
// then; the window of "Keep open in a window" stays open beside another app,
// so a resign only tells the notifier, and the check results, the search and
// the status view stay.
@Test(arguments: [
    ("the panel becomes key", PanelWindowEvent.becameKey, PanelSurface.menuBar, PanelDuties(enter: true)),
    ("the panel resigns key", .resignedKey, .menuBar, PanelDuties(away: true, leave: true)),
    ("the panel closes", .willClose, .menuBar, PanelDuties(away: true, leave: true)),
    ("the window becomes key", .becameKey, .window, PanelDuties(enter: true)),
    ("the window resigns key", .resignedKey, .window, PanelDuties(away: true)),
    ("the window closes", .willClose, .window, PanelDuties(away: true, leave: true)),
])
func eachEventOfTheWindowRunsTheDutiesOfItsSurface(
    name: String, event: PanelWindowEvent, surface: PanelSurface, want: PanelDuties
) {
    #expect(panelDuties(for: event, on: surface) == want, "\(name)")
}

/// Calls counts the duties that `onPanelLeave` runs.
@MainActor
private final class Calls {
    var leave = 0
    var away = 0
    var enter = 0
}

/// counted is a rows view whose duties count into `calls`.
@MainActor
private func counted(_ calls: Calls) -> some View {
    RowsView(rows: Rows(2)).onPanelLeave(
        { calls.leave += 1 }, away: { calls.away += 1 }, onEnter: { calls.enter += 1 })
}

// A titled window, as the window of "Keep open in a window", stays open when
// it resigns key: no leave, only the notifier is told. Its close leaves once.
// Its becoming key runs the enter, as the panel's does. The window is never
// shown, so the notifications are posted on it.
@MainActor
@Test func aTitledWindowLeavesOnlyWhenItCloses() async throws {
    let calls = Calls()
    let (window, hosting) = hostedPanel(
        counted(calls), kind: NSWindow.self, height: 900, style: [.titled, .closable, .resizable])
    await turns(hosting)
    let appeared = calls.enter
    NotificationCenter.default.post(name: NSWindow.didResignKeyNotification, object: window)
    #expect(calls.leave == 0)
    #expect(calls.away == 1)
    NotificationCenter.default.post(name: NSWindow.didBecomeKeyNotification, object: window)
    #expect(calls.enter == appeared + 1)
    NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: window)
    #expect(calls.leave == 1)
    #expect(calls.away == 2)
}

// The content moves between the panel and the window with its state (stage
// 3). After the move only the new window acts on it: the old panel's events
// do nothing, and the move itself runs no duty. A view that is in no window
// observes nothing.
@MainActor
@Test func aViewThatMovesToAnotherWindowObservesOnlyTheNewOne() async throws {
    let calls = Calls()
    let (panel, hosting) = hostedPanel(counted(calls), kind: NSPanel.self, height: 900)
    await turns(hosting)
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: 360, height: 900), styleMask: [.titled, .closable],
        backing: .buffered, defer: false)
    let before = (calls.leave, calls.away, calls.enter)
    panel.contentView = NSView()
    window.contentView = hosting
    await turns(hosting)
    #expect(calls.leave == before.0 && calls.away == before.1 && calls.enter == before.2, "the move ran a duty")
    for name in [NSWindow.didBecomeKeyNotification, NSWindow.didResignKeyNotification, NSWindow.willCloseNotification] {
        NotificationCenter.default.post(name: name, object: panel)
    }
    #expect(calls.leave == before.0 && calls.away == before.1 && calls.enter == before.2, "the old panel still acts")
    // The new window is a titled window: a resign does not leave.
    NotificationCenter.default.post(name: NSWindow.didResignKeyNotification, object: window)
    #expect(calls.leave == before.0)
    #expect(calls.away == before.1 + 1)
    // Out of every window, the view observes nothing.
    window.contentView = NSView()
    await turns(hosting)
    NotificationCenter.default.post(name: NSWindow.willCloseNotification, object: window)
    #expect(calls.leave == before.0)
}
