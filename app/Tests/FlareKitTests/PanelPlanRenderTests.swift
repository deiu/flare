import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The fix plan of a repo in the pane of the two-part panel (plan of the
// two-part panel, Task 5; Part B rows 28 to 35): the open folder at the head
// of the plan and the other folders after it in plan order (M9), the steps
// that fold, the number of the remove step in the attack tone, the commands
// with Copy, the cooldown commands, the packages with "dev", "line N" and
// "Release notes", the override snippet, the folded notes, "Optional
// check", the worktrees, the closing line, "Show N more folders" and "Show
// the first 6 folders", and the editor button of the header with its menu,
// or the "Dependabot" link with no editor. Each is
// drawn in both schemes at 780 by 580 points, to compare with the
// prototype's shots/dark-repo.png, light-repo.png and dark-mono.png. The
// names and paths are generic, because the PNG files go into Git
// (inventory-stays-on-the-mac).

/// The folder of the repo of the pictures.
private let repoFolder = "/Users/example/dev/example-repo"

/// planPackage is one package of a plan step as the engine writes it; the
/// engine leaves out the empty optional fields.
private func planPackage(
    _ name: String, _ from: String, _ to: String, via: String = "", dev: Bool = false, malicious: Bool = false,
    line: Int = 0, release: String = ""
) -> [String: Any] {
    var fields: [String: Any] = ["name": name, "from": from, "to": to]
    if !via.isEmpty { fields["via"] = via }
    if dev { fields["dev"] = true }
    if malicious { fields["malicious"] = true }
    if line > 0 {
        fields["manifest"] = "\(repoFolder)/package.json"
        fields["line"] = line
    }
    if !release.isEmpty { fields["release_url"] = release }
    return fields
}

/// rootFolder is the main folder of the plan: a remove step with the note to
/// rotate the secrets, an update with its form that keeps the cooldown, a
/// refresh with folded notes, an override and a parent, and a new major with
/// its release notes link.
private func rootFolder(sameIn: [String] = []) -> [String: Any] {
    let install = "npm install 'example-lib@4.17.21' 'example-server@4.21.2' 'example-lint-plugin@2.31.0'"
    let refreshed = ["tiny-yaml", "deep-yaml", "core-stream", "lite-yaml", "lite-retry", "core-delay", "smart-queue"]
    return [
        "folder": repoFolder, "relative": "", "tool": "npm", "lock_file": "package-lock.json",
        "closing": "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
        "same_in": sameIn,
        "steps": [
            [
                "kind": "remove",
                "title": "Remove the malicious packages, and remove or limit the packages with no fix",
                "commands": [String](),
                "notes": [
                    "Remove the malicious packages from the project, and change to a safe version if one exists.",
                    "Rotate the secrets on this Mac, because install scripts can already have run.",
                    "For a package with no fix: remove it or limit its use.",
                ],
                "packages": [
                    planPackage("evil-package", "1.0.1", "", malicious: true, line: 14),
                    planPackage("old-parser", "2.3.0", "", via: "legacy-kit"),
                ],
            ],
            [
                "kind": "update", "title": "Update the direct packages in their major version",
                "commands": [install], "notes": [String](),
                "cooldown_commands": ["\(install) --before=2026-11-14"], "cooldown_days": 14,
                "packages": [
                    planPackage("example-lib", "4.17.20", "4.17.21", line: 9),
                    planPackage("example-server", "4.18.2", "4.21.2", line: 8),
                    planPackage("example-lint-plugin", "2.27.5", "2.31.0", dev: true, line: 21),
                ],
            ],
            [
                "kind": "refresh", "title": "Refresh the indirect packages",
                "commands": ["npm update " + refreshed.map { "'\($0)'" }.joined(separator: " ")],
                "notes": [
                    "tiny-yaml and deep-yaml: Flare cannot tell whether package.json lists <name>. If it does, run npm install '<name>@<version>' instead.",
                    "If package-lock.json still has an older version of a package, update the package that brings it in (example-framework), or set it to its fixed version or later in overrides.",
                ],
                "override": "\"overrides\": {\n  \"tiny-yaml\": \"2.0.9\",\n  \"deep-yaml\": \"3.1.4\"\n}",
                "packages": refreshed.enumerated().map {
                    planPackage($1, "2.0.\($0)", "2.0.\($0 + 7)", via: "example-framework", dev: $0 == 4)
                },
            ],
            [
                "kind": "major", "title": "Move to a new major version",
                "commands": ["npm install 'example-client@1.7.4'"],
                "notes": [
                    "Read the release notes of each package first, and run your tests after this: a new major version can change how a package works."
                ],
                "packages": [
                    planPackage(
                        "example-client", "0.27.2", "1.7.4", line: 7,
                        release: "https://example.com/example-client/releases")
                ],
            ],
        ],
    ]
}

/// deployFolder is a folder of Dockerfiles with one step of notes.
private func deployFolder() -> [String: Any] {
    [
        "folder": "\(repoFolder)/deploy", "relative": "deploy", "tool": "docker", "lock_file": "",
        "closing": "Then rebuild and test the image, commit Dockerfile, and press Scan now.",
        "steps": [
            [
                "kind": "other", "title": "Move the base image to node:22", "commands": [String](),
                "notes": ["Change the FROM line of Dockerfile to node:22."],
                "packages": [planPackage("node", "18", "22")],
            ]
        ],
    ]
}

/// memberFolder is one lock folder of a monorepo: one small update step, and
/// with `remove` a remove step first.
private func memberFolder(_ index: Int, remove: Bool) -> [String: Any] {
    var steps: [[String: Any]] = []
    if remove {
        steps.append([
            "kind": "remove", "title": "Remove the malicious packages", "commands": [String](),
            "notes": [
                "Remove the malicious packages from the project, and change to a safe version if one exists.",
                "Rotate the secrets on this Mac, because install scripts can already have run.",
            ],
            "packages": [planPackage("evil-package", "1.0.1", "", malicious: true, line: 6)],
        ])
    }
    steps.append([
        "kind": "update", "title": "Update the direct packages in their major version",
        "commands": ["npm install 'example-lib@4.17.21'"], "notes": [String](),
        "packages": [planPackage("example-lib", "4.17.20", "4.17.21", line: 5)],
    ])
    return [
        "folder": "\(repoFolder)/packages/lib-\(index)", "relative": "packages/lib-\(index)", "tool": "npm",
        "lock_file": "package-lock.json",
        "closing": "Then run your tests, commit package.json and package-lock.json, and press Scan now.",
        "steps": steps,
    ]
}

/// planRepo makes the repo of the pictures with `plan`, with the reason and
/// the main action that fit the plan: by default a malicious package that
/// the plan removes.
private func planRepo(
    _ plan: [[String: Any]], reason: (String, String) = ("malicious", "Malicious package"),
    action: (String, String) = ("remove_dependency", "Remove evil-package")
) -> [String: Any] {
    [
        "id": "repo|\(repoFolder)", "place": "code", "kind": "repo", "name": "example-repo",
        "location": repoFolder, "when": "today",
        "reason": ["code": reason.0, "label": reason.1], "not_sure": false,
        "effort": ["code": "code_change", "label": "Code change"],
        "action": ["type": action.0, "title": action.1],
        "flaws": 14, "critical": 2,
        "counts": ["exploited": 0, "likely": 1, "critical": 2, "high": 4, "medium": 5, "low": 2, "unknown": 0],
        "dependabot_url": "https://example.com/example-repo/security/dependabot",
        "plan": plan,
    ]
}

/// The first Urgent update of the pictures, so the repo is the second row
/// and its pane has no "Do this first", as the prototype's #repo.
private func firstUpdate() -> [String: Any] {
    [
        "id": "app|browser", "place": "mac", "kind": "app", "name": "Example Browser",
        "location": "/Applications/Example Browser.app", "when": "today",
        "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
        "effort": ["code": "relaunch", "label": "Relaunch, 1 min"],
        "action": ["type": "update_app", "title": "Update Example Browser to 142.0", "steps": ["Open Example Browser."]],
        "flaws": 1, "critical": 1,
    ]
}

/// The engine's sentences of the reasons.
private let planTexts: [String: String] = [
    "exploited": "Attackers use a flaw here now. Update today.",
    "malicious": "This package was published to steal data or run harmful code. Remove it today.",
    "critical": "A flaw here has the highest severity.",
]

/// Claude Desktop, so the action bar shows "Open in Claude" with "Copy
/// prompt" in its menu (R750); the path is not read.
private let claudeDesktop = AgentApp(
    kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))

