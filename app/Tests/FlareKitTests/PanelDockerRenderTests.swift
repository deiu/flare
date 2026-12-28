import AppKit
import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The pane of the Docker group (plan of the two-part panel, Task 6; Part B
// rows 9, 23, 24, 25 and 35): the summary line, the sections with their
// entries, one entry open with its commands, steps, buttons and flaws, the
// row of the images that Flare cannot check, Docker off, the ignored entries,
// the result of an entry that left, and a group with no entry left to show.
// Each is drawn in both schemes, to compare with the prototype's
// shots/dark-docker.png. The names are generic, because the PNG files go into
// Git (inventory-stays-on-the-mac); the fixture's paths are under /tmp.

/// The engine's sentences of the reasons of these renders.
private let dockerTexts: [String: String] = [
    "exploited": "Attackers use a flaw here now. Update today.",
    "critical": "A flaw here has the highest severity.",
]

/// Claude Desktop, so the action bar shows "Open in Claude", as the
/// prototype's picture; the path is not read.
private let claudeDesktop = AgentApp(
    kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))

/// otherThing makes a generic app of the list, so the group row is not
/// alone in its tab.
private func otherThing(_ id: String, name: String, when: String, code: String, label: String) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "app", "name": name, "location": "/Applications/\(name).app",
        "when": when, "reason": ["code": code, "label": label], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": "Update \(name)", "steps": ["Open \(name), then update it."]],
        "flaws": 1, "critical": 0,
    ]
}

/// dockerJSON is the Docker fixture as JSON, with Docker off and an ignored
/// entry when asked, and two generic apps after the group: one Urgent, one
/// High.
private func dockerJSON(dockerOff: Bool = false, ignored: Bool = false) throws -> [String: Any] {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    if dockerOff {
        var docker = try #require(things[0]["docker"] as? [String: Any])
        docker["docker_off"] = true
        docker["not_checked"] = [Any]()
        things[0]["docker"] = docker
    }
    things += [
        otherThing("app|notes", name: "Example Notes", when: "today", code: "critical", label: "Critical flaw"),
        otherThing("app|editor", name: "Example Editor", when: "this_week", code: "security_fix", label: "Security fix"),
    ]
    json["things"] = things
    json["texts"] = dockerTexts
    if ignored {
        json["ignored"] = [
            ["id": "docker|containers|cache:7", "place": "mac", "kind": "docker_entry", "name": "cache:7",
             "location": "", "when": "this_week", "ignored_at": "2026-11-10T09:00:00Z", "by_agent": false],
            ["id": "docker|compose|queue:3", "place": "mac", "kind": "docker_entry", "name": "queue:3",
             "location": "", "when": "later", "ignored_at": "2026-11-11T09:00:00Z", "by_agent": true],
            // An app that the person ignored, which shows only in the
            // Ignored list and not in the pane of the group.
            ["id": "app|old", "place": "mac", "kind": "app", "name": "Example Old",
             "location": "", "when": "this_week", "ignored_at": "2026-11-12T09:00:00Z", "by_agent": false],
        ]
    }
    return json
}

/// withoutEntry takes the entry `id` out of the containers of the group in
/// `json`, and out of its order, as a scan after its fix gives it.
private func withoutEntry(_ id: String, in json: [String: Any]) throws -> [String: Any] {
    var json = json
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    let containers = try #require(docker["containers"] as? [[String: Any]])
    docker["containers"] = containers.filter { ($0["id"] as? String) != id }
    docker["order"] = try #require(docker["order"] as? [String]).filter { $0 != id }
    things[0]["docker"] = docker
    json["things"] = things
    return json
}

/// keepingOnly keeps the entries of the group in `json` whose IDs are in
/// `ids`, in every list and in the order.
private func keepingOnly(_ ids: Set<String>, in json: [String: Any]) throws -> [String: Any] {
    var json = json
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    for list in ["containers", "no_fix", "unused"] {
        let entries = try #require(docker[list] as? [[String: Any]])
        docker[list] = entries.filter { ids.contains($0["id"] as? String ?? "") }
    }
    var repos = try #require(docker["repos"] as? [[String: Any]])
    for r in repos.indices {
        var lines = try #require(repos[r]["lines"] as? [[String: Any]])
        for l in lines.indices {
            let entries = try #require(lines[l]["entries"] as? [[String: Any]])
            lines[l]["entries"] = entries.filter { ids.contains($0["id"] as? String ?? "") }
        }
        repos[r]["lines"] = lines.filter { !(($0["entries"] as? [Any])?.isEmpty ?? true) }
    }
    docker["repos"] = repos.filter { !(($0["lines"] as? [Any])?.isEmpty ?? true) }
    docker["order"] = try #require(docker["order"] as? [String]).filter { ids.contains($0) }
    things[0]["docker"] = docker
    json["things"] = things
    return json
}

/// dockerAdviceOutput is the Docker fixture with the entries of the Docker
/// pull advice (R689: a tag to move and a copy to wait for, with no
/// command), of a Compose base file (R707: one command for each project
/// file, and no command with a step in words) and of a very long image name.
/// The tag to move is the main entry, unless `main` names another entry to
/// put first in the engine's order.
private func dockerAdviceJSON(main: String? = nil) throws -> [String: Any] {
    var json = try dockerJSON()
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
            // One flaw, as the engine gives it: the flaw list holds an item
            // for each flaw, and the counts match it.
            "flaws": 1, "critical": 0, "finding_keys": ["k|\(id)"],
            "flaw_list": [
                [
                    "id": "CVE-2026-\(1000 + id.count)", "title": "example: test flaw in the image of the entry",
                    "level": "high", "exploited": true, "likely": false, "fixed": "1.2", "url": "",
                ]
            ],
            "counts": ["exploited": 1, "likely": 0, "critical": 0, "high": 1, "medium": 0, "low": 0, "unknown": 0],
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
        longEntryID, kind: "containers",
        title: "Pull registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821 and start its containers again",
        effort: ("rebuild_from_upstream_mirror", "Rebuild from the upstream mirror first"), steps: [],
        commands: [("", "docker pull 'registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821'")],
        containers: (1...7).map { ["name": "service-worker-\($0)", "state": $0 % 2 == 0 ? "exited" : "running"] })
    var containers = try #require(docker["containers"] as? [[String: Any]])
    containers.insert(move, at: 0)
    docker["containers"] = containers + [wait, twoFiles, baseFile, long]
    var order = try #require(docker["order"] as? [String])
    order.insert("docker|containers|node:16", at: 0)
    order += ["docker|compose|cache:2", "docker|compose|base:3", "docker|compose|base:4", longEntryID]
    if let main {
        order = [main] + order.filter { $0 != main }
    }
    docker["order"] = order
    things[0]["docker"] = docker
    json["things"] = things
    return json
}

private let longEntryID =
    "docker|containers|registry.example.com:5000/platform/team/service-with-a-long-name:2026.11.16-build.4821"

/// DockerRig is the panel of the Docker group: the presenter that shows the
/// output, the model with the group row selected by the person, and an
/// ignore controller whose note never goes by itself.
@MainActor
private struct DockerRig {
    let presenter = Presenter()
    let model = PanelModel()
    let output: ScanOutput
    let now: Date
    let ignore: IgnoreController

