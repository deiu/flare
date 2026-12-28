import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The pane of one update (plan of the two-part panel, Task 3): the header with
// its description and links, the updated box, the reason box with its detail
// and the not checked line, the fix with its commands and other fixes, and
// the flaws, folded and unfolded. Each is drawn in both schemes at 780 by 580
// points, to compare with the prototype's shots/dark.png, dark-browser.png
// and dark-tool.png. The names are generic, because the PNG files go into Git
// (inventory-stays-on-the-mac).

/// paneFlawList makes `count` flaws of a browser: the first two used in real
/// attacks, then a few likely to be used, then the levels in turn. A third of
/// them are fixed in another version than the one of the title, so their rows
/// show the fixed words, and the others say nothing more.
private func paneFlawList(_ count: Int, fixed: String) -> [[String: Any]] {
    let titles = [
        "Heap overflow in the PDF reader", "Use after free in the renderer", "Type confusion in the script engine",
        "Out of bounds read in the font parser", "Race condition in the file picker",
        "Sandbox escape through the GPU process", "Cross-site scripting in the preview pane",
    ]
    let levels = ["critical", "critical", "high", "high", "medium", "low", "unknown"]
    return (0..<count).map { n in
        [
            "id": "CVE-2026-\(21000 + n)", "title": titles[n % titles.count], "level": levels[n % levels.count],
            "exploited": n < 2, "likely": (2..<6).contains(n), "fixed": n % 3 == 2 ? "141.0.7390.122" : fixed,
            "url": "https://example.com/advisory/CVE-2026-\(21000 + n)",
            "attack_url": n < 2 ? "https://example.com/attacks/CVE-2026-\(21000 + n)" : "",
        ]
    }
}

/// paneThing makes one Urgent thing of the engine output: an app by default,
/// with `fields` put over the base fields.
private func paneThing(_ fields: [String: Any]) -> [String: Any] {
    var thing: [String: Any] = [
        "id": "app|browser", "place": "mac", "kind": "app", "name": "Example Browser",
        "location": "/Applications/Example Browser.app", "when": "today",
        "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
        "effort": ["code": "relaunch", "label": "Relaunch, 1 min"],
        "action": [
            "type": "update_app", "title": "Update Example Browser to 142.0.7444.60",
            "steps": [
                "Open Example Browser.",
                "Choose Example Browser, then About Example Browser. The update downloads.",
                "Click Relaunch.",
            ],
        ],
        "flaws": 3, "critical": 2,
        "counts": ["exploited": 1, "likely": 0, "critical": 2, "high": 1, "medium": 0, "low": 0, "unknown": 0],
        "flaw_list": Array(paneFlawList(3, fixed: "142.0.7444.60")),
    ]
    thing.merge(fields) { _, new in new }
    return thing
}

/// The engine's sentences of the reasons and of a not checked code.
private let paneTexts: [String: String] = [
    "exploited": "Attackers use a flaw here now. Update today.",
    "reachable": "Other computers can reach a service on this Mac that has a flaw.",
    "malicious": "A package in this project is malware. Remove it today.",
    "security_fix": "An update fixes flaws in this version.",
    "may_be_behind": "Apple may have fixed these flaws in its own build. Flare cannot tell which version it has.",
    "brew_unreadable": "Flare could not read the Homebrew folder, so this list may miss packages.",
]

/// renderPane draws the panel with `thing` first in the Urgent tab, so the
/// first settle selects it and the pane shows it, two minutes after the
/// scan. `prepare` acts on the model before the draw, for a pane that the
/// person changed.
@MainActor
@discardableResult
private func renderPane(
    _ thing: [String: Any], name: String, size: CGSize = Theme.panelSize,
    prepare: (PanelModel) -> Void = { _ in }
) async throws -> PanelModel {
    let body: [String: Any] = [
        "schema": 4, "generated": "2026-11-28T09:39:00Z", "texts": paneTexts,
        "things": [
            thing,
            paneThing([
                "id": "app|notes", "name": "Example Notes", "location": "/Applications/Example Notes.app",
                "reason": ["code": "critical", "label": "Critical flaw"],
            ]),
        ],
    ]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let model = PanelModel()
    settlePanel(model, presenter: presenter)
    prepare(model)
    var view = PanelView(presenter: presenter, model: model, now: now, scanNow: {})
    view.exists = { _ in true }
    try await renderPanel(view, name: name, size: size)
    return model
}

// An app: the description line, the release notes link, three steps and
// three flaws (Part B rows 30 and 31; the prototype's #browser).
@MainActor
@Test func thePaneOfAnAppRenders() async throws {
    try await renderPane(
        paneThing([
            "description": "A web browser.", "release_notes_url": "https://example.com/browser/releases",
            "version": "141.0.7390.108",
        ]), name: "pane-app")
}

// Sixty flaws: the first 5 and "Show all 60 flaws", then all of them in place,
// where the pane scrolls under the action bar, which stays (M19, R802). The
// panel shows only the top of the unfolded pane, so one more picture draws
// the panel tall enough for the whole list and "Show the first 5" under it.
@MainActor
@Test func aLongFlawListFoldsAndUnfoldsInPlace() async throws {
    let flaws: [String: Any] = [
        "flaws": 60, "critical": 8,
        "counts": ["exploited": 2, "likely": 4, "critical": 8, "high": 26, "medium": 16, "low": 4, "unknown": 0],
        "flaw_list": paneFlawList(60, fixed: "142.0.7444.60"),
    ]
    try await renderPane(paneThing(flaws), name: "pane-flaws-60")
    try await renderPane(paneThing(flaws), name: "pane-flaws-60-all") { $0.showAllFlaws(of: "app|browser") }
    let tall = CGSize(width: Theme.panelWidth, height: 3700)
    try await renderPane(paneThing(flaws), name: "pane-flaws-60-all-tall", size: tall) {
        $0.showAllFlaws(of: "app|browser")
    }
}

