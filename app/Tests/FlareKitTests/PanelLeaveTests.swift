import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// onPanelLeave tells a view that its panel stopped being key or closes.
// The helpers are copies of those of PanelFitTests, because a test panel
// whose hosting view does not size it serves both.

/// Rows is the content of the test panel: a number of rows that the test
/// changes, as a scan changes the things of the popover.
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

// The popover lets go of a held check card when its panel stops being key or
// closes. onDisappear is not used, because the popover's panel keeps its
// views between opens (FlareApp). No unit test makes the panel of the real
// popover, so the window notifications are posted on a panel that hosts the
// view.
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
