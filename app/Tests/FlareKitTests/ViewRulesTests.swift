import Foundation
import SwiftUI
import Testing

@testable import FlareKit

// The small decisions inside the views, such as which glyph a thing gets.
// The look itself is checked in the render tests.

private func thing(kind: String = "app", name: String, title: String, location: String = "") throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "\(kind)", "name": "\(name)", "location": "\(location)", "when": "today",
         "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "\(title)"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// A kind that a newer engine adds must still show, with the app window glyph
// (Review Focus 5). Every app has the kind "app", so a browser is told apart
// by its name only.
@Test(arguments: [
    ("macos", "macOS", Glyph.laptop),
    ("safari", "Safari", .compass),
    ("app", "Google Chrome", .globe),
    ("app", "Firefox Developer Edition", .globe),
    ("app", "Notes", .appWindow),
    ("homebrew", "Homebrew", .terminal),
    ("runtime", "node 16", .terminal),
    ("extension", "Prettier", .puzzle),
    ("image", "postgres:16", .box),
    ("docker", "Docker images", .box),
    ("docker_entry", "web:1", .box),
    ("repo", "web", .folder),
    ("widget", "Something new", .appWindow),
])
func eachKindGetsItsGlyph(kind: String, name: String, want: Glyph) {
    #expect(Glyph.of(kind: kind, name: name) == want)
}