private let grokBuildApp = AgentApp(
    kind: .grokBuild, name: "Grok Build", url: URL(fileURLWithPath: "/Applications/Grok Build.app"))

/// editorChooser is a chooser on a fake Mac that lists `names` as editors of
/// the folder and of plain text, the first used last, and a dictionary store
/// keeps the choices, so a render reads nothing of this Mac and writes
/// nothing to it.
private func editorChooser(_ names: [String]) -> EditorChooser {
    let urls = names.map { URL(fileURLWithPath: "/Applications/\($0).app") }
    var mac = FakeMac(apps: urls, textApps: urls)
    for (url, name) in zip(urls, names) { mac.ids[url.path] = "com.example.\(name.filter(\.isLetter).lowercased())" }
    if let first = urls.first { mac.used[first.path] = Date(timeIntervalSince1970: 1_793_000_000) }
    return EditorChooser(environment: mac, store: DictStore())
}

/// renderPlan draws the panel with the repo `repo` selected in the Urgent
/// tab, after `firstUpdate`, two minutes after the scan. `start` opens steps
/// and folds for the picture, as a person's clicks would.
@MainActor
@discardableResult
private func renderPlan(
    _ repo: [String: Any], name: String, chooser: EditorChooser? = nil, agents: [AgentApp] = [claudeDesktop],
    start: PlanPaneStart? = nil, size: CGSize = Theme.panelSize, ignore: IgnoreController? = nil,
    checks: CheckController? = nil
) async throws -> Thing {
    let (view, thing) = try planPanel(
        repo, chooser: chooser, agents: agents, start: start, ignore: ignore, checks: checks)
    try await renderPanel(view, name: name, size: size)
    return thing
}

