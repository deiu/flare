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
    _ thing: [String: Any], name: String, size: CGSize = PanelTheme.panelSize,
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
    model.settle(rows: presenter.panelRows(held: nil, press: nil))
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
    let tall = CGSize(width: PanelTheme.panelWidth, height: 3700)
    try await renderPane(paneThing(flaws), name: "pane-flaws-60-all-tall", size: tall) {
        $0.showAllFlaws(of: "app|browser")
    }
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
    #expect(paneCommandIsLong(long))
    try await renderPane(toolThing(command: long), name: "pane-tool-long")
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
// major version, whose fixes are steps.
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
