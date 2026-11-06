import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests draw the views with ImageRenderer and write PNG files, so
// that the builder and the reviewer can look at them next to board D (app
// stages design, section 3: the look is checked by screenshots). They assert
// only that each picture exists and has a sensible size; a pixel compare
// would break on every font or spacing change.

/// renderedFolder is one folder per test run for the PNG files, under the
/// temporary folder, so a run never writes into the repo.
private let renderedFolder: URL = {
    let url = FileManager.default.temporaryDirectory
        .appending(path: "flare-app-renders", directoryHint: .isDirectory)
    try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}()

/// render draws `view` at the popover width, writes it to `name`.png and
/// gives the image. The scale is 2, as on a Retina display, and the color
/// scheme is dark, as board D; the views set their own colors anyway.
@MainActor
private func render(_ view: some View, name: String) throws -> CGImage {
    let renderer = ImageRenderer(
        content: view.frame(width: popoverWidth).environment(\.colorScheme, .dark))
    renderer.scale = 2
    let image = try #require(renderer.cgImage, "\(name) did not render")
    let url = renderedFolder.appending(path: "\(name).png")
    let rep = NSBitmapImageRep(cgImage: image)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    try png.write(to: url)
    print("render: \(url.path)")
    return image
}

/// renderInWindow draws `view` through an NSHostingView in a window that is
/// never shown. ImageRenderer draws nothing for a view that holds a
/// ScrollView, because AppKit draws the scroll view; a hosting view lets
/// AppKit draw it. The window size follows the view, after the view had
/// turns to measure itself (CappedScroll sets its height in a second pass).
@MainActor
private func renderInWindow(_ view: some View, name: String) async throws -> CGImage {
    let hosting = NSHostingView(rootView: view.environment(\.colorScheme, .dark))
    hosting.sizingOptions = [.intrinsicContentSize]
    let window = NSWindow(
        contentRect: NSRect(x: 0, y: 0, width: popoverWidth, height: 100), styleMask: [.borderless],
        backing: .buffered, defer: false)
    window.contentView = hosting
    for _ in 0..<20 {
        hosting.layoutSubtreeIfNeeded()
        window.setContentSize(hosting.fittingSize)
        await Task.yield()
    }
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let image = try #require(rep.cgImage)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = renderedFolder.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    return image
}

/// expectPopoverSized checks that a picture is as wide as the popover at
/// scale 2 and tall enough to hold more than a header.
private func expectPopoverSized(_ image: CGImage, minHeight: Int) {
    #expect(image.width == Int(popoverWidth) * 2)
    #expect(image.height >= minHeight * 2)
}