// The fixed words of a flaw row show whole or not at all (controller ruling
// on R696): with an ID so long that they do not fit, the row draws exactly
// as the row of a flaw that has no fixed words, so no row ends in a cut
// stub; with a short ID they fit and show. "2.0" is the version of the
// title, so a flaw fixed in 2.0 has no fixed words (`flawFixedWords`). The
// list draws at the width of the pane's content, as in the panel.
@MainActor
@Test func aFlawRowShowsItsFixedWordsWholeOrNotAtAll() async throws {
    /// row draws the flaws section of an update whose one flaw has the ID
    /// `id`, the level `level` and the fixed version `fixed`.
    func row(_ id: String, level: String, likely: Bool = false, fixed: String) async throws -> Data {
        let thing = try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: paneThing([
            "id": "app|notes", "name": "Example Notes", "location": "/Applications/Example Notes.app",
            "action": ["type": "update_app", "title": "Update Example Notes to 2.0", "steps": []],
            "flaws": 1, "critical": 1,
            "counts": ["exploited": 0, "likely": 0, "critical": 1, "high": 0, "medium": 0, "low": 0, "unknown": 0],
            "flaw_list": [["id": id, "title": "Example flaw", "level": level, "likely": likely, "fixed": fixed]],
        ])))
        let list = FlawList(thing: thing, heading: "Fixes 1 flaw", showsAll: false, showAll: {}, fold: {})
        let width = Theme.panelWidth - Theme.listWidth
        let hosted = await HostedPanel(
            list.padding(.horizontal, 24).background(Theme.ink1), size: CGSize(width: width, height: 120))
        return try #require(try await hosted.image().tiffRepresentation)
    }
    let long = "GHSA-x2m4-9fq7-w3hv-an-advisory-id-far-longer-than-any-real-one"
    let dropped = try await row(long, level: "critical", likely: true, fixed: "1.9.4")
    let none = try await row(long, level: "critical", likely: true, fixed: "2.0")
    #expect(dropped == none, "the fixed words of a row with no room still show")
    let short = try await row("CVE-1", level: "high", fixed: "1.9.4")
    let shortNone = try await row("CVE-1", level: "high", fixed: "2.0")
    #expect(short != shortNone, "the fixed words of a row with room do not show")
}

// A host browser: the note under the chips, the effort "Check for an update",
// and flaw rows with no fixed words, because their fix is a Chrome version
// that the note names (Part B row 15).
@MainActor
@Test func thePaneOfAHostBrowserRenders() async throws {
    var flaws = paneFlawList(4, fixed: "142.0.7444.60")
    for n in flaws.indices { flaws[n]["fixed_in"] = "Chrome" }
    try await renderPane(
        paneThing([
            "name": "Example Host", "location": "/Applications/Example Host.app",
            "effort": ["code": "check_update", "label": "Check for an update"],
            "action": [
                "type": "check_update", "title": "Check Example Host for an update",
                "steps": ["Open Example Host, then check for an update in its menu."],
            ],
            "note": "Example Host is built on Chrome. These flaws are fixed in Chrome 142.0.7444.60; a version of Example Host on that Chrome or later has the fixes.",
            "not_sure": true,
            "flaws": 4,
            "counts": ["exploited": 2, "likely": 2, "critical": 2, "high": 2, "medium": 0, "low": 0, "unknown": 0],
            "flaw_list": flaws,
        ]), name: "pane-browser")
}

/// toolThing is a Homebrew tool that a service on the network reaches, with
/// one command, as the prototype's #tool.
private func toolThing(command: String) -> [String: Any] {
    paneThing([
        "id": "homebrew|node", "kind": "homebrew", "name": "node", "location": "/opt/homebrew/Cellar/node/26.1.0",
        "reason": ["code": "reachable", "label": "Reachable from the internet"],
        "detail": "A node process listens on port 3000 on every network of this Mac.",
        "effort": ["code": "one_command", "label": "One command"],
        "action": ["type": "brew_upgrade", "title": "Update node to 26.3.1", "command": command],
        "flaws": 4, "critical": 1,
        "counts": ["exploited": 0, "likely": 0, "critical": 1, "high": 2, "medium": 1, "low": 0, "unknown": 0],
        "flaw_list": Array(paneFlawList(7, fixed: "26.3.1").suffix(4)),
    ])
}

// A Homebrew tool: the detail of the reason, the command in the well with
// Copy, and "Flare never runs a command." (the prototype's #tool). A long
// command, over the cap of the pane (`paneCommandIsLong`), shows four lines
// and "Show the full command". It is one line, because a command with a line
// end has a control character and so no Copy (R291).
@MainActor
@Test func thePaneOfAToolWithACommandRenders() async throws {
    try await renderPane(toolThing(command: "brew upgrade node"), name: "pane-tool")
    let long = "brew upgrade " + (1...14).map { "example-formula-\($0)" }.joined(separator: " ")
    #expect(paneCommandIsLong(long, lineChars: commandLineChars(.pane, on: .menuBar)))
    try await renderPane(toolThing(command: long), name: "pane-tool-long")
    // The narrowest panel that `panelSize` gives (692 points, M20) has a
    // narrower pane, so the read of the cap of four lines is by eye.
    try await renderPane(toolThing(command: long), name: "pane-tool-long-narrow", size: CGSize(width: 692, height: 580))
}

/// boxHeight lays out a command box with no Copy button, the widest line of
/// its place (`commandLineChars`), at the width of `place` on `surface`
/// (`commandBoxWidth`), and gives the height that it draws.
@MainActor
private func boxHeight(_ command: String, place: CommandBoxPlace, surface: PanelSurface) -> CGFloat {
    let hosting = NSHostingView(
        rootView: CommandBox(command: command, copy: nil, prompt: place != .planSnippet, place: place)
            .frame(width: commandBoxWidth(place, on: surface))
            .fixedSize(horizontal: false, vertical: true)
            .environment(\.panelSurface, surface))
    hosting.layoutSubtreeIfNeeded()
    return hosting.fittingSize.height
}

// The line count of each command box is arithmetic (`commandLineChars`), so
// this measures it against the drawn text: at the width of its place, a
// command of exactly the count draws one line, as high as a command of one
// character, and one more character wraps to a second line. Each is far
// under the cap of 4 lines, so no box is cut.
@MainActor
@Test(arguments: [PanelSurface.menuBar, .window])
func aLineOfTheCountFitsTheDrawnBoxAndOneMoreWraps(surface: PanelSurface) {
    for place in CommandBoxPlace.allCases {
        let count = commandLineChars(place, on: surface)
        let one = boxHeight("a", place: place, surface: surface)
        let full = boxHeight(String(repeating: "a", count: count), place: place, surface: surface)
        let over = boxHeight(String(repeating: "a", count: count + 1), place: place, surface: surface)
        #expect(full == one, "\(place) on \(surface): \(count) characters do not fit one line")
        #expect(over > full, "\(place) on \(surface): \(count + 1) characters fit one line")
    }
}