    init(_ json: [String: Any], marks: FakeMarks = FakeMarks()) throws {
        output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
        now = output.generated.addingTimeInterval(120)
        let now = now
        ignore = IgnoreController(
            runner: marks, store: DictStore(), calendar: Calendar(identifier: .gregorian), now: { now },
            sleep: { try await ManualSleep().sleep($0) }, scanNow: {})
        presenter.apply(.output(output), now: now)
        // The pane shows the tab of the group, which is not Urgent when the
        // group holds only Low entries.
        if let tab = presenter.dockerGroup("docker")?.tab, tab != presenter.shownTab {
            presenter.chooseTab(tab)
        }
        settle()
        model.select("docker", in: presenter.shownTab)
    }

    var group: ShownDockerGroup {
        get throws { try #require(presenter.dockerGroup("docker")) }
    }

    /// settle fits the selection to the rows, as `PanelView` does at each
    /// change of the rows.
    func settle(checks: CheckController? = nil) {
        settlePanel(model, presenter: presenter)
    }

    func view(checks: CheckController? = nil) -> PanelView {
        var view = PanelView(
            presenter: presenter, model: model, now: now, scanNow: {},
            agentChooser: testAgentChooser([claudeDesktop]), ignore: ignore,
            checks: checks)
        view.exists = { _ in true }
        return view
    }

    /// listen gives the presenter the pending ignores and settles at each
    /// change of the entries, as the app does.
    func listen() -> AnyObject {
        let presenter = presenter
        let model = model
        return ignore.$entries.sink { entries in
            presenter.setPending(entries)
            settlePanel(model, presenter: presenter)
        } as AnyObject
    }
}

/// A taller panel, for a state at the end of the pane: the whole pane shows.
private let tallPanel = CGSize(width: Theme.panelWidth, height: 1_400)

/// The panel of the pull advice, whose group has many entries: tall enough
/// that each open entry shows whole.
private let advicePanel = CGSize(width: Theme.panelWidth, height: 2_200)

/// afterFix is `json` after a scan where the fix of the entry `id` took it
/// out of the group, with its done row, as the check of the entry gives it.
private func afterFix(of id: String, name: String, in json: [String: Any]) throws -> ScanOutput {
    var after = try withoutEntry(id, in: json)
    after["generated"] = "2026-11-16T09:10:00Z"
    after["done"] = [
        ["id": id, "name": name, "place": "mac", "kind": "docker_entry", "when": "today",
         "done_at": "2026-11-16T09:09:00Z", "finding_count": 1]
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: after))
}

/// withEntryFields sets `fields` on the entry `id` of the containers of the
/// group in `json`.
private func withEntryFields(_ fields: [String: Any], on id: String, in json: [String: Any]) throws -> [String: Any] {
    var json = json
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    var containers = try #require(docker["containers"] as? [[String: Any]])
    let index = try #require(containers.firstIndex { ($0["id"] as? String) == id })
    containers[index].merge(fields) { _, new in new }
    docker["containers"] = containers
    things[0]["docker"] = docker
    json["things"] = things
    return json
}

// The group as the pane opens it: its name and summary line, the reason of
// its main entry, the sections in the order of R569 with their entries, the
// main entry open (M8), the row of the images that Flare cannot check, and
// the bar with no Ignore (M2), "Check again" and "Open in Claude" of the main
// entry. Then the same pane tall, so the sections under the fold show.
@MainActor
@Test func thePaneOfTheDockerGroupRenders() async throws {
    let rig = try DockerRig(try dockerJSON())
    #expect(rig.model.dockerState(of: "docker").open == .main)
    let checks = CheckController(checker: PanelResultChecker(.locked))
    try await renderPanel(rig.view(checks: checks), name: "docker")
    try await renderPanel(rig.view(checks: checks), name: "docker-whole", size: tallPanel)
}

// The third entry open after a click (mockup 5.1): its commands with Copy and
// "In <folder>", its buttons and its flaws, and the main entry closed.
@MainActor
@Test func anOpenEntryRendersInPlace() async throws {
    let rig = try DockerRig(try dockerJSON())
    let group = try rig.group
    // The third entry of the order of the view, unless it is the main entry,
    // which is open already; then the next one.
    let third = group.entries[2].id == group.main.id ? group.entries[3] : group.entries[2]
    rig.model.openEntry(.entry(third.id), of: "docker")
    try await renderPanel(rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "docker-open")
}

// The row of the images that Flare cannot check, open: each FROM line with
// its Dockerfile and its pull command (R565), with no entry open.
@MainActor
@Test func theRowOfTheImagesThatFlareCannotCheckOpens() async throws {
    let rig = try DockerRig(try dockerJSON())
    rig.model.setDockerState(DockerViewState(open: .none, notCheckedOpen: true), of: "docker")
    try await renderPanel(rig.view(), name: "docker-not-checked-open", size: tallPanel)
}

// An entry's own "Check again" runs on that entry, with no tab and no group:
// nothing is held, the press of the bar and the selection stay, and its
// state is under its own ID. When the fix takes the entry out of the group,
// its result shows at the top of the pane (R697, `docker-group-fixed-at-top`).
@MainActor
@Test func anEntryCheckRunsOnTheEntryAndItsLostResultShowsAtTheTop() async throws {
    let json = try dockerJSON()
    let rig = try DockerRig(json)
    let entry = try #require(rig.presenter.thing("docker")?.docker?.containers.first { $0.id == "docker|compose|db:1" })
    #expect(try rig.group.main.id != entry.id)
    var after = try withoutEntry(entry.id, in: json)
    after["generated"] = "2026-11-16T09:10:00Z"
    after["done"] = [
        ["id": entry.id, "name": entry.name, "place": "mac", "kind": "docker_entry", "when": "this_week",
         "done_at": "2026-11-16T09:09:00Z", "finding_count": 1]
    ]
    let fixed = try decodeScanOutput(JSONSerialization.data(withJSONObject: after))
    let presenter = rig.presenter
    let now = rig.now
    let checks = CheckController(
        checker: PanelResultChecker(.output(fixed)) { presenter.apply(.output(fixed), now: now.addingTimeInterval(600)) })
    let presses = rig.model.presses
    await pressEntryCheck(
        entry, group: "docker", tab: rig.presenter.shownTab, model: rig.model, checks: checks, presenter: rig.presenter)
    rig.settle(checks: checks)
    #expect(checks.held == nil)
    #expect(checks.state(for: entry.id) == .done(.fixed, name: entry.name, imagesLeft: nil))
    #expect(checks.state(for: try rig.group.main.id) == nil)
    #expect(rig.model.presses == presses)
    #expect(rig.model.selected[rig.presenter.shownTab] == "docker")
    #expect(rig.model.dockerState(of: "docker").checked?.id == entry.id)
    try await renderPanel(rig.view(checks: checks), name: "docker-fixed-at-top")
}