/// repoThing is a repo for the button rules. With a plan, the first folder
/// is the repo root with a direct package in a remove step that has no
/// command and an update step with one command, and the second folder holds
/// Dockerfiles, with one step that has no command and no manifest.
private func repoThing(
    kind: String = "repo", plan: Bool = true, dependabot: Bool = true, id: String = "repo|/r/web",
    location: String = "/r/web"
) throws -> Thing {
    let folders = """
        [{"folder": "/r/web", "relative": "", "tool": "npm", "steps": [
           {"kind": "remove", "title": "Remove the malicious packages", "commands": [],
            "packages": [{"name": "evil-pkg", "from": "1.0.1", "to": "", "malicious": true,
                          "manifest": "/r/web/package.json", "line": 14}]},
           {"kind": "update", "title": "Update the direct packages", "commands": ["npm install 'lodash@4.17.21'"],
            "packages": [{"name": "lodash", "from": "4.17.20", "to": "4.17.21",
                          "manifest": "/r/web/package.json", "line": 9}]}]},
         {"folder": "/r/web/deploy", "relative": "deploy", "tool": "docker", "steps": [
           {"kind": "other", "title": "Move the base image to node:22", "commands": [],
            "packages": [{"name": "node", "from": "18", "to": "22"}]}]}]
        """
    let link = dependabot ? #", "dependabot_url": "https://github.com/example/web/security/dependabot""# : ""
    let json = """
        {"id": "\(id)", "place": "code", "kind": "\(kind)", "name": "web", "location": "\(location)",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "code_change", "label": "Code change"}, "action": {"type": "x", "title": "Fix web"},
         "flaws": 2, "critical": 1\(plan ? #", "plan": \#(folders)"# : "")\(link)}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

private let claude = EditorApp(
    id: "com.anthropic.claudefordesktop", name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))

// The link keeps a prompt of at most ClaudeLink.maxEncodedPrompt encoded
// characters, below the cut of about 14,000 of Claude Desktop (ruling R750),
// and gives no link for a longer one, so the caller takes the short prompt
// and no prompt is ever cut. The count is of the encoded text: a space
// takes three characters there.
@Test(arguments: [
    ("letters at the limit", String(repeating: "a", count: ClaudeLink.maxEncodedPrompt), true),
    ("one letter over the limit", String(repeating: "a", count: ClaudeLink.maxEncodedPrompt + 1), false),
    ("spaces that pass the limit only when encoded", String(repeating: " ", count: 4_001), false),
])
func theLinkHoldsNoPromptLongerThanTheLimit(name: String, prompt: String, wantLink: Bool) {
    #expect((ClaudeLink.code(prompt: prompt, folder: "/r/web") != nil) == wantLink, "\(name)")
}

private let home = "/Users/example"

/// agentFolder is the agent folder of Flare under `home`, written out, so a
/// test fails when the code names another folder (ruling R760).
private let agentFolder = "/Users/example/Library/Application Support/Flare/agent"

/// cardThing is an app for the card rules, with these action steps and
/// command.
private func cardThing(steps: [String] = [], command: String = "") throws -> Thing {
    let fields: [String: Any] = [
        "id": "x", "place": "mac", "kind": "app", "name": "web",
        "location": "/r/web", "when": "today", "reason": ["code": "critical", "label": "Critical flaw"],
        "not_sure": false, "effort": ["code": "update", "label": "Update"],
        "action": ["type": "x", "title": "Fix web", "steps": steps, "command": command],
        "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// Ruling R549: the link of an empty tab names the next less urgent tab with
// things, else the nearest more urgent one with things (the build's reading
// of R549: the nearest, as the less urgent side is), and none when no tab
// has a thing.
@Test(arguments: [
    ("an empty Urgent tab links to High", UrgencyTab.urgent, ["urgent": 0, "high": 2, "low": 1], UrgencyTab.high as UrgencyTab?),
    ("an empty Urgent tab and High links to Low", .urgent, ["urgent": 0, "high": 0, "low": 1], .low),
    ("an empty High tab links to Low first", .high, ["urgent": 3, "high": 0, "low": 1], .low),
    ("an empty High tab with no Low links to Urgent", .high, ["urgent": 3, "high": 0, "low": 0], .urgent),
    ("an empty Low tab links to the nearest, High", .low, ["urgent": 3, "high": 2, "low": 0], .high),
    ("an empty Low tab with no High links to Urgent", .low, ["urgent": 3, "high": 0, "low": 0], .urgent),
    ("no thing anywhere gives no link", .urgent, ["urgent": 0, "high": 0, "low": 0], nil),
] as [(String, UrgencyTab, [String: Int], UrgencyTab?)])
func anEmptyTabLinksToTheNearestTabWithThings(name: String, shown: UrgencyTab, counts: [String: Int], want: UrgencyTab?) {
    var tabs: [UrgencyTab: [Thing.ID]] = [:]
    for (tab, count) in counts {
        tabs[UrgencyTab(rawValue: tab)!] = (0..<count).map { "\(tab)-\($0)" }
    }
    #expect(emptyTabLink(from: shown, tabs: tabs) == want, "\(name)")
}

// The words of an empty tab must be true for a person who never had an
// update in the tab: they name the tab and say that it is empty, and never
// that updates were there and left ("left", "Fixed", "ignored"), which
// the old words said to a new person.
@Test(arguments: [
    ("Urgent", UrgencyTab.urgent, "urgent"),
    ("High", .high, "High"),
    ("Low", .low, "Low"),
] as [(String, UrgencyTab, String)])
func theWordsOfAnEmptyTabClaimNoPastUpdate(name: String, tab: UrgencyTab, tabWord: String) {
    let words = [tab.emptyTitle, UrgencyTab.emptyLine]
    #expect(tab.emptyTitle.contains(tabWord), "\(name)")
    for word in ["left", "fixed", "ignored"] {
        #expect(!words.joined(separator: " ").lowercased().contains(word), "\(name): \(word)")
    }
}

// Spec 3.4 and O2: the label over the pane is "Do this first" only for the
// first update of the Urgent tab, because only that one is the most urgent
// of all. Every other row has none: the tab name of the old card and its
// "Docker images" went with the card, and the tab bar names the tab. The
// Docker group follows the same rule as any other row.
@Test(arguments: [
    ("the first Urgent thing", UrgencyTab.urgent, 0, "Do this first" as String?),
    ("the second Urgent thing", .urgent, 1, nil),
    ("the first High thing", .high, 0, nil),
    ("a later Low thing", .low, 3, nil),
] as [(String, UrgencyTab, Int, String?)])
func theCardSaysDoThisFirstOnlyOnTheFirstUrgentThing(name: String, tab: UrgencyTab, index: Int, want: String?) {
    #expect(cardLabel(tab: tab, index: index) == want, "\(name)")
}

private func listThing(_ id: String, code: String, label: String, notSure: Bool = false) throws -> Thing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "", "when": "today",
         "reason": {"code": "\(code)", "label": "\(label)"}, "not_sure": \(notSure),
         "effort": {"code": "update", "label": "Update"}, "action": {"type": "update_app", "title": "Update"},
         "flaws": 1, "critical": 1}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

// Ruling R552: the list of a tab groups the things of a tab by the sign of their
// reason, in the order in which each group first appears. A thing in doubt
// goes to the "Not sure" group, whatever its reason code, and a code that
// this app does not know makes a group of its own, titled with the engine's
// words, so a newer engine still reads.
@Test func wholeListGroupsFollowR552() throws {
    let things = [
        try listThing("a", code: "critical", label: "Critical flaw"),
        try listThing("b", code: "exploited", label: "Used in real attacks"),
        try listThing("c", code: "critical", label: "Critical flaw", notSure: true),
        try listThing("d", code: "critical", label: "Critical flaw"),
        try listThing("e", code: "brand_new", label: "A new reason"),
        try listThing("f", code: "may_be_behind", label: "May be behind", notSure: true),
        try listThing("g", code: "exploited", label: "Used in real attacks"),
    ]
    let groups = wholeListGroups(things)
    #expect(groups.map(\.ids) == [["a", "d"], ["b", "g"], ["c", "f"], ["e"]])
    #expect(groups.map(\.title) == ["Critical flaw", "Used in real attacks", "Not sure", "A new reason"])
    #expect(groups[3].sign.code == "brand_new")
}

private func ignoredThing(_ id: String, when: String, byAgent: Bool = false) throws -> IgnoredThing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "/Applications/\(id).app",
         "when": "\(when)", "ignored_at": "2026-11-05T14:00:00Z", "by_agent": \(byAgent)}
        """
    let decoder = JSONDecoder()
    decoder.dateDecodingStrategy = .iso8601
    return try decoder.decode(IgnoredThing.self, from: Data(json.utf8))
}

