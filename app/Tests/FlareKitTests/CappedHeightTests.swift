import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The height that a view with a capped scroll asks for on its first layout
// pass (ruling R662). The owner saw the Settings window open once as a
// strip as tall as its tab bar: the Health tab asked for 1 point until it
// had measured itself, and a window that takes its size on that pass keeps
// it (R296). The real Settings window cannot be made in a unit test, so
// these tests measure what a window reads from a new hosting view.

/// firstHeight is the height that `view` asks for in the first layout pass
/// of a new hosting view, before any measured state can change it. A window
/// that takes its size at that moment gets this height.
@MainActor
private func firstHeight(_ view: some View) -> CGFloat {
    NSHostingController(rootView: view.environment(\.colorScheme, .dark)).view.fittingSize.height
}

/// settledHeight is the height that `view` asks for after its measured
/// state has had its turns.
@MainActor
private func settledHeight(_ view: some View) async -> CGFloat {
    let hosting = NSHostingController(rootView: view.environment(\.colorScheme, .dark)).view
    for _ in 0..<20 {
        hosting.frame.size = hosting.fittingSize
        hosting.layoutSubtreeIfNeeded()
        await Task.yield()
    }
    return hosting.fittingSize.height
}

/// presenter shows `output`, and gives the time to draw it at.
@MainActor
private func presenter(_ output: ScanOutput) -> (Presenter, Date) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

/// fixturePresenter shows the output of the real engine scan.
@MainActor
private func fixturePresenter() throws -> (Presenter, Date) {
    presenter(try decodeScanOutput(Data(contentsOf: engineOutputFixture())))
}

/// The Health pages of the test: the fixture, and a page with its two rows
/// open, long enough to reach the cap of its form (SettingsForm, R699).
/// General and Code Folders are forms with a capped height of their own
/// too, which SettingsRenderTests checks; About asks for the height of its
/// content, and Agent access and Sources have a fixed height (R296, R420).
private enum HealthCase: String, CaseIterable, Sendable {
    case fixture, long
}

// The Health tab asks for its settled height on the first layout pass, so
// a window that takes its size then is never a strip with only the tab bar
// (R662). The long page asks for the cap of its form at once.
@MainActor
@Test(arguments: HealthCase.allCases)
private func theHealthTabAsksForItsSettledHeightOnTheFirstPass(page: HealthCase) async throws {
    let (presenter, now) =
        switch page {
        case .fixture: try fixturePresenter()
        case .long: presenter(try healthOutput(feed: "2026-11-04T01:00:00Z", errors: 30, items: 40))
        }
    let open: Set<HealthRow> = page == .long ? [.problem("errors"), .notChecked("not_in_mapping")] : []
    let tab = HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation(), open: open)
        .environment(\.scanNow, ScanNowAction {})
    let first = firstHeight(tab)
    let settled = await settledHeight(tab)
    #expect(first >= 100, "\(page.rawValue): \(first)")
    #expect(abs(first - settled) < 1, "\(page.rawValue): \(first) then \(settled)")
    // The long page reaches the cap of its form, 600 points, which a form
    // that had not measured its open rows would not reach.
    if page == .long {
        #expect(first >= 599, "long: \(first)")
    }
}

// A list of the popover asks for the height of its content on the first
// pass, and not for 1 point until it has measured itself. A long detail
// view asks for its cap on the first pass, and not for a height that drops
// when it has measured its top: a window that grew to the first height
// could keep it (R662). The full flaw list is left out: its lazy stack
// estimates its height on the first pass.
@MainActor
@Test func aListAndTheDetailViewOfThePopoverAskForTheirSettledHeightOnTheFirstPass() async throws {
    let (presenter, now) = try fixturePresenter()
    let router = PopoverRouter()
    router.stack.append(.list(.urgent))
    let list = PopoverView(presenter: presenter, router: router, now: now, scanNow: {})
    #expect(abs(firstHeight(list) - (await settledHeight(list))) < 1)
    let output = try flawsOutput()
    let detail = DetailView(
        thing: output.things[1], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }
    ).frame(width: popoverWidth)
    #expect(abs(firstHeight(detail) - (await settledHeight(detail))) < 1)
}

/// settingsWindowHeight is the content height of a window that sizes as the
/// SwiftUI Settings window does on macOS 15: its content's minimum and
/// maximum sizes bound the window, and the window takes no ideal size, so a
/// frame that macOS restores stays when it is within those bounds. A probe
/// app with a real Settings scene on macOS 15.5 showed this: the window's
/// content minimum and maximum followed the tab, and the window opened at
/// its restored or default height. The window starts with a short frame,
/// as the owner's Mac restored one (R676), and is never shown. The frame is
/// shorter than every page of the test, because a frame taller than a page
/// is cut down to it by the maximum alone.
@MainActor
private func settingsWindowHeight(_ view: some View, restored: CGFloat) async -> CGFloat {
    let controller = NSHostingController(rootView: view.environment(\.colorScheme, .dark))
    controller.sizingOptions = [.minSize, .maxSize]
    let window = NSWindow(
        contentRect: NSRect(x: 100, y: 200, width: settingsWidth, height: restored),
        styleMask: [.titled, .closable], backing: .buffered, defer: false)
    window.contentViewController = controller
    window.setContentSize(NSSize(width: settingsWidth, height: restored))
    for _ in 0..<20 {
        window.layoutIfNeeded()
        await Task.yield()
    }
    return window.contentLayoutRect.height
}

// The Settings window opens at the height of the Health tab, also when
// macOS restores a shorter frame (R676). The owner's window opened at a
// saved 336 points in all and the tab scrolled inside it, because the tab
// took any height below its own.
@MainActor
@Test(arguments: HealthCase.allCases)
private func theSettingsWindowOpensAtTheHeightOfTheHealthTab(page: HealthCase) async throws {
    let (presenter, now) =
        switch page {
        case .fixture: try fixturePresenter()
        case .long: presenter(try healthOutput(feed: "2026-11-04T01:00:00Z", errors: 30, items: 40))
        }
    let tab = HealthTab(presenter: presenter, now: { now }, navigation: SettingsNavigation())
        .environment(\.scanNow, ScanNowAction {})
    let own = await settledHeight(tab)
    let window = await settingsWindowHeight(tab, restored: 100)
    #expect(abs(window - own) < 1, "\(page.rawValue): the window has \(window) points, the tab \(own)")
}
