import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The render tests draw the views with ImageRenderer and write PNG files, so
// that the builder and the reviewer can look at them next to board D (app
// stages design, section 3: the look is checked by screenshots). They assert
// only that each picture exists and has a sensible size, and for the menu
// bar icon that each panel is not empty; a pixel compare would break on
// every font or spacing change.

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
    let hosting = NSHostingView(rootView: view.frame(width: popoverWidth).environment(\.colorScheme, .dark))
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
/// that Flare did not check. The fixture has neither. Neither has counts or
/// a flaw list, as a thing from an engine older than the stage 1 polish, so
/// these pictures also show the counts line without them. The names are generic,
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
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "popover")
    expectPopoverSized(image, minHeight: 300)
}

@MainActor
@Test func theAllClearPopoverRenders() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "all-clear")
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
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "header-scanning")
    expectPopoverSized(image, minHeight: 100)
}

// A last scan 23 hours old gives the longest time words that the header
// shows ("Checked 23 hours ago"), so this picture is also the check that
// the header holds them, the button, the gear and the quit button on one
// line (Task 14).
@MainActor
@Test func theHeaderShowsAnOverdueScanInWarmText() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(23 * 3_600)
    presenter.apply(.output(output), now: now)
    #expect(presenter.screen.scanIsOverdue(now: now))
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "header-overdue")
    expectPopoverSized(image, minHeight: 100)
}

/// flawJSON is one flaw as the engine writes it in `flaw_list`.
private func flawJSON(
    _ id: String, _ title: String, level: String, exploited: Bool = false, likely: Bool = false,
    fixed: String, url: String = "https://example.com/advisories/1", attack: String = "", fixedIn: String = ""
) -> String {
    """
    {"id": "\(id)", "title": "\(title)", "level": "\(level)", "exploited": \(exploited), "likely": \(likely),
     "fixed": "\(fixed)", "url": "\(url)", "attack_url": "\(attack)", "fixed_in": "\(fixedIn)"}
    """
}

/// countsJSON gives the `counts` of a flaw list as the engine counts them
/// (internal/things/flaws.go): every level once, and likely only for a flaw
/// not already used in real attacks. The render data takes its counts from
/// its rows, so the counts line and the rows never disagree.
private func countsJSON(_ rows: [String]) throws -> (json: String, critical: Int) {
    let flaws = try JSONDecoder().decode([Flaw].self, from: Data("[\(rows.joined(separator: ","))]".utf8))
    let level = { (name: String) in flaws.filter { $0.level == name }.count }
    let known = ["critical", "high", "medium", "low"]
    let json = """
        {"exploited": \(flaws.filter(\.exploited).count), "likely": \(flaws.filter { $0.likely && !$0.exploited }.count),
         "critical": \(level("critical")), "high": \(level("high")), "medium": \(level("medium")), "low": \(level("low")),
         "unknown": \(flaws.filter { !known.contains($0.level) }.count)}
        """
    return (json, level("critical"))
}

/// inEngineOrder sorts flaw rows as the engine does (internal/things/flaws.go):
/// used in real attacks first, then the level from critical to unknown, then
/// likely to be used soon, then the ID. The rows have no EPSS, so it is not a
/// key. The renders show the list in the order the person sees it.
private func inEngineOrder(_ rows: [String]) throws -> [String] {
    let rank = ["critical": 4, "high": 3, "medium": 2, "low": 1]
    let flaws = try JSONDecoder().decode([Flaw].self, from: Data("[\(rows.joined(separator: ","))]".utf8))
    return zip(rows, flaws).sorted { a, b in
        let (x, y) = (a.1, b.1)
        if x.exploited != y.exploited { return x.exploited }
        if rank[x.level, default: 0] != rank[y.level, default: 0] { return rank[x.level, default: 0] > rank[y.level, default: 0] }
        if x.likely != y.likely { return x.likely }
        return x.id < y.id
    }.map(\.0)
}

