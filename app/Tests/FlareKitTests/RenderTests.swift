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

/// Two checkouts of the repo, run in parallel, must not write their pictures
/// into one folder, or each would look at the other's.
@Test func eachCheckoutHasItsOwnRenderFolder() {
    let a = renderFolder(packageFile: "/work/one/app/Tests/FlareKitTests/RenderTests.swift")
    let b = renderFolder(packageFile: "/work/two/app/Tests/FlareKitTests/RenderTests.swift")
    let again = renderFolder(packageFile: "/work/one/app/Tests/FlareKitTests/TellRenderTests.swift")
    #expect(a != b)
    #expect(a == again)
}

private let renderedFolder = renderFolder()

/// render draws `view` at the popover width, writes it to `name`.png and
/// gives the image. The scale is 2, as on a Retina display, and the color
/// scheme is dark, as board D, unless the test names another (R706): the
/// picture never depends on the appearance of this Mac.
@MainActor
private func render(_ view: some View, name: String, scheme: ColorScheme = .dark) throws -> CGImage {
    let renderer = ImageRenderer(
        content: view.frame(width: popoverWidth).environment(\.colorScheme, scheme))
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
/// turns to lay itself out, so a view that changes its height after the
/// first pass is drawn at the height that it settles on. The hosting view
/// gets the appearance of `scheme` too, so the native controls in it follow
/// the scheme of the colors.
@MainActor
private func renderInWindow(_ view: some View, name: String, scheme: ColorScheme = .dark) async throws -> CGImage {
    let hosting = NSHostingView(rootView: view.frame(width: popoverWidth).environment(\.colorScheme, scheme))
    hosting.appearance = NSAppearance(named: scheme == .light ? .aqua : .darkAqua)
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
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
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
@Test func theAllClearPopoverRenders() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "all-clear")
    expectPopoverSized(image, minHeight: 120)
}

// With no code folder, the main view ends with the quiet row "Flare checks
// no code yet." and "Add folders…", under the all clear block and under the
// lists of a tab (welcome design, section 8). The all clear block then says
// "Nothing to do on your Mac", so the block and the row do not say the same
// thing twice. Each picture with the row is taller than the same view
// without it, which proves that the row is drawn.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theMainViewDrawsTheNoCodeRow(scheme: ColorScheme) throws {
    let suffix = scheme == .light ? "-light" : ""
    let clear = try smallOutput()
    let busy = try mainOutput(Array(nineUrgentThings().prefix(4)))
    for (output, name) in [(clear, "all-clear"), (busy, "things")] {
        let presenter = Presenter()
        let now = output.generated.addingTimeInterval(120)
        presenter.apply(.output(output), now: now)
        let without = try render(
            PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}),
            name: "no-code-row-\(name)-without\(suffix)", scheme: scheme)
        let with = try render(
            PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, noCodeFolders: true),
            name: "no-code-row-\(name)\(suffix)", scheme: scheme)
        expectPopoverSized(with, minHeight: 120)
        #expect(with.height > without.height)
    }
}

// A ready update shows as one line under the header of the main view, with
// its button "Update" (R791). It takes `UpdateLine.height` points, and the
// bottom line no longer takes the 40 points that it took before, so the
// popover grows by the height of the line and no more. The gear menu offers
// the same update.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theMainViewShowsTheUpdateLineUnderTheHeader(scheme: ColorScheme) throws {
    let suffix = scheme == .light ? "-light" : ""
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let with = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, update: "0.5.0"),
        name: "update-line\(suffix)", scheme: scheme)
    let none = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, update: nil),
        name: "update-line-none\(suffix)", scheme: scheme)
    expectPopoverSized(with, minHeight: 120)
    #expect(with.height - none.height == Int(UpdateLine.height) * 2)
}

// While a scan runs, the ring takes the place of the "Scan now" arrow of the
// header, and the button takes no click (R713, R784; owner, 2026-11-17). A
// person reads this picture for the ring next to the gear: it must not move
// the gear or the time words from their place in `header-longest`. The
// picture comes from a window, because the popover holds a ScrollView, which
// ImageRenderer does not draw.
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

// While the first scan runs, the ring takes the place of the magnifying glass
// in the tile (R784). The header arrow changes too while a scan runs, so the
// test compares only the tile of the two pictures (36 points, at scale 2, at
// the left of the block, below the header). They differ only if the block
// draws the ring, and the ring must show on the dark and the light popover.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theFirstScanBlockShowsTheRing(scheme: ColorScheme) throws {
    let suffix = scheme == .light ? "light" : "dark"
    let now = Date(timeIntervalSince1970: 1_700_000_000)
    func tileData(scanning: Bool, name: String) throws -> Data {
        let presenter = Presenter()
        presenter.applySaved(.noSavedScan, now: now)
        if scanning { presenter.scanStarted() }
        #expect(presenter.screen.state == .firstScan)
        let image = try render(
            PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: name,
            scheme: scheme)
        // The tile is 36 points wide and starts 16 points from the left,
        // about 57 points from the top, far below the header arrow. The
        // box is a little larger than the tile.
        let tile = CGRect(x: 14 * 2, y: 54 * 2, width: 40 * 2, height: 42 * 2)
        let crop = try #require(image.cropping(to: tile))
        return try #require(NSBitmapImageRep(cgImage: crop).representation(using: .png, properties: [:]))
    }
    let running = try tileData(scanning: true, name: "first-scan-scanning-\(suffix)")
    let idle = try tileData(scanning: false, name: "first-scan-idle-\(suffix)")
    #expect(running != idle)
}

// A last scan 23 hours old gives the longest time words that the header
// shows ("Checked 23 hours ago"), so this picture is the check that the
// header holds them, the "Scan now" arrow and the gear on one line (Task
// 14). With one safety scan a day, that age is in time, so the words
// stay muted.
@MainActor
@Test func theHeaderHoldsItsLongestTimeWords() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(23 * 3_600)
    presenter.apply(.output(output), now: now)
    #expect(!presenter.screen.scanIsOverdue(now: now))
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "header-longest")
    expectPopoverSized(image, minHeight: 100)
}

