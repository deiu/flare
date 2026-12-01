import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The list column of the two-part panel (plan of the two-part panel, Task 2):
// the group headings in their tones, the Docker row, the "Not sure" group, a
// long list, a held fixed row, the progress line, an empty tab, the Ignored
// list and the no-code row, drawn in both schemes at 780 by 580 points, to
// compare with the prototype's shots/dark.png, dark-ignored.png and
// dark-fixed.png. The names are generic, because the PNG files go into Git
// (inventory-stays-on-the-mac).

/// listThing is one thing of the engine output, with the reason and the
/// effort that a row of the list shows.
private func listThing(
    _ id: String, kind: String = "app", name: String, when: String = "today",
    reason: (String, String) = ("exploited", "Used in real attacks"),
    effort: (String, String) = ("update", "Update, a few min"), notSure: Bool = false
) -> [String: Any] {
    ["id": id, "place": kind == "repo" ? "code" : "mac", "kind": kind, "name": name,
     "location": kind == "app" ? "/Applications/\(name).app" : "/Users/example/dev/\(name)", "when": when,
     "reason": ["code": reason.0, "label": reason.1], "not_sure": notSure,
     "effort": ["code": effort.0, "label": effort.1],
     "action": ["type": "update_app", "title": "Update \(name)", "steps": [String]()], "flaws": 1, "critical": 1,
     "finding_keys": ["key|\(id)"]]
}

/// listOutput makes an output of `things`, with the other top keys of
/// `extra` (progress, done, ignored).
private func listOutput(_ things: [[String: Any]], extra: [String: Any] = [:]) throws -> ScanOutput {
    var body: [String: Any] = ["schema": 4, "generated": "2026-11-28T09:39:00Z", "things": things]
    body.merge(extra) { _, new in new }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// dockerGroupThing is the Docker group of the app's fixture, so the row is
/// signed by its main entry and shows the effort of that entry (R571).
private func dockerGroupThing() throws -> [String: Any] {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let body = try #require(try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    let things = try #require(body["things"] as? [[String: Any]])
    return try #require(things.first { $0["kind"] as? String == "docker" })
}

/// groupThings is an Urgent tab with a heading in each tone: two threats in
/// red (with the Docker group), a calm one, two apricot ones, the "Not sure"
/// group and a reason that this app does not know.
private func groupThings() throws -> [[String: Any]] {
    [
        listThing("macos", kind: "macos", name: "macOS", effort: ("restart", "Restart, about 20 min")),
        try dockerGroupThing(),
        listThing(
            "repo|web", kind: "repo", name: "web", reason: ("malicious", "Malicious package"),
            effort: ("code_change", "Code change")),
        listThing(
            "runtime|node", kind: "runtime", name: "node 26", reason: ("reachable", "Reachable from the internet"),
            effort: ("one_command", "One command")),
        listThing("app|notes", name: "Example Notes", reason: ("critical", "Critical flaw")),
        listThing(
            "repo|tools", kind: "repo", name: "tools", reason: ("critical_dev", "Critical flaw in a dev dependency"),
            effort: ("code_change", "Code change")),
        listThing("app|player", name: "Example Player", notSure: true),
        listThing("app|fonts", name: "Example Fonts", reason: ("brand_new", "A reason of a newer engine")),
        listThing("app|mail", name: "Example Mail", when: "this_week", reason: ("security_fix", "Security fix")),
    ]
}

/// panel draws the panel of `presenter` with the file check of a render
/// test, because the apps of the output are not on the Mac that draws it.
@MainActor
private func panel(
    _ presenter: Presenter, model: PanelModel = PanelModel(), now: Date, ignore: IgnoreController? = nil,
    checks: CheckController? = nil, noCodeFolders: Bool = false
) -> PanelView {
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, ignore: ignore, checks: checks,
        noCodeFolders: noCodeFolders)
    view.exists = { _ in true }
    return view
}

/// shown makes a presenter that shows `output` two minutes after it.
@MainActor
private func shown(_ output: ScanOutput) -> (Presenter, Date) {
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    return (presenter, now)
}

// Every heading tone, the Docker row and the "Not sure" group: red for the
// threats, apricot for the critical flaws, calm for the rest (O7, B6).
@MainActor
@Test func theGroupsOfTheListRender() async throws {
    let (presenter, now) = shown(try listOutput(try groupThings()))
    let model = PanelModel()
    try await renderPanel(panel(presenter, model: model, now: now), name: "list-groups")
    let titles = presenter.panelGroups(of: .urgent, held: nil, presses: [:]).map(\.title)
    #expect(titles.contains("Not sure") && titles.contains("A reason of a newer engine"))
    #expect(model.selected[.urgent] == "macos")
}

// Forty Low rows scroll inside the fixed height of the panel (R803).
@MainActor
@Test func aLongListScrollsInsideThePanel() async throws {
    let efforts = [("update", "Update, a few min"), ("relaunch", "Relaunch"), ("one_command", "One command")]
    let things = (1...40).map { n in
        listThing(
            "app|\(n)", name: "Example Tool \(n)", when: "later", reason: ("security_fix", "Security fix"),
            effort: efforts[n % efforts.count])
    }
    let (presenter, now) = shown(try listOutput(things))
    try await renderPanel(panel(presenter, now: now), name: "list-long")
    #expect(presenter.shownTab == .low)
}