/// flawsOutput has an app with five flaws of every kind of row, and a host
/// browser like Arc with 60 flaws: engine flaws fixed in Chrome versions,
/// one flaw of its own fixed in its own version, the check_update effort
/// and the engine note. The fixture has neither. The
/// names are generic, because the PNG files go into Git
/// (inventory-stays-on-the-mac).
private func flawsOutput() throws -> ScanOutput {
    let editorFlaws = [
        flawJSON(
            "CVE-2026-21001", "Remote code execution through a crafted workspace file that runs a task when the folder opens",
            level: "critical", exploited: true, fixed: "3.0.0",
            attack: "https://www.cisa.gov/known-exploited-vulnerabilities-catalog?search_api_fulltext=CVE-2026-21001"),
        flawJSON("CVE-2026-21002", "Prompt injection in the agent lets a web page run terminal commands", level: "high", likely: true, fixed: "3.0.0"),
        flawJSON("GHSA-x2m4-9fq7-w3hv", "Extension host loads a module from the workspace folder", level: "high", fixed: "2.6.4", url: ""),
        flawJSON("CVE-2026-21004", "Path traversal in the file preview", level: "medium", fixed: "2.6.4"),
        flawJSON("CVE-2026-21005", "Open redirect in the sign-in page", level: "low", fixed: ""),
    ]
    let browserTitles = [
        "Use after free in the V8 JavaScript engine lets a crafted page run code",
        "Heap buffer overflow in WebGPU",
        "Type confusion in V8",
        "Out of bounds read in the PDF viewer",
        "Inappropriate implementation in the Extensions API lets a site read data of another site",
        "Insufficient validation of untrusted input in Mojo",
    ]
    let levels = ["critical", "high", "high", "medium", "high", "medium", "low", "unknown"]
    var browserFlaws = [
        flawJSON(
            "CVE-2026-9001", "Out of bounds memory access in V8", level: "high", exploited: true, fixed: "157.0.8103.38",
            attack: "https://www.cisa.gov/known-exploited-vulnerabilities-catalog?search_api_fulltext=CVE-2026-9001",
            fixedIn: "Chrome"),
        flawJSON("CVE-2026-9002", "Use after free in Dawn", level: "critical", likely: true, fixed: "156.0.8095.12", fixedIn: "Chrome"),
        // The browser's own flaw: its fix is a version of the browser, not
        // of Chrome.
        flawJSON("CVE-2026-9003", "Sidebar lets a page read the history of another space", level: "high", fixed: "1.170.0"),
    ]
    browserFlaws += (4...60).map { i in
        flawJSON(
            "CVE-2026-9\(String(format: "%03d", i))", browserTitles[i % browserTitles.count],
            level: levels[i % levels.count], fixed: i % 2 == 0 ? "157.0.8103.38" : "156.0.8095.12", fixedIn: "Chrome")
    }
    browserFlaws = try inEngineOrder(browserFlaws)
    let note = "Example Browser uses Chromium 155.0.8059.80. Chrome has fixes up to 157.0.8103.38. "
        + "Example Browser may already have some of these fixes, because Flare compares its Chromium version only. "
        + "If Example Browser says it is up to date, it has not shipped a newer Chromium yet."
    let editorCounts = try countsJSON(editorFlaws)
    let browserCounts = try countsJSON(browserFlaws)
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "app|/Applications/Example Editor.app", "place": "mac", "kind": "app",
           "name": "Example Editor", "location": "/Applications/Example Editor.app", "when": "today",
           "reason": {"code": "exploited", "label": "Used in real attacks"}, "not_sure": false,
           "effort": {"code": "update", "label": "Update, a few min"},
           "action": {"type": "update_app", "title": "Update Example Editor to 3.0.0",
                      "steps": ["Open Example Editor and install the update it offers."]},
           "flaws": \(editorFlaws.count), "critical": \(editorCounts.critical), "counts": \(editorCounts.json),
           "flaw_list": [\(editorFlaws.joined(separator: ","))]},
          {"id": "app|/Applications/Example Browser.app", "place": "mac", "kind": "app",
           "name": "Example Browser", "location": "/Applications/Example Browser.app", "when": "today",
           "reason": {"code": "may_be_behind", "label": "May be behind on security fixes"}, "not_sure": true,
           "effort": {"code": "check_update", "label": "Check for an update"},
           "action": {"type": "update_app", "title": "Check Example Browser for an update",
                      "steps": ["Open Example Browser and look for an update."]},
           "flaws": \(browserFlaws.count), "critical": \(browserCounts.critical), "counts": \(browserCounts.json),
           "flaw_list": [\(browserFlaws.joined(separator: ","))],
           "note": "\(note)"}
        ],
        "texts": {
          "exploited": "Attackers use a flaw here now. Update today.",
          "may_be_behind": "This app ships its own browser engine, and Flare compares only that engine's version. It may already have the fixes."
        }}
        """
    return try decodeScanOutput(Data(json.utf8))
}

// An app with flaws: the open button under the title, the counts line, the
// first three flaws and "Show all".
@MainActor
@Test func theDetailOfAnAppWithFlawsRenders() async throws {
    let output = try flawsOutput()
    let image = try await renderInWindow(
        DetailView(thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
        name: "detail-flaws")
    expectPopoverSized(image, minHeight: 450)
}

// An app with a description, a release notes link and three steps: the
// description under the title, the button and the link in one row.
@MainActor
@Test func theDetailOfAnAppWithStepsAndReleaseNotesRenders() async throws {
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "app|/Applications/Example Editor.app", "place": "mac", "kind": "app",
           "name": "Example Editor", "location": "/Applications/Example Editor.app", "when": "today",
           "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
           "effort": {"code": "download", "label": "Download the new version"},
           "description": "A code editor with built-in terminal and extensions.",
           "release_notes_url": "https://example.com/editor/releases",
           "action": {"type": "update_app", "title": "Update Example Editor to 3.0.0",
                      "steps": ["Open Example Editor.",
                                "In the menu bar, choose Example Editor, then Check for Updates.",
                                "If Example Editor came from the App Store, open the App Store and choose Updates instead."]},
           "flaws": 1, "critical": 1}
        ],
        "texts": {"critical": "A serious flaw. Update soon."}}
        """
    let output = try decodeScanOutput(Data(json.utf8))
    let image = try await renderInWindow(
        DetailView(thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
        name: "detail-app-guide")
    expectPopoverSized(image, minHeight: 300)
}