// A last scan 25 hours old means that the safety scan was missed (R594), so
// the header time ("Checked yesterday") turns warm.
@MainActor
@Test func theHeaderShowsAnOverdueScanInWarmText() throws {
    let presenter = Presenter()
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(25 * 3_600)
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
func flawsOutput() throws -> ScanOutput {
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
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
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
// description under the title, the button and the link in one row, and
// "Flare never runs a command." right under the steps, with no "Copy prompt"
// (ruling R736).
@MainActor
@Test func theDetailOfAnAppWithStepsAndReleaseNotesRenders() async throws {
    let json = """
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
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

// A host browser like Arc: "Check for an update", the note under the count
// chips, and its engine flaws with no fixed words in their rows, because the
// note names the version (R696), in both appearances.
@MainActor
@Test func theDetailOfAHostBrowserRenders() async throws {
    let output = try flawsOutput()
    for (scheme, suffix) in [(ColorScheme.dark, ""), (ColorScheme.light, "-light")] {
        let image = try await renderInWindow(
            DetailView(thing: output.things[1], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
            name: "detail-browser\(suffix)", scheme: scheme)
        expectPopoverSized(image, minHeight: 400)
    }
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
    for (scheme, suffix) in [(ColorScheme.dark, ""), (ColorScheme.light, "-light")] {
        let image = try await renderInWindow(
            PopoverView(presenter: presenter, router: PopoverRouter(stack: [.detail(id), .flaws(id)]), now: now, scanNow: {}),
            name: "flaw-list\(suffix)", scheme: scheme)
        #expect(image.height >= 560 * 2)
        #expect(image.height <= 720 * 2)
    }
}

// The fixed words of a flaw row show whole or not at all (controller ruling
// on R696): a row whose second line has no room for them draws exactly as
// the same row with no fixed words, and a short row draws them. A malicious
// flaw says "Malicious" in warm red, in both appearances.
@MainActor
@Test func aFlawRowShowsItsFixedWordsWholeOrNotAtAll() throws {
    let thing = try checkOutput().things[0]
    func flaw(_ id: String, level: String, likely: Bool = false, fixed: String, malicious: Bool = false) throws -> Flaw {
        try JSONDecoder().decode(Flaw.self, from: Data("""
            {"id": "\(id)", "title": "Example flaw", "level": "\(level)", "likely": \(likely),
             "fixed": "\(fixed)", "malicious": \(malicious)}
            """.utf8))
    }
    func row(_ flaw: Flaw, _ name: String, scheme: ColorScheme = .dark) throws -> CGImage {
        try render(FlawRow(flaw: flaw, thing: thing).padding(.horizontal, 16).background(Theme.surface), name: name, scheme: scheme)
    }
    // "2.0" is the version of the title, so the second row has no fixed words.
    let long = "GHSA-x2m4-9fq7-w3hv-long-id"
    let dropped = try row(try flaw(long, level: "critical", likely: true, fixed: "1.9.4"), "flaw-row-no-room")
    let none = try row(try flaw(long, level: "critical", likely: true, fixed: "2.0"), "flaw-row-no-fix-words")
    #expect(try differentPixels(dropped, none) == 0)
    let short = try row(try flaw("CVE-1", level: "high", fixed: "1.9.4"), "flaw-row-room")
    let shortNone = try row(try flaw("CVE-1", level: "high", fixed: "2.0"), "flaw-row-room-no-fix-words")
    #expect(try differentPixels(short, shortNone) > 0)
    for (scheme, suffix) in [(ColorScheme.dark, ""), (ColorScheme.light, "-light")] {
        let malicious = try row(
            try flaw("MAL-2026-1", level: "critical", fixed: "", malicious: true), "flaw-row-malicious\(suffix)",
            scheme: scheme)
        expectPopoverSized(malicious, minHeight: 30)
    }
}

// A thing with 60 flaws and a long note: the content is longer than the
// popover, so the view is as tall as the popover cap and no taller. Then a
// cap far below the height of the top: the top is outside the scroll, so it
// keeps its whole height and only the scroll area shrinks, to its floor.
// A view whose whole content scrolls would be as tall as that cap. The
// picture shows the top, then the part from "How to fix" down cut at the
// bottom of the scroll area.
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
/// folder has a remove, an update with its form that keeps the cooldown, a
/// refresh with an override and a parent,
/// and a new major with its release link, and the second folder is a folder
/// of Dockerfiles with an other step. With more folders, each folder has one
/// small update step, as a monorepo with many lock files, and folders 5 and
/// 12 also a remove step. The
/// names are generic, because the PNG files go into Git
/// (inventory-stays-on-the-mac).
private func planOutput(folders: Int, dependabot: Bool = true, current: Bool = false) throws -> ScanOutput {
    // The homepage shows the update step of this plan to visitors, so the
    // site picture asks for current versions (`current`). The other tests
    // keep the old versions; each pair has the same length, so the two forms
    // draw the same lines.
    let direct = current
        ? (lodash: ("4.17.21", "4.17.23"), express: ("4.21.2", "4.22.1"), eslint: ("2.31.0", "2.32.0"))
        : (lodash: ("4.17.20", "4.17.21"), express: ("4.18.2", "4.21.2"), eslint: ("2.27.5", "2.31.0"))
    let install =
        "npm install 'lodash@\(direct.lodash.1)' 'express@\(direct.express.1)' 'eslint-plugin-import@\(direct.eslint.1)'"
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
           "commands": ["\(install)"], "notes": [],
           "cooldown_commands": ["\(install) --before=2026-10-22"],
           "cooldown_days": 14,
           "packages": [\(planPackageJSON("lodash", direct.lodash.0, direct.lodash.1, line: 9)),
                        \(planPackageJSON("express", direct.express.0, direct.express.1, line: 8)),
                        \(planPackageJSON("eslint-plugin-import", direct.eslint.0, direct.eslint.1, dev: true, line: 21))]},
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
        let remove = """
            {"kind": "remove", "title": "Remove the malicious packages", "commands": [],
             "notes": ["Remove the malicious packages from the project, and change to a safe version if one exists.",
                       "Rotate the secrets on this Mac, because install scripts can already have run."],
             "packages": [\(planPackageJSON("evil-pkg", "1.0.1", "", malicious: true, line: 6))]},
            """
        return """
        {"folder": "/Users/me/dev/web/packages/lib-\(i)", "relative": "packages/lib-\(i)", "tool": "npm",
         "lock_file": "package-lock.json", "closing": "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
         "steps": [\([5, 12].contains(i) ? remove : "")
                   {"kind": "update", "title": "Update the direct packages in their major version",
                    "commands": ["npm install 'lodash@4.17.21'"], "notes": [],
                    "packages": [\(planPackageJSON("lodash", "4.17.20", "4.17.21", line: 5))]}]}
        """
    }
    let plan = folders <= 2 ? Array([root, docker].prefix(folders)) : (1...folders).map(member)
    let json = """
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
          {"id": "repo|/Users/me/dev/web", "place": "code", "kind": "repo", "name": "web",
           "location": "/Users/me/dev/web", "when": "today",
           "reason": {"code": "malicious", "label": "Malicious package"}, "not_sure": false,
           "effort": {"code": "code_change", "label": "Code change"},
           "action": {"type": "remove_dependency", "title": "Remove evil-pkg"},
           "flaws": 14, "critical": 2, "counts": {"exploited": 0, "likely": 0, "critical": 2, "high": 5, "medium": 6, "low": 1, "unknown": 0},
           \(dependabot ? #""dependabot_url": "https://github.com/example/web/security/dependabot","# : "")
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

// A repo with a fix plan: the plan in place of the action block, folded to
// its steps (R698). The first folder shows its four step rows with the
// first step open, which holds the malicious package and keeps its notes
// open; the second folder is folded. With each step open the picture was
// more than 1,100 points tall.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theDetailOfARepoWithAPlanRenders(scheme: ColorScheme) async throws {
    let output = try planOutput(folders: 2)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            foldsOpen: true, heightCap: uncapped),
        name: scheme == .light ? "repo-plan-light" : "repo-plan", scheme: scheme)
    expectPopoverSized(image, minHeight: 450)
    #expect(image.height <= 850 * 2)
}

// The third step of the plan open (R698): opening it closed the first, so
// only the refresh step shows its command, its packages one line each with
// "Show all 7 packages", and its folded notes and override snippet, here
// opened, under one row each. Steps 2 and 4 draw the lines with "dev", a
// manifest link and "Release notes", the longest package lines of the
// fixture. An editor is given, so the manifest links are links.
@MainActor
@Test(arguments: [(2, ColorScheme.dark), (2, .light), (1, .dark), (3, .dark)] as [(Int, ColorScheme)])
func thePlanDrawsAnOpenThirdStep(step: Int, scheme: ColorScheme) async throws {
    let output = try planOutput(folders: 2)
    var steps = PlanStepFolds(folders: output.things[0].plan)
    steps.open(folder: 0, step: step)
    #expect(steps.isOpen(folder: 0, step: step))
    #expect(!steps.isOpen(folder: 0, step: 0))
    let chooser = editorChooser([("/Applications/Cursor.app", "com.todesktop.cursor")])
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            foldsOpen: true, planSteps: steps, chooser: chooser, heightCap: uncapped),
        name: "repo-plan-step\(step + 1)" + (scheme == .light ? "-light" : ""), scheme: scheme)
    expectPopoverSized(image, minHeight: 450)
    #expect(image.height <= 1_200 * 2)
}

// A monorepo with 24 lock folders: only one folder is open, the first with
// a remove step (lib-5), with that step open, and each of the other 23 is
// one folded row with its count of steps (mockup 4.1, controller ruling on
// Task 6), and lib-12 adds "remove" (controller ruling of 2026-11-16 on
// R698), so the picture is about 1,450 points tall (review focus 1). With
// every folder open it would be more than 3,000 points tall.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theDetailOfAMonorepoFoldsItsFolders(scheme: ColorScheme) async throws {
    let output = try planOutput(folders: 24)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            heightCap: uncapped),
        name: scheme == .light ? "repo-plan-folded-light" : "repo-plan-folded", scheme: scheme)
    expectPopoverSized(image, minHeight: 400)
    #expect(image.height <= 1_500 * 2)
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
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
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

// A refresh of 85 packages, the first and only step, so it is open: the
// command and the open override show four lines each with a button, the
// step shows four packages one line each, and its note folds under one row,
// here opened. Without the caps it is more than 2,500 points.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func aStepOf85PackagesIsCapped(scheme: ColorScheme) async throws {
    let output = try longStepOutput()
    #expect(output.things[0].plan[0].steps[0].commands[0].count > 1_000)
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            foldsOpen: true, heightCap: uncapped),
        name: scheme == .light ? "repo-plan-long-light" : "repo-plan-long", scheme: scheme)
    expectPopoverSized(image, minHeight: 500)
    #expect(image.height <= 1_100 * 2)
}

/// editorChooser is a chooser on a fake Mac that lists the editors of
/// `apps` for the folder and for text, with the first used last, and a
/// dictionary store keeps the choices, so a render reads nothing of this Mac
/// and writes nothing to it.
private func editorChooser(_ apps: [(path: String, id: String)]) -> EditorChooser {
    let urls = apps.map { URL(fileURLWithPath: $0.path) }
    var mac = FakeMac(apps: urls, textApps: urls)
    for app in apps { mac.ids[app.path] = app.id }
    mac.used[apps[0].path] = Date(timeIntervalSince1970: 1_793_000_000)
    return EditorChooser(environment: mac, store: DictStore())
}

// The buttons of a repo under its title: "Open in Cursor" with the menu of
// the other editor and "Open Dependabot on GitHub" (R698), then "Copy
// prompt"; in the plan, the package rows with their "line N" links. The
// menu is an AppKit control, so the picture is drawn in a window. With no
// editor there is no menu, so Dependabot keeps a link of its own in the row.
@MainActor
@Test func theButtonsOfARepoRender() async throws {
    let output = try planOutput(folders: 2)
    let chooser = editorChooser([
        ("/Applications/Cursor.app", "com.todesktop.cursor"), ("/Applications/Zed.app", "dev.zed.Zed"),
    ])
    let image = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            chooser: chooser, heightCap: uncapped
        ).frame(width: popoverWidth),
        name: "repo-buttons")
    expectPopoverSized(image, minHeight: 700)
    let noEditor = try await renderInWindow(
        DetailView(
            thing: output.things[0], sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            heightCap: 400
        ).frame(width: popoverWidth),
        name: "repo-buttons-no-editor")
    expectPopoverSized(noEditor, minHeight: 300)
}