// The entries of the pull advice and of a Compose base file, each open: a
// tag to move with its steps and no command, two commands for two project
// files, a copy to wait for, a base file with its step in words, and a very
// long image name with an effort label of a code that this app does not know.
@MainActor
@Test func theEntriesOfThePullAdviceRender() async throws {
    let rig = try DockerRig(try dockerAdviceJSON())
    #expect(try rig.group.main.id == "docker|containers|node:16")
    for (id, name) in [
        ("docker|containers|node:16", "docker-advice-move"), ("docker|compose|base:3", "docker-advice-files"),
        ("docker|compose|cache:2", "docker-advice-wait"), ("docker|compose|base:4", "docker-advice-base-file"),
        (longEntryID, "docker-advice-long"),
    ] {
        rig.model.openEntry(.entry(id), of: "docker")
        try await renderPanel(rig.view(), name: name, size: advicePanel)
    }
}

/// manyDockerfilesJSON is the Docker fixture in the shape of the group in
/// the owner's report of 2026-12-01, with generic names: Dockerfile entries
/// in three repos (2, 2 and 6), each an out of support base image whose long
/// path wraps the second line of its row, and after them the containers,
/// where the main entry is, a pull entry that heads the engine's order. So
/// the head of the main entry is about 1,000 points down a pane that shows
/// 526 points.
private func manyDockerfilesJSON() throws -> [String: Any] {
    var json = try dockerJSON()
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    func line(repo: String, path: String, from: String, to: String) -> [String: Any] {
        let dockerfile = "\(repo)/\(path)"
        let id = "docker|from|\(dockerfile)|1|\(from)|tag"
        let action: [String: Any] = [
            "type": "rebuild_image", "title": "Rebuild on \(to)", "command": "",
            "steps": ["Change FROM \(from) to FROM \(to) in \(dockerfile)."],
        ]
        let entry: [String: Any] = [
            "id": id, "place": "code", "kind": "docker_entry", "name": from, "location": dockerfile, "when": "later",
            "reason": ["code": "out_of_support", "label": "Out of support"], "not_sure": false,
            "effort": ["code": "code_change", "label": "Code change"], "action": action, "actions": [action],
            "flaws": 1, "critical": 0, "finding_keys": ["eol|\(id)"],
            "counts": ["exploited": 0, "likely": 0, "critical": 0, "high": 0, "medium": 0, "low": 0, "unknown": 1],
            "flaw_list": [
                [
                    "id": "eol:\(from)", "title": "\(from) is out of support", "level": "unknown", "exploited": false,
                    "likely": false, "fixed": to, "url": "", "attack_url": "",
                ]
            ],
            "docker_entry": [
                "entry": "from_tag", "dockerfile": dockerfile, "repo": repo, "ref": from, "stage": "shipped",
                "stage_id": "1", "commands": [Any](),
            ],
        ]
        return ["dockerfile": dockerfile, "stage_id": "1", "ref": from, "stage": "shipped", "entries": [entry]]
    }
    func repo(_ name: String, _ lines: [(String, String, String)]) -> [String: Any] {
        let location = "/tmp/flare-fixture/010/\(name)"
        return [
            "name": name, "location": location,
            "lines": lines.map { line(repo: location, path: $0.0, from: $0.1, to: $0.2) }, "built": [Any](),
        ]
    }
    let services = ["scheduler", "worker", "indexer"].flatMap { name in
        [
            ("services/\(name)/cmd/\(name)/Dockerfile", "alpine:3.18", "alpine:3.22"),
            ("services/\(name)/cmd/\(name)/Dockerfile.build", "golang:1.21-alpine", "golang:1.25-alpine"),
        ]
    }
    docker["repos"] = [
        repo(
            "site",
            [
                ("services/gateway/cmd/gateway/Dockerfile", "alpine:3.17", "alpine:3.22"),
                ("Dockerfile", "node:18-alpine", "node:22-alpine"),
            ]),
        repo(
            "tools",
            [
                ("example-service/cmd/example-service/Dockerfile", "alpine:3.18", "alpine:3.22"),
                ("example-service/cmd/example-service/Dockerfile.build", "golang:1.21-alpine", "golang:1.25-alpine"),
            ]),
        repo("platform", services),
    ]
    // The order keeps the entries that are still in the group; its first, a
    // container entry with the effort "Pull", is the main entry.
    docker["order"] = try #require(docker["order"] as? [String]).filter { !$0.hasPrefix("docker|from|") }
    docker["not_checked"] = [Any]()
    things[0]["docker"] = docker
    json["things"] = things
    return json
}

// The owner's rule of 2026-12-01: "When starting the app, the lists should
// always scroll to the top. Right now the right panel doesn't start from
// the top." So the pane of the Docker group is at rest at its top each time
// it shows for a selection, also when its main entry is far down and open
// (R837). The panel opens as the app opens it after a launch: no row is
// selected before, the first settle of the root selects the group row, and
// the pane of that selection shows for the first time. The second row then
// selects another row and the group row again, as a click does: the pane of
// each selection is a new view, so a fix for the launch only fails it. A
// scroll of the first appear to the open entry (R697, controller ruling 1)
// leaves the pane 555.5 points down, with its header and its reason box out
// of sight.
@MainActor
@Test(arguments: ["at the first open", "when the group row is selected from another row"])
func thePaneOfTheDockerGroupStartsAtItsTop(when: String) async throws {
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: try manyDockerfilesJSON()))
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(120)
    presenter.apply(.output(output), now: now)
    let main = try #require(presenter.dockerGroup("docker")).main
    #expect(main.dockerEntry?.entry == "containers", "the main entry is not under the Dockerfile entries")
    let model = PanelModel()
    var view = PanelView(presenter: presenter, model: model, now: now, scanNow: {})
    view.exists = { _ in true }
    let hosted = await HostedPanel(openedAsThePanel: view)
    let tab = presenter.shownTab
    #expect(model.selected[tab] == "docker", "the first settle did not select the group row")
    if when == "when the group row is selected from another row" {
        let other = try #require(presenter.screen.tabs[tab]?.first { $0 != "docker" })
        model.select(other, in: tab)
        await hosted.turns()
        model.select("docker", in: tab)
        await hosted.turns()
    }
    #expect(model.dockerState(of: "docker").open == .main, "the main entry is not open")
    let scroll = try #require(paneScrollView(in: hosted.hosting))
    // At rest the clip view starts above the content by the top margin of
    // the fade (`scrollEdgeFade`), as the lists of
    // `theFirstOpenLeavesInSightWhatIsInSight` do.
    let fromTop = scroll.contentView.bounds.minY
    #expect(scroll.documentView?.isFlipped == true)
    #expect(
        fromTop == -ScrollFade.topHeight,
        "\(when): the pane is scrolled \(fromTop + ScrollFade.topHeight) points down from its top")
    // A scroll with no anchor moves nothing when its row is in sight, so
    // the place above proves the rule only while the head of the main
    // entry is below the part of the pane that shows at rest (from the top
    // margin down, whatever place the pane has now).
    let head = try await manyDockerfilesMainHead(main: main.id)
    #expect(
        head > scroll.contentView.bounds.height - ScrollFade.topHeight,
        "the head of the main entry, \(head) points down, is in sight at rest, so a scroll to it would move nothing")
}