// A host browser like Arc: "Check for an update", the note under the counts,
// the engine fixes named as Chrome versions and its own fix as its own.
@MainActor
@Test func theDetailOfAHostBrowserRenders() async throws {
    let output = try flawsOutput()
    let image = try await renderInWindow(
        DetailView(thing: output.things[1], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
        name: "detail-browser")
    expectPopoverSized(image, minHeight: 450)
}

// The full list of a host browser's 60 flaws is drawn and stops at the cap,
// as a long list of things does: its rows are lazy, and a lazy stack that
// never measured its rows would be empty.
@MainActor
@Test func theFullFlawListIsCappedAndNotEmpty() async throws {
    let output = try flawsOutput()
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let id = output.things[1].id
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.detail(id), .flaws(id)]), now: now, scanNow: {}),
        name: "flaw-list")
    #expect(image.height >= 560 * 2)
    #expect(image.height <= 720 * 2)
}

// A thing with 60 flaws and a long note: the content is longer than the
// popover, so the view is as tall as the popover cap and no taller. Then a
// cap far below the height of the top: the top is outside the scroll, so it
// keeps its whole height and only the scroll area shrinks, to its floor.
// A view whose whole content scrolls would be as tall as that cap. The
// picture shows the top, then the part from "What this fixes" down cut at
// the bottom of the scroll area.
@MainActor
@Test func theDetailOfAThingWithManyFlawsKeepsItsTopAndScrollsTheRest() async throws {
    let output = try flawsOutput()
    let thing = output.things[1]
    func detail(cap: CGFloat) -> DetailView {
        DetailView(
            thing: thing, sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            heightCap: cap)
    }
    let capped = try await renderInWindow(detail(cap: PopoverView.maxScrollHeight), name: "detail-many-flaws")
    #expect(capped.height == Int(PopoverView.maxScrollHeight) * 2)
    let whole = try await renderInWindow(detail(cap: uncapped), name: "detail-many-flaws-whole")
    #expect(whole.height > capped.height)
    let tiny = try await renderInWindow(detail(cap: 100), name: "detail-many-flaws-tiny")
    // The top here is about 260 points; the floor adds 120.
    #expect(tiny.height > 340 * 2)
    #expect(tiny.height < 460 * 2)
}