// A pip folder (ruling R176): the step changes the pins and has no command,
// and its check shows after the notes under "Optional check", with a Copy
// button as a command has. The picture, with no height cap, is about 650
// points tall; without the check block it is under 600.
@MainActor
@Test func theCheckOfAPipStepRenders() async throws {
    let json = """
        {"schema": 4, "generated": "2026-11-05T14:50:00Z", "things": [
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

// MARK: The main view of the popover redesign (spec 3)

/// MainThing is one thing of a main view render: only the fields that the
/// tabs, the card and "Then" read.
private struct MainThing {
    var id: String
    var when = "today"
    var kind = "app"
    var name: String
    var reason = ("critical", "Critical flaw")
    var notSure = false
    var effort = ("update", "Update, a few min")
    var title: String
    var steps: [String] = []
    var command = ""
}

/// mainOutput is an output with these things, these ignored things (each a
/// name and a `when`) and the engine's progress of the Today things. The
/// names are generic, because the PNG files go into Git
/// (inventory-stays-on-the-mac).
private func mainOutput(
    _ things: [MainThing], ignored: [(String, String)] = [], progress: String = "{}", byAgent: Set<String> = []
) throws -> ScanOutput {
    let rows: [[String: Any]] = things.map { t in
        ["id": t.id, "place": t.kind == "repo" || t.kind == "image" ? "code" : "mac", "kind": t.kind, "name": t.name,
         "location": "/Applications/\(t.name).app", "when": t.when,
         "reason": ["code": t.reason.0, "label": t.reason.1], "not_sure": t.notSure,
         "effort": ["code": t.effort.0, "label": t.effort.1],
         "action": ["type": "update_app", "title": t.title, "steps": t.steps, "command": t.command],
         "flaws": 1, "critical": 1]
    }
    let hidden: [[String: Any]] = ignored.map { name, when in
        ["id": "app|/Applications/\(name).app", "place": "mac", "kind": "app", "name": name,
         "location": "/Applications/\(name).app", "when": when, "ignored_at": "2026-11-05T14:00:00Z", "by_agent": byAgent.contains(name)]
    }
    let body: [String: Any] = [
        "schema": 4, "generated": "2026-11-05T14:50:00Z", "things": rows, "ignored": hidden,
        "progress": try JSONSerialization.jsonObject(with: Data(progress.utf8)),
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// nineUrgentThings are nine Urgent things of every kind, with long names,
/// so the card and the rows show that no text goes past the popover edge.
private func nineUrgentThings() -> [MainThing] {
    [
        MainThing(
            id: "macos", kind: "macos", name: "macOS", reason: ("exploited", "Used in real attacks"),
            effort: ("restart", "Restart, about 20 min"), title: "Update macOS to 15.8.3",
            steps: ["Open System Settings › General › Software Update.", "Install 15.8.3 and restart."]),
        MainThing(
            id: "image|golang", kind: "image", name: "golang:1.25-bookworm-with-a-long-tag-name",
            reason: ("exploited", "Used in real attacks"), effort: ("rebuild", "Rebuild"),
            title: "Rebuild golang:1.25-bookworm-with-a-long-tag-name",
            steps: ["Pull the new base image.", "Rebuild the image and restart its containers."],
            command: "docker pull golang:1.25-bookworm-with-a-long-tag-name"),
        MainThing(
            id: "app|editor", name: "Example Editor With A Very Long Application Name",
            reason: ("malicious", "Malicious package"), effort: ("relaunch", "Relaunch, 1 min"),
            title: "Update Example Editor With A Very Long Application Name to 3.0.0"),
        MainThing(
            id: "runtime|node", kind: "runtime", name: "node 26", reason: ("reachable", "Reachable from the internet"),
            title: "Update node 26 to 26.3.1", command: "nvm install 26.3.1"),
        MainThing(id: "app|notes", name: "Example Notes", title: "Update Example Notes to 2.0"),
        MainThing(
            id: "app|browser", name: "Example Browser", reason: ("may_be_behind", "May be behind on security fixes"),
            notSure: true, effort: ("check_update", "Check for an update"), title: "Check Example Browser for an update"),
        MainThing(
            id: "homebrew", kind: "homebrew", name: "Homebrew", reason: ("security_fix", "Security fix"),
            effort: ("one_command", "One command"), title: "Upgrade Homebrew packages", command: "brew upgrade"),
        MainThing(
            id: "runtime|python", kind: "runtime", name: "python 3.9", reason: ("out_of_support", "Out of support"),
            title: "Update python to 3.12.6 (a new major version)"),
        MainThing(id: "app|mail", name: "Example Mail", title: "Update Example Mail to 9.1"),
    ]
}

/// siteUrgentThings are the nine things of the homepage pictures. The page
/// shows them to visitors, so they hold plain, current data, and
/// nineUrgentThings keeps the long names that the truncation tests need. The
/// kinds, efforts and order are the same, so the counts in the pictures
/// stay the same; the editor has a critical flaw, because a malicious package
/// in a Mac app reads as a strange claim on the homepage.
private func siteUrgentThings() -> [MainThing] {
    [
        MainThing(
            id: "macos", kind: "macos", name: "macOS", reason: ("exploited", "Used in real attacks"),
            effort: ("restart", "Restart, about 20 min"), title: "Update macOS to 27.2.1",
            steps: ["Open System Settings › General › Software Update.", "Install 27.2.1 and restart."]),
        MainThing(
            id: "image|postgres", kind: "image", name: "postgres:17",
            reason: ("exploited", "Used in real attacks"), effort: ("rebuild", "Rebuild"),
            title: "Rebuild postgres:17",
            steps: ["Pull the new base image.", "Rebuild the image and restart its containers."],
            command: "docker pull postgres:17"),
        MainThing(
            id: "app|editor", name: "Example Editor",
            reason: ("critical", "Critical flaw"), effort: ("relaunch", "Relaunch, 1 min"),
            title: "Update Example Editor to 3.0.0"),
        MainThing(
            id: "runtime|node", kind: "runtime", name: "node 26", reason: ("reachable", "Reachable from the internet"),
            title: "Update node 26 to 26.3.1", command: "nvm install 26.3.1"),
        MainThing(id: "app|notes", name: "Example Notes", title: "Update Example Notes to 2.0"),
        MainThing(
            id: "app|browser", name: "Example Browser", reason: ("may_be_behind", "May be behind on security fixes"),
            notSure: true, effort: ("check_update", "Check for an update"), title: "Check Example Browser for an update"),
        MainThing(
            id: "homebrew", kind: "homebrew", name: "Homebrew", reason: ("security_fix", "Security fix"),
            effort: ("one_command", "One command"), title: "Upgrade Homebrew packages", command: "brew upgrade"),
        MainThing(
            id: "runtime|python", kind: "runtime", name: "python 3.9", reason: ("out_of_support", "Out of support"),
            title: "Update python to 3.14.2"),
        MainThing(id: "app|mail", name: "Example Mail", title: "Update Example Mail to 9.1"),
    ]
}

/// SquareIcons is the fixed icon source of the icon render: a plain square
/// for every thing, so the picture never depends on the apps of this Mac.
private struct SquareIcons: IconSource {
    func icon(for thing: Thing) -> NSImage? {
        NSImage(size: NSSize(width: 64, height: 64), flipped: false) { rect in
            NSColor(red: 0.4, green: 0.75, blue: 0.85, alpha: 1).setFill()
            rect.fill()
            return true
        }
    }
}

// The Urgent tab of the fixture: the tabs with their counts and the red dot,
// "0 of 2 fixed", the card of a repo with its details (R749), "Then" with the
// second Urgent thing, and "See the whole list ›".
@MainActor
@Test func theUrgentTabRendersTheCardAndThen() throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    #expect(presenter.shownTab == .urgent)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "popover")
    expectPopoverSized(image, minHeight: 300)
}

// The appearance (R706): the Urgent tab and a detail view drawn light and
// dark. The light pictures must be light on the whole and the dark ones
// dark, so no part keeps a color of the other palette over most of the
// picture.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theMainViewAndADetailViewFollowTheAppearance(scheme: ColorScheme) async throws {
    let suffix = scheme == .light ? "light" : "dark"
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let popover = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}),
        name: "appearance-popover-\(suffix)", scheme: scheme)
    expectPopoverSized(popover, minHeight: 300)
    #expect((meanLightness(popover) > 0.5) == (scheme == .light))
    let flaws = try flawsOutput()
    let detail = try await renderInWindow(
        DetailView(thing: flaws.things[0], sentence: { flaws.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true }),
        name: "appearance-detail-\(suffix)", scheme: scheme)
    expectPopoverSized(detail, minHeight: 450)
    #expect((meanLightness(detail) > 0.5) == (scheme == .light))
}

// The card stepped to 2 of 9: the label is the tab's name, the card shows
// the image with its chips and no step (R749), "Then" holds the 3 things after it,
// and the link counts the 4 after those. Stepped to 7 of 9, fewer than 4
// remain after the card, so the link says "See the whole list ›".
@MainActor
@Test func theCardOnAMiddleThingRenders() throws {
    let output = try mainOutput(nineUrgentThings(), progress: #"{"mac": {"done": 3, "left": 9}}"#)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    presenter.stepCard(.next)
    #expect(presenter.stepper(for: .urgent).position == "2 of 9")
    #expect(presenter.cardWindow.moreAfter == 4)
    let middle = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: nil),
        name: "card-middle")
    expectPopoverSized(middle, minHeight: 400)
    for _ in 0..<5 { presenter.stepCard(.next) }
    #expect(presenter.stepper(for: .urgent).position == "7 of 9")
    #expect(presenter.cardWindow.moreAfter == 0)
    let end = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "card-near-end")
    expectPopoverSized(end, minHeight: 300)
}

// The Urgent tab chosen while only High and Low have things: the calm block,
// then its two ways out as rows, "High" with its count and "Ignored" with
// its count (mockup 2.2). The Urgent tab is dim, because it has no thing.
@MainActor
@Test func anEmptyTabGivesTwoRows() throws {
    let output = try mainOutput(
        [MainThing(id: "app|a", when: "this_week", name: "Example Notes", title: "Update Example Notes to 2.0"),
         MainThing(id: "app|b", when: "this_week", name: "Example Mail", title: "Update Example Mail to 9.1"),
         MainThing(id: "app|c", when: "later", name: "Example Maps", title: "Update Example Maps to 4.0")],
        ignored: [("Example Editor", "today")])
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    presenter.chooseTab(.urgent)
    #expect(presenter.screen.tabs[.urgent]?.isEmpty == true)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "tab-empty")
    // About 216 points with both rows of 32 points; a block that lost one
    // is about 184.
    expectPopoverSized(image, minHeight: 210)
}

// The gear of the main header, which opens the menu with Settings and Quit
// (mockup 1.6, R733), is drawn by SwiftUI in both appearances and with a
// notice. A menu drawn by AppKit would be a yellow placeholder in every
// picture of the popover; the pixel check of that yellow is an accepted
// exception to the size-only rule of these tests (ruling of the Task 3
// review).
@MainActor
@Test func theHeaderGearIsDrawnAndNotAPlaceholder() throws {
    let output = try smallOutput()
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    for scheme in [ColorScheme.dark, .light] {
        let suffix = scheme == .light ? "light" : "dark"
        let image = try render(
            PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}),
            name: "header-gear-\(suffix)", scheme: scheme)
        expectPopoverSized(image, minHeight: 100)
        #expect(!hasPlaceholderYellow(image, rows: 44 * 2), "\(suffix): the gear is drawn as a placeholder")
    }
    let notice = try render(
        PopoverView(
            presenter: presenter, router: PopoverRouter(), now: now, scanNow: {},
            notice: "The engine is missing from the app bundle"),
        name: "header-notice")
    expectPopoverSized(notice, minHeight: 100)
}

/// hasPlaceholderYellow says whether the top `rows` pixel rows of a picture
/// hold the strong yellow of the box that ImageRenderer draws in place of a
/// control that AppKit draws. No color of the popover is that yellow: the
/// warm colors of Theme have much more blue.
private func hasPlaceholderYellow(_ image: CGImage, rows: Int) -> Bool {
    let rep = NSBitmapImageRep(cgImage: image)
    for y in 0..<min(rows, rep.pixelsHigh) {
        for x in 0..<rep.pixelsWide {
            guard let color = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { continue }
            if color.redComponent > 0.85 && color.greenComponent > 0.65 && color.blueComponent < 0.3 {
                return true
            }
        }
    }
    return false
}

// The one line at the bottom draws each of its six messages, the three
// offers of the Docker line and the three of the Chrome note (R693, R712,
// R761, R766). A
// failed scan says "The last scan failed." whatever its raw text, so a long
// raw text no longer makes the line taller: it is in the Health tab.
@MainActor
@Test func theBottomLineDrawsEachMessage() throws {
    let note = IgnoreNote(text: "Example Browser ignored", undo: "app|/Applications/Example Browser.app")
    let messages: [(String, BottomMessage)] = [
        ("ignored", .ignored(note)),
        ("error", .error(words: Presenter.scanFailedLine, part: .top)),
        ("data", .data(words: "The vulnerability data is 11 days old", part: .top)),
        ("notifications-off", .notificationsOff(.turnOn)),
        ("docker-off", .dockerOff(.learnMore)),
        ("docker-launch", .dockerOff(.launch)),
        ("docker-starting", .dockerOff(.starting)),
        (
            "not-checked",
            .notChecked(
                words: BottomLineWords.chromeNotChecked, part: .notChecked(reason: "browser_data_not_readable"),
                access: .learnMore)
        ),
        (
            "not-checked-open-settings",
            .notChecked(
                words: BottomLineWords.chromeNotChecked, part: .notChecked(reason: "browser_data_not_readable"),
                access: .openSettings)
        ),
        (
            "not-checked-checking",
            .notChecked(
                words: BottomLineWords.chromeChecking, part: .notChecked(reason: "browser_data_not_readable"),
                access: .checking)
        ),
    ]
    for scheme in [ColorScheme.dark, .light] {
        let suffix = scheme == .light ? "light" : "dark"
        for (name, message) in messages {
            // The line's fill is a shade over the popover, so the picture
            // puts the popover's surface under it.
            let image = try render(
                BottomLineView(message: message, undo: { _ in }, action: { _ in }, learnMore: { _ in })
                    .background(Theme.surface),
                name: "bottom-\(name)-\(suffix)", scheme: scheme)
            #expect(image.width == Int(popoverWidth) * 2, "\(name)")
            #expect(image.height >= Int(BottomLineView.minHeight) * 2, "\(name)")
        }
    }
    let output = try smallOutput()
    let now = output.generated.addingTimeInterval(120)
    var heights: [Int] = []
    for raw in ["boom", String(repeating: "feedsync: read manifest: open /Volumes/feed/manifest.json: no such file. ", count: 4)] {
        let presenter = Presenter()
        presenter.apply(.output(output), now: now)
        presenter.apply(.failed(raw), now: now)
        let image = try render(
            PopoverView(
                presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, settings: SettingsNavigation()),
            name: "bottom-failed-\(raw.count)")
        heights.append(image.height)
    }
    #expect(heights[0] == heights[1])
}

// No thing in any tab and two ignored things: "Nothing to fix" with no
// second line, and "Ignored · 2 ›" (ruling R549). The picture is as tall as
// the stage 1 all-clear view, so the size cannot tell the two apart; the
// count that picks the view is checked here, and the words in the picture.
@MainActor
@Test func theAllClearWithIgnoredThingsRenders() throws {
    let output = try mainOutput([], ignored: [("Example Editor", "today"), ("Example Mail", "later")])
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    #expect(presenter.screen.state == .allClear)
    #expect(presenter.ignoredCount == 2)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}), name: "all-clear-ignored")
    expectPopoverSized(image, minHeight: 120)
}

// The person pressed Ignore on the first thing: the card shows the next one
// with its Ignore button, the progress line counts the ignore, and the note
// "<name> ignored" with Undo takes the bottom line. The fake engine writes
// at once and the note's wait never ends, so the note stays for the picture.
@MainActor
@Test func theUndoNoteRenders() async throws {
    let output = try mainOutput(Array(nineUrgentThings().prefix(4)))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let sleep = ManualSleep()
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { try await sleep.sleep($0) }, scanNow: {})
    await ignore.ignore(output.things[0])
    presenter.setPending(ignore.entries)
    #expect(ignore.note?.undo == output.things[0].id)
    #expect(presenter.stepper(for: .urgent).current == output.things[1].id)
    let image = try render(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: ignore),
        name: "note-undo")
    expectPopoverSized(image, minHeight: 400)
}

// "Then" and the whole list draw rows of one line of 32 points, in both
// appearances, even with a very long name and an engine label that the app
// does not know (R691): a long word is cut in its place and never makes the
// row taller. The light picture is lighter than the dark one.
@MainActor
@Test func aThenListAndTheWholeListKeepOneLineForEachRowInBothAppearances() throws {
    let rows = [
        ("exploited", "Used in real attacks", "one_command", "Run one command", "Example App"),
        (
            "critical_dev", "Critical flaw in dev dependencies", "code_change", "Change the code",
            "A Repository With A Very Long Name That Cannot Fit In One Line Of The Popover"
        ),
        (
            "brand_new", "A reason that the engine words at great length", "brand_new",
            "An effort that the engine words at great length", "Example Runtime"
        ),
    ]
    let output = try mainOutput(rows.enumerated().map { i, row in
        MainThing(
            id: "app|\(i)", name: row.4, reason: (row.0, row.1), notSure: false, effort: (row.2, row.3), title: "Update")
    })
    var lightness: [Double] = []
    for (scheme, suffix) in [(ColorScheme.dark, "dark"), (ColorScheme.light, "light")] {
        let then = try render(
            ThenList(things: output.things, linkWords: thenLinkWords(moreAfter: 5), select: { _ in }, openList: {})
                .background(Theme.surface),
            name: "row-then-\(suffix)", scheme: scheme)
        let list = try render(
            WholeListView(things: output.things, cardID: output.things[1].id, ignored: [], select: { _ in }, showAgain: nil)
                .background(Theme.surface),
            name: "row-list-\(suffix)", scheme: scheme)
        // Each row is 32 points, so a list of three rows with its headings
        // stays below the height that a second line for any row would give.
        let oneRow = try render(
            ThingRowView(thing: output.things[2], group: nil, select: {}).background(Theme.surface),
            name: "row-one-\(suffix)", scheme: scheme)
        #expect(oneRow.height == 32 * 2)
        expectPopoverSized(then, minHeight: 3 * 32)
        expectPopoverSized(list, minHeight: 3 * 32)
        lightness.append(meanLightness(then))
    }
    #expect(lightness[1] > lightness[0])
}

// One "Then" row for each sign of spec 5.2, with its words and short effort,
// and the not sure sign in place of the reason sign.
@MainActor
@Test func aRowForEachSignRenders() throws {
    let reasons = [
        ("exploited", "Used in real attacks", false), ("malicious", "Malicious package", false),
        ("reachable", "Reachable from the internet", false), ("critical", "Critical flaw", false),
        ("out_of_support", "Out of support", false), ("security_fix", "Security fix", false),
        ("critical", "Critical flaw", true),
    ]
    let output = try mainOutput(reasons.enumerated().map { i, reason in
        MainThing(
            id: "app|\(i)", name: "Example App With A Long Name \(i)", reason: (reason.0, reason.1), notSure: reason.2,
            effort: ("check_advisory", "Check the advisory"), title: "Update")
    })
    let image = try render(
        ThenList(things: output.things, linkWords: thenLinkWords(moreAfter: 5), select: { _ in }, openList: {})
            .background(Theme.surface),
        name: "signs")
    expectPopoverSized(image, minHeight: 7 * 34)
}

// The card of an app takes the icon of the icon source in place of its
// glyph tile (spec 5.1). The same view with the default source, which has
// no icons, must give other pixels, or the card did not read the source.
@MainActor
@Test func theCardShowsAnAppIcon() throws {
    let output = try mainOutput(Array(nineUrgentThings().dropFirst(2).prefix(2)))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let view = PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {})
    let image = try render(view.environment(\.iconSource, SquareIcons()), name: "card-icon")
    expectPopoverSized(image, minHeight: 250)
    let glyphs = try render(view, name: "card-icon-glyphs")
    let changed = try differentPixels(image, glyphs)
    #expect(changed > 1_000)
}

/// differentPixels counts the pixels whose color differs clearly between two
/// pictures of one size. Two renders of one view can differ by a little
/// antialiasing, so only a clear change counts.
private func differentPixels(_ a: CGImage, _ b: CGImage) throws -> Int {
    let x = NSBitmapImageRep(cgImage: a)
    let y = NSBitmapImageRep(cgImage: b)
    #expect(x.pixelsWide == y.pixelsWide && x.pixelsHigh == y.pixelsHigh)
    var count = 0
    for row in 0..<min(x.pixelsHigh, y.pixelsHigh) {
        for column in 0..<min(x.pixelsWide, y.pixelsWide) {
            guard let c = x.colorAt(x: column, y: row), let d = y.colorAt(x: column, y: row) else { continue }
            let diff = abs(c.redComponent - d.redComponent) + abs(c.greenComponent - d.greenComponent)
                + abs(c.blueComponent - d.blueComponent)
            if diff > 0.3 { count += 1 }
        }
    }
    return count
}

// The whole list of the Urgent tab (spec 3.6): groups by sign with their
// counts, the thing of the card marked with the accent bar, and at the end
// "Ignored" with a row of the agent and a row of the person, each with
// "Show again". The fake engine writes at once; the pending row is the
// person's press that no scan has applied yet.
@MainActor
@Test func theWholeListWithAnIgnoredThingRenders() async throws {
    let output = try mainOutput(
        Array(nineUrgentThings().prefix(6)), ignored: [("Example Editor", "today"), ("Example Mail", "later")],
        byAgent: ["Example Editor"])
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    presenter.stepCard(.next)
    let sleep = ManualSleep()
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { try await sleep.sleep($0) }, scanNow: {})
    await ignore.ignore(output.things[5])
    presenter.setPending(ignore.entries)
    let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores, tab: .urgent)
    #expect(rows.map(\.byAgent) == [true, false])
    #expect(rows.map(\.pending) == [false, true])
    let image = try await renderInWindow(
        PopoverView(
            presenter: presenter, router: PopoverRouter(stack: [.list(.urgent)]), now: now, scanNow: {},
            ignore: ignore),
        name: "list-urgent")
    expectPopoverSized(image, minHeight: 440)
}

// A long tab is drawn and stops at the cap of the scroll area, as the lists
// of stage 1 did: a list that never measured its rows would be empty.
@MainActor
@Test func aLongWholeListIsCappedAndNotEmpty() async throws {
    let things = (0..<40).map {
        MainThing(id: "app|\($0)", name: "Example App \($0)", title: "Update Example App \($0) to 2.0")
    }
    let output = try mainOutput(things)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.list(.urgent)]), now: now, scanNow: {}),
        name: "list-long")
    #expect(image.height >= 560 * 2)
    #expect(image.height <= 720 * 2)
}

// The list of every ignored thing, most urgent tab first, with the tab of
// each row (ruling R549).
@MainActor
@Test func theListOfIgnoredThingsRenders() async throws {
    let output = try mainOutput(
        [MainThing(id: "app|a", name: "Example Notes", title: "Update Example Notes to 2.0")],
        ignored: [("Example Maps", "later"), ("Example Editor", "today"), ("Example Mail", "this_week")],
        byAgent: ["Example Mail"])
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.ignored]), now: now, scanNow: {}, ignore: ignore),
        name: "list-ignored")
    expectPopoverSized(image, minHeight: 170)
}

// MARK: The Docker group

private func dockerOutput(dockerOff: Bool = false, ignored: Bool = false) throws -> ScanOutput {
    try dockerFixtureOutput(dockerOff: dockerOff, ignored: ignored)
}

@MainActor
private func dockerPresenter(_ output: ScanOutput) -> (Presenter, Date) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

// The group view (R697): the counts of the group, the Dockerfiles of each
// repo, the containers, the packages with no fix and the unused images, one
// row each, with the first entry open (its steps and its buttons), then the
// one folded row of the images that Flare cannot check, and the ignored
// entries.
@MainActor
@Test func theDockerGroupRenders() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput(ignored: true))
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    let image = try await renderInWindow(
        PopoverView(
            presenter: presenter, router: PopoverRouter(stack: [.detail("docker")]), now: now, scanNow: {},
            ignore: ignore),
        name: "docker-group")
    expectPopoverSized(image, minHeight: 500)
    // The whole body with no cap, so the picture also shows the sections
    // under the fold: the unused images, the row of the images that Flare
    // cannot check and the ignored entries.
    let shown = try #require(presenter.dockerGroup("docker"))
    let rows = ignoredRows(output: presenter.screen.ignored, pending: [], tab: nil)
    for scheme in [ColorScheme.dark, .light] {
        let whole = try await renderInWindow(
            DockerGroupView(
                group: shown, ignored: rows, openDetail: { _ in }, ignore: { _ in }, showAgain: { _ in },
                checkAgain: { _ in }
            )
            .background(Theme.surface),
            name: scheme == .dark ? "docker-group-whole" : "docker-group-whole-light", scheme: scheme)
        expectPopoverSized(whole, minHeight: 400)
    }
}

// The third entry open after a click (mockup 5.1): its commands with Copy,
// the folder line, its step and its buttons, and the result of a check of
// it under them; the other rows closed, and "1 image that Flare cannot
// check" folded. Then the same row open, which lists the FROM line with
// its pull command.
@MainActor
@Test func theDockerGroupDrawsAnOpenEntry() async throws {
    let (presenter, _) = dockerPresenter(try dockerOutput())
    let shown = try #require(presenter.dockerGroup("docker"))
    let third = shown.entries[2]
    let notFixed = CheckState.done(.notFixed(count: 1), name: third.name, imagesLeft: nil)
    for scheme in [ColorScheme.dark, .light] {
        let image = try await renderInWindow(
            DockerGroupView(
                group: shown, ignored: [], openDetail: { _ in }, ignore: { _ in }, showAgain: nil,
                checkAgain: { _ in }, check: { $0 == third.id ? notFixed : nil }, state: .constant(DockerViewState(open: .entry(third.id)))
            )
            .background(Theme.surface),
            name: scheme == .dark ? "docker-group-open" : "docker-group-open-light", scheme: scheme)
        expectPopoverSized(image, minHeight: 400)
    }
    let notChecked = try await renderInWindow(
        DockerGroupView(
            group: shown, ignored: [], openDetail: { _ in }, ignore: { _ in }, showAgain: nil,
            state: .constant(DockerViewState(open: .entry(third.id), notCheckedOpen: true))
        )
        .background(Theme.surface),
        name: "docker-group-not-checked-open")
    expectPopoverSized(notChecked, minHeight: 400)
    // A check from the view that fixed its entry: the row is gone, and the
    // result shows at the top.
    let gone = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [
          {"id": "docker|containers|gone:1", "place": "mac", "kind": "docker_entry", "name": "gone:1",
           "location": "", "when": "today", "reason": {"code": "critical", "label": "Critical flaw"},
           "not_sure": false, "effort": {"code": "pull", "label": "Pull a new copy"},
           "action": {"type": "rebuild_image", "title": "Pull gone:1"}, "flaws": 1, "critical": 1}]}
        """.utf8)).things[0]
    let fixed = CheckState.done(.fixed, name: gone.name, imagesLeft: nil)
    let top = try await renderInWindow(
        DockerGroupView(
            group: shown, ignored: [], openDetail: { _ in }, ignore: { _ in }, showAgain: nil, checkAgain: { _ in },
            check: { $0 == gone.id ? fixed : nil }, state: .constant(DockerViewState(checked: gone))
        )
        .background(Theme.surface),
        name: "docker-group-fixed-at-top")
    expectPopoverSized(top, minHeight: 400)
}