// A thing in doubt: the dashed tile, the calm reason box with the question
// mark, and the flaws (Part B row 14, doubt-means-not-sure).
@MainActor
@Test func thePaneOfAThingInDoubtRenders() async throws {
    try await renderPane(
        paneThing([
            "id": "runtime|apple|python|3.9", "kind": "runtime", "name": "python 3.9",
            "location": "/Library/Developer/CommandLineTools/usr/bin/python3",
            "reason": ["code": "may_be_behind", "label": "Apple may be behind"], "not_sure": true,
            "effort": ["code": "update", "label": "Update, a few min"],
            "action": [
                "type": "update_os", "title": "Update the Command Line Tools", "command": "softwareupdate --list",
                "steps": ["Install the newest Command Line Tools in Software Update."],
            ],
            "flaws": 2, "critical": 0,
            "counts": ["exploited": 0, "likely": 0, "critical": 0, "high": 1, "medium": 1, "low": 0, "unknown": 0],
            "flaw_list": Array(paneFlawList(5, fixed: "3.9.21").suffix(2)),
        ]), name: "pane-not-sure")
}

/// updatedThing is an app that the scan saw updated two hours before, with
/// flaws that stay open; `doubt` makes one of them not sure.
private func updatedThing(doubt: Bool) -> [String: Any] {
    var flaws = paneFlawList(7, fixed: "142.0.7444.60")
    if doubt { flaws[6]["not_sure"] = true }
    return paneThing([
        "version": "141.0.7390.108", "updated_from": "140.0.7339.80", "updated_at": "2026-11-28T07:39:00Z",
        "flaws": 7, "critical": 3,
        "counts": ["exploited": 2, "likely": 2, "critical": 3, "high": 2, "medium": 1, "low": 1, "unknown": 1],
        "flaw_list": flaws,
    ])
}

// An updated thing that still has flaws: the updated box above the reason
// box, red when every flaw is sure, calm with quieter words when one is not
// (Part B row 22).
@MainActor
@Test func thePaneOfAnUpdatedThingRenders() async throws {
    try await renderPane(updatedThing(doubt: false), name: "pane-updated")
    try await renderPane(updatedThing(doubt: true), name: "pane-updated-not-sure")
}

// A thing whose place the last scan did not check: the line and its
// sentence in the reason box (Part B row 16).
@MainActor
@Test func thePaneOfAThingThatWasNotCheckedRenders() async throws {
    var tool = toolThing(command: "brew upgrade node")
    tool["not_checked"] = "brew_unreadable"
    tool["reason"] = ["code": "security_fix", "label": "Security fix"]
    tool["detail"] = nil
    try await renderPane(tool, name: "pane-not-checked")
}

// Other fixes (Part B row 36, inventory `card-fixes-*`): the Homebrew group,
// whose other fix is one formula, and a runtime with an update in another
// major version, whose fixes are steps. Each other fix is a closed row,
// because the main fix has a command or no other fix has one.
@MainActor
@Test func thePaneShowsTheOtherFixes() async throws {
    let homebrew: [String: Any] = paneThing([
        "id": "homebrew", "kind": "homebrew", "name": "Homebrew", "location": "/opt/homebrew",
        "reason": ["code": "security_fix", "label": "Security fix"],
        "effort": ["code": "one_command", "label": "One command"],
        "action": ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
        "actions": [
            ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
            ["type": "brew_upgrade", "title": "Upgrade node to 20.12.2", "command": "brew upgrade node"],
        ],
        "flaws": 1, "critical": 0,
        "counts": ["exploited": 0, "likely": 0, "critical": 0, "high": 1, "medium": 0, "low": 0, "unknown": 0],
        "flaw_list": Array(paneFlawList(3, fixed: "20.12.2").suffix(1)),
    ])
    try await renderPane(homebrew, name: "pane-other-fixes")
    let runtime: [String: Any] = paneThing([
        "id": "runtime|nvm|node|16", "kind": "runtime", "name": "node 16",
        "location": "/Users/example/.nvm/versions/node/v16.20.0/bin/node",
        "reason": ["code": "security_fix", "label": "Security fix"],
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": [
            "type": "update_app", "title": "Update node to 16.20.2",
            "steps": ["Install node 16.20.2 with nvm.", "Use it in each project that runs node 16."],
        ],
        "actions": [
            ["type": "update_app", "title": "Update node to 16.20.2", "steps": ["Install node 16.20.2 with nvm."]],
            [
                "type": "update_app", "title": "Update node to 22.9.0",
                "steps": ["Node 16 has no support. Install node 22.9.0 with nvm and move each project to it."],
            ],
        ],
        "flaws": 2, "critical": 0,
        "counts": ["exploited": 0, "likely": 0, "critical": 0, "high": 2, "medium": 0, "low": 0, "unknown": 0],
        "flaw_list": Array(paneFlawList(4, fixed: "16.20.2").suffix(2)),
    ])
    try await renderPane(runtime, name: "pane-other-fixes-runtime")
}

// A malicious package in a repo with no plan: the title of its action, which
// the title of the pane (the repo name) does not say, its other fix with a
// command, the Dependabot link, and flaw rows that say "Malicious" and
// "remove this package" (Part B rows 29 and 37).
@MainActor
@Test func thePaneOfAMaliciousPackageRenders() async throws {
    let flaws: [[String: Any]] = [
        [
            "id": "MAL-2026-1001", "title": "Malicious code in example-pkg", "level": "critical", "malicious": true,
            "exploited": false, "fixed": "", "url": "https://example.com/advisory/MAL-2026-1001",
        ],
        [
            "id": "GHSA-2026-abcd", "title": "Prototype pollution in example-merge", "level": "high",
            "exploited": true, "fixed": "4.17.21", "url": "https://example.com/advisory/GHSA-2026-abcd",
            "attack_url": "https://example.com/attacks/GHSA-2026-abcd",
        ],
    ]
    try await renderPane(
        paneThing([
            "id": "repo|/Users/example/dev/web", "kind": "repo", "place": "code", "name": "web",
            "location": "/Users/example/dev/web",
            "reason": ["code": "malicious", "label": "Malicious package"],
            "effort": ["code": "code_change", "label": "Code change"],
            "dependabot_url": "https://github.com/example/web/security/dependabot",
            "action": ["type": "remove_package", "title": "Remove example-pkg from web"],
            "actions": [
                ["type": "remove_package", "title": "Remove example-pkg from web"],
                [
                    "type": "bump_dependency", "title": "Update example-merge to 4.17.21",
                    "command": "npm install 'example-merge@4.17.21'",
                ],
            ],
            "flaws": 2, "critical": 1,
            "counts": ["exploited": 1, "likely": 0, "critical": 1, "high": 1, "medium": 0, "low": 0, "unknown": 0],
            "flaw_list": flaws,
        ]), name: "pane-flaw-malicious")
}

// MARK: The action bar, check results, gone results and the note (Task 4)

/// The time of the output of `paneThing`'s renders, and the time of a result
/// after a check: six minutes later.
private let checkedAt = "2026-11-28T09:45:00Z"