private func pendingIgnore(_ id: String, when: String, _ state: PendingIgnore.State) -> PendingIgnore {
    PendingIgnore(
        thingID: id, name: id, when: when, kind: "app", location: "/Applications/\(id).app",
        pressedAt: Date(timeIntervalSince1970: 0), findingKeys: [], state: state)
}

// The ignored rows are the output's rows and the pending entries that hide
// their thing, most urgent tab first (ruling R549), the output first within
// a tab; an entry that asks a thing back leaves it out, also when the output
// still lists it, and a row keeps whether the agent ignored it.
@Test func theIgnoredRowsComeMostUrgentTabFirst() throws {
    let output = [
        try ignoredThing("low1", when: "later"), try ignoredThing("urgent1", when: "today", byAgent: true),
        try ignoredThing("high1", when: "this_week"), try ignoredThing("urgent2", when: "today"),
    ]
    let pending = [
        pendingIgnore("urgent3", when: "today", .toWrite), pendingIgnore("high2", when: "this_week", .written(at: Date())),
        pendingIgnore("urgent2", when: "today", .toRemove), pendingIgnore("gone", when: "today", .removed(at: Date())),
    ]
    let rows = ignoredRows(output: output, pending: pending)
    #expect(rows.map(\.id) == ["urgent1", "urgent3", "high1", "high2", "low1"])
    #expect(rows.map(\.pending) == [false, true, false, true, false])
    #expect(rows.map(\.byAgent) == [true, false, false, false, false])
}


// MARK: The Docker group

/// dockerFixture gives a presenter that shows the app's Docker fixture.
@MainActor
private func dockerFixture() throws -> Presenter {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let presenter = Presenter()
    let output = try decodeScanOutput(Data(contentsOf: url))
    presenter.apply(.output(output), now: output.generated.addingTimeInterval(60))
    return presenter
}

/// dockerEntryJSON is the JSON of one Docker entry: its entry kind, its
/// commands as (folder, command) pairs, its steps and its effort code.
private func dockerEntryJSON(
    id: String, entry: String = "containers", commands: [(String, String)] = [], steps: [String] = [],
    effort: String = "pull", actionCommand: String? = nil, images: [String] = [], type: String = "rebuild_image"
) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "docker_entry", "name": id, "location": "", "when": "today",
        "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": effort, "label": effort],
        "action": [
            "type": type, "title": "Fix \(id)", "steps": steps,
            "command": actionCommand ?? commands.first?.1 ?? "",
        ],
        "flaws": 1, "critical": 1,
        "docker_entry": [
            "entry": entry, "images": images, "commands": commands.map { ["folder": $0.0, "command": $0.1] },
        ],
    ]
}

/// shownGroup gives the group that `sections` (the JSON keys of a Docker
/// group) makes, as the panel shows it with nothing pending.
private func shownGroup(_ sections: [String: Any]) throws -> ShownDockerGroup {
    let group = try JSONDecoder().decode(DockerGroup.self, from: JSONSerialization.data(withJSONObject: sections))
    return try #require(shownDockerGroup(group, hidden: [], now: Date()))
}


// A row says where its entry is on its second line (R697): a FROM line by
// its ref and Dockerfile, a container by its state, a package with no fix by
// its images, unused images by their names. A row never hides how much it
// holds: a long list of images names three and counts the rest.
@MainActor
@Test func eachRowSaysWhereItsEntryIs() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let context = { (id: String) in dockerRowContext(of: id, in: shown) }
    #expect(context("docker|from|/tmp/flare-fixture/002/app/Dockerfile|1|worker|pull") == ["FROM worker:1", "Dockerfile"])
    #expect(
        context("docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag")
            == ["FROM node:16-alpine", "Dockerfile", "Build stage, not shipped"])
    #expect(context("docker|containers|web:1") == ["api running, api-old stopped"])
    #expect(context("docker|compose|db:1") == ["Not running now"])
    #expect(context("docker|no_fix|Debian|glibc") == ["in db:1"])
    #expect(context("docker|unused") == ["old:1, spare:1"])
    let many = try shownGroup([
        "unused": [dockerEntryJSON(id: "docker|unused", entry: "unused", images: ["a:1", "b:1", "c:1", "d:1", "e:1"])]
    ])
    let line = try #require(dockerRowContext(of: "docker|unused", in: many).first)
    #expect(["a:1", "b:1", "c:1", "2"].allSatisfy(line.contains))
    #expect(!line.contains("d:1") && !line.contains("e:1"))
}