/// dockerAdviceOutput is the Docker fixture with the entries of the Docker
/// pull advice (R689: a tag to move and a copy to wait for, with no
/// command) and of a Compose base file (R707: one command for each project
/// file, and no command with a step in words). The tag to move is the main
/// entry, so the card says its words and details, unless `main` names
/// another entry to put first in the engine's order. The names are
/// generic, because the PNG files go into Git.
private func dockerAdviceOutput(main: String? = nil) throws -> ScanOutput {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    func entry(
        _ id: String, kind: String, title: String, effort: (String, String), steps: [String],
        commands: [(String, String)] = [], containers: [[String: Any]] = []
    ) -> [String: Any] {
        [
            "id": id, "place": "mac", "kind": "docker_entry", "name": id.split(separator: "|").last.map(String.init) ?? id,
            "location": "", "when": "today", "reason": ["code": "exploited", "label": "Used in real attacks"],
            "not_sure": false,
            "effort": ["code": effort.0, "label": effort.1],
            "action": ["type": "rebuild_image", "title": title, "steps": steps, "command": commands.first?.1 ?? ""],
            "flaws": 1, "critical": 0, "finding_keys": ["k|\(id)"],
            "docker_entry": [
                "entry": kind, "containers": containers,
                "commands": commands.map { ["folder": $0.0, "command": $0.1] },
            ],
        ]
    }
    let move = entry(
        "docker|containers|node:16", kind: "containers", title: "Move node:16 to node:22",
        effort: ("move_tag", "Move to a supported tag"),
        steps: [
            "The release of node:16 is out of support, so its maker no longer gives it security fixes and a pull cannot fix its flaws.",
            "Start web again from node:22 in place of node:16.",
        ],
        containers: [["name": "web", "state": "running"]])
    let wait = entry(
        "docker|compose|cache:2", kind: "compose", title: "Wait for a new copy of cache:2",
        effort: ("wait_rebuild", "Wait for a new copy"),
        steps: [
            "You pulled cache:2 on 2 November 2026. The flaws are still in that copy, so a new pull helps only after the image is rebuilt."
        ])
    let twoFiles = entry(
        "docker|compose|base:3", kind: "compose", title: "Pull base:3 and rebuild web",
        effort: ("pull", "Pull a new copy"), steps: [],
        commands: [
            ("/tmp/flare-fixture/003/app", "docker compose -f 'compose.yml' build --pull 'web'"),
            ("/tmp/flare-fixture/003/app", "docker compose -f 'compose.dev.yml' build --pull 'web-dev'"),
        ])
    let baseFile = entry(
        "docker|compose|base:4", kind: "compose", title: "Pull base:4 and rebuild api",
        effort: ("pull", "Pull a new copy"),
        steps: [
            "compose.base.yml is a base file: compose.yml and compose.dev.yml extend its service api, and Flare cannot tell which one you run. Run docker compose build --pull for the file that you use."
        ])
    // Long words: a long registry ref in the title, an effort label of a code
    // that this app does not know, and many containers. Nothing may overlap
    // and no line may end cut.
    let long = entry(
        "docker|containers|registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821",
        kind: "containers",
        title: "Pull registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821 and start its containers again",
        effort: ("rebuild_from_upstream_mirror", "Rebuild from the upstream mirror first"), steps: [],
        commands: [("", "docker pull 'registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821'")],
        containers: (1...7).map { ["name": "service-worker-\($0)", "state": $0 % 2 == 0 ? "exited" : "running"] })
    var containers = try #require(docker["containers"] as? [[String: Any]])
    containers.insert(move, at: 0)
    docker["containers"] = containers + [wait, twoFiles, baseFile, long]
    var order = try #require(docker["order"] as? [String])
    order.insert("docker|containers|node:16", at: 0)
    order += ["docker|compose|cache:2", "docker|compose|base:3", "docker|compose|base:4", long["id"] as! String]
    if let main {
        order = [main] + order.filter { $0 != main }
    }
    docker["order"] = order
    things[0]["docker"] = docker
    json["things"] = things
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

// The entries of the pull advice and of a Compose base file in the group
// view and on the card: a tag to move open with its steps and no command,
// an entry with one command for each project file open with both, and the
// card of a group whose main entry has no command, which shows the details
// of that entry and counts the other entries (R749). Each in both
// appearances.
@MainActor
@Test func theDockerGroupDrawsTheEntriesOfThePullAdvice() async throws {
    let (presenter, _) = dockerPresenter(try dockerAdviceOutput())
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(shown.main.id == "docker|containers|node:16")
    for scheme in [ColorScheme.dark, .light] {
        let suffix = scheme == .dark ? "" : "-light"
        let longID =
            "docker|containers|registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821"
        for (id, name) in [
            ("docker|containers|node:16", "docker-advice-move"), ("docker|compose|base:3", "docker-advice-files"),
            ("docker|compose|cache:2", "docker-advice-wait"), ("docker|compose|base:4", "docker-advice-base-file"),
            (longID, "docker-advice-long"),
        ] {
            let image = try await renderInWindow(
                DockerGroupView(
                    group: shown, ignored: [], openDetail: { _ in }, ignore: { _ in }, showAgain: nil,
                    checkAgain: { _ in }, state: .constant(DockerViewState(open: .entry(id)))
                )
                .background(Theme.surface),
                name: name + suffix, scheme: scheme)
            expectPopoverSized(image, minHeight: 400)
        }
        let card = NextUpCard(
            thing: try #require(presenter.thing("docker")), label: "Do this first · Docker images", open: {},
            ignore: {}, group: shown, checkAgain: {})
        expectPopoverSized(
            try render(card.background(Theme.surface), name: "card-docker-advice" + suffix, scheme: scheme),
            minHeight: 140)
    }
}

// The group view opens with the entry of its card open and scrolls it into
// sight, also when that entry is far down the order of the view: here the
// unused images are the main entry, under every other section.
@MainActor
@Test func theGroupViewOpensOnTheEntryOfItsCard() async throws {
    let (presenter, now) = dockerPresenter(try dockerAdviceOutput(main: "docker|unused"))
    #expect(presenter.dockerGroup("docker")?.main.id == "docker|unused")
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.detail("docker")]), now: now, scanNow: {}),
        name: "docker-group-main-far-down")
    expectPopoverSized(image, minHeight: 400)
}