/// paneOutput makes an output of `things` at `generated`, with the other
/// top keys of `extra` (done, ignored).
private func paneOutput(
    _ things: [[String: Any]], generated: String = "2026-11-28T09:39:00Z", extra: [String: Any] = [:]
) throws -> ScanOutput {
    var body: [String: Any] = ["schema": 4, "generated": generated, "texts": paneTexts, "things": things]
    body.merge(extra) { _, new in new }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

/// notesThing is the second update of the Urgent tab of these renders, with
/// its own fix, because the pane shows it after an Ignore.
private func notesThing(when: String = "today") -> [String: Any] {
    paneThing([
        "id": "app|notes", "name": "Example Notes", "location": "/Applications/Example Notes.app", "when": when,
        "reason": ["code": "critical", "label": "Critical flaw"],
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": [
            "type": "update_app", "title": "Update Example Notes to 5.2",
            "steps": ["Open Example Notes.", "Choose Check for Updates in its menu, then install 5.2."],
        ],
    ])
}

/// doneRow is the done row of `id` that a scan after the press wrote.
private func doneRow(_ id: String, name: String) -> [String: Any] {
    ["id": id, "name": name, "place": "mac", "kind": "app", "when": "today", "done_at": "2026-11-28T09:44:00Z",
     "finding_count": 3]
}

/// quietIgnore is an ignore controller whose note never goes by itself:
/// its wait sleeps until the test wakes it.
@MainActor
private func quietIgnore(_ marks: FakeMarks = FakeMarks(), sleep: ManualSleep = ManualSleep(), now: Date)
    -> IgnoreController
{
    IgnoreController(
        runner: marks, store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
        sleep: { try await sleep.sleep($0) }, scanNow: {})
}

/// CheckRig is the panel of one check: the presenter that shows the output
/// before the press, the model with the update selected by the person, and
/// the controllers of the pane.
@MainActor
private struct CheckRig {
    let presenter = Presenter()
    let model = PanelModel()
    let before: ScanOutput
    let now: Date
    let ignore: IgnoreController
    var agents: [AgentApp] = []
    var exists: (String) -> Bool = { _ in true }

    init(_ things: [[String: Any]], select id: Thing.ID) throws {
        before = try paneOutput(things)
        now = before.generated.addingTimeInterval(120)
        ignore = quietIgnore(now: now)
        presenter.apply(.output(before), now: now)
        settlePanel(model, presenter: presenter)
        model.select(id, in: presenter.shownTab)
    }

    func view(checks: CheckController? = nil) -> PanelView {
        var view = PanelView(
            presenter: presenter, model: model, now: now, scanNow: {},
            agentChooser: agents.isEmpty ? nil : testAgentChooser(agents), ignore: ignore,
            checks: checks)
        view.exists = exists
        return view
    }

    /// check presses "Check again" on the selected update through the
    /// press of the pane (`pressCheckAgain`), lets the check end with
    /// `result`, applied to the presenter before the end, as the scheduler
    /// does, then settles the selection on the rows, as `PanelView` does.
    func check(_ id: Thing.ID, result: ScanResult) async throws -> CheckController {
        let presenter = presenter
        let now = now
        let checks = CheckController(
            checker: PanelResultChecker(result) {
                if case .output(let after) = result { presenter.apply(.output(after), now: now.addingTimeInterval(360)) }
            })
        let thing = try #require(presenter.thing(id))
        let target = panelCheckTarget(
            thing: thing, row: id, tab: presenter.shownTab, group: presenter.dockerGroup(id), output: presenter.output)
        await pressCheckAgain(target, model: model, checks: checks, presenter: presenter)
        settlePanel(model, presenter: presenter)
        return checks
    }
}

/// sevenFlaws is the browser with seven flaws, so a result can list five
/// and say "and N more".
private func sevenFlaws(_ fields: [String: Any] = [:]) -> [String: Any] {
    var thing = paneThing([
        "flaws": 7, "critical": 2,
        "counts": ["exploited": 2, "likely": 4, "critical": 2, "high": 2, "medium": 1, "low": 1, "unknown": 1],
        "flaw_list": paneFlawList(7, fixed: "142.0.7444.60"),
    ])
    thing.merge(fields) { _, new in new }
    return thing
}

/// partlyFields are the fields of the browser of `sevenFlaws` after a fix
/// of its first two flaws, the two used in real attacks: the last 5 flaws of
/// the list, with the counts and the reason that agree with them.
private func partlyFields() -> [String: Any] {
    [
        "flaws": 5, "critical": 0,
        "counts": ["exploited": 0, "likely": 4, "critical": 0, "high": 2, "medium": 1, "low": 1, "unknown": 1],
        "flaw_list": Array(paneFlawList(7, fixed: "142.0.7444.60").dropFirst(2)),
        "reason": ["code": "security_fix", "label": "Security fix"],
    ]
}

// A check that runs: "Checking…" with the ring in the action bar, and the
// pane as it was (`check-checking`).
@MainActor
@Test func aCheckThatRunsShowsInTheActionBar() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let gate = Gate()
    let checks = CheckController(checker: PanelResultChecker(.locked, gate: gate))
    let thing = try #require(rig.presenter.thing("app|browser"))
    let task = Task { await checks.check(thing, shownAt: rig.before.generated, tab: .urgent, group: nil, after: { nil }) }
    for _ in 0..<1_000 where checks.state(for: "app|browser")?.isChecking != true { await Task.yield() }
    #expect(checks.state(for: "app|browser")?.isChecking == true)
    try await renderPanel(rig.view(checks: checks), name: "check-checking")
    gate.open()
    await task.value
}

// The time between the output of a check and its end (R810, the update
// stays until its check ends): the output no longer lists the update, but
// the check has not ended, so the pane keeps the update as it was shown, with "Checking…" in the bar and no
// "Ignore", and shows no gone result yet (`check-output-before-end`).
@MainActor
@Test func theUpdateStaysWithCheckingUntilTheCheckEnds() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let presenter = rig.presenter
    let fixed = try paneOutput(
        [notesThing()], generated: checkedAt, extra: ["done": [doneRow("app|browser", name: "Example Browser")]])
    let resume = Gate()
    let applied = Flag()
    let checks = CheckController(
        checker: PanelResultChecker(.output(fixed), resume: resume) {
            presenter.apply(.output(fixed), now: rig.now.addingTimeInterval(360))
            applied.on = true
        })
    let thing = try #require(presenter.thing("app|browser"))
    let target = panelCheckTarget(thing: thing, row: "app|browser", tab: .urgent, group: nil, output: presenter.output)
    let press = Task { await pressCheckAgain(target, model: rig.model, checks: checks, presenter: presenter) }
    await eventually("the output is applied") { applied.on }
    settlePanel(rig.model, presenter: presenter)
    #expect(rig.model.gone[.urgent]?.id == "app|browser")
    let shown = presenter.paneShown(tab: .urgent, selection: nil, rows: ["app|notes"], held: nil, model: rig.model)
    let kept: Thing.ID? = if case .checking(let thing) = shown { thing.id } else { nil }
    #expect(kept == "app|browser")
    try await renderPanel(rig.view(checks: checks), name: "check-output-before-end")
    resume.open()
    await press.value
}