// A check that fixes the third row keeps that row at its place, quiet, with
// "Fixed" at its end, and marked as the selection, until the result goes
// (M16, R800); the progress line counts the fix. The check runs as in the
// app: the panel shows, and the scheduler applies the result before the check
// ends, so the row leaves the list first and comes back with the held result.
// When the result goes, the row at its place is selected.
@MainActor
@Test func aHeldFixedRowStaysAtItsPlace() async throws {
    let before = [
        listThing("macos", kind: "macos", name: "macOS", effort: ("restart", "Restart, about 20 min")),
        listThing("app|browser", name: "Example Browser", effort: ("relaunch", "Relaunch")),
        listThing("app|editor", name: "Example Editor"),
        listThing(
            "repo|web", kind: "repo", name: "web", reason: ("malicious", "Malicious package"),
            effort: ("code_change", "Code change")),
        listThing("app|notes", name: "Example Notes", reason: ("critical", "Critical flaw")),
    ]
    let output = try listOutput(before)
    let (presenter, now) = shown(output)
    let after = try listOutput(
        before.filter { $0["id"] as? String != "app|editor" },
        extra: [
            "generated": "2026-11-28T09:45:00Z", "progress": ["mac": ["done": 1, "left": 3]],
            "done": [["id": "app|editor", "name": "Example Editor", "place": "mac", "kind": "app", "when": "today",
                      "done_at": "2026-11-28T09:44:00Z"]],
        ])
    let model = PanelModel()
    // The panel draws between the apply and the end of the check, as in the
    // app, so its settle sees the rows without the fixed thing first.
    let hosted = HostBox()
    let checks = CheckController(checker: PanelResultChecker(.output(after)) {
        presenter.apply(.output(after), now: now.addingTimeInterval(360))
        await hosted.panel?.turns()
    })
    let host = await HostedPanel(panel(presenter, model: model, now: now, checks: checks))
    hosted.panel = host
    // The person selects the editor and presses "Check again" in its pane,
    // as Task 4 wires it.
    model.select("app|editor", in: .urgent)
    let editor = try #require(presenter.thing("app|editor"))
    await pressCheckAgain(
        panelCheckTarget(thing: editor, row: "app|editor", tab: .urgent, group: nil, output: output),
        model: model, checks: checks, presenter: presenter)
    #expect(model.presses["app|editor"]?.index == 2)
    await host.turns()
    #expect(checks.held?.outcome == .fixed)
    let rows = presenter.panelRows(held: checks.held, presses: model.presses)[.urgent] ?? []
    #expect(rows == ["macos", "app|browser", "app|editor", "repo|web", "app|notes"])
    let selection = panelSelection(
        tab: .urgent, selected: model.selected[.urgent], held: checks.held, state: presenter.screen.state, rows: rows)
    #expect(selection == "app|editor")
    try await renderPanel(panel(presenter, model: model, now: now, checks: checks), name: "list-held")
    // "Next" ends the held result: the row at its place is selected, with
    // no gone result.
    pressHeldNext(model: model, checks: checks, presenter: presenter)
    await host.turns()
    #expect(model.selected[.urgent] == "repo|web")
    #expect(model.gone[.urgent] == nil)
}

// The progress line shows under the tabs with news: a fix and an ignore of
// today (R548, R694).
@MainActor
@Test func theProgressLineRenders() async throws {
    let output = try listOutput(
        try groupThings(),
        extra: [
            "progress": ["mac": ["done": 2, "left": 7], "code": ["done": 1, "left": 2]],
            "ignored": [["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old", "location": "",
                         "when": "today", "ignored_at": "2026-11-28T08:00:00Z", "by_agent": false]],
        ])
    let (presenter, now) = shown(output)
    try await renderPanel(panel(presenter, now: now), name: "list-progress")
    let progress = try #require(presenter.progress)
    #expect(showsProgress(progress) && progress.ignoredToday == 1)
}

// An empty Urgent tab: the list says the tab's calm title, and the pane shows
// the same block with the way to the High tab and to the Ignored list (Part
// B row 40, M21).
@MainActor
@Test func anEmptyTabRenders() async throws {
    let output = try listOutput(
        [
            listThing("app|mail", name: "Example Mail", when: "this_week", reason: ("security_fix", "Security fix")),
            listThing("app|maps", name: "Example Maps", when: "this_week", reason: ("security_fix", "Security fix")),
            listThing("app|fonts", name: "Example Fonts", when: "later", reason: ("security_fix", "Security fix")),
        ],
        extra: [
            "ignored": [
                ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old", "location": "",
                 "when": "today", "ignored_at": "2026-11-26T08:00:00Z", "by_agent": false],
                ["id": "app|kit", "place": "mac", "kind": "app", "name": "Example Kit", "location": "",
                 "when": "today", "ignored_at": "2026-11-27T08:00:00Z", "by_agent": true],
            ]
        ])
    let (presenter, now) = shown(output)
    presenter.chooseTab(.urgent)
    try await renderPanel(panel(presenter, now: now), name: "list-empty-tab")
    #expect(emptyTabLink(from: .urgent, tabs: presenter.screen.tabs) == .high)
}