/// manyDockerfilesMainHeadY is the measure of the head of the main entry of
/// `manyDockerfilesJSON`, made once for both rows of
/// `thePaneOfTheDockerGroupStartsAtItsTop`, because `entryHeadY` draws two
/// tall panels.
@MainActor private var manyDockerfilesMainHeadY: Task<CGFloat, any Error>?

/// manyDockerfilesMainHead gives how far down the content of the pane the
/// head of the main entry `main` of `manyDockerfilesJSON` is (`entryHeadY`).
@MainActor
private func manyDockerfilesMainHead(main: Thing.ID) async throws -> CGFloat {
    if let measure = manyDockerfilesMainHeadY {
        return try await measure.value
    }
    let measure = Task { try await entryHeadY(try manyDockerfilesJSON(), entry: main) }
    manyDockerfilesMainHeadY = measure
    return try await measure.value
}

/// ClickCase is one row of the table of a click on a notification of a
/// Docker entry: where the panel is when the click comes.
private enum ClickCase: Sendable {
    /// The pane of the group shows already.
    case paneShows
    /// The panel shows another row of the tab, so the pane of the group
    /// shows first with the click.
    case otherRowShows
    /// The panel is closed, and the click opens it.
    case panelClosed
}

// A click on a notification of an entry opens it in the pane of the group
// and brings its head into sight (M15, `settleAndShow`, `PanelModel.reveal`),
// though the pane starts at its top (R837). The entry is far down the pane:
// its head is out of sight before the click and in sight after it. The click
// goes through the view's own trigger, so the request to scroll comes from
// the click path, as in the app, and the pane takes it once. While another
// row shows, the request comes before the pane of the group, which takes it
// at its first appear (`initial: true`); with no initial run, that row
// fails. The closed panel opens as the app opens it, through the panel of 1
// by 1 point, with the group row selected, so the pane of the group shows
// before the settle of the open takes the click.
@MainActor
@Test(arguments: [
    ("the pane of the group shows", ClickCase.paneShows),
    ("another row of the tab shows", ClickCase.otherRowShows),
    ("the panel is closed", ClickCase.panelClosed),
])
fileprivate func aClickOnANotificationOfAnEntryBringsItsHeadIntoSight(name: String, at place: ClickCase) async throws {
    let json = try dockerAdviceJSON()
    let entry = "docker|unused"
    let head = try await entryHeadY(json, entry: entry)
    let rig = try DockerRig(json)
    #expect(try rig.group.main.id != entry)
    let tab = rig.presenter.shownTab
    let shown: HostedPanel
    switch place {
    case .paneShows:
        shown = await HostedPanel(rig.view())
        let before = try #require(paneScrollView(in: shown.hosting))
        #expect(!showsInSight(head, in: before), "\(name): the head of the entry is in sight before the click")
        rig.model.show(thing: entry)
    case .otherRowShows:
        let other = try #require(rig.presenter.screen.tabs[tab]?.first { $0 != "docker" })
        rig.model.select(other, in: tab)
        shown = await HostedPanel(rig.view())
        rig.model.show(thing: entry)
    case .panelClosed:
        rig.model.show(thing: entry)
        shown = await HostedPanel(openedAsThePanel: rig.view())
    }
    await shown.turns()
    await eventually("the click resolves") { rig.model.clicked == nil }
    #expect(rig.model.selected[tab] == "docker", "\(name)")
    #expect(rig.model.dockerState(of: "docker").open == .entry(entry), "\(name)")
    #expect(rig.model.reveal == nil, "\(name): the pane did not take the request")
    let after = try #require(paneScrollView(in: shown.hosting))
    #expect(showsInSight(head, in: after), "\(name): the head of the entry is not in sight after the click")
}

/// entryHeadY gives how far down the content of the pane of the Docker
/// group a point of the head of `entry` is, with that entry open: the first
/// row of pixels of the pane that changes when the entry opens (the arrow
/// of its head turns), in a panel tall enough that the pane does not
/// scroll. SwiftUI gives a test no frame of a view inside the pane, and an
/// open changes nothing above the head of the entry.
@MainActor
private func entryHeadY(_ json: [String: Any], entry: Thing.ID) async throws -> CGFloat {
    let size = CGSize(width: Theme.panelWidth, height: 3_000)
    let rect = PanelRegion.pane.rect(in: size)
    let closedRig = try DockerRig(json)
    closedRig.model.openEntry(.none, of: "docker")
    let closed = try await HostedPanel(closedRig.view(), size: size).image(of: rect)
    let openRig = try DockerRig(json)
    openRig.model.openEntry(.entry(entry), of: "docker")
    let hosted = await HostedPanel(openRig.view(), size: size)
    let open = try await hosted.image(of: rect)
    let scroll = try #require(paneScrollView(in: hosted.hosting))
    let document = try #require(scroll.documentView)
    #expect(document.isFlipped)
    #expect(document.frame.height <= scroll.contentView.bounds.height, "the tall pane scrolls")
    let row = try #require(firstChangedRow(closed, open), "the open changes no pixel of the pane")
    let frame = hosted.hosting.convert(scroll.bounds, from: scroll)
    let top = hosted.hosting.isFlipped ? frame.minY : hosted.hosting.bounds.height - frame.maxY
    return CGFloat(row) / 2 - top + scroll.contentView.bounds.minY
}

/// firstChangedRow gives the first row of pixels, from the top, in which
/// `a` and `b` differ, or nil when they are the same.
private func firstChangedRow(_ a: NSBitmapImageRep, _ b: NSBitmapImageRep) -> Int? {
    guard let one = a.bitmapData, let two = b.bitmapData else { return nil }
    let width = min(a.bytesPerRow, b.bytesPerRow)
    for row in 0..<min(a.pixelsHigh, b.pixelsHigh)
    where memcmp(one + row * a.bytesPerRow, two + row * b.bytesPerRow, width) != 0 {
        return row
    }
    return nil
}

/// showsInSight says whether the point `y` down the content of `scroll`
/// is inside the part of the pane that shows.
@MainActor
private func showsInSight(_ y: CGFloat, in scroll: NSScrollView) -> Bool {
    let clip = scroll.contentView.bounds
    return y >= clip.minY && y <= clip.maxY
}

// With Docker off the group says so in place of the FROM lines that Flare
// cannot check, and the notes of the containers say "was running" (Part B
// row 9); the line stays in view (hide-only-on-evidence).
@MainActor
@Test func thePaneOfTheDockerGroupWithDockerOffRenders() async throws {
    let rig = try DockerRig(try dockerJSON(dockerOff: true))
    try await renderPanel(rig.view(), name: "docker-off", size: tallPanel)
}

// The ignored entries of the group, at its end, each with "Show again": one
// that the person ignored, one that the agent ignored, and one whose ignore
// waits for a scan (Part B row 25).
@MainActor
@Test func theIgnoredEntriesOfTheGroupRender() async throws {
    let rig = try DockerRig(try dockerJSON(ignored: true))
    let listen = rig.listen()
    defer { _ = listen }
    let unused = try #require(rig.presenter.thing("docker")?.docker?.unused.first)
    await pressEntryIgnore(unused, group: "docker", model: rig.model, checks: nil, ignore: rig.ignore, presenter: rig.presenter)
    #expect(rig.presenter.dockerIgnoredRows.map(\.id) == [
        "docker|containers|cache:7", "docker|compose|queue:3", "docker|unused",
    ])
    #expect(rig.model.selected[rig.presenter.shownTab] == "docker")
    try await renderPanel(
        rig.view(), name: "docker-ignored", size: CGSize(width: Theme.panelWidth, height: 1_800))
}