/// detailOutput is a small output with one reachable thing and one thing
/// that Flare did not check. The fixture has neither. The names are generic,
/// because the PNG files go into Git (inventory-stays-on-the-mac).
private func detailOutput() throws -> ScanOutput {
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "app|/Applications/Example Browser.app", "place": "mac", "kind": "app",
           "name": "Example Browser", "location": "/Applications/Example Browser.app", "when": "today",
           "reason": {"code": "reachable", "label": "Reachable from the internet"},
           "detail": "Example Browser opens web pages", "not_sure": false,
           "effort": {"code": "relaunch", "label": "Relaunch, 1 min"},
           "action": {"type": "update_app", "title": "Update Example Browser to 157.0.8103.38",
                      "command": "open -a \\"Example Browser\\"", "steps": ["Relaunch when it asks."]},
           "flaws": 583, "critical": 64},
          {"id": "repo|/tmp/flare-fixture/code-npm/web", "place": "code", "kind": "repo", "name": "web",
           "location": "/tmp/flare-fixture/code-npm/web", "when": "this_week",
           "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
           "effort": {"code": "code_change", "label": "Code change"},
           "action": {"type": "bump_dependency", "title": "Update the dependencies of web"},
           "actions": [{"type": "bump_dependency", "title": "Update the dependencies of web"},
                       {"type": "bump_dependency", "title": "Update lodash to 4.17.21",
                        "command": "npm install lodash@4.17.21"}],
           "flaws": 3, "critical": 1, "not_checked": "scan_incomplete"}
        ],
        "texts": {
          "reachable": "This software talks to the network or the internet, so a flaw here can be used from outside. Update soon.",
          "critical": "A flaw here is very serious. Update soon.",
          "scan_incomplete": "Flare could not finish the check of this place in this scan. Its list may be missing items."
        }}
        """
    return try decodeScanOutput(Data(json.utf8))
}

@MainActor
@Test func thePopoverRendersTheFixture() throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try render(PopoverView(presenter: presenter, now: now, scanNow: {}), name: "popover")
    expectPopoverSized(image, minHeight: 300)
}

@MainActor
@Test func theAllClearPopoverRenders() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try render(PopoverView(presenter: presenter, now: now, scanNow: {}), name: "all-clear")
    expectPopoverSized(image, minHeight: 120)
}

// While a scan runs, "Scan now" shows a spinner and "Scanning…". The
// spinner is an AppKit view, which ImageRenderer draws as a placeholder, so
// this picture goes through a window.
@MainActor
@Test func theHeaderShowsAScanThatRuns() async throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    presenter.scanStarted()
    #expect(presenter.screen.scanning)
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, now: now, scanNow: {}), name: "header-scanning")
    expectPopoverSized(image, minHeight: 100)
}

// A last scan 23 hours old gives the longest time words that the header
// shows ("Checked 23 hours ago"), so this picture is also the check that
// the header holds them, the button and the quit button on one line.
@MainActor
@Test func theHeaderShowsAnOverdueScanInWarmText() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(23 * 3_600)
    presenter.apply(.output(output), now: now)
    #expect(presenter.screen.scanIsOverdue(now: now))
    let image = try render(PopoverView(presenter: presenter, now: now, scanNow: {}), name: "header-overdue")
    expectPopoverSized(image, minHeight: 100)
}

@MainActor
@Test func theDetailOfAReachableThingRenders() throws {
    let output = try detailOutput()
    let image = try render(
        DetailView(thing: output.things[0], sentence: { output.texts[$0] }, back: {}), name: "detail-reachable")
    expectPopoverSized(image, minHeight: 250)
}

@MainActor
@Test func theDetailOfAThingFlareDidNotCheckRenders() throws {
    let output = try detailOutput()
    let image = try render(
        DetailView(thing: output.things[1], sentence: { output.texts[$0] }, back: {}), name: "detail-not-checked")
    expectPopoverSized(image, minHeight: 250)
}

@MainActor
@Test(arguments: [(IconState.idle, "icon-idle"), (.attention(count: 4), "icon-attention")])
func theMenuIconRenders(state: IconState, name: String) throws {
    let renderer = ImageRenderer(content: MenuIcon(state: state).padding(2).background(Color.white))
    renderer.scale = 8
    let image = try #require(renderer.cgImage, "\(name) did not render")
    let rep = NSBitmapImageRep(cgImage: image)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = renderedFolder.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    // The icon sits in the 22 point menu bar, so it is at most that tall.
    #expect(image.height <= 22 * 8 + 4 * 8)
    #expect(image.width >= 16 * 8)
}

// The fixture's python 3.9 is not sure: its tile has the dashed square and
// its reason the dashed pill (board D, the Arc row).
@MainActor
@Test func theDetailOfANotSureThingRenders() throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let thing = try #require(output.things.first { $0.notSure })
    let image = try render(
        DetailView(thing: thing, sentence: { output.texts[$0] }, back: {}), name: "detail-not-sure")
    expectPopoverSized(image, minHeight: 200)
}

/// manyThingsOutput has one Today thing, `count` This week things (every
/// third one not sure) and one Later thing, so the This week list is longer
/// than the scroll cap and the main view has rows of both kinds.
private func manyThingsOutput(thisWeek count: Int, today: Bool = true) throws -> ScanOutput {
    func thing(_ i: Int, when: String, notSure: Bool) -> String {
        """
        {"id": "app|/Applications/App \(i).app", "place": "mac", "kind": "app", "name": "App \(i)",
         "location": "/Applications/App \(i).app", "when": "\(when)",
         "reason": {"code": "\(notSure ? "may_be_behind" : "critical")",
                    "label": "\(notSure ? "May be behind on security fixes" : "Critical flaw")"},
         "not_sure": \(notSure), "effort": {"code": "relaunch", "label": "Relaunch, 1 min"},
         "action": {"type": "update_app", "title": "Update App \(i) to 2.0"}, "flaws": 1, "critical": 0}
        """
    }
    var things = today ? [thing(0, when: "today", notSure: false)] : []
    things += (1...max(count, 1)).prefix(count).map { thing($0, when: "this_week", notSure: $0 % 3 == 0) }
    things.append(thing(99, when: "later", notSure: false))
    let json = #"{"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [\#(things.joined(separator: ","))]}"#
    return try decodeScanOutput(Data(json.utf8))
}

// With only Later things there is no Next up card; board D's calm block
// takes its place above the strip.
@MainActor
@Test func thePopoverWithOnlyLaterThingsRenders() throws {
    let output = try manyThingsOutput(thisWeek: 0, today: false)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    #expect(presenter.screen.nextUp == nil)
    let image = try render(PopoverView(presenter: presenter, now: now, scanNow: {}), name: "later-only")
    // The header, the calm block and the strip; this output gives no footer.
    expectPopoverSized(image, minHeight: 150)
}

// A list longer than the cap must be drawn, and stop at the cap: a
// CappedScroll that never measured its content would be 1 point tall.
@MainActor
@Test func aLongListIsCappedAndNotEmpty() async throws {
    let output = try manyThingsOutput(thisWeek: 20)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, now: now, scanNow: {}, opened: [.list(.thisWeek)]), name: "list-this-week")
    // The header, the capped list and the footer: more than the cap, and
    // much less than 20 rows of 48 points.
    #expect(image.height >= 560 * 2)
    #expect(image.height <= 720 * 2)
}