// The images that Flare cannot check are one row that counts them (R697;
// the words of one image are those of mockup 5.1). A FROM line of one image
// in two Dockerfiles is one image.
@Test func theNotCheckedRowCountsTheImages() throws {
    func group(_ lines: [(String, String)]) throws -> DockerGroup {
        let json = lines.map { ["dockerfile": $0.0, "ref": $0.1, "repo": "/r", "command": ""] }
        return try JSONDecoder().decode(
            DockerGroup.self, from: JSONSerialization.data(withJSONObject: ["not_checked": json]))
    }
    let one = try group([("/r/a/Dockerfile", "node:22"), ("/r/b/Dockerfile", "node:22")])
    #expect(notCheckedRowWords(one.notChecked) == "1 image that Flare cannot check")
    let two = try group([("/r/a/Dockerfile", "node:22"), ("/r/a/Dockerfile", "redis:7")])
    let words = notCheckedRowWords(two.notChecked)
    #expect(words.hasPrefix("2 ") && words != notCheckedRowWords(one.notChecked))
}

// The group is one row that opens the Docker pane, and its Ignore would
// hide every entry at once; the engine refuses it (exit 64). So the action
// bar of the group has no Ignore button, and an entry or any other thing
// has one.
@Test(arguments: [("docker", false), ("docker_entry", true), ("app", true), ("repo", true)])
func theGroupCardHasNoIgnore(kind: String, want: Bool) throws {
    #expect(showsIgnore(try thing(kind: kind, name: "x", title: "y")) == want)
}

private func dockerCommand(folder: String, command: String) throws -> DockerCommand {
    let json = try JSONSerialization.data(withJSONObject: ["folder": folder, "command": command])
    return try JSONDecoder().decode(DockerCommand.self, from: json)
}

// A Compose command names bare file names, so it runs only in its folder
// (R562): Copy gives the cd line, and a command with no folder copies as it
// is. A control character in either part gives no Copy, because a terminal
// takes a pasted control character as a key (R291).
@Test(arguments: [
    ("/r/app", "docker compose up -d", "cd '/r/app' && docker compose up -d"),
    ("", "docker pull 'web:1'", "docker pull 'web:1'"),
    ("/r/it's", "docker compose up -d", "cd '/r/it'\\''s' && docker compose up -d"),
    ("/r/a\u{1B}pp", "docker compose up -d", nil),
    ("", "docker pull\u{1B}[201~", nil),
])
func aDockerCommandCopiesWithItsFolder(folder: String, command: String, want: String?) throws {
    #expect(dockerCopyText(try dockerCommand(folder: folder, command: command)) == want)
}

// The engine gives a FROM line whose image is not pulled once for each
// stage that names it; the view shows no stage, so "Flare cannot check
// these" lists the line once, as the Health page does.
@Test func aFromLineOfTwoStagesIsListedOnceInTheGroup() throws {
    let line = ["dockerfile": "/r/app/Dockerfile", "ref": "node:22", "repo": "/r/app", "command": "docker pull 'node:22'"]
    let other = ["dockerfile": "/r/app/Dockerfile", "ref": "redis:7", "repo": "/r/app", "command": "docker pull 'redis:7'"]
    let json = try JSONSerialization.data(withJSONObject: ["not_checked": [line, line, other]])
    let group = try JSONDecoder().decode(DockerGroup.self, from: json)
    #expect(group.keeping { _ in true }.notChecked.map(\.ref) == ["node:22", "redis:7"])
}

// R569: the sections of the Docker pane, in order, each only when it has an
// entry; the line of Docker not running comes in place of the list of lines
// that Flare cannot check.
@MainActor
@Test func theGroupViewListsItsSectionsInTheOrderOfTheView() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(
        dockerSections(shown.sections).map(\.title) == [
            "Dockerfiles", "Containers", "No fix yet", "Unused images", "Flare cannot check these",
        ])
    let off = try dockerFixtureOutput(dockerOff: true)
    let offGroup = try #require(off.things[0].docker)
    #expect(dockerSections(offGroup).last == .dockerOff)
    #expect(dockerSections(offGroup).last?.title == "Docker is not running")
    #expect(dockerSections(offGroup).contains(.notChecked) == false)
}