// The Ignored list in the column: the back row, a row that the agent
// ignored, a row of another tab, and a pending row that no scan has applied
// yet, each with "Show again" (Part B row 26).
@MainActor
@Test func theIgnoredListRenders() async throws {
    let output = try listOutput(
        try groupThings(),
        extra: [
            "ignored": [
                ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Player Classic", "location": "",
                 "when": "this_week", "ignored_at": "2026-11-25T08:00:00Z", "by_agent": false],
                ["id": "app|kit", "place": "mac", "kind": "app", "name": "Example Fonts Kit", "location": "",
                 "when": "today", "ignored_at": "2026-11-26T08:00:00Z", "by_agent": true],
            ]
        ])
    let (presenter, now) = shown(output)
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { _ in }, scanNow: {})
    await ignore.ignore(try #require(presenter.thing("app|notes")))
    presenter.setPending(ignore.entries)
    let model = PanelModel()
    model.showIgnored()
    try await renderPanel(panel(presenter, model: model, now: now, ignore: ignore), name: "list-ignored")
    let rows = ignoredRows(output: presenter.screen.ignored, pending: presenter.pendingIgnores)
    // Most urgent tab first (R549): the two Urgent rows, then the High one.
    #expect(rows.map(\.pending) == [false, true, false])
    #expect(model.mode == .ignored)
}

// The no-code row sits at the end of the list column, under the rows (B12).
@MainActor
@Test func theNoCodeRowRenders() async throws {
    let (presenter, now) = shown(try sliceOutput())
    try await renderPanel(panel(presenter, now: now, noCodeFolders: true), name: "list-no-code")
}