/// siteCheckFixedPanel is the panel of the `check-fixed` render, for the
/// picture of the homepage (`writeTheSiteImages`): the browser with seven
/// flaws after a check whose scan wrote its done row, so the pane says
/// "Fixed".
@MainActor
func siteCheckFixedPanel() async throws -> PanelView {
    let rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    let fixed = try paneOutput(
        [notesThing()], generated: checkedAt, extra: ["done": [doneRow("app|browser", name: "Example Browser")]])
    let checks = try await rig.check("app|browser", result: .output(fixed))
    #expect(checks.held?.outcome == .fixed)
    return rig.view(checks: checks)
}

// The results of "Check again" (Part B rows 19 to 22): "Fixed" with "Next"
// and no reason box or fix (`#fixed`), the red box of the flaws that remain
// with "and N more", not fixed, the calm box of doubt, could not check, left
// the list, and the updated box of a "partly" result.
@MainActor
@Test func eachCheckResultRendersInThePane() async throws {
    let gone: [[String: Any]] = [notesThing()]
    // Fixed: the scan after the press wrote a done row.
    var rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    var checks = try await rig.check(
        "app|browser",
        result: .output(try paneOutput(gone, generated: checkedAt, extra: ["done": [doneRow("app|browser", name: "Example Browser")]])))
    #expect(checks.held?.outcome == .fixed)
    try await renderPanel(rig.view(checks: checks), name: "check-fixed")
    // Partly: the two flaws used in real attacks are gone, five stay.
    rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    let still = Array(paneFlawList(7, fixed: "142.0.7444.60").dropFirst(2))
    checks = try await rig.check(
        "app|browser",
        result: .output(try paneOutput([sevenFlaws(partlyFields()), notesThing()], generated: checkedAt)))
    #expect(checks.held?.outcome == .partly(fixed: 2, of: 7, still: still.compactMap { $0["id"] as? String }))
    try await renderPanel(rig.view(checks: checks), name: "check-partly")
    // Not fixed: every flaw stays; the box lists 5 and "and 2 more".
    rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    checks = try await rig.check(
        "app|browser", result: .output(try paneOutput([sevenFlaws(), notesThing()], generated: checkedAt)))
    #expect(checks.held?.outcome == .notFixed(count: 7))
    try await renderPanel(rig.view(checks: checks), name: "check-not-fixed")
    // Not fixed, with a flaw in doubt: the calm box, "may still be open".
    var doubtFlaws = paneFlawList(7, fixed: "142.0.7444.60")
    doubtFlaws[6]["not_sure"] = true
    let doubt = sevenFlaws(["flaw_list": doubtFlaws])
    rig = try CheckRig([doubt, notesThing()], select: "app|browser")
    checks = try await rig.check(
        "app|browser", result: .output(try paneOutput([doubt, notesThing()], generated: checkedAt)))
    try await renderPanel(rig.view(checks: checks), name: "check-doubt-not-fixed")
    // Could not check: another scan held the engine.
    rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    checks = try await rig.check("app|browser", result: .locked)
    #expect(checks.held?.outcome == .couldNotCheck(.busy))
    try await renderPanel(rig.view(checks: checks), name: "check-could-not")
    // Left the list with no done row: no proof of a fix, and "Next".
    rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    checks = try await rig.check("app|browser", result: .output(try paneOutput(gone, generated: checkedAt)))
    #expect(checks.held?.outcome == .leftList)
    try await renderPanel(rig.view(checks: checks), name: "check-left")
    // Partly on an updated thing: the updated box in place of the red box.
    let updated: [String: Any] = [
        "version": "141.0.7390.108", "updated_from": "140.0.7339.80", "updated_at": "2026-11-28T07:39:00Z",
    ]
    rig = try CheckRig([sevenFlaws(updated), notesThing()], select: "app|browser")
    checks = try await rig.check(
        "app|browser",
        result: .output(
            try paneOutput(
                [sevenFlaws(updated.merging(partlyFields()) { _, new in new }), notesThing()],
                generated: checkedAt)))
    try await renderPanel(rig.view(checks: checks), name: "check-updated-partly")
}

// A fix that empties the whole list keeps its result over the all clear
// state, and a fix that empties the Urgent tab keeps the tab of the press,
// with its row "Fixed" in the list (`check-held-all-clear`,
// `check-held-tab-emptied`; R674, R800).
@MainActor
@Test func aHeldResultStaysWhenTheFixEmptiesItsTabOrTheList() async throws {
    // The progress line of the Urgent tab counts the fix (R548).
    let done: [String: Any] = [
        "done": [doneRow("app|browser", name: "Example Browser")], "progress": ["mac": ["done": 1, "left": 0]],
    ]
    var rig = try CheckRig([paneThing([:])], select: "app|browser")
    var checks = try await rig.check(
        "app|browser", result: .output(try paneOutput([], generated: checkedAt, extra: done)))
    #expect(rig.presenter.screen.state == .allClear)
    try await renderPanel(rig.view(checks: checks), name: "held-all-clear")
    rig = try CheckRig([paneThing([:]), notesThing(when: "this_week")], select: "app|browser")
    checks = try await rig.check(
        "app|browser", result: .output(try paneOutput([notesThing(when: "this_week")], generated: checkedAt, extra: done)))
    #expect(rig.presenter.shownTab == .high)
    #expect(cardTab(held: checks.held, shown: rig.presenter.shownTab) == .urgent)
    try await renderPanel(rig.view(checks: checks), name: "held-tab-emptied")
}