// scrollCap gives the scroll area what the pinned top leaves of the popover
// cap, and never less than the floor, so a very tall top still leaves room
// to scroll (ruling R532; the view then grows past the cap).
@Test(arguments: [
    (560.0, 240.0, 320.0), (560.0, 441.0, 120.0), (560.0, 600.0, 120.0), (560.0, 0.0, 560.0),
])
@MainActor func theScrollAreaTakesWhatTheTopLeaves(total: CGFloat, pinned: CGFloat, want: CGFloat) {
    #expect(DetailView.scrollCap(total: total, pinned: pinned) == want)
}

@MainActor
@Test func theDetailOfAReachableThingRenders() async throws {
    let output = try detailOutput()
    let image = try await renderInWindow(
        DetailView(thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
        name: "detail-reachable")
    expectPopoverSized(image, minHeight: 250)
}

@MainActor
@Test func theDetailOfAThingFlareDidNotCheckRenders() async throws {
    let output = try detailOutput()
    let image = try await renderInWindow(
        DetailView(thing: output.things[1], sentence: { output.texts[$0] }, back: {}), name: "detail-not-checked")
    expectPopoverSized(image, minHeight: 250)
}

// The menu bar icon at scale 8, twice side by side: on white under a light
// appearance and on a dark gray under a dark one. The menu bar colors a
// template image itself, so the render tints the idle and no-result images
// as the menu bar does (black on light, white on dark); the attention image
// picks its own colors. The test supplies that ink for the templates, so for
// them it proves only that the mask is not empty; for the attention image
// it also proves that its own glyph color shows on both grounds.
@MainActor
@Test(arguments: [(IconState.idle, "icon-idle"), (.attention(count: 4), "icon-attention"), (.noResult, "icon-no-result")])
func theMenuIconRenders(state: IconState, name: String) throws {
    let scale: CGFloat = 8
    let pad: CGFloat = 2
    let icon = MenuIcon.image(for: state)
    let panel = NSSize(width: (icon.size.width + 2 * pad) * scale, height: (icon.size.height + 2 * pad) * scale)
    let rep = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: Int(panel.width * 2), pixelsHigh: Int(panel.height),
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0))
    let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = context
    let looks: [(NSAppearance.Name, NSColor, NSColor)] = [
        (.aqua, .white, .black), (.darkAqua, NSColor(white: 0.17, alpha: 1), .white),
    ]
    for (index, (name, ground, ink)) in looks.enumerated() {
        let appearance = try #require(NSAppearance(named: name))
        let frame = NSRect(x: CGFloat(index) * panel.width, y: 0, width: panel.width, height: panel.height)
        ground.setFill()
        frame.fill()
        let glyph = frame.insetBy(dx: pad * scale, dy: pad * scale)
        // The icon goes into a layer of its own, so the tint of a template
        // touches only the icon's pixels and not the ground.
        let layer = NSImage(size: glyph.size, flipped: false) { rect in
            appearance.performAsCurrentDrawingAppearance {
                icon.draw(in: rect)
                if icon.isTemplate {
                    ink.setFill()
                    rect.fill(using: .sourceAtop)
                }
            }
            return true
        }
        appearance.performAsCurrentDrawingAppearance {
            layer.draw(in: glyph)
        }
    }
    context.flushGraphics()
    NSGraphicsContext.restoreGraphicsState()
    let png = try #require(rep.representation(using: .png, properties: [:]))
    let url = renderedFolder.appending(path: "\(name).png")
    try png.write(to: url)
    print("render: \(url.path)")
    // Each panel has pixels far from its ground color: for a template this
    // means that the mask is not empty, because the ink is the test's own.
    for index in 0..<2 {
        let ground = try #require(rep.colorAt(x: index * Int(panel.width) + 1, y: 1))
        var marked = 0
        for y in 0..<Int(panel.height) {
            for x in (index * Int(panel.width))..<((index + 1) * Int(panel.width)) {
                guard let c = rep.colorAt(x: x, y: y) else { continue }
                let diff = abs(c.redComponent - ground.redComponent) + abs(c.greenComponent - ground.greenComponent)
                    + abs(c.blueComponent - ground.blueComponent)
                if diff > 0.6 { marked += 1 }
            }
        }
        #expect(marked > 100, "\(name): the glyph does not show in panel \(index)")
    }
}