// A very long name is cut at its end, and the effort stays whole, also an
// effort of a newer engine that the app shows in the engine's words.
//
// The row has no column of a fixed width: the effort takes its own width
// (`fixedSize`) before the name (`layoutPriority`), so every word of
// `shortEffort` fits whatever the name (R691). So for each known effort the
// right end of a row whose name is far too long, as wide as the effort
// words, draws exactly as the right end of a row with a short name. A cut
// effort would end in "…" and draw other pixels there.
@MainActor
@Test func aLongNameIsCutAndTheEffortStaysWhole() async throws {
    let (presenter, now) = shown(
        try listOutput([
            listThing(
                "app|long", name: "Example Application With A Very Long Name That Cannot Fit In One Row",
                effort: ("brand_new", "Check the vendor")),
            listThing("app|short", name: "Example Notes"),
        ]))
    try await renderPanel(panel(presenter, now: now), name: "row-long")

    // The row has the width that the list column gives it: the column less
    // its edge line and the padding of 8 points at each side.
    let size = CGSize(width: Theme.listWidth - 17, height: 36)
    /// end draws the row of an app named `name` with the effort `words`
    /// and gives the pixels of its right end, which is `width` points wide
    /// and ends at the padding of the row.
    func end(name: String, words: String, width: CGFloat) async throws -> Data {
        let thing = try JSONDecoder().decode(
            Thing.self, from: JSONSerialization.data(withJSONObject: listThing("app|row", name: name)))
        let row = UpdateRow(thing: thing, end: .effort(words), selected: false, select: {})
        let hosted = await HostedPanel(row.background(Theme.ink0), size: size)
        let rect = CGRect(x: size.width - 8 - width, y: 0, width: width, height: size.height)
        return try #require(try await hosted.image(of: rect).tiffRepresentation)
    }
    let efforts = [
        "relaunch", "update", "restart", "one_command", "code_change", "rebuild", "no_fix", "app_store", "download",
        "check_update", "check_advisory", "pull", "remove", "move_tag", "wait_rebuild",
    ]
    for code in efforts {
        let label = try JSONDecoder().decode(CodedLabel.self, from: Data(#"{"code":"\#(code)","label":"x"}"#.utf8))
        let words = shortEffort(label)
        // The width of the words, plus 4 points, which stays inside the
        // gap of 10 points between the name and the effort, so the cut
        // name never reaches the strip.
        let measure = NSHostingView(rootView: Text(words).font(Theme.font(.caption)).fixedSize())
        let width = measure.fittingSize.width.rounded(.up) + 4
        let long = try await end(
            name: "Example Application With A Very Long Name That Cannot Fit In One Row", words: words, width: width)
        let short = try await end(name: "Example", words: words, width: width)
        #expect(long == short, "the effort \(words) is cut beside a long name")
    }
}

/// SquareIcons is a fixed icon source for the icon test: a plain square of
/// one color for every thing, so a draw with it differs from a draw of the
/// glyph tiles wherever a view reads the source.
private struct SquareIcons: IconSource {
    func icon(for thing: Thing) -> NSImage? {
        NSImage(size: NSSize(width: 64, height: 64), flipped: false) { rect in
            NSColor(red: 0.4, green: 0.75, blue: 0.85, alpha: 1).setFill()
            rect.fill()
            return true
        }
    }
}

// The rows of the list and the header of the pane draw the icon of the
// icon source (spec 5.1, R546): the app gives `WorkspaceIcons`, and the
// default has no icons, so a test draws glyph tiles. The two draws below
// differ only by the source, so the list column and the top band of the pane
// must each differ, or that part did not read the source.
@MainActor
@Test func theRowsAndThePaneHeaderDrawTheIconOfTheSource() async throws {
    let (presenter, now) = shown(
        try listOutput([listThing("app|notes", name: "Example Notes", reason: ("critical", "Critical flaw"))]))
    let glyphs = await HostedPanel(panel(presenter, now: now))
    let icons = await HostedPanel(panel(presenter, now: now).environment(\.iconSource, SquareIcons()))
    #expect(try await icons.pixels(.list) != glyphs.pixels(.list), "the row did not draw the icon of the source")
    #expect(
        try await icons.pixels(.paneTop) != glyphs.pixels(.paneTop),
        "the header of the pane did not draw the icon of the source")
}

// SwiftUI runs `onChange(initial: true)` again when the hosting view moves to
// another window (R828, point 9), and the content moves between the panel and
// the window of "Keep open in a window". A list that the person scrolled away
// from its selection must stay where the person left it, as the other scroll
// places do; only a new selection scrolls the list. The list of a tab and the
// results of the search each scroll to their selection.
@MainActor
@Test(arguments: ["the list of a tab", "the results of the search"])
func aMoveToAnotherWindowKeepsTheScrollOfTheList(list: String) async throws {
    let things = (1...40).map { n in
        listThing(
            "app|\(n)", name: "Example Tool \(n)", when: "later", reason: ("security_fix", "Security fix"))
    }
    let (presenter, now) = shown(try listOutput(things))
    let model = PanelModel()
    if list == "the results of the search" {
        model.openSearch()
        model.setQuery("Example Tool", pick: "app|1")
    }
    let hosted = await HostedPanel(panel(presenter, model: model, now: now))
    let atSelection = try await rows(of: hosted)
    let scroll = try #require(listScrollView(in: hosted.hosting))
    let clip = scroll.contentView
    let document = try #require(scroll.documentView)
    let bottom = document.isFlipped ? document.bounds.height - clip.bounds.height : 0
    clip.scroll(to: NSPoint(x: 0, y: bottom))
    scroll.reflectScrolledClipView(clip)
    let atBottom = try await rows(of: hosted)
    #expect(atBottom != atSelection, "the list did not scroll away from its selection")

    let other = NSWindow(
        contentRect: NSRect(origin: .zero, size: hosted.size), styleMask: [.borderless], backing: .buffered,
        defer: false)
    hosted.window.contentView = NSView()
    other.contentView = hosted.hosting
    await hosted.turns()
    #expect(try await rows(of: hosted) == atBottom, "the move scrolled the list back to its selection")
}

/// rows gives the pixels of the list column under the search field and the
/// tabs, where the rows scroll. The search field is left out: it takes the
/// focus again when the content moves to another window (its `onAppear`),
/// which draws its ring and selects its words, and that is no scroll.
@MainActor
private func rows(of hosted: HostedPanel) async throws -> Data {
    let top: CGFloat = 130
    let rect = CGRect(x: 0, y: top, width: Theme.listWidth, height: hosted.size.height - top)
    return try #require(try await hosted.image(of: rect).tiffRepresentation)
}

/// listScrollView gives the scroll view of the rows of the list column: the
/// tallest scroll view inside the list column.
@MainActor
private func listScrollView(in root: NSView) -> NSScrollView? {
    var found: [NSScrollView] = []
    var queue = [root]
    while let view = queue.popLast() {
        if let scroll = view as? NSScrollView { found.append(scroll) }
        queue.append(contentsOf: view.subviews)
    }
    return found.filter { root.convert($0.bounds, from: $0).maxX <= Theme.listWidth + 1 }
        .max { $0.bounds.height < $1.bounds.height }
}

// The list scrolls to its selection when the person cannot see it: at the
// first draw, at the first draw of the results of the search, and when the
// list of a tab comes back from the Ignored list, which makes it again. A
// move to another window is no such draw (`aMoveToAnotherWindowKeepsTheScrollOfTheList`).
@MainActor
@Test(arguments: ["the first draw of a tab", "the first draw of the results of the search", "the way back from the Ignored list"])
func theListScrollsToASelectionThatItDoesNotShow(when: String) async throws {
    let things = (1...40).map { n in
        listThing(
            "app|\(n)", name: "Example Tool \(n)", when: "later", reason: ("security_fix", "Security fix"))
    }
    let (presenter, now) = shown(try listOutput(things))
    let model = PanelModel()
    model.select("app|40", in: .low)
    if when == "the first draw of the results of the search" {
        model.openSearch()
        model.setQuery("Example Tool", pick: "app|40")
    }
    let hosted = await HostedPanel(panel(presenter, model: model, now: now))
    if when == "the way back from the Ignored list" {
        let scroll = try #require(listScrollView(in: hosted.hosting))
        scroll.contentView.scroll(to: NSPoint(x: 0, y: topOffset(of: scroll)))
        scroll.reflectScrolledClipView(scroll.contentView)
        #expect(scrolledFromTop(scroll) == 0, "the list did not scroll to its top")
        model.showIgnored()
        await hosted.turns()
        model.showUpdates()
        await hosted.turns()
    }
    let scroll = try #require(listScrollView(in: hosted.hosting))
    #expect(scrolledFromTop(scroll) > 0, "the list shows its top, not its selection")
}

/// topOffset gives the origin of the clip view that shows the top of the
/// document of `scroll`.
@MainActor
private func topOffset(of scroll: NSScrollView) -> CGFloat {
    guard let document = scroll.documentView, !document.isFlipped else { return 0 }
    return document.bounds.height - scroll.contentView.bounds.height
}

/// scrolledFromTop gives how far the list of `scroll` is scrolled down from
/// its top, in points.
@MainActor
private func scrolledFromTop(_ scroll: NSScrollView) -> CGFloat {
    let clip = scroll.contentView.bounds
    guard let document = scroll.documentView else { return 0 }
    return document.isFlipped ? clip.minY : document.bounds.height - clip.maxY
}

// The Low tab of real data (shape F): a "Not sure" group of 7 rows whose
// fix is to read the advisory, one of them with a long name, and a group of
// 15 repos with a security fix. The pane shows the first row.
@MainActor
@Test func aLowTabOfRealDataRenders() async throws {
    let names = [
        "Example Studio Code Editor", "Example Player", "Example Mail", "Example Fonts", "Example Notes",
        "Example Viewer", "Example Sync",
    ]
    let advisory = names.enumerated().map { n, name in
        var thing = listThing(
            "app|advisory\(n)", name: name, when: "later", reason: ("may_be_behind", "May be behind on security fixes"),
            effort: ("check_advisory", "Check the advisory"), notSure: true)
        thing["action"] = [
            "type": "check_advisory",
            "title": "Flare cannot tell which versions of \(name) have this flaw: check the advisory",
            "steps": [RealShape.advisoryStep],
        ]
        return thing
    }
    let efforts = [("code_change", "Code change"), ("one_command", "One command"), ("update", "Update, a few min")]
    let repos = (1...15).map { n in
        listThing(
            "repo|\(n)", kind: "repo", name: "example-repo-\(n)", when: "later",
            reason: ("security_fix", "Security fix"), effort: efforts[n % efforts.count])
    }
    let (presenter, now) = shown(try listOutput(advisory + repos))
    let model = PanelModel()
    try await renderPanel(panel(presenter, model: model, now: now), name: "real-low-list")
    // The picture is of the Low tab only when no other tab has updates.
    // The title of the pane of such a row is a rule of the tables
    // (`thePaneTitleIsShortAndNeverSaysTheNameTwice`), and its height is
    // measured in `thePaneOfAnAdvisoryAppRenders`.
    #expect(presenter.shownTab == .low)
}

// MARK: The fade at the edges, and the glow

/// fortyLowRows is a list of forty Low rows of one group: each row is 36
/// points high, under a heading of 28, so the center of row `n` (from 1) is
/// 46 + 36 (n - 1) points down the content, which ends with the last row.
/// The margins of the fades lie outside the content.
private func fortyLowRows() throws -> ScanOutput {
    try listOutput(lowThings())
}

/// rowCenter is the center of row `n` of `fortyLowRows`, in points down the
/// content of the list.
private func rowCenter(_ n: Int) -> CGFloat { 46 + 36 * CGFloat(n - 1) }

/// scrollFrame gives the frame of `scroll` in the points of the picture of
/// `hosted`, from its top left corner.
@MainActor
private func scrollFrame(_ scroll: NSScrollView, in hosted: HostedPanel) -> CGRect {
    let frame = hosted.hosting.convert(scroll.bounds, from: scroll)
    guard !hosted.hosting.isFlipped else { return frame }
    return CGRect(x: frame.minX, y: hosted.size.height - frame.maxY, width: frame.width, height: frame.height)
}

/// shownAt gives where the point `y` points down the content of the list
/// of `scroll` shows now, in points down its view. The top margin of the
/// fade lies above the content, so at rest the content starts that far
/// down the view.
@MainActor
private func shownAt(_ y: CGFloat, in scroll: NSScrollView) -> CGFloat {
    y - scrolledFromTop(scroll)
}

/// scrollList scrolls `scroll` so that the point `y` points down its
/// content shows at `at` points down its view, as a person's scroll does.
@MainActor
private func scrollList(_ scroll: NSScrollView, showing y: CGFloat, at: CGFloat) throws {
    let document = try #require(scroll.documentView)
    try #require(document.isFlipped, "the list is not drawn from its top")
    scroll.contentView.scroll(to: NSPoint(x: 0, y: y - at))
    scroll.reflectScrolledClipView(scroll.contentView)
}

// A list that continues past an edge fades out toward that edge
// (`scrollFade`). The effort words at the right end of each row are
// measured, away from the glow of the corner: a band of 1.5 points at an
// edge that cuts a row through its middle is close to the ground, while the
// same band through a row in the middle of the view is not. The margins of
// `scrollEdgeFade` keep the first row at rest and the last row at the end of
// the scroll clear of the fades, so the bands there hold no row and no
// picture can show either row faded; `aFadeGrowsWithTheContentPastItsEdge`
// measures a fade that is only partly in.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theListFadesAtAnEdgeThatCutsARow(scheme: ColorScheme) async throws {
    let (presenter, now) = shown(try fortyLowRows())
    let hosted = await HostedPanel(panel(presenter, now: now), scheme: scheme)
    let scroll = try #require(listScrollView(in: hosted.hosting))
    let frame = scrollFrame(scroll, in: hosted)
    let height = frame.height
    /// band gives the spread of the effort words in a band of 1.5 points
    /// whose middle is `y` points down the view of the list.
    func band(_ y: CGFloat) async throws -> Double {
        bandSpread(try await hosted.image(), CGRect(x: 200, y: frame.minY + y - 0.75, width: 96, height: 1.5))
    }

    // At rest the words of a row show, so a band close to the ground below
    // says that a fade took them.
    #expect(try await band(shownAt(rowCenter(5), in: scroll)) > 0.2, "the words of a row do not show")

    // Row 20 cut through its middle by the bottom edge.
    try scrollList(scroll, showing: rowCenter(20), at: height - 0.75)
    #expect(try await band(height - 0.75) < 0.08, "the bottom edge does not fade")
    #expect(try await band(shownAt(rowCenter(14), in: scroll)) > 0.2, "a row in the middle is washed out")

    // Row 8 cut through its middle by the top edge. The picture shows both
    // fades, because the list continues past both edges.
    try scrollList(scroll, showing: rowCenter(8), at: 0.75)
    #expect(try await band(0.75) < 0.08, "the top edge does not fade")
    #expect(try await band(shownAt(rowCenter(14), in: scroll)) > 0.2, "a row in the middle is washed out")
    try await hosted.image().representation(using: .png, properties: [:])?.write(
        to: renderFolder().appending(path: "panel-list-long-scrolled\(scheme == .light ? "-light" : "").png"))

    // At the end of the scroll: the content ends with row 40, and the bottom
    // margin of the fade is under it.
    try scrollList(scroll, showing: rowCenter(40) + 18, at: height - ScrollFade.bottomHeight)
    let end = try #require(scroll.documentView).bounds.height + ScrollFade.bottomHeight - height
    #expect(scrolledFromTop(scroll) == end, "the list is not at the end of its scroll")
    try await hosted.image().representation(using: .png, properties: [:])?.write(
        to: renderFolder().appending(path: "panel-list-long-end\(scheme == .light ? "-light" : "").png"))
}