// When the person ignores the last entry that shows, the group row leaves the
// list, and the pane says that no entry is left to show (Part B row 25), with
// "Next" and the note with Undo. An Undo brings the row back, and the settle
// selects it again.
@MainActor
@Test func aGroupWithNoEntryLeftSaysSo() async throws {
    let rig = try DockerRig(try keepingOnly(["docker|unused"], in: try dockerJSON()))
    let listen = rig.listen()
    defer { _ = listen }
    let tab = rig.presenter.shownTab
    let unused = try #require(rig.presenter.thing("docker")?.docker?.unused.first)
    await pressEntryIgnore(unused, group: "docker", model: rig.model, checks: nil, ignore: rig.ignore, presenter: rig.presenter)
    #expect(rig.presenter.noDockerEntryLeft("docker"))
    #expect(rig.model.gone[tab]?.id == "docker")
    try await renderPanel(rig.view(), name: "docker-none-left")
    await rig.ignore.undo(unused.id)
    #expect(rig.model.selected[tab] == "docker")
}

// An Ignore of an entry keeps the group row selected while other entries of
// its tab show. When it hides the last Urgent entry, the group moves to the
// High tab and the selection follows it there (R799), while the shown tab
// stays, so the pane shows the row at the place of the group. This is the
// rule of an update that moves to another tab; the test says it, so a
// change of it is seen.
@MainActor
@Test func anIgnoreOfAnEntryKeepsTheGroupSelectedUntilTheGroupMoves() async throws {
    let rig = try DockerRig(try dockerJSON())
    let listen = rig.listen()
    defer { _ = listen }
    let group = try rig.group
    let urgent = group.entries.filter { UrgencyTab.of(when: $0.when) == .urgent }
    #expect(urgent.count == 2)
    await pressEntryIgnore(urgent[0], group: "docker", model: rig.model, checks: nil, ignore: rig.ignore, presenter: rig.presenter)
    #expect(rig.model.selected[.urgent] == "docker")
    await pressEntryIgnore(urgent[1], group: "docker", model: rig.model, checks: nil, ignore: rig.ignore, presenter: rig.presenter)
    #expect(rig.presenter.screen.tabs[.high]?.contains("docker") == true)
    #expect(rig.model.selected[.high] == "docker")
    #expect(rig.model.selected[.urgent] == "app|notes")
}

/// ShowAgainCase is one row of the "Show again" table.
private enum ShowAgainCase: Sendable {
    /// A row that no scan applied yet: the Undo of its ignore.
    case pending
    /// A row that the output lists as ignored: the remove of its marks.
    case listed
    /// A row that the output no longer lists: nothing.
    case notListed
}

// "Show again" of an ignored row (`pressShowAgain`, in the Ignored list and
// in the pane of the Docker group): a pending row is undone, so its ignore
// goes; a row that the output lists has its marks removed, with an entry
// that asks it back; a row that the output no longer lists does nothing,
// because its marks are gone already.
@MainActor
@Test(arguments: [
    ("a pending row is undone", ShowAgainCase.pending),
    ("a listed row has its marks removed", ShowAgainCase.listed),
    ("a row that the output no longer lists does nothing", ShowAgainCase.notListed),
])
fileprivate func showAgainUndoesOrRemovesTheMarksOfTheRow(name: String, row kind: ShowAgainCase) async throws {
    let marks = FakeMarks()
    let rig = try DockerRig(try dockerJSON(ignored: kind != .notListed), marks: marks)
    let listed = try #require(
        try DockerRig(try dockerJSON(ignored: true)).presenter.dockerIgnoredRows.first { $0.id == "docker|containers|cache:7" })
    let row: IgnoredRow
    switch kind {
    case .pending:
        let unused = try #require(rig.presenter.thing("docker")?.docker?.unused.first)
        await pressEntryIgnore(unused, group: "docker", model: rig.model, checks: nil, ignore: rig.ignore, presenter: rig.presenter)
        rig.presenter.setPending(rig.ignore.entries)
        row = try #require(rig.presenter.dockerIgnoredRows.first { $0.id == unused.id && $0.pending })
    case .listed, .notListed:
        row = listed
    }
    let before = marks.calls.count
    await pressShowAgain(row, ignore: rig.ignore, presenter: rig.presenter)
    let calls = Array(marks.calls.dropFirst(before))
    let entry = rig.ignore.entries.first { $0.thingID == row.id }
    switch kind {
    case .pending:
        #expect(calls == [FakeMarks.Call(ignore: false, thing: row.id, reason: nil)], "\(name)")
        #expect(entry == nil, "\(name)")
    case .listed:
        #expect(calls == [FakeMarks.Call(ignore: false, thing: row.id, reason: nil)], "\(name)")
        #expect(entry?.state.asksBack == true, "\(name)")
    case .notListed:
        #expect(calls.isEmpty, "\(name)")
        #expect(entry == nil, "\(name)")
    }
}

// The fix of the only Urgent entry, which is the main entry, moves the group
// to the High tab: the group row follows there, the state of its pane goes
// with it, and the shown tab goes with it (R810), so the result of that
// entry's own check shows at the top of the group pane in High
// (`dockerLostResult`).
@MainActor
@Test func theResultOfAnEntryWhoseFixMovesTheGroupShowsInItsNewTab() async throws {
    let worker = "docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull"
    let keep: Set<String> = [
        "docker|containers|web:1", "docker|compose|db:1", "docker|unused", "docker|no_fix|Debian|glibc",
        "docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag",
    ]
    #expect(!keep.contains(worker))
    let json = try keepingOnly(keep, in: try dockerJSON())
    let rig = try DockerRig(json)
    let main = try rig.group.main
    #expect(main.id == "docker|containers|web:1")
    #expect(rig.presenter.screen.tabs[.urgent]?.contains("docker") == true)
    let fixed = try afterFix(of: main.id, name: main.name, in: json)
    let presenter = rig.presenter
    let now = rig.now
    let checks = CheckController(
        checker: PanelResultChecker(.output(fixed)) { presenter.apply(.output(fixed), now: now.addingTimeInterval(600)) })
    await pressEntryCheck(
        main, group: "docker", tab: .urgent, model: rig.model, checks: checks, presenter: rig.presenter)
    rig.settle(checks: checks)
    #expect(rig.presenter.screen.tabs[.high]?.contains("docker") == true)
    #expect(rig.model.selected[.high] == "docker")
    #expect(rig.model.selected[.urgent] != "docker")
    let state = rig.model.dockerState(of: "docker")
    #expect(state.checked?.id == main.id)
    let top = paneTopResult(
        check: nil, thing: try #require(rig.presenter.thing("docker")), group: try rig.group, docker: state,
        state: { checks.state(for: $0) }, now: now)
    #expect(top == .line(PaneResultLine(kind: .fixed, headline: "Fixed. web:1 has no known flaws now.", lines: [])))
    #expect(rig.presenter.shownTab == .high)
    try await renderPanel(rig.view(checks: checks), name: "docker-fixed-moved")
}