/// planPanel builds the panel of `renderPlan` without drawing it, so the
/// homepage picture of a plan (`sitePlanPanel`) shows the same state.
@MainActor
private func planPanel(
    _ repo: [String: Any], chooser: EditorChooser? = nil, agents: [AgentApp] = [claudeDesktop],
    start: PlanPaneStart? = nil, ignore: IgnoreController? = nil, checks: CheckController? = nil
) throws -> (view: some View, thing: Thing) {
    let body: [String: Any] = [
        "schema": 4, "generated": "2026-11-28T09:39:00Z", "texts": planTexts, "things": [firstUpdate(), repo],
    ]
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let model = PanelModel()
    settlePanel(model, presenter: presenter)
    let thing = try #require(output.things.first { $0.kind == "repo" })
    model.select(thing.id, in: .urgent)
    var view = PanelView(
        presenter: presenter, model: model, now: now, scanNow: {}, chooser: chooser,
        agentChooser: agents.isEmpty ? nil : testAgentChooser(agents),
        ignore: ignore, checks: checks)
    view.exists = { _ in true }
    return (view.environment(\.planPaneStart, start), thing)
}

/// sitePlanPanel is the panel of the `plan` render, for the picture of the
/// homepage (`writeTheSiteImages`): a repo with a plan of two folders, the
/// remove step open.
@MainActor
func sitePlanPanel() throws -> some View {
    try planPanel(planRepo([rootFolder(), deployFolder()])).view
}

// A repo with a plan of two folders, as the prototype's #repo: the first
// folder open with its four step rows and the remove step open, with the
// note to rotate the secrets and the malicious package; the second folder one
// row. With no editor the header has the "Dependabot" link, and with Claude
// Desktop the action bar has "Open in Claude", whose menu copies the plan
// prompt (R750).
@MainActor
@Test func thePaneOfARepoWithAPlanRenders() async throws {
    try await renderPlan(planRepo([rootFolder(), deployFolder()]), name: "plan")
}

