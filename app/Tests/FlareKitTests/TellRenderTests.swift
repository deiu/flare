import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests of stage 3 ("Tell"): the line "Notifications are off" in
// the main view (app stages 3 and 4 plan, Task 10; ruling R198). As in
// RenderTests.swift, they write PNG files for a person to read next to board
// D, and assert only sizes: the line adds height where it shows, and adds
// none where it must not show.

private let tellRenders = renderFolder()

/// tellerWith gives a teller whose last read of a fake notifier gave
/// `permission`, as the app's teller after a read.
@MainActor
private func tellerWith(_ permission: NotifyPermission) async -> Teller {
    let teller = Teller(notifier: FakeNotifier(permission), clock: TestClock())
    await teller.refreshPermission()
    return teller
}

/// renderPopover draws the popover with a teller whose permission is
/// `permission`, at the popover width and scale 2, writes it to
/// `name`.png and gives the image. The views here hold no ScrollView, so
/// ImageRenderer draws them.
@MainActor
private func renderPopover(
    _ presenter: Presenter, permission: NotifyPermission, stack: [Route] = [], notice: String? = nil,
    now: Date, name: String
) async throws -> CGImage {
    let teller = await tellerWith(permission)
    #expect(teller.permission == permission)
    let view = PopoverView(
        presenter: presenter, router: PopoverRouter(stack: stack), now: now, scanNow: {}, notice: notice,
        teller: teller)
    let renderer = ImageRenderer(content: view.frame(width: popoverWidth).environment(\.colorScheme, .dark))
    renderer.scale = 2
    let image = try #require(renderer.cgImage, "\(name) did not render")
    let rep = NSBitmapImageRep(cgImage: image)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = tellRenders.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return image
}

// The line shows in the main view when the permission is not "allowed",
// with "Turn on" when macOS has a "no" and with "Allow" when macOS has not
// asked. The fixture has Today things, so the line sits at the bottom. It
// is the last of the messages of the one bottom line (R693): with old data,
// the line says that instead, and the popover is as tall as with
// notifications allowed.
@MainActor
@Test(arguments: [(NotifyPermission.denied, "notifications-off"), (.notAsked, "notifications-not-asked")])
func theMainViewSaysWhenNotificationsAreOff(permission: NotifyPermission, name: String) async throws {
    let text = try String(contentsOf: engineOutputFixture(), encoding: .utf8)
    let old = try decodeScanOutput(Data(text.utf8))
    // The fixture's data (2026-11-01) is many days older than its scan; the
    // fresh copy has data of the time of its scan. The time comes from the
    // fixture itself, because scripts/app-fixture.sh writes the fixture with
    // the clock of the day it runs.
    let scanTime = ISO8601DateFormatter().string(from: old.generated)
    let fresh = try decodeScanOutput(Data(
        text.replacingOccurrences(of: #""feed_generated": "2026-11-01T01:00:00Z""#,
                                  with: "\"feed_generated\": \"\(scanTime)\"").utf8))
    for (output, suffix) in [(fresh, ""), (old, "-old-data")] {
        let presenter = Presenter()
        let now = output.generated.addingTimeInterval(120)
        presenter.apply(.output(output), now: now)
        let allowed = try await renderPopover(
            presenter, permission: .allowed, now: now, name: "notifications-allowed\(suffix)")
        let off = try await renderPopover(presenter, permission: permission, now: now, name: "\(name)\(suffix)")
        #expect(off.width == allowed.width)
        if suffix.isEmpty {
            #expect(presenter.screen.footerWarning == nil)
            // The line is at least 40 points high.
            #expect(off.height >= allowed.height + 2 * Int(BottomLineView.minHeight))
        } else {
            #expect(presenter.screen.footerWarning != nil)
            #expect(off.height == allowed.height)
        }
    }
}

// The line belongs to the main view only (ruling R198): a view opened on top
// (here the detail of a thing that the last scan no longer has, which holds
// no ScrollView) does not show it, and neither does the notice of a bundle
// without its engine, where no scan can run and nothing can record.
@MainActor
@Test(arguments: [
    ("a view opened on top", true, String?.none),
    ("the notice of a missing engine", false, .some("The engine is missing from the app bundle")),
])
func theLineShowsInTheMainViewOnly(name: String, openOnTop: Bool, notice: String?) async throws {
    // Route is not Sendable, so the row says only whether a view is open.
    let stack = openOnTop ? [Route.detail("gone")] : []
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let file = name.replacingOccurrences(of: " ", with: "-")
    let allowed = try await renderPopover(
        presenter, permission: .allowed, stack: stack, notice: notice, now: now, name: "\(file)-allowed")
    let off = try await renderPopover(presenter, permission: .denied, stack: stack, notice: notice, now: now, name: file)
    #expect(off.height == allowed.height, "\(name)")
}