// An open entry that is not the main entry says its reason above its fix:
// the sentence, the detail and "Not checked in the last scan" with the
// sentence of its code (doubt-means-not-sure), in the plain look of a note.
@MainActor
@Test func anOpenEntryThatIsNotTheMainEntryRendersItsReason() async throws {
    var json = try withEntryFields(
        ["detail": "Used by the service db.", "not_checked": "docker_not_running"], on: "docker|compose|db:1",
        in: try dockerJSON())
    var texts = dockerTexts
    texts["docker_not_running"] = "Docker was not running, so the list of this entry may be short."
    json["texts"] = texts
    let rig = try DockerRig(json)
    #expect(try rig.group.main.id != "docker|compose|db:1")
    rig.model.openEntry(.entry("docker|compose|db:1"), of: "docker")
    try await renderPanel(
        rig.view(checks: CheckController(checker: PanelResultChecker(.locked))), name: "docker-open-not-checked-entry",
        size: tallPanel)
}

// "Check again" in the action bar checks the main entry and holds its
// result with the tab of the press (R674, the rule of the old card): the pane
// then shows the main entry's own pane with that result, until a click or a
// tab change. Not fixed (the output is the same), and fixed (the entry left).
@MainActor
@Test func theCheckOfTheBarHoldsTheResultOfTheMainEntry() async throws {
    let json = try dockerJSON()
    for (name, fixed) in [("docker-bar-held-not-fixed", false), ("docker-bar-held-fixed", true)] {
        let rig = try DockerRig(json)
        let main = try rig.group.main
        let after = fixed ? try afterFix(of: main.id, name: main.name, in: json) : rig.output
        let presenter = rig.presenter
        let now = rig.now
        let checks = CheckController(
            checker: PanelResultChecker(.output(after)) {
                presenter.apply(.output(after), now: now.addingTimeInterval(600))
            })
        let target = panelCheckTarget(
            thing: try #require(rig.presenter.thing("docker")), row: "docker", tab: rig.presenter.shownTab,
            group: try rig.group, output: rig.presenter.output)
        await pressCheckAgain(target, model: rig.model, checks: checks, presenter: rig.presenter)
        rig.settle(checks: checks)
        #expect(checks.held?.snapshot.id == main.id, "\(name)")
        try await renderPanel(rig.view(checks: checks), name: name)
    }
}

// MARK: The defects of the selection change (R810) on the Docker group

/// movesKeep keeps the entries of the fixture whose fix of the main entry
/// moves the group from the Urgent tab to the High tab.
private let movesKeep: Set<String> = [
    "docker|containers|web:1", "docker|compose|db:1", "docker|unused", "docker|no_fix|Debian|glibc",
    "docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag",
]

// D11 and D13: the group row that the model selected at the open, and the
// group row that the person clicked. The check of its only Urgent entry
// fixes it and moves the group to the High tab: the group row is the
// person's choice, the selection follows it, the shown tab goes to High
// with it, and the result of the entry shows at the top of its pane.
@MainActor
@Test(arguments: [false, true])
fileprivate func anEntryCheckThatMovesTheGroupShowsItInItsNewTab(clicked: Bool) async throws {
    let json = try keepingOnly(movesKeep, in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: clicked ? "docker" : nil)
    #expect(walk.marked == "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let check = walk.plan(.output(try afterFix(of: main.id, name: main.name, in: json)))
    let press = await walk.pressEntryCheck(main)
    await walk.applied(check)
    walk.settle()
    // In the window the Urgent tab keeps the group as it was shown, with its
    // main entry under check, and the bar shows the ring with no "Check
    // again"; the list marks no row there.
    #expect(walk.tab == .urgent, "clicked \(clicked)")
    #expect(walk.marked == nil, "clicked \(clicked)")
    #expect(walk.pane == "docker checking", "clicked \(clicked)")
    #expect(walk.offers == [.checking(turns: false)], "clicked \(clicked)")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "docker", "clicked \(clicked)")
    #expect(walk.model.dockerState(of: "docker").checked?.id == main.id, "clicked \(clicked)")
    #expect(walk.tab == .high, "clicked \(clicked)")
    #expect(walk.pane == "docker fixed", "clicked \(clicked)")
}

// The move of the shown tab after the check of an entry is a tab choice
// (R810, point 12), so it also ends the kept tab of another check that the
// person started in the same tab and that still runs: the panel shows the
// group in the High tab when the check of its entry ends, not when the other
// check ends.
@MainActor
@Test func anEntryCheckThatMovesTheGroupEndsTheKeptTabOfAnotherCheck() async throws {
    let json = try keepingOnly(movesKeep, in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: "app|notes")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let fixed = try afterFix(of: main.id, name: main.name, in: json)
    let other = walk.plan(.output(fixed))
    let second = try await walk.pressCheck()
    walk.click("docker")
    let check = walk.plan(.output(fixed))
    let press = await walk.pressEntryCheck(main)
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "docker")
    #expect(walk.tab == .high)
    await walk.end(other, second)
}

// D11: the Ignore of the last entry of a group row that the model selected:
// the pane says that no entry is left, with "Next", and Undo selects the
// group row again.
@MainActor
@Test func anIgnoreOfTheLastEntryOfTheFirstRowSaysNoneIsLeft() async throws {
    let walk = PanelWalk(try decodeScanOutput(
        JSONSerialization.data(withJSONObject: try keepingOnly(["docker|unused"], in: try dockerJSON()))))
    // The group holds only a Low entry; the person shows its tab, where the
    // model selects the group row as the first row.
    walk.showTab(.low)
    #expect(walk.marked == "docker")
    let unused = try #require(walk.presenter.thing("docker")?.docker?.unused.first)
    await walk.pressEntryIgnore(unused)
    walk.settle()
    #expect(walk.pane == "none left next")
    await walk.undo(unused.id)
    walk.settle()
    #expect(walk.marked == "docker")
}