// An entry on its own: its commands each in a block with Copy, and "In
// <folder>" above the one that has a folder, in place of the single command.
@MainActor
@Test func aDockerEntryDetailRenders() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput())
    let image = try await renderInWindow(
        PopoverView(
            presenter: presenter, router: PopoverRouter(stack: [.detail("docker"), .detail("docker|containers|web:1")]),
            now: now, scanNow: {}),
        name: "docker-entry")
    expectPopoverSized(image, minHeight: 400)
}

// With Docker off the group says so in place of the FROM lines that Flare
// cannot check, and has no pull command for them.
@MainActor
@Test func theDockerGroupWithDockerOffRenders() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput(dockerOff: true))
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.detail("docker")]), now: now, scanNow: {}),
        name: "docker-off")
    expectPopoverSized(image, minHeight: 400)
    let shown = try #require(presenter.dockerGroup("docker"))
    let whole = try await renderInWindow(
        DockerGroupView(group: shown, ignored: [], openDetail: { _ in }, ignore: { _ in }, showAgain: nil)
            .background(Theme.surface),
        name: "docker-off-whole")
    expectPopoverSized(whole, minHeight: 400)
}

// The Urgent tab with the group row: the card has the label "Docker
// images", the details of the main entry and the line that counts the other
// entries (R749), with no Ignore, and "Then" has no other thing.
@MainActor
@Test func theUrgentTabWithTheDockerRowRenders() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput())
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: ignore),
        name: "docker-row")
    expectPopoverSized(image, minHeight: 300)
}