// Gone results (Part B row 18, R734): the update that the person selected
// left the list with a scan. A done row says "Fixed" with the count and the
// time; an ignored update offers "Show again"; any other gone update says
// that Flare has no proof, with "Check again". No row is selected, and "Next"
// goes on to the row at its place.
@MainActor
@Test func eachGoneResultRendersInThePane() async throws {
    let cases: [(String, [String: Any])] = [
        ("gone-fixed", ["done": [doneRow("app|browser", name: "Example Browser")]]),
        ("gone-ignored", ["ignored": [
            ["id": "app|browser", "place": "mac", "kind": "app", "name": "Example Browser",
             "location": "/Applications/Example Browser.app", "when": "today",
             "ignored_at": "2026-11-28T09:44:00Z", "by_agent": true]
        ]]),
        ("gone-no-proof", [:]),
    ]
    for (name, extra) in cases {
        let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
        rig.presenter.apply(
            .output(try paneOutput([notesThing()], generated: checkedAt, extra: extra)), now: rig.now)
        settlePanel(rig.model, presenter: rig.presenter)
        #expect(rig.model.gone[.urgent]?.id == "app|browser", "\(name)")
        #expect(rig.model.selected[.urgent] == nil, "\(name)")
        let checks = CheckController(checker: PanelResultChecker(.locked))
        try await renderPanel(rig.view(checks: checks), name: name)
    }
    // The last update of the tab is gone: "Next" is still its way out
    // (R808), and after it the tab shows as it is, empty (`gone-last`).
    let rig = try CheckRig([paneThing([:]), notesThing(when: "this_week")], select: "app|browser")
    rig.presenter.apply(
        .output(
            try paneOutput(
                [notesThing(when: "this_week")], generated: checkedAt,
                extra: ["done": [doneRow("app|browser", name: "Example Browser")]])),
        now: rig.now)
    settlePanel(rig.model, presenter: rig.presenter)
    #expect(rig.model.gone[.urgent]?.id == "app|browser")
    #expect(rig.presenter.screen.tabs[.urgent]?.isEmpty == true)
    // The tab rule shows the High tab now; the person goes back to Urgent.
    rig.presenter.chooseTab(.urgent)
    let view = rig.view(checks: CheckController(checker: PanelResultChecker(.locked)))
    try await renderPanel(view, name: "gone-last")
    rig.model.moveOn(tab: .urgent)
    try await renderPanel(view, name: "gone-last-next")
}

// The small note of an Ignore above the action bar (O6, Part B row 12):
// "<name> ignored" with "Undo", after the row left and the row at its place
// is selected; and a failed Ignore in the attack tone, with the engine's
// whole reason and no Undo.
@MainActor
@Test func theNoteOfAnIgnoreRendersAboveTheActionBar() async throws {
    var rig = try CheckRig([paneThing([:]), notesThing(), sevenFlaws([
            "id": "app|third", "name": "Example Third", "location": "/Applications/Example Third.app",
            "action": ["type": "update_app", "title": "Update Example Third to 3.1", "steps": ["Open Example Third."]],
        ])],
        select: "app|browser")
    let thing = try #require(rig.presenter.thing("app|browser"))
    let presenter = rig.presenter
    let sink = rig.ignore.$entries.sink { presenter.setPending($0) }
    defer { sink.cancel() }
    await pressIgnore(thing, tab: .urgent, model: rig.model, checks: nil, ignore: rig.ignore, presenter: presenter)
    #expect(rig.model.selected[.urgent] == "app|notes")
    #expect(rig.ignore.note?.undo == "app|browser")
    try await renderPanel(rig.view(), name: "note-undo")
    let reason = "The engine refused the mark, because the database of the engine is locked by another program that"
        + " writes to it. Close the other program, then try again."
    rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let failing = IgnoreController(
        runner: FakeMarks(ignores: [.failed(reason)]), store: DictStore(), calendar: Calendar(identifier: .gregorian),
        now: { rig.now }, sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
    await failing.ignore(thing)
    #expect(failing.note?.undo == nil)
    var view = PanelView(presenter: rig.presenter, model: rig.model, now: rig.now, scanNow: {}, ignore: failing)
    view.exists = { _ in true }
    try await renderPanel(view, name: "note-failed")
}

// The main button of the action bar (B4, B5, Part B row 38): the open button
// of an app with its short words, "Open in Claude" with Claude Desktop, "Copy
// prompt" without it, and no main button for an app whose bundle is gone.
@MainActor
@Test func eachMainButtonOfTheActionBarRenders() async throws {
    var rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    try await renderPanel(rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "bar-open")
    let tool = toolThing(command: "brew upgrade node")
    rig = try CheckRig([tool, notesThing()], select: "homebrew|node")
    rig.agents = [
        AgentApp(kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app")),
    ]
    try await renderPanel(rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "bar-claude")
    rig.agents = [
        AgentApp(kind: .grokBuild, name: "Grok Build", url: URL(fileURLWithPath: "/Applications/Grok Build.app")),
        AgentApp(kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app")),
    ]
    try await renderPanel(
        rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "bar-grok-build")
    rig.agents = []
    try await renderPanel(rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "bar-copy")
    rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    rig.exists = { _ in false }
    try await renderPanel(rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "bar-none")
}

// The note of an Ignore shows in the band above the action bar and goes
// after its 5 seconds (R550, O6). The pane observes the ignore controller,
// so the note goes with no other change of the panel. It replaces the old
// popover's `thePopoverGivesTheLineBackWhenTheNoteGoes`, which measured a
// height that the fixed panel cannot change. The presenter does not learn
// the pending ignore here, so only the note changes the band. The top band
// of the pane (the header and the reason box) stays as it is, so the note
// takes its place at the bottom and moves nothing above it.
@MainActor
@Test func theNoteGoesAfterItsTime() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let sleep = ManualSleep()
    let ignore = quietIgnore(sleep: sleep, now: rig.now)
    let host = await HostedPanel(
        PanelView(presenter: rig.presenter, model: rig.model, now: rig.now, scanNow: {}, ignore: ignore))
    let quiet = try await host.pixels(.aboveActionBar)
    let top = try await host.pixels(.paneTop)
    let thing = try #require(rig.presenter.thing("app|browser"))
    await ignore.ignore(thing)
    #expect(ignore.note != nil)
    let shown = try await host.pixels(.aboveActionBar)
    #expect(shown != quiet, "the note does not show above the action bar")
    #expect(try await host.pixels(.paneTop) == top, "the note moves the top of the pane")
    for _ in 0..<1_000 where sleep.durations.isEmpty { await Task.yield() }
    sleep.wake(0)
    for _ in 0..<1_000 where ignore.note != nil { await Task.yield() }
    #expect(ignore.note == nil)
    let after = try await host.pixels(.aboveActionBar)
    #expect(after == quiet, "the note stays after its time")
}

// MARK: The presses of the pane (R808)

// The press of "Check again" keeps the press in the model before the check
// runs, because the app applies the result before the check ends, and the
// held row takes the place of the press (M16).
@MainActor
@Test func thePressIsKeptBeforeTheCheckRuns() async throws {
    let rig = try CheckRig([notesThing(), paneThing([:])], select: "app|browser")
    let model = rig.model
    var atCheck: PanelPress?
    let checks = CheckController(checker: PanelResultChecker(.locked) { atCheck = model.presses["app|browser"] })
    let thing = try #require(rig.presenter.thing("app|browser"))
    let target = panelCheckTarget(
        thing: thing, row: "app|browser", tab: .urgent, group: nil, output: rig.presenter.output)
    await pressCheckAgain(target, model: model, checks: checks, presenter: rig.presenter)
    #expect(atCheck == PanelPress(tab: .urgent, row: "app|browser", checked: "app|browser", index: 1))
}

// A fixed result is held, and "Next" selects the row at its place with no
// gone result (`pressHeldNext`, R810).
@MainActor
@Test func nextAfterAHeldFixGivesTheRowAtItsPlace() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let checks = try await rig.check(
        "app|browser",
        result: .output(
            try paneOutput(
                [notesThing()], generated: checkedAt, extra: ["done": [doneRow("app|browser", name: "Example Browser")]])))
    #expect(checks.held?.outcome == .fixed)
    pressHeldNext(model: rig.model, checks: checks, presenter: rig.presenter)
    settlePanel(rig.model, presenter: rig.presenter)
    #expect(rig.model.selected[.urgent] == "app|notes")
    #expect(rig.model.gone[.urgent] == nil)
}

// The target of "Check again" (R674): a plain thing checks itself with the
// time of its part of the output; the Docker group checks its main entry,
// with the time of the Docker part, and keeps the group row.
@MainActor
@Test func checkAgainChecksTheThingOrTheMainEntryOfTheGroup() async throws {
    let macAt = "2026-11-28T09:30:00Z"
    let dockerAt = "2026-11-28T09:20:00Z"
    let areas: [String: Any] = ["area_scans": ["mac": macAt, "docker": dockerAt]]
    let presenter = Presenter()
    let output = try paneOutput([paneThing([:])], extra: areas)
    presenter.apply(.output(output), now: output.generated)
    let thing = try #require(presenter.thing("app|browser"))
    let plain = panelCheckTarget(thing: thing, row: "app|browser", tab: .urgent, group: nil, output: presenter.output)
    #expect(plain.checked == "app|browser", "a plain thing")
    #expect(plain.row == "app|browser", "a plain thing")
    #expect(plain.shownAt == ISO8601DateFormatter().date(from: macAt), "a plain thing")
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var body = try #require(try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    body.merge(areas) { _, new in new }
    let docker = try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
    presenter.apply(.output(docker), now: docker.generated.addingTimeInterval(60))
    let group = try #require(presenter.dockerGroup("docker"))
    let groupThing = try #require(presenter.thing("docker"))
    let target = panelCheckTarget(
        thing: groupThing, row: "docker", tab: .urgent, group: group, output: presenter.output)
    #expect(target.checked == group.main.id, "the Docker group")
    #expect(target.checked != "docker", "the Docker group")
    #expect(target.row == "docker", "the Docker group")
    #expect(target.shownAt == ISO8601DateFormatter().date(from: dockerAt), "the Docker group")
}

// A failed Ignore shows its update again, and the pane selects it again as
// the choice of the person, by the rule of Undo, so the note that says why
// stands beside it (R550, R808). The app gives the presenter the pending
// ignores, and the view settles on the rows, at each change of the entries.
@MainActor
@Test func aFailedIgnoreSelectsItsUpdateAgain() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let failing = IgnoreController(
        runner: FakeMarks(ignores: [.failed("A reason.")]), store: DictStore(),
        calendar: Calendar(identifier: .gregorian), now: { rig.now }, sleep: { try await ManualSleep().sleep($0) },
        scanNow: {})
    var moved: [Thing.ID?] = []
    let sink = failing.$entries.sink { entries in
        rig.presenter.setPending(entries)
        settlePanel(rig.model, presenter: rig.presenter)
        moved.append(rig.model.selected[.urgent])
    }
    defer { sink.cancel() }
    let thing = try #require(rig.presenter.thing("app|browser"))
    await pressIgnore(thing, tab: .urgent, model: rig.model, checks: nil, ignore: failing, presenter: rig.presenter)
    // The row left while the write ran, and the row at its place was selected.
    #expect(moved.contains("app|notes"))
    #expect(failing.note?.undo == nil)
    #expect(rig.model.selected[.urgent] == "app|browser")
}