// A fade grows with the content that lies past its edge, so it comes in
// over the first points of a scroll (`scrollFade`), and the drawing applies
// the strength of the rule: with half of a fade height past an edge, the
// content in the band of that edge keeps the share of its strength that the
// mask of `scrollEdgeFade` gives at that height, between no fade and the
// full fade. At the top the words of the first heading are measured, at
// rest and in the band; at the bottom the fill of the selected last row,
// which spans the whole band, against the same fill in the middle of the
// view. The words of the heading lie at the rim of the warm light of the
// corner, which is a little stronger in the band than at rest, so the share
// at the top reads about 3 % low; the tolerance holds that.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func aFadeGrowsWithTheContentPastItsEdge(scheme: ColorScheme) async throws {
    let (presenter, now) = shown(try fortyLowRows())
    let model = PanelModel()
    model.select("app|40", in: .low)
    let hosted = await HostedPanel(panel(presenter, model: model, now: now), scheme: scheme)
    let scroll = try #require(listScrollView(in: hosted.hosting))
    let frame = scrollFrame(scroll, in: hosted)
    let height = frame.height
    let document = try #require(scroll.documentView)
    /// fade is the fade that the rule gives at the scroll of now.
    func fade() -> ScrollFade {
        scrollFade(offset: scrolledFromTop(scroll), contentHeight: document.bounds.height, viewHeight: height)
    }
    // The words of the first heading lie 14 points down the content: their
    // spread at rest, and with 6 of the 12 points of the top fade past the
    // edge (the content scrolled 6 points), 6 points down the view, in the
    // middle of the band. The mask there keeps 1 - fade.top / 2.
    let headingWords: CGFloat = 14
    let atRest = -ScrollFade.topHeight
    func heading(_ y: CGFloat) async throws -> Double {
        bandSpread(try await hosted.image(), CGRect(x: 16, y: frame.minY + y - 0.75, width: 120, height: 1.5))
    }
    try scrollList(scroll, showing: headingWords, at: headingWords - atRest)
    let rest = try await heading(headingWords - atRest)
    #expect(rest > 0.2, "the words of the heading do not show")
    let topY = ScrollFade.topHeight / 2
    try scrollList(scroll, showing: headingWords, at: topY)
    let top = fade().top
    #expect(top > 0 && top < 1, "the scroll does not put the top fade halfway in: \(top)")
    let topWant = 1 - top * (1 - topY / ScrollFade.topHeight)
    let topGot = try await heading(topY) / rest
    #expect(abs(topGot - topWant) < 0.07, "the top band keeps \(topGot) of the words, not \(topWant)")

    // The fill of the selected row 40, whose end lies 9 points past the
    // bottom edge, so half of the bottom fade is in; the point 9 points
    // into the band (its middle pixel row) against the fill of the same row
    // in the middle of the view. The mask there keeps
    // 1 - fade.bottom * 9.25 / 18.
    var ink0 = try rgba(Theme.ink0, scheme)
    ink0.removeLast()
    func fill(_ y: CGFloat) async throws -> Double {
        colorStep(pointColor(try await hosted.image(), x: 200, y: frame.minY + y), ink0)
    }
    try scrollList(scroll, showing: rowCenter(40), at: height / 2)
    let whole = try await fill(height / 2 + 12)
    #expect(whole > 0.04, "the fill of the selected row does not show")
    let past = ScrollFade.bottomHeight / 2
    try scrollList(scroll, showing: rowCenter(40) + 18, at: height + past)
    let bottom = fade().bottom
    #expect(bottom > 0 && bottom < 1, "the scroll does not put the bottom fade halfway in: \(bottom)")
    let into: CGFloat = 9
    let bottomWant = 1 - bottom * (into + 0.25) / ScrollFade.bottomHeight
    let bottomGot = try await fill(height - ScrollFade.bottomHeight + into) / whole
    #expect(abs(bottomGot - bottomWant) < 0.07, "the bottom band keeps \(bottomGot) of the fill, not \(bottomWant)")
}