// The whole list of the High tab holds the group row too, with the summary
// line under its name.
@MainActor
@Test func theGroupRowShowsInTheWholeList() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput())
    presenter.chooseTab(.urgent)
    let image = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(stack: [.list(.urgent)]), now: now, scanNow: {}),
        name: "docker-list")
    expectPopoverSized(image, minHeight: 150)
}

// MARK: The card row and the results of Check again

/// checkOutput holds one app with `count` flaws, the first of them used in
/// real attacks, so the red box shows a level, an ID and "Exploited". The
/// names are generic, because the PNG files go into Git
/// (inventory-stays-on-the-mac).
private func checkOutput(flaws count: Int = 3, updated: Bool = false, notSure: Bool = false) throws -> ScanOutput {
    let levels = ["critical", "high", "medium", "low", "unknown"]
    let list = (1...count).map { n in
        """
        {"id": "CVE-2026-\(1000 + n)", "title": "Example flaw \(n)", "level": "\(levels[(n - 1) % levels.count])",
         "exploited": \(n == 1)\(notSure ? #", "not_sure": true"# : "")}
        """
    }
    let json = """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [
          {"id": "app|/Applications/Example Notes.app", "place": "mac", "kind": "app", "name": "Example Notes",
           "location": "/Applications/Example Notes.app", "when": "today",
           "reason": {"code": "exploited", "label": "Used in real attacks"}, "not_sure": false,
           "effort": {"code": "update", "label": "Update, a few min"},
           "action": {"type": "update_app", "title": "Update Example Notes to 2.0",
                      "steps": ["Open the App Store and update Example Notes."]},
           "flaws": \(count), "critical": 1, "flaw_list": [\(list.joined(separator: ","))],
           \(updated ? #""version": "2.0", "updated_from": "1.9", "updated_at": "2026-11-16T08:48:00Z","# : "")
           "finding_keys": ["k|notes"]}
        ]}
        """
    return try decodeScanOutput(Data(json.utf8))
}

// The details block of the card (R749) in its tallest form: five count
// chips on two rows, two long package lines, one with the dev mark, and the
// line of the rest. It must take no more room than the 4 step lines and the
// "…" that R544 allowed, so "Then" stays above the fold of a 13 inch screen;
// the old block of plain steps is drawn here as the measure, which is the
// smallest form the old block had. Each in both appearances.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theCardDetailsTakeNoMoreRoomThanTheOldSteps(scheme: ColorScheme) throws {
    let suffix = scheme == .light ? "-light" : ""
    let packages = [
        ("@example-scope/a-really-long-package-name-for-the-card", "1.2.3", "1.2.4", "notify", true),
        ("another-quite-long-package-name-for-tests", "10.20.30", "11.0.0", "top", false),
        ("small", "1.0.0", "1.0.1", "list", false), ("tiny", "2.0.0", "", "list", false),
    ].map { #"{"name": "\#($0.0)", "from": "\#($0.1)", "to": "\#($0.2)", "tier": "\#($0.3)", "dev": \#($0.4)}"# }
    let json = """
        {"schema": 4, "generated": "2026-11-19T09:00:00Z", "things": [
          {"id": "repo|/tmp/example/web", "place": "code", "kind": "repo", "name": "web",
           "location": "/tmp/example/web", "when": "today",
           "reason": {"code": "exploited", "label": "Used in real attacks"}, "not_sure": false,
           "effort": {"code": "update", "label": "Several updates"},
           "action": {"type": "bump_dependency", "title": "Update the dependencies of web", "steps": []},
           "flaws": 583, "critical": 64,
           "counts": {"exploited": 113, "likely": 102, "critical": 64, "high": 249, "medium": 200, "low": 70, "unknown": 0},
           "plan": [{"folder": "/tmp/example/web", "relative": "", "tool": "npm", "lock_file": "package-lock.json",
                     "steps": [{"kind": "update", "title": "Update", "commands": ["npm update"],
                                "packages": [\(packages.joined(separator: ","))]}]}]}
        ]}
        """
    let output = try decodeScanOutput(Data(json.utf8))
    let details = cardDetails(output.things[0])
    #expect(details.chips.count == 5)
    #expect(details.lines.count == 3)
    let card = NextUpCard(thing: output.things[0], label: "Do this first", open: {}, ignore: {}, checkAgain: {})
    expectPopoverSized(try render(card.background(Theme.surface), name: "card-details-repo" + suffix, scheme: scheme), minHeight: 140)
    // The block and the old steps get the inner width of the card: the
    // popover less the padding of the card on both sides.
    let inner = popoverWidth - 2 * (8 + 14)
    let block = try render(
        CardDetailsBlock(details: details).frame(width: inner).background(Theme.cardFill),
        name: "card-details-block" + suffix, scheme: scheme)
    let oldSteps = try render(
        VStack(alignment: .leading, spacing: 6) {
            ForEach(1...4, id: \.self) { Text("\($0). Step").font(Theme.text(.body)) }
            Text("…").font(Theme.text(.body))
        }
        .frame(width: inner, alignment: .leading),
        name: "card-details-old-steps" + suffix, scheme: scheme)
    #expect(block.height <= oldSteps.height, "the details block is taller than the old steps")
}

// The cards of a runtime with an update in another major and of the
// Homebrew group (R749): the chips, then the other update as a fix line,
// because the title already says the main one. Each in both appearances.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theCardDrawsTheOtherFixesOfAThing(scheme: ColorScheme) throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    for id in ["runtime|nvm|node|16", "homebrew"] {
        let thing = try #require(output.things.first { $0.id == id })
        #expect(cardDetails(thing).lines.contains { if case .fix = $0 { true } else { false } }, "\(id)")
        let card = NextUpCard(thing: thing, label: "High", open: {}, ignore: {}, checkAgain: {})
        let name = "card-fixes-" + (id == "homebrew" ? "homebrew" : "node") + (scheme == .light ? "-light" : "")
        expectPopoverSized(try render(card.background(Theme.surface), name: name, scheme: scheme), minHeight: 140)
    }
}

// The row of the card: "Details" in the accent, the two icon buttons, and at
// the right edge "Open app" for an app (R736) or "Copy prompt" for the
// Docker group, which has no Ignore. The app of the output is not on the Mac
// that runs the test, so the test gives the file check.
@MainActor
@Test func theCardDrawsItsButtonRow() throws {
    let output = try checkOutput()
    let card = NextUpCard(
        thing: output.things[0], label: "Do this first", open: {}, ignore: {}, checkAgain: {}, exists: { _ in true })
    expectPopoverSized(try render(card.background(Theme.surface), name: "card-buttons"), minHeight: 140)
    let docker = try dockerOutput()
    let (presenter, _) = dockerPresenter(docker)
    let group = try #require(presenter.dockerGroup("docker"))
    let groupCard = NextUpCard(
        thing: try #require(presenter.thing("docker")), label: "Do this first", open: {}, ignore: {},
        group: group, checkAgain: {})
    expectPopoverSized(try render(groupCard.background(Theme.surface), name: "card-buttons-docker"), minHeight: 140)
}

// The card of a repo with Claude Desktop installed (R750): "Open in Claude"
// with its arrow at the right end, neutral, so "Details" stays the one main
// button, and the row fits the card with Ignore and Check again. In both
// appearances. The window render draws the Menu of the arrow, which an
// ImageRenderer may not.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theCardOfARepoOpensClaude(scheme: ColorScheme) async throws {
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    let thing = try #require(output.things.first { $0.id == "repo|/tmp/flare-fixture/code-npm/app" })
    let claude = EditorApp(
        id: SystemClaudeDesktop.bundleID, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))
    let card = NextUpCard(
        thing: thing, label: "Do this first", open: {}, ignore: {}, checkAgain: {}, claude: claude)
    let name = "card-open-in-claude" + (scheme == .light ? "-light" : "")
    expectPopoverSized(
        try await renderInWindow(card.background(Theme.surface), name: name, scheme: scheme), minHeight: 140)
}

// The name wins its room over a long label that the app does not know: the
// name of a row with an unknown, long reason and effort is drawn as the same
// name in a row with short words (R691). Only the label may be cut.
@MainActor
@Test func aLongUnknownLabelIsCutBeforeTheNameIs() throws {
    let short = try mainOutput([
        MainThing(id: "app|1", name: "Example Runtime", reason: ("exploited", "Exploited"), effort: ("pull", "Pull"), title: "Update")
    ])
    let long = try mainOutput([
        MainThing(
            id: "app|1", name: "Example Runtime",
            reason: ("brand_new", "A reason that the engine words at great length"),
            effort: ("brand_new", "An effort that the engine words at great length"), title: "Update")
    ])
    func row(_ output: ScanOutput, _ name: String) throws -> CGImage {
        try render(
            ThingRowView(thing: output.things[0], group: nil, select: {}).background(Theme.surface), name: name)
    }
    let a = try row(short, "row-name-short-labels")
    let b = try row(long, "row-name-long-labels")
    // The name sits in the first 125 points; the labels start after it.
    let box = CGRect(x: 0, y: 0, width: 250, height: a.height)
    let nameA = try #require(a.cropping(to: box))
    let nameB = try #require(b.cropping(to: box))
    #expect(try differentPixels(nameA, nameB) == 0)
}