// D12: "Ignore" in the action bar while the pane shows the held result of
// the main entry, the last entry of the group. The group row is the model's
// first row and no press of the pane claimed it: the hold comes from the
// controller itself.
// The Ignore claims the group row (`panelRow(of:)`), so when the group
// leaves the list the pane says that no entry is left, with "Next"; a failed
// Ignore brings the group back, and the press itself, with no settle of the
// view, selects the group row again.
@MainActor
@Test(arguments: [false, true])
fileprivate func theBarIgnoreOfTheHeldMainEntryKeepsTheGroupRow(fails: Bool) async throws {
    let json = try keepingOnly(["docker|containers|web:1"], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let gate = Gate()
    let marks = WalkMarks()
    marks.plan(fails ? .failed("A reason.") : .done, gate: gate)
    let walk = PanelWalk(output, marks: marks)
    #expect(walk.marked == "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    let thing = try #require(walk.presenter.thing("docker"))
    let check = walk.plan(.output(output))
    let checks = walk.checks
    let shownAt = output.partTime(of: group.main.kind)
    let hold = Task { await checks.check(thing, shownAt: shownAt, tab: .urgent, group: group, after: { nil }) }
    await walk.end(check, hold)
    #expect(walk.checks.held?.snapshot.id == group.main.id)
    let press = Task { try? await walk.pressIgnore() }
    await eventually("the write runs") { marks.calls == 1 }
    walk.settle()
    #expect(walk.pane == "none left next", "fails \(fails)")
    gate.open()
    await press.value
    #expect(walk.pane == (fails ? "docker" : "none left next"), "fails \(fails)")
    #expect(walk.marked == (fails ? "docker" : nil), "fails \(fails)")
}

// D8: two presses of "Check again" on the group while the first runs, after
// a scan made another entry the main entry, on the group row that the model
// selected at the open: the first press claims it, both checks end, and the
// group row is still the person's choice, so when the group leaves, its gone
// result shows.
@MainActor
@Test func twoChecksOfTheGroupWithAnotherMainEntryKeepTheGroupThePersons() async throws {
    let json = try keepingOnly(["docker|containers|web:1", "docker|compose|db:1"], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    // The model selects the group row at the open; the press claims it.
    let walk = PanelWalk(output)
    #expect(walk.marked == "docker")
    let first = walk.plan(.output(output))
    let one = try await walk.pressCheck()
    var reordered = json
    var things = try #require(reordered["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    docker["order"] = ["docker|compose|db:1", "docker|containers|web:1"]
    things[0]["docker"] = docker
    reordered["things"] = things
    walk.scan(try decodeScanOutput(JSONSerialization.data(withJSONObject: reordered)))
    walk.settle()
    #expect(walk.presenter.dockerGroup("docker")?.main.id == "docker|compose|db:1")
    let second = walk.plan(.output(output))
    let two = try await walk.pressCheck()
    await walk.end(second, two)
    walk.settle()
    await walk.end(first, one)
    walk.settle()
    walk.closeAndOpen()
    var gone = try keepingOnly([], in: json)
    gone["things"] = try #require(gone["things"] as? [[String: Any]]).filter { ($0["id"] as? String) != "docker" }
    walk.scan(try decodeScanOutput(JSONSerialization.data(withJSONObject: gone)))
    walk.settle()
    #expect(walk.pane.hasPrefix("gone docker"))
}

// MARK: The walks of R810 on the Docker group

// Walk (g): "Check again" in the action bar on the group row, which checks
// its main entry. With other entries left, the held "Fixed" of the entry
// shows, and "Next" shows the group again, its row the person's choice. With
// its last entry fixed, the group leaves: the entry's row takes its place
// while the result is held, and "Next" selects the row at that place. Both
// orders of the settle and the end of the check.
@MainActor
@Test(arguments: [(false, true), (false, false), (true, true), (true, false)])
fileprivate func walkGTheCheckOfTheGroupRow(lastEntry: Bool, settleFirst: Bool) async throws {
    let worker = "docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull"
    let keep: Set<String> = lastEntry ? ["docker|containers|web:1"] : ["docker|containers|web:1", worker]
    let json = try keepingOnly(keep, in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let after = lastEntry ? try lastEntryFixed(main, in: json) : try afterFix(of: main.id, name: main.name, in: json)
    #expect(walk.rows(.urgent) == ["docker", "app|notes"])
    let check = walk.plan(.output(after))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    if settleFirst {
        walk.settle()
        // With its last entry fixed, the group left the list: the pane keeps
        // the group as it was shown, with the check of its main entry
        // running. With other entries left, the group shows with its new
        // main entry, whose own check does not run (`panelShownCheck`).
        #expect(walk.pane == (lastEntry ? "docker checking" : "docker"))
    }
    await walk.end(check, press)
    #expect(walk.pane == "\(main.id) fixed next")
    #expect(walk.stable)
    walk.next()
    if lastEntry {
        // The group was the first row, so "Next" selects the row that is
        // first now.
        #expect(walk.marked == "app|notes")
        #expect(walk.model.gone[.urgent] == nil)
    } else {
        #expect(walk.pane == "docker")
        walk.scan(try decodeScanOutput(JSONSerialization.data(withJSONObject: try {
            var body = json
            body["things"] = try #require(body["things"] as? [[String: Any]]).filter { ($0["id"] as? String) != "docker" }
            return body
        }())))
        walk.settle()
        #expect(walk.pane.hasPrefix("gone docker"))
    }
}

// Walk (p): "Ignore" in the action bar on the held main entry when it is the
// last entry of the group: the group leaves, and the pane says that no entry
// is left, with "Next"; and when the Ignore moves the group to another tab:
// the selection follows the group there, and the shown tab stays, because an
// Ignore makes no tab choice (R550).
@MainActor
@Test(arguments: [false, true])
fileprivate func walkPTheBarIgnoreOfTheLastOrTheMovingEntry(moves: Bool) async throws {
    let keep: Set<String> = moves ? ["docker|containers|web:1", "docker|compose|db:1"] : ["docker|containers|web:1"]
    let json = try keepingOnly(keep, in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let walk = PanelWalk(output)
    #expect(walk.marked == "docker")
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    try await walk.pressIgnore()
    walk.settle()
    if moves {
        #expect(walk.model.selected[.high] == "docker")
        #expect(walk.tab == .urgent)
    } else {
        #expect(walk.pane == "none left next")
    }
    #expect(walk.stable)
}

// D11, the Undo: "Undo" of an entry names the entry, but the row of the list
// is the group, so after the person clicked another row, Undo selects the
// group row again, as an Undo of an update selects that update (R550).
@MainActor
@Test func anUndoOfAnEntrySelectsTheGroupRowAgain() async throws {
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: try dockerJSON())))
    #expect(walk.marked == "docker")
    let unused = try #require(walk.presenter.thing("docker")?.docker?.unused.first)
    await walk.pressEntryIgnore(unused)
    walk.click("app|notes")
    #expect(walk.marked == "app|notes")
    await walk.undo(unused.id)
    #expect(walk.marked == "docker")
}

// MARK: The defects of the walk review of R810 on the Docker group

/// lastEntryFixed is the output after a fix of `main`, the last entry of the
/// group: the group leaves the list, and the done row of the entry is newer
/// than the output that showed it.
private func lastEntryFixed(_ main: Thing, in json: [String: Any]) throws -> ScanOutput {
    var body = try withoutEntry(main.id, in: json)
    body["things"] = try #require(body["things"] as? [[String: Any]]).filter { ($0["id"] as? String) != "docker" }
    body["generated"] = "2026-11-16T09:10:00Z"
    body["done"] = [
        ["id": main.id, "name": main.name, "place": "mac", "kind": "docker_entry", "when": "today",
         "done_at": "2026-11-16T09:09:00Z", "finding_count": 1]
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

// The entry's own "Ignore" while the bar's check of that entry runs: the
// person ignored the entry, so the check holds no result of it, and the pane
// shows the group.
@MainActor
@Test func anEntryIgnoreDuringTheBarCheckOfThatEntryHoldsNoResult() async throws {
    let worker = "docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull"
    let json = try keepingOnly(["docker|containers|web:1", worker], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let walk = PanelWalk(output, select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.pressEntryIgnore(main)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.pane == "docker")
}

// The entry's own "Check again" that fixes the last entry of the group: the
// group leaves the list, but until the check ends the pane keeps the group
// as it was shown, with the check of the entry running, and the list marks
// no row; then the gone result of the group shows.
@MainActor
@Test func theKeptGroupShowsWhileTheCheckOfItsLastEntryRuns() async throws {
    let json = try keepingOnly(["docker|containers|web:1"], in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let check = walk.plan(.output(try lastEntryFixed(main, in: json)))
    let press = await walk.pressEntryCheck(main)
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "docker checking")
    #expect(walk.marked == nil)
    await walk.end(check, press)
    walk.settle()
    // The fix of its last entry took the group off the list: "Fixed".
    #expect(walk.pane == "gone docker fixed next")
}

// Walk (p) with other entries left: "Ignore" in the action bar on the held
// main entry keeps the group row, which stays in its tab and selected, and
// the pane shows the group with its next entry; Undo selects the group row
// again after a click on another row.
@MainActor
@Test func theBarIgnoreOfTheHeldMainEntryWithOtherEntriesLeftKeepsTheGroup() async throws {
    let worker = "docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull"
    let json = try keepingOnly(["docker|containers|web:1", worker], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let walk = PanelWalk(output)
    #expect(walk.marked == "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.applied(check)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.checks.held?.snapshot.id == main.id)
    try await walk.pressIgnore()
    walk.settle()
    #expect(walk.checks.held == nil)
    #expect(walk.marked == "docker")
    #expect(walk.pane == "docker")
    #expect(walk.presenter.dockerGroup("docker")?.main.id == worker)
    walk.click("app|notes")
    await walk.undo(main.id)
    #expect(walk.marked == "docker")
}

// MARK: The second walk review of R810 on the Docker group

// The bar's check of the group, then the Ignore of its last entry while the
// check runs: the group leaves the list, and the pane says at once that no
// entry is left, with "Next"; it does not keep the group of the check.
@MainActor
@Test func anIgnoreOfTheLastEntryDuringTheBarCheckSaysNoneIsLeft() async throws {
    let json = try keepingOnly(["docker|containers|web:1"], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let walk = PanelWalk(output, select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.pressEntryIgnore(main)
    #expect(walk.pane == "none left next")
    #expect(walk.marked == nil)
    await walk.end(check, press)
    walk.settle()
    #expect(walk.pane == "none left next")
}

// The bar's check of the group, then the Ignore of an entry that moves the
// group to the High tab while the check runs: the selection follows the
// group, and the shown tab stays when the check ends, because an Ignore
// makes no tab choice (R550).
@MainActor
@Test func anEntryIgnoreThatMovesTheGroupDuringTheBarCheckMovesNoTab() async throws {
    let json = try keepingOnly(["docker|containers|web:1", "docker|compose|db:1"], in: try dockerJSON())
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let walk = PanelWalk(output, select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    #expect(main.id == "docker|containers|web:1")
    let check = walk.plan(.output(output))
    let press = try await walk.pressCheck()
    await walk.pressEntryIgnore(main)
    #expect(walk.model.selected[.high] == "docker")
    await walk.end(check, press)
    walk.settle()
    #expect(walk.tab == .urgent)
}

// The check of one entry, then the Ignore of another entry while it runs,
// and the fix of the checked entry moves the group to the High tab: the
// Ignore releases every run of the group row, so the check moves no tab at
// its end. The rule of an Ignore that moves the group wins (the selection
// follows the group, and the shown tab stays, R550), so the Urgent tab shows
// the row at the place of the group.
@MainActor
@Test func anEntryIgnoreDuringTheCheckOfAnotherEntryMovesNoTab() async throws {
    let worker = "docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull"
    let json = try keepingOnly(["docker|containers|web:1", worker, "docker|compose|db:1"], in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: "docker")
    let group = try #require(walk.presenter.dockerGroup("docker"))
    let checked = try #require(group.entries.first { $0.id == "docker|containers|web:1" })
    let ignored = try #require(group.entries.first { $0.id == worker })
    var fixed = try withoutEntry(checked.id, in: json)
    fixed["generated"] = "2026-11-16T09:10:00Z"
    fixed["done"] = [
        ["id": checked.id, "name": checked.name, "place": "mac", "kind": "docker_entry", "when": "today",
         "done_at": "2026-11-16T09:09:00Z", "finding_count": 1]
    ]
    let check = walk.plan(.output(try decodeScanOutput(JSONSerialization.data(withJSONObject: fixed))))
    let press = await walk.pressEntryCheck(checked)
    await walk.pressEntryIgnore(ignored)
    await walk.applied(check)
    walk.settle()
    await walk.end(check, press)
    walk.settle()
    #expect(walk.model.selected[.high] == "docker")
    #expect(walk.tab == .urgent)
    #expect(walk.marked == "app|notes")
}

// The kept group of a running check offers no "Check again" on its entries:
// they are the entries as the press saw them, and the settle dropped the
// view state of the group.
@MainActor
@Test func theEntriesOfAKeptGroupOfferNoCheck() async throws {
    let json = try keepingOnly(["docker|containers|web:1"], in: try dockerJSON())
    let walk = PanelWalk(try decodeScanOutput(JSONSerialization.data(withJSONObject: json)), select: "docker")
    let main = try #require(walk.presenter.dockerGroup("docker")?.main)
    #expect(walk.entryChecks)
    let check = walk.plan(.output(try lastEntryFixed(main, in: json)))
    let press = await walk.pressEntryCheck(main)
    await walk.applied(check)
    walk.settle()
    #expect(walk.pane == "docker checking")
    #expect(!walk.entryChecks)
    await walk.end(check, press)
}

// The scroll of the pane comes along when the content moves between the
// panel and the window of "Keep open in a window" (R827, point 2). SwiftUI
// calls `onAppear` again when the hosting view moves to another window, and
// the pane starts at its top (R837), so a pane that the person scrolled
// down stays where the person put it: neither at its top nor at the open
// entry, which is far down here.
@MainActor
@Test func aMoveToAnotherWindowKeepsTheScrollOfTheDockerPane() async throws {
    let rig = try DockerRig(try dockerAdviceJSON(main: "docker|unused"))
    let shown = await HostedPanel(rig.view())
    let atTop = try await shown.pixels(.pane)
    let scroll = try #require(paneScrollView(in: shown.hosting))
    let clip = scroll.contentView
    let document = try #require(scroll.documentView)
    let down: CGFloat = 200
    let y = document.isFlipped ? down : document.bounds.height - clip.bounds.height - down
    clip.scroll(to: NSPoint(x: 0, y: y))
    scroll.reflectScrolledClipView(clip)
    let scrolled = try await shown.pixels(.pane)
    #expect(scrolled != atTop, "the pane did not scroll down")

    let other = NSWindow(
        contentRect: NSRect(origin: .zero, size: shown.size), styleMask: [.borderless], backing: .buffered,
        defer: false)
    shown.window.contentView = NSView()
    other.contentView = shown.hosting
    await shown.turns()
    #expect(try await shown.pixels(.pane) == scrolled, "the move scrolled the pane")
}

/// paneScrollView gives the scroll view of the pane: the tallest scroll view
/// right of the list column.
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