// A row that a key or a notification selects comes to rest clear of the
// fade: the margins of `scrollEdgeFade` stop the scroll with no anchor when
// the row's bottom is the height of the bottom fade over the bottom edge.
// At the first open of the panel, the scroll of the first draw to a row far
// down still runs and still stops there. That row fails when the scroll is
// dropped at the open, and when the panel grows from 1 point after its
// content went in (`holdContent`): the scroll then puts the row at the
// bottom of a list of 30 points, and the row stays near the top of the
// grown list.
@MainActor
@Test(arguments: ["in a window of its size", "at the first open of the panel"])
func aSelectedRowComesToRestClearOfTheFade(held: String) async throws {
    let select: (PanelModel) -> Void = { $0.select("app|20", in: .low) }
    let hosted: HostedPanel
    if held == "at the first open of the panel" {
        hosted = try await firstOpen(lowThings(), select).0
    } else {
        let (presenter, now) = shown(try fortyLowRows())
        let model = PanelModel()
        select(model)
        hosted = await HostedPanel(panel(presenter, model: model, now: now))
    }
    let scroll = try #require(listScrollView(in: hosted.hosting))
    let height = scroll.contentView.bounds.height
    let rowBottom = shownAt(rowCenter(20) + 18, in: scroll)
    #expect(abs(rowBottom - (height - ScrollFade.bottomHeight)) < 1, "row 20 ends \(height - rowBottom) over the edge")
}