/// lavenderPixels counts the pixels of the dark accent fill (and of its
/// words), to tell how many main buttons a picture holds.
private func lavenderPixels(_ image: CGImage) -> Int {
    let rep = NSBitmapImageRep(cgImage: image)
    var count = 0
    for row in 0..<rep.pixelsHigh {
        for column in 0..<rep.pixelsWide {
            guard let c = rep.colorAt(x: column, y: row) else { continue }
            if abs(c.redComponent - 0.769) < 0.05, abs(c.greenComponent - 0.710) < 0.05,
                abs(c.blueComponent - 0.992) < 0.05
            {
                count += 1
            }
        }
    }
    return count
}

// A card that a check ended shows "Next" and no other main button
// (mockup 1.4): the part of the picture that "Next" adds is the size of one
// "Next" button, not of two buttons.
@MainActor
@Test func aFixedCardShowsOnlyNextAsItsButton() throws {
    let output = try checkOutput()
    let state = CheckState.done(.fixed, name: "Example Notes", imagesLeft: nil)
    func card(next: (() -> Void)?) -> some View {
        NextUpCard(
            thing: output.things[0], label: "Do this first", open: {}, ignore: {}, check: state,
            checkAgain: {}, nextThing: next)
            .background(Theme.surface)
    }
    let without = lavenderPixels(try render(card(next: nil), name: "check-fixed-no-next"))
    let with = lavenderPixels(try render(card(next: {}), name: "check-fixed-next"))
    let next = lavenderPixels(try render(NextThingButton(action: {}).padding(8).background(Theme.surface), name: "next-button"))
    #expect(next > 0)
    #expect(without < next / 2, "a card with no Next holds a main button")
    #expect(with - without < next * 13 / 10)
}

// Each result of a check on the card, as spec 4 words it.
@MainActor
@Test func theCardDrawsEachCheckResult() throws {
    let output = try checkOutput(flaws: 7)
    let notes = output.things[0]
    func card(_ state: CheckState, name: String, thing: Thing = notes, group: ShownDockerGroup? = nil) throws {
        let view = NextUpCard(
            thing: thing, label: "Do this first", open: {}, ignore: {}, group: group, check: state,
            checkAgain: {}, nextThing: {})
        expectPopoverSized(try render(view.background(Theme.surface), name: name), minHeight: 140)
    }
    try card(.checking(name: "Example Notes"), name: "check-checking")
    try card(.done(.fixed, name: "Example Notes", imagesLeft: nil), name: "check-fixed")
    try card(
        .done(.partly(fixed: 2, of: 9, still: notes.flawList.map(\.id)), name: "Example Notes", imagesLeft: nil),
        name: "check-partly")
    try card(.done(.notFixed(count: 7), name: "Example Notes", imagesLeft: nil), name: "check-not-fixed")
    // A result of flaws in doubt, with no update, is the grey box and not
    // the red one: fewer red pixels than the same result with sure flaws.
    let doubtful = try checkOutput(flaws: 7, notSure: true).things[0]
    let sureNotFixed = try render(
        NextUpCard(
            thing: notes, label: "Do this first", open: {}, ignore: {}, check: .done(.notFixed(count: 7), name: "Example Notes", imagesLeft: nil),
            checkAgain: {}, nextThing: {}).background(Theme.surface), name: "check-not-fixed")
    let doubtNotFixed = try render(
        NextUpCard(
            thing: doubtful, label: "Do this first", open: {}, ignore: {},
            check: .done(.notFixed(count: 7), name: "Example Notes", imagesLeft: nil), checkAgain: {},
            nextThing: {}).background(Theme.surface), name: "check-doubt-not-fixed")
    expectPopoverSized(doubtNotFixed, minHeight: 140)
    #expect(redPixels(doubtNotFixed) < redPixels(sureNotFixed))
    try card(.done(.couldNotCheck(.dockerOff), name: "Example Notes", imagesLeft: nil), name: "check-could-not")
    try card(.done(.leftList, name: "Example Notes", imagesLeft: nil), name: "check-left")
    try updatedCards()
    let (presenter, _) = dockerPresenter(try dockerOutput())
    let group = try #require(presenter.dockerGroup("docker"))
    try card(
        .done(.fixed, name: group.main.name, imagesLeft: 4), name: "check-group-fixed",
        thing: try #require(presenter.thing("docker")), group: group)
}

// A thing that was updated and still has flaws says so on its card with no
// press, and in a result that is partly or not fixed (spec 4, the update box).
@MainActor
private func updatedCards() throws {
    let plain = try checkOutput(flaws: 3).things[0]
    let output = try checkOutput(flaws: 3, updated: true)
    let thing = output.things[0]
    let now = output.generated
    func card(_ thing: Thing, _ state: CheckState?, _ name: String) throws -> CGImage {
        let view = NextUpCard(
            thing: thing, label: "Do this first", open: {}, ignore: {}, check: state, checkAgain: {},
            nextThing: {}, now: now)
        return try render(view.background(Theme.surface), name: name)
    }
    let without = try card(plain, nil, "card-not-updated")
    let with = try card(thing, nil, "card-updated")
    expectPopoverSized(with, minHeight: 140)
    #expect(with.height > without.height)
    let ids = thing.flawList.map(\.id)
    let partly = try card(thing, .done(.partly(fixed: 1, of: 4, still: ids), name: "Example Notes", imagesLeft: nil), "check-updated-partly")
    expectPopoverSized(partly, minHeight: 140)
    let notFixed = try card(thing, .done(.notFixed(count: 3), name: "Example Notes", imagesLeft: nil), "check-updated-not-fixed")
    expectPopoverSized(notFixed, minHeight: 140)

    // A flaw in doubt (the owner's Cursor case) says "may still be open" and
    // takes the muted color, not the red of a sure flaw. Same words length
    // class and rows, so the two cards have one size and differ by color.
    let doubt = try checkOutput(flaws: 3, updated: true, notSure: true).things[0]
    let muted = try card(doubt, nil, "card-updated-not-sure")
    expectPopoverSized(muted, minHeight: 140)
    #expect(redPixels(muted) < redPixels(with))
}

/// redPixels counts the pixels that are clearly red: the urgent color of a
/// box that is sure. Used to tell the sure box from the muted one.
private func redPixels(_ image: CGImage) -> Int {
    let rep = NSBitmapImageRep(cgImage: image)
    var count = 0
    for y in 0..<rep.pixelsHigh {
        for x in 0..<rep.pixelsWide {
            guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { continue }
            if c.redComponent > c.greenComponent + 0.2 && c.redComponent > c.blueComponent + 0.2 { count += 1 }
        }
    }
    return count
}

// The detail view has the check button at the right end of the row of the
// open button, with the result under it; a fixed thing shows its result in
// place of the sentence that the last scan no longer has it.
@MainActor
@Test func theDetailViewDrawsItsCheckButtonAndResult() async throws {
    let output = try checkOutput(flaws: 4)
    let thing = output.things[0]
    let image = try await renderInWindow(
        DetailView(
            thing: thing, sentence: { output.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            checkAgain: {}, check: .done(.partly(fixed: 1, of: 5, still: thing.flawList.map(\.id)), name: "Example Notes", imagesLeft: nil)),
        name: "detail-check-partly")
    expectPopoverSized(image, minHeight: 300)
    // The check made a done row, so the new output no longer lists the thing
    // and the gone view says "Fixed" for the state of its ID.
    let after = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:10:00Z", "things": [], "done": [
          {"id": "\(thing.id)", "name": "Example Notes", "place": "mac", "kind": "app", "when": "today",
           "done_at": "2026-11-16T09:09:00Z"}]}
        """.utf8))
    let presenter = Presenter()
    let now = after.generated.addingTimeInterval(60)
    presenter.apply(.output(after), now: now)
    let checks = CheckController(checker: ResultChecker(.output(after)))
    await checks.check(thing, shownAt: output.generated, tab: nil, group: nil, after: { nil })
    let gone = try await renderInWindow(
        PopoverView(
            presenter: presenter, router: PopoverRouter(stack: [.detail(thing.id)]), now: now, scanNow: {},
            checks: checks),
        name: "detail-check-gone")
    expectPopoverSized(gone, minHeight: 80)
}

/// ResultChecker answers every check with one result at once.
private final class ResultChecker: CheckRequesting, Sendable {
    let result: ScanResult
    init(_ result: ScanResult) { self.result = result }
    func check(_ area: ScanArea) async -> ScanResult { result }
}

// A check from the Docker group card is held like any card check: the card
// keeps the entry that was checked, with its result and the entries left,
// and after "Next" the group card shows again with its own steps and
// no result.
@MainActor
@Test func theGroupCardKeepsItsCheckedEntryUntilNextThing() async throws {
    let (presenter, now) = dockerPresenter(try dockerOutput())
    let group = try #require(presenter.dockerGroup("docker"))
    let entry = group.main
    let done = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:10:00Z", "things": [], "done": [
          {"id": "\(entry.id)", "name": "\(entry.name)", "place": "mac", "kind": "docker_entry", "when": "today",
           "done_at": "2026-11-16T09:09:00Z"}]}
        """.utf8))
    let checks = CheckController(checker: ResultChecker(.output(done)))
    let shownAt = try #require(presenter.output).generated
    await checks.check(
        try #require(presenter.thing("docker")), shownAt: shownAt, tab: .urgent, group: group,
        after: { presenter.dockerGroup("docker") })
    let held = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, checks: checks),
        name: "docker-check-held")
    expectPopoverSized(held, minHeight: 200)
    checks.dismissHeld()
    let released = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, checks: checks),
        name: "docker-check-released")
    expectPopoverSized(released, minHeight: 200)
}