// A "Check again" from the gone pane whose result is "not fixed" under the
// same ID lists the update again: the settle selects it again, and its pane
// shows the result, which is not held (R734, R808; `check-not-held`).
@MainActor
@Test func aCheckFromTheGonePaneShowsItsResultOnTheUpdate() async throws {
    let rig = try CheckRig([sevenFlaws(), notesThing()], select: "app|browser")
    rig.presenter.apply(.output(try paneOutput([notesThing()], generated: checkedAt)), now: rig.now)
    settlePanel(rig.model, presenter: rig.presenter)
    #expect(rig.model.gone[.urgent]?.id == "app|browser")
    let kept = try #require(rig.presenter.lastShown("app|browser"))
    let back = try paneOutput([sevenFlaws(), notesThing()], generated: "2026-11-28T09:51:00Z")
    let presenter = rig.presenter
    let checks = CheckController(
        checker: PanelResultChecker(.output(back)) { presenter.apply(.output(back), now: rig.now) })
    await checks.check(kept.thing, shownAt: kept.shownAt, tab: nil, group: nil, after: { nil })
    settlePanel(rig.model, presenter: rig.presenter)
    #expect(checks.held == nil)
    #expect(rig.model.selected[.urgent] == "app|browser")
    let thing = try #require(rig.presenter.thing("app|browser"))
    let shown = panelShownCheck(thing: thing, groupMain: nil, held: nil) { checks.state(for: $0) }
    #expect(shown == .done(.notFixed(count: 7), name: "Example Browser", imagesLeft: nil))
    try await renderPanel(rig.view(checks: checks), name: "check-not-held")
}

// A second press of "Check again" while the check runs changes nothing:
// the controller refuses the second check, and the press must not act as a
// press whose check ended. The bar shows "Checking…" then, but the keys of
// Task 8 can press it. Here the output of the first check moved the update
// to the High tab: a second press that ran on to its end would see no hold
// and move the shown tab there, so after the held result the person would
// not be back on the Urgent tab.
@MainActor
@Test func aSecondPressDuringTheCheckChangesNothing() async throws {
    let walk = try PanelWalk(walkList(), select: "c")
    let moved = try walkOutput(walkList(urgent: ["a", "b", "d"]) + [walkThing("c", when: "this_week")], minute: 44)
    let check = walk.plan(.output(moved))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    walk.settle()
    let second = try await walk.pressCheck()
    await second.value
    walk.settle()
    #expect(walk.pane == "c checking")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "c box")
    walk.click("a")
    walk.settle()
    #expect(walk.tab == .urgent)
    #expect(walk.pane == "a")
}

