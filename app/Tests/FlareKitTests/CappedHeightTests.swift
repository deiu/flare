import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The height that a view with a capped scroll asks for on its first layout
// pass (ruling R662). The owner saw the Settings window open once as a
// strip as tall as its tab bar: the Health tab asked for 1 point until it
// had measured itself, and a window that takes its size on that pass keeps
// it. The Health tab is now as tall as its page up to the cap of the
// Settings window (R738), which SettingsRenderTests checks; the popover
// keeps its capped scrolls. The real popover panel cannot be made in a unit
// test, so these tests measure what a window reads from a new hosting view.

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