// The notes under an entry: a build stage, a Compose line that no container
// runs, its containers, and the other entries that use its images, named by
// their words and not by their IDs.
@MainActor
@Test func anEntryNamesWhatElseUsesItsImage() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let byID = Dictionary(uniqueKeysWithValues: shown.entries.map { ($0.id, $0) })
    let notes = { (id: String) in dockerEntryNotes(byID[id]!, among: shown.entries) }
    #expect(notes("docker|no_fix|Debian|glibc") == ["Also used by db:1"])
    #expect(notes("docker|compose|db:1") == ["Not running now"])
    #expect(notes("docker|containers|web:1") == ["api running, api-old stopped"])
    // With Docker off the states are those of the last scan that saw them.
    #expect(
        dockerEntryNotes(byID["docker|containers|web:1"]!, among: shown.entries, dockerOff: true)
            == ["api was running, api-old was stopped"])
    #expect(notes("docker|from|/tmp/flare-fixture/002/app/Dockerfile|build|node|tag") == ["Build stage, not shipped"])
}

/// dockerEntry is an entry thing with these steps and commands, each command
/// a (folder, command) pair.
private func dockerEntryThing(
    steps: [String], commands: [(String, String)], flawIDs: [String] = [], type: String = "rebuild_image"
) throws -> Thing {
    let fields: [String: Any] = [
        "id": "docker|containers|web:1", "place": "mac", "kind": "docker_entry", "name": "web:1",
        "location": "", "when": "today", "reason": ["code": "critical", "label": "Critical flaw"],
        "not_sure": false, "effort": ["code": "pull", "label": "Pull a new copy"],
        "action": ["type": type, "title": "Pull web:1", "steps": steps, "command": commands.first?.1 ?? ""],
        "flaws": 1, "critical": 1,
        "flaw_list": flawIDs.map {
            ["id": $0, "title": "A flaw", "level": "high", "exploited": false, "likely": false, "fixed": "",
             "url": "", "attack_url": "", "fixed_in": ""]
        },
        "docker_entry": ["entry": "containers", "commands": commands.map { ["folder": $0.0, "command": $0.1] }],
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

// The Docker pane draws the steps of an entry (the unused note, the advice
// of a package with no fix), but never a step that names a flaw or links.
// An advisory to read (`check_advisory`) has no visible step at all, because
// the engine's step names the advisory by its ID or its link, and the entry
// gets the one plain step dockerAdvisoryStep in its place (R544, spec 2).
@MainActor
@Test func theGroupViewDrawsTheStepsOfEachEntry() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let byID = Dictionary(uniqueKeysWithValues: shown.entries.map { ($0.id, $0) })
    #expect(visibleSteps(byID["docker|unused"]!) == ["If you still need one, pull a new copy: docker pull <ref>"])
    #expect(
        visibleSteps(byID["docker|no_fix|Debian|glibc"]!) == [
            "In db:1.", "Wait for a fix, or move these images to another base image.",
        ])
    let flawed = try dockerEntryThing(
        steps: ["Fix CVE-2026-1 now.", "Read https://example.com/a.", "Start it again."], commands: [],
        flawIDs: ["CVE-2026-1"])
    #expect(visibleSteps(flawed) == ["Start it again."])
    #expect(dockerEntrySteps(flawed) == ["Start it again."])
    let advisory = try dockerEntryThing(
        steps: ["Read the advisory GHSA-x2m4-9fq7-w3hv: it says which version fixes the flaw."], commands: [],
        type: "check_advisory")
    #expect(visibleSteps(advisory) == [])
    #expect(dockerEntrySteps(advisory) == [dockerAdvisoryStep])
}

// An entry that does not show is left out of "Also used by": its ID ends in
// "pull" or "tag" and is no name.
@MainActor
@Test func anEntryThatDoesNotShowIsLeftOutOfAlsoUsedBy() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    let glibc = try #require(shown.entries.first { $0.id == "docker|no_fix|Debian|glibc" })
    #expect(dockerEntryNotes(glibc, among: shown.entries.filter { $0.id != "docker|compose|db:1" }) == [])
}