/// firstOpen holds the panel of `things` as the menu bar panel shows it
/// at its first open, after `prepare` set the model up.
@MainActor
private func firstOpen(
    _ things: [[String: Any]], _ prepare: (PanelModel) -> Void
) async throws -> (HostedPanel, PanelModel) {
    let (presenter, now) = shown(try listOutput(things))
    let model = PanelModel()
    prepare(model)
    return (await HostedPanel(openedAsThePanel: panel(presenter, model: model, now: now)), model)
}

/// lowThings are the forty Low rows of `fortyLowRows`.
private func lowThings() -> [[String: Any]] {
    (1...40).map { n in
        listThing("app|\(n)", name: "Example Tool \(n)", when: "later", reason: ("security_fix", "Security fix"))
    }
}

/// paneScrollView gives the scroll view of the pane: the tallest scroll
/// view right of the list column.
@MainActor
private func paneScrollView(in root: NSView) -> NSScrollView? {
    var found: [NSScrollView] = []
    var queue = [root]
    while let view = queue.popLast() {
        if let scroll = view as? NSScrollView { found.append(scroll) }
        queue.append(contentsOf: view.subviews)
    }
    return found.filter { root.convert($0.bounds, from: $0).minX >= Theme.listWidth - 1 }
        .max { $0.bounds.height < $1.bounds.height }
}

