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
          "reachable": "Attackers can reach this from the internet. Update soon.",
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
@Test func theMenuIconRendersBothStates() throws {
    for (state, name) in [(IconState.idle, "icon-idle"), (.attention(count: 4), "icon-attention")] {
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
}