// The action bar gives the prompt of its thing (owner, 2026-11-12): the
// repo plan prompt for a repo with a plan, the generic one for every other
// thing, and none for the Docker group or an app (R736). The
// button shows exactly when there is a prompt to copy.
@Test(arguments: [
    ("an app", "app", nil),
    ("a Docker entry", "docker_entry", "flare_update"),
    ("a repo with a plan", "repo", "flare_repo_plan"),
    ("a repo with no plan", "repo with no plan", "flare_update"),
    ("the Docker group", "docker", nil),
    ("a repo path with a control character", "bad repo", nil),
] as [(String, String, String?)])
func theCardCopiesThePromptOfItsDetailView(name: String, which: String, tool: String?) throws {
    let thing: Thing
    switch which {
    case "app": thing = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    case "repo": thing = try repoThing()
    case "repo with no plan": thing = try repoThing(plan: false)
    case "docker": thing = try repoThing(kind: "docker", plan: false)
    default: thing = try repoThing(id: #"repo|/r/w\u001b[201~eb"#)
    }
    let prompt = cardPrompt(for: thing)
    #expect(cardCopiesPrompt(thing) == (tool != nil), "\(name)")
    #expect((prompt != nil) == (tool != nil), "\(name)")
    if let tool {
        #expect(prompt?.contains(tool) == true, "\(name)")
    }
}

/// openThing is a thing of `kind` at `location` with the effort `effort`,
/// for the rule of the open button of the action bar. The app path is one that no Mac
/// has; the tests give `exists`.
private func openThing(kind: String, location: String = "", effort: String = "update") throws -> Thing {
    let fields: [String: Any] = [
        "id": "\(kind)|x", "place": "mac", "kind": kind, "name": "Example Thing", "location": location,
        "when": "today", "reason": ["code": "critical", "label": "Critical flaw"], "not_sure": false,
        "effort": ["code": effort, "label": "words"], "action": ["type": "x", "title": "Fix it", "steps": ["Do it."]],
        "flaws": 1, "critical": 1,
    ]
    return try JSONDecoder().decode(Thing.self, from: JSONSerialization.data(withJSONObject: fields))
}

private let claudeAgent = AgentApp(
    kind: .claudeDesktop, name: "Claude", url: URL(fileURLWithPath: "/Applications/Claude.app"))
private let grokBuildAgent = AgentApp(
    kind: .grokBuild, name: "Grok Build", url: URL(fileURLWithPath: "/Applications/Grok Build.app"))
private let cursorAgent = AgentApp(
    kind: .cursor, name: "Cursor", url: URL(fileURLWithPath: "/Applications/Cursor.app"))
private let codexAgent = AgentApp(
    kind: .codex, name: "ChatGPT", url: URL(fileURLWithPath: "/Applications/ChatGPT.app"))

// The action bar of an app, macOS and Safari opens the place of the update in
// place of "Copy prompt", because the person does that update in the app or
// in Software Update (R736). Its words never name the app, and its tooltip
// does. An app from the App Store opens the App Store, where its update is
// (R737). An app whose bundle is gone has no button at that end. A repo
// with a prompt gets "Open in <Agent>" when an agent desktop app is installed
// (R750), and only a repo whose path a link can open; a Homebrew tool, a
// runtime (R760), an extension, an image and a Docker entry (R787) get it
// too, and so does the Docker group, through the main entry whose prompt it
// copies (R787). With no installed agent app each keeps "Copy prompt". The
// Docker group with no main entry has no prompt, so it has no button, with
// installed agent apps too.
@Test(arguments: [
    ("an app", "app", true, CardEndButton.open(.openApp, .app(
        label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("an app that waits for a relaunch", "relaunch", true, .open(.switchToApp, .app(
        label: "Switch to Example Thing",
        url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("an app from the App Store", "app_store", true, .open(.openAppStore, .appStore(
        label: "Open Example Thing in the App Store", path: "/Applications/Example Thing.app"))),
    ("an app whose bundle is gone", "app", false, CardEndButton.none),
    ("macOS", "macos", false, .open(.openSettings, .softwareUpdate)),
    ("Safari", "safari", false, .open(.openSettings, .softwareUpdate)),
    ("Homebrew", "homebrew", true, .copyPrompt),
    ("a runtime", "runtime", true, .copyPrompt),
    ("an extension", "extension", true, .copyPrompt),
    ("an image", "image", true, .copyPrompt),
    ("a Docker entry", "docker_entry", true, .copyPrompt),
    ("a repo with no plan", "repo with no plan", true, .copyPrompt),
    ("a repo with a plan", "repo", true, .copyPrompt),
    ("the Docker group", "docker", true, .copyPrompt),
    ("a repo with a plan and Claude Desktop", "repo+claude", true,
     .openInAgent(claudeAgent, others: [], place: .repo)),
    ("a repo with no plan and Claude Desktop", "repo with no plan+claude", true,
     .openInAgent(claudeAgent, others: [], place: .repo)),
    ("a repo path that is not absolute and Claude Desktop", "relative repo+claude", true, .copyPrompt),
    ("Homebrew and Claude Desktop", "homebrew+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("a runtime and Claude Desktop", "runtime+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("an extension and Claude Desktop", "extension+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("an image and Claude Desktop", "image+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("a Docker entry and Claude Desktop", "docker_entry+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("the Docker group and Claude Desktop", "docker+claude", true,
     .openInAgent(claudeAgent, others: [], place: .agentFolder)),
    ("the Docker group with no main entry and Claude Desktop", "lone docker+claude", true, CardEndButton.none),
    ("an app and Claude Desktop", "app+claude", true, .open(.openApp, .app(
        label: "Open Example Thing", url: URL(fileURLWithPath: "/Applications/Example Thing.app", isDirectory: true)))),
    ("macOS and Claude Desktop", "macos+claude", false, .open(.openSettings, .softwareUpdate)),
    ("a repo with Grok Build leading and Claude + Cursor in menu", "repo+multi", true,
     .openInAgent(grokBuildAgent, others: [claudeAgent, cursorAgent], place: .repo)),
    ("Homebrew with Grok Build", "homebrew+grok", true,
     .openInAgent(grokBuildAgent, others: [], place: .agentFolder)),
    ("a repo with Codex / ChatGPT", "repo+codex", true,
     .openInAgent(codexAgent, others: [], place: .repo)),
    ("Homebrew with Codex / ChatGPT", "homebrew+codex", true,
     .openInAgent(codexAgent, others: [], place: .agentFolder)),
] as [(String, String, Bool, CardEndButton)])
func theCardOpensTheAppInPlaceOfThePrompt(name: String, row: String, exists: Bool, want: CardEndButton) throws {
    let agents: [AgentApp]
    let which: String
    if row.hasSuffix("+claude") {
        agents = [claudeAgent]
        which = String(row.dropLast("+claude".count))
    } else if row.hasSuffix("+multi") {
        agents = [grokBuildAgent, claudeAgent, cursorAgent]
        which = String(row.dropLast("+multi".count))
    } else if row.hasSuffix("+grok") {
        agents = [grokBuildAgent]
        which = String(row.dropLast("+grok".count))
    } else if row.hasSuffix("+codex") {
        agents = [codexAgent]
        which = String(row.dropLast("+codex".count))
    } else {
        agents = []
        which = row
    }
    let app = "/Applications/Example Thing.app"
    let thing: Thing
    var main: Thing?
    switch which {
    case "app": thing = try openThing(kind: "app", location: app)
    case "relaunch": thing = try openThing(kind: "app", location: app, effort: "relaunch")
    case "app_store": thing = try openThing(kind: "app", location: app, effort: "app_store")
    case "repo": thing = try repoThing()
    case "repo with no plan": thing = try repoThing(plan: false)
    case "relative repo": thing = try repoThing(id: "repo|r/web", location: "r/web")
    case "docker_entry": thing = try dockerEntryThing(steps: [], commands: [("", "docker pull 'web:1'")])
    case "docker":
        thing = try repoThing(kind: "docker", plan: false)
        main = try repoThing(kind: "docker_entry", plan: false, id: "docker|image|web")
    case "lone docker": thing = try repoThing(kind: "docker", plan: false)
    default: thing = try openThing(kind: which, location: which == "safari" ? "/Applications/Safari.app" : "")
    }
    let button = cardEndButton(
        for: thing, prompt: cardPromptThing(thing, groupMain: main), exists: { _ in exists },
        agents: agents, home: home)
    #expect(button == want, "\(name)")
    // The words of the button are the same for every app, so the tooltip
    // and the VoiceOver label name what the press opens.
    switch button {
    case .open(_, .app):
        #expect(button.help?.contains("Example Thing") == true, "\(name)")
        #expect(button.spokenLabel?.contains("Example Thing") == true, "\(name)")
    case .open(_, .appStore(let label, _)):
        // The tooltip and VoiceOver say the label of the target (the words
        // of the old detail view's button), never the one of Software
        // Update.
        #expect(button.help == label, "\(name)")
        #expect(button.spokenLabel == label, "\(name)")
    case .open(_, .softwareUpdate):
        #expect(button.spokenLabel?.contains("Software Update") == true, "\(name)")
    case .openInAgent(let agent, _, let place):
        switch agent.kind {
        case .claudeDesktop:
            // "Claude" alone does not say that Claude Code opens. The tooltip
            // says where: the repo, or the empty Flare folder of every other
            // kind, which has no project folder to start in (R760, R787).
            #expect(button.spokenLabel?.contains("Claude Code") == true, "\(name)")
            #expect(button.help?.contains(place == .repo ? "repo" : "Flare folder") == true, "\(name)")
            #expect(button.spokenLabel?.contains("repo") == (place == .repo), "\(name)")
        case .codex:
            #expect(button.help?.contains(place == .repo ? "repo" : "Flare folder") == true, "\(name)")
            #expect(button.spokenLabel?.contains(agent.name) == true, "\(name)")
            #expect(button.spokenLabel?.contains("repo") == (place == .repo), "\(name)")
        case .grokBuild, .cursor:
            // Prompt-only deeplinks do not open a folder, so the tooltip never
            // claims to open the empty Flare folder.
            #expect(button.help?.contains(agent.name) == true, "\(name)")
            #expect(button.help?.contains("Flare folder") == false, "\(name)")
            #expect(button.spokenLabel?.contains(agent.name) == true, "\(name)")
        }
    default:
        #expect(button.spokenLabel == nil, "\(name)")
    }
}

// The pane of the Docker group shows the reason and the fix of its main
// entry first, so its "Copy prompt" copies the prompt of that entry (owner,
// 2026-11-17); with no main entry the group has no prompt. Every other pane
// keeps its own thing.
@Test func theDockerGroupCardCopiesThePromptOfItsMainEntry() throws {
    let group = try repoThing(kind: "docker", plan: false)
    let entry = try repoThing(kind: "docker_entry", plan: false, id: "docker|image|web")
    let app = try cardThing(steps: ["Open web."], command: "brew upgrade --cask 'web'")
    #expect(cardPromptThing(group, groupMain: entry).id == entry.id)
    #expect(cardPrompt(for: cardPromptThing(group, groupMain: entry))?.contains(entry.id) == true)
    #expect(cardPromptThing(group, groupMain: nil).id == group.id)
    #expect(cardPrompt(for: cardPromptThing(group, groupMain: nil)) == nil)
    #expect(cardPromptThing(app, groupMain: entry).id == app.id)
}

// A disabled button is dimmed, so the person sees that a click does
// nothing, and a pressed one shows a little less (R691).
@MainActor
@Test func aDisabledOrPressedButtonShowsLess() {
    let dimmed = FlareButtonStyle.opacity(isEnabled: false, isPressed: false)
    let normal = FlareButtonStyle.opacity(isEnabled: true, isPressed: false)
    let pressed = FlareButtonStyle.opacity(isEnabled: true, isPressed: true)
    #expect(dimmed < normal)
    #expect(pressed < normal)
}

// Every look of button shows a fill of its own under the pointer and while
// it is pressed, and a disabled button keeps its fill at rest, so the pointer
// never offers a click that does nothing (R733). `link` is the words in the
// accent of Settings (`ShowMoreButton` of a code block and the mail address
// of About), with the accent tint of the panel's `MoreLink`, as the prototype's
// `.text-btn` and `.more-link`.
@Test(arguments: [HoverLook.main, .neutral, .plain, .link])
func aButtonLightsUnderThePointerOnlyWhenEnabled(look: HoverLook) {
    let rest = ButtonFill.of(look, hovered: false, pressed: false, enabled: true)
    #expect(ButtonFill.of(look, hovered: true, pressed: false, enabled: true) != rest, "hovered")
    #expect(ButtonFill.of(look, hovered: false, pressed: true, enabled: true) != rest, "pressed")
    #expect(ButtonFill.of(look, hovered: true, pressed: false, enabled: false) == rest, "disabled and hovered")
    #expect(ButtonFill.of(look, hovered: true, pressed: true, enabled: false) == rest, "disabled and pressed")
}

// The words of a button take their lit color exactly when its fill lights:
// under the pointer or pressed, and only when enabled, so a disabled button
// under the pointer keeps the words at rest as it keeps its fill (R733).
// Each look has the words of the panel's button with the same role: the main
// look `onAccent` in both states, the neutral and the plain look `t2` that
// turns `t1`.
@Test(arguments: [
    ("main", FlareButtonStyle.Look.main, Theme.onAccent, Theme.onAccent),
    ("neutral", .neutral, Theme.t2, Theme.t1),
    ("plain", .plain, Theme.t2, Theme.t1),
])
func theWordsOfAButtonLightOnlyWithItsFill(row: String, look: FlareButtonStyle.Look, rest: Color, lit: Color) {
    let words = look.words
    #expect(words.color(hovered: false, pressed: false, enabled: true) == rest, "\(row): at rest")
    #expect(words.color(hovered: true, pressed: false, enabled: true) == lit, "\(row): hovered")
    #expect(words.color(hovered: false, pressed: true, enabled: true) == lit, "\(row): pressed")
    #expect(words.color(hovered: true, pressed: false, enabled: false) == rest, "\(row): disabled and hovered")
    #expect(words.color(hovered: true, pressed: true, enabled: false) == rest, "\(row): disabled and pressed")
}

// The progress line of the Urgent tab shows only with news: a thing fixed or
// ignored today. "0 of 2 fixed" with nothing ignored says nothing new
// (proposal 5.2).
@Test(arguments: [
    ("0 fixed and 0 ignored", 0, 0, false),
    ("1 fixed", 1, 0, true),
    ("1 ignored today", 0, 1, true),
])
func theProgressLineShowsOnlyWithNews(row: String, fixed: Int, ignored: Int, want: Bool) {
    let progress = UrgentProgress(fixed: fixed, total: 2 + fixed, ignoredToday: ignored)
    #expect(showsProgress(progress) == want, "\(row)")
}