// The fixture's python 3.9 is not sure: its tile has the dashed square and
// its reason the dashed pill (board D, the Arc row).
@MainActor
@Test func theDetailOfANotSureThingRenders() async throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let thing = try #require(output.things.first { $0.notSure })
    let image = try await renderInWindow(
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

// The Next up card with its Previous and Next links on a list of three Today
// things, stepped once, so both links are on and the position reads "2 of 3".
@MainActor
@Test func theNextUpCardRendersItsStepLinks() throws {
    func today(_ i: Int) -> String {
        """
        {"id": "app|/Applications/App \(i).app", "place": "mac", "kind": "app", "name": "App \(i)",
         "location": "/Applications/App \(i).app", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "relaunch", "label": "Relaunch, 1 min"},
         "action": {"type": "update_app", "title": "Update App \(i) to 2.0"}, "flaws": 1, "critical": 1}
        """
    }
    let json = #"{"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [\#((1...3).map(today).joined(separator: ","))]}"#
    let output = try decodeScanOutput(Data(json.utf8))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    presenter.stepCard(.next)
    #expect(presenter.stepper(for: .urgent).position == "2 of 3")
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "next-up-steps")
    expectPopoverSized(image, minHeight: 250)
}

// With only Later things there is no Next up card; board D's calm block
// takes its place above the strip.
@MainActor
@Test func thePopoverWithOnlyLaterThingsRenders() throws {
    let output = try manyThingsOutput(thisWeek: 0, today: false)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    #expect(presenter.screen.tabs[.urgent]?.isEmpty == true)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "later-only")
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
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.list(.thisWeek)]), now: now, scanNow: {}),
        name: "list-this-week")
    // The header, the capped list and the footer: more than the cap, and
    // much less than 20 rows of 48 points.
    #expect(image.height >= 560 * 2)
    #expect(image.height <= 720 * 2)
}