// The action bar at the least width that `panelSize` gives (692 points,
// M20): "Ignore", "Check again" and the split "Open in Claude" with its menu,
// in a pane of 388 points. The read of the bar is by eye.
@MainActor
@Test func theFullActionBarRendersAtTheLeastWidth() async throws {
    let ignore = IgnoreController(
        runner: FakeMarks(), store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { walkStart },
        sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
    try await renderPlan(
        planRepo([rootFolder(), deployFolder()]), name: "plan-bar-narrow", size: CGSize(width: 692, height: 580),
        ignore: ignore, checks: CheckController(checker: PanelResultChecker(.locked)))
    try await renderPlan(
        planRepo([rootFolder(), deployFolder()]), name: "plan-bar-narrow-grok",
        agents: [grokBuildApp, claudeDesktop], size: CGSize(width: 692, height: 580),
        ignore: ignore, checks: CheckController(checker: PanelResultChecker(.locked)))
}

// Steps 2, 3 and 4 open, with their folds open: the command and the form
// that keeps the cooldown of 14 days with their Copy, the packages with
// "dev" and the "line N" links of the chosen editor (step 2); the refresh
// with its folded notes, the override snippet and "Show all 7 packages"
// (step 3); the new major with "Release notes" on its package (step 4). The
// pictures are tall, so they show the whole open step under the pane's top.
@MainActor
@Test(arguments: [1, 2, 3])
func theOpenStepsOfThePlanRender(step: Int) async throws {
    let plan = [rootFolder(sameIn: ["example-repo-feature"]), deployFolder()]
    let thing = try renderPlanThing(plan)
    var steps = PlanStepFolds(folders: thing.plan)
    steps.open(folder: 0, step: step)
    try await renderPlan(
        planRepo(plan), name: "plan-step\(step + 1)", chooser: editorChooser(["Example Editor"]),
        start: PlanPaneStart(steps: steps, foldsOpen: true), size: CGSize(width: Theme.panelWidth, height: 1300))
}

/// renderPlanThing decodes the repo of `plan` without drawing, so a test can
/// make the state of its steps.
private func renderPlanThing(_ plan: [[String: Any]]) throws -> Thing {
    let body: [String: Any] = ["schema": 4, "generated": "2026-11-28T09:39:00Z", "things": [planRepo(plan)]]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body)).things[0]
}

// A monorepo of 24 lock folders, as the prototype's #mono, whose plan
// removes a malicious package: the first folder with a remove step (lib-3)
// is open at the head of the plan with its remove step, the other folders of
// the first 6 follow as rows, lib-5 says "· remove" on its folded row, and
// the row "Show 18 more folders" holds the others (M9). A tall picture shows
// the rest of the pane under it. When the only remove step is in lib-12,
// that folder heads the plan, so the malicious package is in view at once,
// and the row says "Show 17 more folders". After the press every folder
// shows, and the row reads "Show the first 6 folders".
@MainActor
@Test func aPlanOf24FoldersShowsSixAndTheRestBehindARow() async throws {
    let plan = (1...24).map { memberFolder($0, remove: [3, 5].contains($0)) }
    let repo = planRepo(plan)
    try await renderPlan(repo, name: "plan-folded")
    try await renderPlan(
        repo, name: "plan-folded-tall", size: CGSize(width: Theme.panelWidth, height: 1200))
    try await renderPlan(
        repo, name: "plan-folded-all", start: PlanPaneStart(showsAll: true),
        size: CGSize(width: Theme.panelWidth, height: 1900))
    let late = (1...24).map { memberFolder($0, remove: $0 == 12) }
    try await renderPlan(planRepo(late), name: "plan-folded-late")
}