// At the first open the panel gets its size before its content shows
// (`holdContent`), so a scroll by code at the first draw sees the real
// height of its view and leaves alone what is whole in sight: the list, the
// results of the search and the pane stay at rest at their top, with the
// heading of the first group whole under the top margin. The rows cover the
// two paths of the first selection of a tab: a row that the model holds
// when the list is made (as when the list comes back from the Ignored list
// or from the results of the search), which the first draw scrolls to
// (`onFirstAppear`), and no row before the
// open, so that the first settle of the root selects the first row and the
// list scrolls to it as a new selection, with no animation
// (`selectionScrollAnimates`). Each list here (40 rows) is longer than its
// view, and each row fails when the panel grows from 1 point after its
// content went in: the scroll then sees a list of 30 points and leaves the
// row or the entry at the top margin. A list that fits its view (5 rows)
// goes back to its rest place when the view grows, so it passes with either
// order, and no test here shows the first frame of a short tab; the owner's
// live check does. The open entry of the Docker group of the app's fixture
// is the main entry, whose head is in sight at rest.
@MainActor
@Test(arguments: [
    "the first row of a tab", "the first row that the first settle selects", "the first result of the search",
    "the open entry of the Docker group",
])
func theFirstOpenLeavesInSightWhatIsInSight(what: String) async throws {
    let docker = what == "the open entry of the Docker group"
    let (hosted, model) = try await firstOpen((docker ? [try dockerGroupThing()] : []) + lowThings()) { model in
        switch what {
        case "the first row of a tab": model.select("app|1", in: .low)
        case "the first result of the search":
            model.openSearch()
            model.setQuery("Example Tool", pick: "app|1")
        default: break
        }
    }
    if what == "the first row that the first settle selects" {
        #expect(model.selected[.low] == "app|1", "the first settle did not select the first row")
    }
    let scroll = try #require(docker ? paneScrollView(in: hosted.hosting) : listScrollView(in: hosted.hosting))
    #expect(scrolledFromTop(scroll) == -ScrollFade.topHeight, "the view is scrolled \(scrolledFromTop(scroll))")
}

// A list that Flare works fine with has no status zone: the rows scroll to
// the bottom of the column, and no hairline crosses its bottom band.
@MainActor
@Test func aHealthyListHasNoFoot() async throws {
    let output = try sliceOutput(extra: 14)
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let hosted = await HostedPanel(panel(presenter, now: now))
    let scroll = try #require(listScrollView(in: hosted.hosting))
    #expect(scrollFrame(scroll, in: hosted).maxY == hosted.size.height, "the rows stop over a foot")
    let picture = try await hosted.image()
    let size = hosted.size
    #expect(hairlineY(picture, x: 4, from: size.height - 80, to: size.height) == nil, "a hairline crosses the foot")
}

// The warm light in the corner shows in every state of the list column, in
// both schemes (R833): with no Urgent update and in all clear.
// The ground near the mark differs from the ground of the far side of the
// header by a clear step, and the far side is the plain `ink0`. At points
// of plain ground in its reach the light is `emberGlow` at the strength of
// `EmberGlow.strength(at:)` over `ink0`, so the contrast table of
// ThemeTests, which reads that strength, measures the light as it is drawn.
@MainActor
@Test(arguments: [ColorScheme.dark, .light])
func theGlowShowsWithNoUrgentUpdate(scheme: ColorScheme) async throws {
    let low = shown(try fortyLowRows())
    let clear = shown(try listOutput([]))
    #expect(clear.0.screen.state == .allClear)
    var ink0 = try rgba(Theme.ink0, scheme)
    ink0.removeLast()
    let glow = try rgba(Theme.emberGlow, scheme)
    /// lit gives the color of the plain ground under the light at `point`.
    func lit(_ point: CGPoint) -> [Double] {
        let alpha = glow[3] * Double(EmberGlow.strength(at: point))
        return (0..<3).map { glow[$0] * alpha + ink0[$0] * (1 - alpha) }
    }
    // Points of plain ground in both states: left of the mark, and at the
    // bottom of the header, halfway to the end of the light; in all clear
    // the column under the header is empty, so the light shows there too.
    let header = [CGPoint(x: 6, y: 24), CGPoint(x: 100, y: 45)]
    let below = [CGPoint(x: 40, y: 70), CGPoint(x: 26, y: 100)]
    for ((presenter, now), points) in [(low, header), (clear, header + below)] {
        #expect(!panelTabLit(.urgent, tabs: presenter.screen.tabs))
        let picture = try await HostedPanel(panel(presenter, now: now), scheme: scheme).image()
        let near = pointColor(picture, x: 6, y: 24)
        let far = pointColor(picture, x: 299, y: 24)
        #expect(colorStep(near, far) > 0.06, "no glow near the mark in \(presenter.screen.state)")
        #expect(colorStep(far, ink0) < 0.02, "the far side of the header is not the ground")
        for point in points {
            let drawn = pointColor(picture, x: point.x, y: point.y)
            #expect(
                colorStep(drawn, lit(point)) < 0.006,
                "the light at \(point) is \(drawn), not \(lit(point)), in \(presenter.screen.state)")
        }
    }
}