/// planPackageJSON is one package of a plan step as the engine writes it;
/// the engine leaves out the empty optional fields.
private func planPackageJSON(
    _ name: String, _ from: String, _ to: String, via: String = "", dev: Bool = false, malicious: Bool = false,
    line: Int = 0, release: String = ""
) -> String {
    var fields = [#""name": "\#(name)""#, #""from": "\#(from)""#, #""to": "\#(to)""#]
    if !via.isEmpty { fields.append(#""via": "\#(via)""#) }
    if dev { fields.append(#""dev": true"#) }
    if malicious { fields.append(#""malicious": true"#) }
    if line > 0 { fields += [#""manifest": "/Users/me/dev/web/package.json""#, #""line": \#(line)"#] }
    if !release.isEmpty { fields.append(#""release_url": "\#(release)""#) }
    return "{" + fields.joined(separator: ", ") + "}"
}

/// planOutput has one repo with a fix plan. With `folders` 2, the first
/// folder has a remove, an update, a refresh with an override and a parent,
/// and a new major with its release link, and the second folder is a folder
/// of Dockerfiles with an other step. With more folders, each folder has one
/// small update step, as a monorepo with many lock files. The
/// names are generic, because the PNG files go into Git
/// (inventory-stays-on-the-mac).
private func planOutput(folders: Int) throws -> ScanOutput {
    let refreshed = [
        planPackageJSON("ws", "8.11.0", "8.17.1", via: "socket.io"),
        planPackageJSON("braces", "3.0.2", "3.0.3", via: "socket.io"),
        planPackageJSON("cookie", "0.5.0", "0.7.0", via: "socket.io"),
        planPackageJSON("path-to-regexp", "0.1.7", "0.1.12", via: "socket.io"),
        planPackageJSON("micromatch", "4.0.5", "4.0.8", via: "socket.io", dev: true),
        planPackageJSON("send", "0.18.0", "0.19.0", via: "socket.io"),
        planPackageJSON("body-parser", "1.20.1", "1.20.3", via: "socket.io"),
    ]
    // The snippet is a JSON string inside the JSON, so its quotes and line
    // ends are written escaped, as the engine writes them.
    let override = #"\"overrides\": {\n  \"ws\": \"8.17.1\",\n  \"braces\": \"3.0.3\"\n}"#
    let root = """
        {"folder": "/Users/me/dev/web", "relative": "", "tool": "npm", "lock_file": "package-lock.json",
         "closing": "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
         "steps": [
          {"kind": "remove", "title": "Remove the malicious packages, and remove or limit the packages with no fix",
           "commands": [], "notes": [
             "Remove the malicious packages from the project, and change to a safe version if one exists.",
             "Rotate the secrets on this Mac, because install scripts can already have run.",
             "For a package with no fix: remove it or limit its use."],
           "packages": [\(planPackageJSON("evil-pkg", "1.0.1", "", malicious: true, line: 14)),
                        \(planPackageJSON("old-parser", "2.3.0", "", via: "legacy-kit"))]},
          {"kind": "update", "title": "Update the direct packages in their major version",
           "commands": ["npm install 'lodash@4.17.21' 'express@4.21.2' 'eslint-plugin-import@2.31.0'"], "notes": [],
           "packages": [\(planPackageJSON("lodash", "4.17.20", "4.17.21", line: 9)),
                        \(planPackageJSON("express", "4.18.2", "4.21.2", line: 8)),
                        \(planPackageJSON("eslint-plugin-import", "2.27.5", "2.31.0", dev: true, line: 21))]},
          {"kind": "refresh", "title": "Refresh the indirect packages",
           "commands": ["npm update 'ws' 'braces' 'cookie' 'path-to-regexp' 'micromatch' 'send' 'body-parser'"],
           "notes": [
             "ws and braces: Flare cannot tell whether package.json lists <name>. If it does, run npm install '<name>@<version>' instead.",
             "If package-lock.json still has an older version of a package, update the package that brings it in (socket.io), or set it to its fixed version or later in overrides."],
           "override": "\(override)",
           "packages": [\(refreshed.joined(separator: ","))]},
          {"kind": "major", "title": "Move to a new major version",
           "commands": ["npm install 'axios@1.7.4'"],
           "notes": ["Read the release notes of each package first, and run your tests after this: a new major version can change how a package works."],
           "packages": [\(planPackageJSON("axios", "0.27.2", "1.7.4", line: 7, release: "https://www.npmjs.com/package/axios?activeTab=versions"))]}
         ]}
        """
    let docker = """
        {"folder": "/Users/me/dev/web/deploy", "relative": "deploy", "tool": "docker", "lock_file": "",
         "closing": "Then rebuild and test the image, commit Dockerfile, and press Scan now.",
         "steps": [{"kind": "other", "title": "Move the base image to node:22", "commands": [],
                    "notes": ["Change the FROM line of Dockerfile to node:22."],
                    "packages": [\(planPackageJSON("node", "18", "22"))]}]}
        """
    func member(_ i: Int) -> String {
        """
        {"folder": "/Users/me/dev/web/packages/lib-\(i)", "relative": "packages/lib-\(i)", "tool": "npm",
         "lock_file": "package-lock.json", "closing": "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
         "steps": [{"kind": "update", "title": "Update the direct packages in their major version",
                    "commands": ["npm install 'lodash@4.17.21'"], "notes": [],
                    "packages": [\(planPackageJSON("lodash", "4.17.20", "4.17.21", line: 5))]}]}
        """
    }
    let plan = folders <= 2 ? Array([root, docker].prefix(folders)) : (1...folders).map(member)
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "repo|/Users/me/dev/web", "place": "code", "kind": "repo", "name": "web",
           "location": "/Users/me/dev/web", "when": "today",
           "reason": {"code": "malicious", "label": "Malicious package"}, "not_sure": false,
           "effort": {"code": "code_change", "label": "Code change"},
           "action": {"type": "remove_dependency", "title": "Remove evil-pkg"},
           "flaws": 14, "critical": 2, "counts": {"exploited": 0, "likely": 0, "critical": 2, "high": 5, "medium": 6, "low": 1, "unknown": 0},
           "dependabot_url": "https://github.com/example/web/security/dependabot",
           "plan": [\(plan.joined(separator: ","))]}
        ],
        "texts": {"malicious": "This package was published to steal data or run harmful code. Remove it today."}}
        """
    return try decodeScanOutput(Data(json.utf8))
}

/// uncapped is the height cap of a render that measures how long the content
/// is. The popover cap would cut the picture at 560 points, and a bound on
/// the length of the content would then pass whatever the content is.
private let uncapped: CGFloat = 100_000

// A repo with a fix plan: the plan in place of the action block, the first
// folder open with every step kind, the override snippet open, and the
// second folder folded.
@MainActor
@Test func theDetailOfARepoWithAPlanRenders() async throws {
    let output = try planOutput(folders: 2)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            overridesOpen: true, heightCap: uncapped),
        name: "repo-plan")
    expectPopoverSized(image, minHeight: 900)
}

// A monorepo with 24 lock folders: only the first folder is open, and the
// other 23 fold under one line, so the picture stays about as tall as one
// folder (review focus 1). With every folder open it would be more than
// 3,000 points tall.
@MainActor
@Test func theDetailOfAMonorepoFoldsItsFolders() async throws {
    let output = try planOutput(folders: 24)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            heightCap: uncapped),
        name: "repo-plan-folded")
    expectPopoverSized(image, minHeight: 400)
    #expect(image.height <= 800 * 2)
}

/// longStepOutput has one repo whose plan has one refresh step of 85
/// packages, as a real scan gave: one command of about 1,200 characters and
/// an override of 87 lines.
private func longStepOutput() throws -> ScanOutput {
    let names = (1...85).map { "transitive-package-\($0)" }
    let packages = names.map { planPackageJSON($0, "1.0.0", "1.0.1", via: "framework") }
    let command = "npm update " + names.map { "'\($0)'" }.joined(separator: " ")
    let override = #"\"overrides\": {\n"# + names.map { #"  \"\#($0)\": \"1.0.1\""# }.joined(separator: #",\n"#) + #"\n}"#
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "repo|/Users/me/dev/web", "place": "code", "kind": "repo", "name": "web",
           "location": "/Users/me/dev/web", "when": "this_week",
           "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
           "effort": {"code": "one_command", "label": "One command"},
           "action": {"type": "bump_dependency", "title": "Update the dependencies of web"},
           "flaws": 85, "critical": 1,
           "plan": [{"folder": "/Users/me/dev/web", "relative": "", "tool": "npm", "lock_file": "package-lock.json",
                     "closing": "Then run your tests, commit package-lock.json, and press Scan now.",
                     "steps": [{"kind": "refresh", "title": "Refresh the indirect packages", "commands": ["\(command)"],
                                "notes": ["If package-lock.json still has an older version of a package, update the package that brings it in (framework), or set it to its fixed version or later in overrides."],
                                "override": "\(override)", "packages": [\(packages.joined(separator: ","))]}]}]}
        ],
        "texts": {"critical": "A flaw here is very serious. Update soon."}}
        """
    return try decodeScanOutput(Data(json.utf8))
}

// A refresh of 85 packages: the command and the open override show four
// lines each with a button, and the step shows five packages, so the view
// stays under 1,000 points. Without the caps it is more than 2,500 points.
@MainActor
@Test func aStepOf85PackagesIsCapped() async throws {
    let output = try longStepOutput()
    #expect(output.things[0].plan[0].steps[0].commands[0].count > 1_000)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            overridesOpen: true, heightCap: uncapped),
        name: "repo-plan-long")
    expectPopoverSized(image, minHeight: 500)
    #expect(image.height <= 1_200 * 2)
}

// The buttons of a repo under its title: "Open in Cursor" with the menu of
// the other editor, "Copy prompt" and "Dependabot ↗", and in the plan the
// package rows with their manifest line and "Open the manifest". A fake Mac
// lists Cursor and Zed for the folder and for text, with Cursor used last,
// and a dictionary store keeps the choices, so the
// render reads nothing of this Mac and writes nothing to it. The menu is an
// AppKit control, so the picture is drawn in a window.
@MainActor
@Test func theButtonsOfARepoRender() async throws {
    let output = try planOutput(folders: 2)
    let editors = [URL(fileURLWithPath: "/Applications/Zed.app"), URL(fileURLWithPath: "/Applications/Cursor.app")]
    var mac = FakeMac(apps: editors, textApps: editors)
    mac.ids["/Applications/Zed.app"] = "dev.zed.Zed"
    mac.ids["/Applications/Cursor.app"] = "com.todesktop.cursor"
    mac.used["/Applications/Cursor.app"] = Date(timeIntervalSince1970: 1_793_000_000)
    let chooser = EditorChooser(environment: mac, store: DictStore())
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            chooser: chooser, heightCap: uncapped
        ).frame(width: popoverWidth),
        name: "repo-buttons")
    expectPopoverSized(image, minHeight: 900)
}

// A pip folder (ruling R176): the step changes the pins and has no command,
// and its check shows after the notes under "Optional check", with a Copy
// button as a command has. The picture, with no height cap, is about 680 points tall; without the
// check block it is under 600.
@MainActor
@Test func theCheckOfAPipStepRenders() async throws {
    let json = """
        {"schema": 3, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "repo|/Users/me/dev/api", "place": "code", "kind": "repo", "name": "api",
           "location": "/Users/me/dev/api", "when": "this_week",
           "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
           "effort": {"code": "code_change", "label": "Code change"},
           "action": {"type": "bump_dependency", "title": "Update jinja2 to 3.1.6"},
           "flaws": 2, "critical": 1,
           "plan": [{"folder": "/Users/me/dev/api", "relative": "", "tool": "pip", "lock_file": "requirements.txt",
                     "closing": "Then run your tests, commit requirements.txt, and press Scan now.",
                     "steps": [{"kind": "update", "title": "Change the pins in requirements.txt", "commands": [],
                                "notes": ["jinja2 and requests: Change the pin of <name> in requirements.txt to <name>==<version>.",
                                          "Optional check, after the change: run the check in the virtual environment of this project. Outside one, pip changes the Python of this Mac, or fails on Homebrew Python."],
                                "checks": ["pip install -r 'requirements.txt'"],
                                "packages": [\(planPackageJSON("jinja2", "3.1.2", "3.1.6")),
                                             \(planPackageJSON("requests", "2.31.0", "2.32.4"))]}]}]}
        ],
        "texts": {"critical": "A flaw here is very serious. Update soon."}}
        """
    let output = try decodeScanOutput(Data(json.utf8))
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            heightCap: uncapped),
        name: "repo-plan-pip")
    expectPopoverSized(image, minHeight: 640)
}