// A fix that empties the Urgent tab moves the shown tab to High, and a fix
// that empties the list makes the view all clear. The held card stays with
// "Fixed", "Next" and "1 of 1 fixed" under the Urgent tab, and above
// the all clear view (R674).
@MainActor
@Test func theHeldCardStaysWhenTheFixEmptiesItsTabOrTheList() async throws {
    let output = try checkOutput()
    let thing = output.things[0]
    let presenter = Presenter()
    presenter.apply(.output(output), now: output.generated)
    let later = """
        {"id": "app|/Applications/Example Mail.app", "place": "mac", "kind": "app", "name": "Example Mail",
         "location": "/Applications/Example Mail.app", "when": "this_week",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update, a few min"},
         "action": {"type": "update_app", "title": "Update Example Mail", "steps": []}, "flaws": 1, "critical": 1}
        """
    func after(_ things: [String]) throws -> ScanOutput {
        try decodeScanOutput(Data(
            """
            {"schema": 4, "generated": "2026-11-16T09:10:00Z", "things": [\(things.joined(separator: ","))],
             "progress": {"mac": {"done": 1, "left": 0}},
             "done": [{"id": "\(thing.id)", "name": "Example Notes", "place": "mac", "kind": "app", "when": "today",
                       "done_at": "2026-11-16T09:09:00Z"}]}
            """.utf8))
    }
    let now = output.generated.addingTimeInterval(600)
    /// heldView renders the popover after a check pressed in `tab` whose
    /// result is `result`.
    func heldView(_ result: ScanOutput, tab: UrgencyTab, name: String) async throws -> (CGImage, CheckController) {
        let checks = CheckController(checker: ResultChecker(.output(result)))
        await checks.check(thing, shownAt: output.generated, tab: tab, group: nil, after: { nil })
        presenter.apply(.output(result), now: now)
        let image = try await renderInWindow(
            PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, checks: checks),
            name: name)
        return (image, checks)
    }
    // The tab of the press names the card and shows the progress line,
    // which only the Urgent tab has, though the result moved the shown tab
    // to High; the same held card pressed in High has no progress line.
    let emptied = try after([later])
    let (urgent, _) = try await heldView(emptied, tab: .urgent, name: "check-held-tab-emptied")
    let (high, _) = try await heldView(emptied, tab: .high, name: "check-held-tab-emptied-high")
    #expect(urgent.height > high.height)
    // The held card is drawn on top of the all clear view.
    let (allClear, checks) = try await heldView(try after([]), tab: .urgent, name: "check-held-all-clear")
    checks.dismissHeld()
    let released = try await renderInWindow(
        PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, checks: checks),
        name: "check-held-all-clear-released")
    #expect(allClear.height > released.height)
}

// The pictures of the homepage (feed-less site design, spec 4). They are
// drawn with the test data of this file, never with the owner's scan, and
// written to site/images/ of the repo, which `make site-images` commits to
// the working tree. The test is off in a normal run, so `swift test` never
// writes into the repo.
private let siteImagesEnabled = ProcessInfo.processInfo.environment["FLARE_WRITE_SITE_IMAGES"] == "1"

/// writeSiteImage writes a picture as PNG to site/images/<name>.png of the
/// repo that holds this file.
private func writeSiteImage(_ image: CGImage, name: String, filePath: String = #filePath) throws {
    var root = URL(filePath: filePath)
    for _ in 0..<4 { root.deleteLastPathComponent() }
    let folder = root.appending(path: "site/images", directoryHint: .isDirectory)
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    let rep = NSBitmapImageRep(cgImage: image)
    let png = try #require(rep.representation(using: .png, properties: [:]))
    try png.write(to: folder.appending(path: "\(name).png"))
    print("site image: \(name).png \(image.width)x\(image.height)")
}

@MainActor
@Test(.enabled(if: siteImagesEnabled))
func writeTheSiteImages() async throws {
    // The popover on its first card, and stepped to the second one.
    let output = try mainOutput(siteUrgentThings(), progress: #"{"mac": {"done": 3, "left": 9}}"#)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    // The apps of the pictures are not on the Mac that draws them, and their
    // cards show the open button (R736).
    var popoverView = PopoverView(presenter: presenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: nil)
    popoverView.exists = { _ in true }
    let popover = try render(popoverView, name: "site-popover")
    try writeSiteImage(popover, name: "popover")
    // The High tab, with its own card and list.
    let highThings = [
        MainThing(id: "app|notes", when: "this_week", name: "Example Notes", title: "Update Example Notes to 2.0"),
        MainThing(id: "app|mail", when: "this_week", name: "Example Mail", title: "Update Example Mail to 9.1"),
        MainThing(
            id: "runtime|python", when: "this_week", kind: "runtime", name: "python 3.9",
            reason: ("out_of_support", "Out of support"), title: "Update python to 3.14.2"),
        MainThing(
            id: "homebrew", when: "this_week", kind: "homebrew", name: "Homebrew",
            reason: ("security_fix", "Security fix"), effort: ("one_command", "One command"),
            title: "Upgrade Homebrew packages", command: "brew upgrade"),
    ]
    let highOutput = try mainOutput(Array(siteUrgentThings().prefix(2)) + highThings)
    let highPresenter = Presenter()
    highPresenter.apply(.output(highOutput), now: now)
    highPresenter.chooseTab(.high)
    #expect(highPresenter.shownTab == .high)
    var urgentView = PopoverView(presenter: highPresenter, router: PopoverRouter(), now: now, scanNow: {}, ignore: nil)
    urgentView.exists = { _ in true }
    let urgent = try render(urgentView, name: "site-urgent")
    try writeSiteImage(urgent, name: "urgent")

    // The fix plan of a repo, with its second step open (R698), so the page
    // shows the cooldown command of that step (R728).
    let plan = try planOutput(folders: 2, current: true)
    var planSteps = PlanStepFolds(folders: plan.things[0].plan)
    planSteps.open(folder: 0, step: 1)
    let planImage = try await renderInWindow(
        DetailView(
            thing: plan.things[0], sentence: { plan.texts[$0] }, back: {}, showFlaws: {}, exists: { _ in true },
            foldsOpen: true, planSteps: planSteps, heightCap: uncapped),
        name: "site-plan")
    // The plan of a big repo is tall; the crop keeps its top, which holds
    // the open step 2 with its whole cooldown command (R728). A change of
    // the fixture or of the folds moves it: look at plan.png after
    // `make site-images`.
    let planTop = try #require(
        planImage.cropping(to: CGRect(x: 0, y: 0, width: planImage.width, height: min(planImage.height, 1944))))
    try writeSiteImage(planTop, name: "plan")

    // The result of "Check again" after a fix.
    let checkThings = try checkOutput(flaws: 7)
    let card = NextUpCard(
        thing: checkThings.things[0], label: "Do this first", open: {}, ignore: {},
        check: .done(.fixed, name: "Example Notes", imagesLeft: nil), checkAgain: {}, nextThing: {})
    let check = try render(card.background(Theme.surface), name: "site-check")
    // The page gives each picture its own round corners and shadow, so the
    // card's own line and the margin of the popover around it showed as a
    // second, uneven frame (owner, 2026-11-18). The crop keeps the inside
    // of the line: the margin is 8 points at the sides, 2 at the top and 4
    // at the bottom (NextUpCard), the line is 1 point, and the render has 2
    // pixels to a point. The page's corners (14 px) are rounder than the
    // card's (10 pt), so they hide the corners of the line.
    let inset = (side: 9 * 2, top: 3 * 2, bottom: 5 * 2)
    let checkInside = try #require(
        check.cropping(
            to: CGRect(
                x: inset.side, y: inset.top, width: check.width - 2 * inset.side,
                height: check.height - inset.top - inset.bottom)))
    try writeSiteImage(checkInside, name: "check")

    // The Agent tab with access on.
    let runner = FakeSettingsRunner(stored: [])
    runner.access = true
    runner.accessSince = fakeEnableTime
    // The setup of one agent, so that the picture holds whole elements and no cut text.
    runner.setup = .success(try agentSetupFixture())
    let model = AgentModel(
        runner: runner, confirmer: FakeConfirmer(true),
        engine: URL(filePath: "/Applications/Flare.app/Contents/MacOS/flare-engine"),
        claudeDesktop: FakeClaudeDesktop(file: URL(filePath: "/x/Flare.mcpb"), app: URL(filePath: "/x/Claude.app")))
    await model.load()
    model.choice = .claudeCode
    let hosting = NSHostingView(rootView: AgentTab(model: model).environment(\.colorScheme, .dark))
    hosting.frame.size = hosting.fittingSize
    hosting.layoutSubtreeIfNeeded()
    let rep = try #require(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
    hosting.cacheDisplay(in: hosting.bounds, to: rep)
    let agent = try #require(rep.cgImage)
    // The window is taller than its content; the crop sits below the last line.
    let agentTop = try #require(agent.cropping(to: CGRect(x: 0, y: 0, width: agent.width, height: min(agent.height, 680))))
    try writeSiteImage(agentTop, name: "agent")
}

// The three gone views of R734: an item that a scan dropped while its detail
// was open. A done row after the shown output gives "Fixed" with the count,
// the time and "Next" to the next Urgent item; an ignored item gives "Show
// again"; an item with neither gives no "fixed" and "Check again".
@MainActor
@Test func theGoneViewsRender() async throws {
    let before = try checkOutput(flaws: 3)
    let thing = before.things[0]
    let other = """
        {"id": "app|/Applications/Example Maps.app", "place": "mac", "kind": "app", "name": "Example Maps",
         "location": "/Applications/Example Maps.app", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update, a few min"},
         "action": {"type": "update_app", "title": "Update Example Maps to 3.1"}, "flaws": 1, "critical": 1}
        """
    let cases: [(name: String, after: String)] = [
        ("detail-gone-fixed", """
            "things": [\(other)], "done": [
              {"id": "\(thing.id)", "name": "Example Notes", "place": "mac", "kind": "app", "when": "today",
               "done_at": "2026-11-16T09:09:00Z", "finding_count": 4}]
            """),
        ("detail-gone-ignored", """
            "things": [\(other)], "ignored": [
              {"id": "\(thing.id)", "place": "mac", "kind": "app", "name": "Example Notes",
               "location": "/Applications/Example Notes.app", "when": "today",
               "ignored_at": "2026-11-16T09:05:00Z", "by_agent": true}]
            """),
        ("detail-gone-no-proof", #""things": [\#(other)]"#),
    ]
    for (name, body) in cases {
        let after = try decodeScanOutput(Data(#"{"schema": 4, "generated": "2026-11-16T09:10:00Z", \#(body)}"#.utf8))
        let presenter = Presenter()
        let now = after.generated.addingTimeInterval(20 * 60)
        presenter.apply(.output(before), now: now)
        presenter.apply(.output(after), now: now)
        let ignore = IgnoreController(
            runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
            sleep: { _ in }, scanNow: {})
        let checks = CheckController(checker: ResultChecker(.output(after)))
        let image = try await renderInWindow(
            PopoverView(
                presenter: presenter, router: PopoverRouter(stack: [.detail(thing.id)]), now: now, scanNow: {},
                ignore: ignore, checks: checks),
            name: name)
        expectPopoverSized(image, minHeight: 110)
    }
}