// An Undo while the ignore is written drops the entry too, but it is no
// failure: the Ignore does not select its update again, so a row that the
// person chose after the Undo stays selected.
@MainActor
@Test func anUndoDuringTheWriteIsNoFailedIgnore() async throws {
    let rig = try CheckRig([paneThing([:]), notesThing()], select: "app|browser")
    let gate = Gate()
    let marks = FakeMarks(gate: gate)
    let ignore = IgnoreController(
        runner: marks, store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { rig.now },
        sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
    let thing = try #require(rig.presenter.thing("app|browser"))
    let press = Task {
        await pressIgnore(thing, tab: .urgent, model: rig.model, checks: nil, ignore: ignore, presenter: rig.presenter)
    }
    for _ in 0..<1_000 where marks.calls.isEmpty { await Task.yield() }
    await ignore.undo("app|browser")
    rig.model.select("app|notes", in: .urgent)
    gate.open()
    await press.value
    #expect(ignore.entries.isEmpty)
    #expect(rig.model.selected[.urgent] == "app|notes")
}

// MARK: The shapes of real data

// The panes of the shapes that real data gives (RealShape, in
// PanelTestSupport.swift), which the prototype's data did not have: a long
// advisory title, the Homebrew group with other fixes, runtimes whose title
// does not hold the name, a command of 230 characters, and a fix with
// nothing in it. Each picture is to compare with shots/dark-tool.png: one
// short title, at most two lines of small text under it (three for the deep
// path of D), one reason box, one fix. The tables of `PanelRowsTests` hold the words and the choices of
// these panes; each test here measures one part of the drawn pane that only
// a layout shows, against the same part drawn as the rule would not have it.

/// renderRealShape draws the pane of `shape` over the Urgent app of these
/// renders, as panel-real-<name>, and gives the thing that the pane shows.
@MainActor
@discardableResult
private func renderRealShape(_ shape: RealShape, name: String) async throws -> Thing {
    try await renderPane(paneThing(shape.fields), name: "real-\(name)")
    return try realThing(shape.fields)
}

/// realThing gives the thing of `fields` over the Urgent app of these
/// renders, as the pane reads it.
private func realThing(_ fields: [String: Any]) throws -> Thing {
    try #require(try paneOutput([paneThing(fields)]).things.first)
}

/// drawnHeight lays out `view` at the width of the content of the pane on
/// the menu bar panel, and gives the height that it draws.
@MainActor
private func drawnHeight(_ view: some View) -> CGFloat {
    let width = Theme.panelWidth - Theme.listWidth - 2 * CommandBoxMeasure.paneInset
    let hosting = NSHostingView(
        rootView: view
            .frame(width: width)
            .fixedSize(horizontal: false, vertical: true)
            .environment(\.panelSurface, .menuBar))
    hosting.layoutSubtreeIfNeeded()
    return hosting.fittingSize.height
}

/// headerHeight gives the height of the header of the pane of `thing`, with
/// its links.
@MainActor
private func headerHeight(_ thing: Thing) -> CGFloat {
    drawnHeight(PaneHeader(thing: thing, eyebrow: nil, links: paneLinks(thing)))
}

// A: the header is titled by the name, so it is shorter than the header of
// the same app whose title is the sentence of the advisory (the same fields
// with an action that is not an advisory to read).
@MainActor
@Test func thePaneOfAnAdvisoryAppRenders() async throws {
    let thing = try await renderRealShape(.advisoryApp, name: "advisory-app")
    var sentence = RealShape.advisoryApp.fields
    sentence["action"] = ["type": "update_app", "title": thing.action.title, "steps": [RealShape.advisoryStep]]
    let short = headerHeight(thing)
    let long = headerHeight(try realThing(sentence))
    #expect(short < long, "the header is \(short) points tall with the name and \(long) with the sentence")
}

// B: the first other fix shows open, because the main fix has no command,
// so "Other fixes" draws taller than with that row closed by a click.
@MainActor
@Test func thePaneOfAnAdvisoryHomebrewGroupRenders() async throws {
    let fix = paneFix(try await renderRealShape(.advisoryHomebrew, name: "advisory-homebrew"))
    var closed = OtherFixFolds()
    closed.toggle(0, in: fix)
    let first = drawnHeight(FixSection(fix: fix, folds: .constant(OtherFixFolds())))
    let shut = drawnHeight(FixSection(fix: fix, folds: .constant(closed)))
    #expect(first > shut + 30, "the fix is \(first) points tall at first and \(shut) with its rows closed")
}

// C: the title of the header is the action alone, and the fix under it has
// no title of its own. The tables hold both words
// (`thePaneTitleIsShortAndNeverSaysTheNameTwice`,
// `thePaneShowsEveryFixWithItsCommands`); a header with the name in front
// of the action is one line too at this width, so no measure of the
// drawing shows the rule, and this test only draws the picture.
@MainActor
@Test func thePaneOfARuntimeWhoseTitleLacksItsNameRenders() async throws {
    _ = try await renderRealShape(.runtimeLead, name: "runtime-lead")
}

// D: the command of 230 characters is over the cap of four lines on the
// menu bar panel, so its box folds it under "Show the full command" and
// draws as tall as the box of a command twice as long.
@MainActor
@Test func thePaneOfARuntimeWithALongCommandRenders() async throws {
    let command = try await renderRealShape(.runtimeLongCommand, name: "runtime-long-command").action.command
    #expect(paneCommandIsLong(command, lineChars: commandLineChars(.pane, on: .menuBar)))
    let twice = "\(command) && \(command)"
    let folded = drawnHeight(CommandBox(command: command, copy: command))
    let longer = drawnHeight(CommandBox(command: twice, copy: twice))
    #expect(folded == longer, "the box is \(folded) points tall, and \(longer) for a command twice as long")
}

// E: no command and no step: the fix is empty, so the pane draws no "How
// to fix" with nothing under it, and the flaws follow the reason box.
@MainActor
@Test func thePaneOfARuntimeWithNoStepsRenders() async throws {
    let fix = paneFix(try await renderRealShape(.runtimeNoSteps, name: "runtime-no-steps"))
    let height = drawnHeight(FixSection(fix: fix, folds: .constant(OtherFixFolds())))
    #expect(height == 0, "the empty fix draws \(height) points")
}