// A refresh of 85 packages, as a real scan gave: the command of about 1,200
// characters shows 4 lines and "Show the full command", the step shows 4
// packages and "Show all 85 packages", and the override snippet of 87 lines
// shows 4 lines and "Show the full snippet" (Part B rows 33 and 35).
@MainActor
@Test func aStepOf85PackagesIsCappedInThePane() async throws {
    let names = (1...85).map { "transitive-package-\($0)" }
    let override = "\"overrides\": {\n" + names.map { "  \"\($0)\": \"1.0.1\"" }.joined(separator: ",\n") + "\n}"
    let folder: [String: Any] = [
        "folder": repoFolder, "relative": "", "tool": "npm", "lock_file": "package-lock.json",
        "closing": "Then run your tests, commit package-lock.json, and press Scan now.",
        "steps": [
            [
                "kind": "refresh", "title": "Refresh the indirect packages",
                "commands": ["npm update " + names.map { "'\($0)'" }.joined(separator: " ")],
                "notes": [
                    "If package-lock.json still has an older version of a package, update the package that brings it in (example-framework), or set it to its fixed version or later in overrides."
                ],
                "override": override,
                "packages": names.map { planPackage($0, "1.0.0", "1.0.1", via: "example-framework") },
            ]
        ],
    ]
    let repo = planRepo(
        [folder], reason: ("critical", "Critical flaw"), action: ("bump_dependency", "Update transitive-package-1"))
    try await renderPlan(
        repo, name: "plan-long", start: PlanPaneStart(foldsOpen: true),
        size: CGSize(width: Theme.panelWidth, height: 1000))
    // After "Show all 85 packages": every package line, and under them the
    // folded notes and the override.
    try await renderPlan(
        repo, name: "plan-long-all", start: PlanPaneStart(showsAll: true),
        size: CGSize(width: Theme.panelWidth, height: 3800))
}

// A pip folder (R176): the step changes the pins and has no command, so its
// notes stay open, and its check shows after them under "Optional check"
// with a Copy button.
@MainActor
@Test func theCheckOfAPipStepRendersInThePane() async throws {
    let folder: [String: Any] = [
        "folder": repoFolder, "relative": "", "tool": "pip", "lock_file": "requirements.txt",
        "closing": "Then run your tests, commit requirements.txt, and press Scan now.",
        "steps": [
            [
                "kind": "update", "title": "Change the pins in requirements.txt", "commands": [String](),
                "notes": [
                    "example-templates and example-http: Change the pin of <name> in requirements.txt to <name>==<version>.",
                    "Optional check, after the change: run the check in the virtual environment of this project. Outside one, pip changes the Python of this Mac, or fails on Homebrew Python.",
                ],
                "checks": ["pip install -r 'requirements.txt'"],
                "packages": [
                    planPackage("example-templates", "3.1.2", "3.1.6"), planPackage("example-http", "2.31.0", "2.32.4"),
                ],
            ]
        ],
    ]
    let repo = planRepo(
        [folder], reason: ("critical", "Critical flaw"), action: ("bump_dependency", "Update example-templates to 3.1.6"))
    try await renderPlan(repo, name: "plan-pip")
}

// The editor button of the header (Part B rows 28 and 29): "Open in Example
// Editor" with the arrow of its menu, which holds the other editor and "Open
// Dependabot on GitHub", so the header has no "Dependabot" link. The list is
// loaded after the pane shows. With no editor the header keeps the
// "Dependabot" link, and with no Claude Desktop the action bar has "Copy
// prompt".
@MainActor
@Test func theEditorButtonOfARepoRenders() async throws {
    let repo = planRepo([rootFolder(), deployFolder()])
    try await renderPlan(repo, name: "plan-editor", chooser: editorChooser(["Example Editor", "Second Editor"]))
    try await renderPlan(repo, name: "plan-no-editor", chooser: editorChooser([]), agents: [])
}

// An editor with a very long name: the words of the editor button are cut
// in the middle on one line, so the link row is never wider than the pane;
// the tooltip keeps the whole name (review finding 13).
@MainActor
@Test func aLongEditorNameIsCutInTheMiddle() async throws {
    let name = "Example Editor With A Very Long Name That Would Not Fit In The Header Of The Pane"
    try await renderPlan(
        planRepo([rootFolder(), deployFolder()]), name: "plan-editor-long", chooser: editorChooser([name, "Second Editor"]))
}
