import Foundation
import Testing

@testable import FlareKit

// The short line of the Docker group row (Docker group design, section 4):
// each part is left out at 0 and singular at 1.
@Test(arguments: [
    ("nothing", DockerSummary(), ""),
    ("one of each", DockerSummary(dockerfiles: 1, repos: 1, running: 1, stopped: 1, unusedImages: 1),
     "1 Dockerfile in 1 repo · 1 running container · 1 stopped container · 1 unused image"),
    ("many", DockerSummary(dockerfiles: 3, repos: 2, running: 4, stopped: 0, unusedImages: 2),
     "3 Dockerfiles in 2 repos · 4 running containers · 2 unused images"),
    ("only stopped containers", DockerSummary(stopped: 2), "2 stopped containers"),
])
func theSummaryLineFollowsTheCounts(name: String, summary: DockerSummary, want: String) {
    #expect(dockerSummaryLine(summary) == want, "\(name)")
}

// With Docker off the counts of the containers come from the last scan
// that saw them, so the line names the containers with no state: a line
// that says "running" while Docker is off would be false.
@Test func theSummaryLineNamesNoStateWithDockerOff() {
    let s = DockerSummary(dockerfiles: 1, repos: 1, running: 1, stopped: 1, unusedImages: 2)
    #expect(dockerSummaryLine(s, dockerOff: true) == "1 Dockerfile in 1 repo · 2 containers · 2 unused images")
}

// The second line of the group row in the whole list is the summary line;
// with every count at 0 (a group of only no-fix or other images) it is the
// title of the main entry, so the row never has an empty line.
@Test(arguments: [
    ("counts", DockerSummary(running: 1), "1 running container"),
    ("no count", DockerSummary(), "Pull web:1"),
])
func theGroupRowLineFallsBackToTheMainEntry(name: String, summary: DockerSummary, want: String) throws {
    let json = """
        {"id": "docker|containers|web:1", "place": "mac", "kind": "docker_entry", "name": "web:1", "location": "",
         "when": "today", "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull a new copy"}, "action": {"type": "rebuild_image", "title": "Pull web:1"},
         "flaws": 1, "critical": 1}
        """
    let main = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
    let sections = DockerGroup(
        summary: summary, repos: [], containers: [main], built: [], noFix: [], other: [], unused: [], notChecked: [],
        dockerOff: false, order: [main.id])
    let group = ShownDockerGroup(
        entries: [main], sections: sections, main: main, flaws: 1, critical: 1,
        counts: FlawCounts(exploited: 0, likely: 0, critical: 1, high: 0, medium: 0, low: 0, unknown: 0))
    #expect(dockerRowLine(group) == want, "\(name)")
}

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
/// group) makes, as the main view shows it with nothing pending.
private func shownGroup(_ sections: [String: Any]) throws -> ShownDockerGroup {
    let group = try JSONDecoder().decode(DockerGroup.self, from: JSONSerialization.data(withJSONObject: sections))
    return try #require(shownDockerGroup(group, hidden: [], now: Date()))
}

// The group view opens with the entry of its card open, the group's main
// entry (controller ruling on Task 5), also when that entry is not the first
// of the view's order, so "Details" on the card opens the entry it named;
// when a pending ignore hides the main entry, the next main entry opens.
@MainActor
@Test func theGroupOpensTheEntryOfItsCard() throws {
    let presenter = try dockerFixture()
    let shown = try #require(presenter.dockerGroup("docker"))
    #expect(shown.entries.first?.id != "docker|containers|web:1")
    #expect(dockerShownOpen(.main, in: shown) == "docker|containers|web:1")
    let unused = try shownGroup(["unused": [dockerEntryJSON(id: "docker|unused", entry: "unused")]])
    #expect(dockerShownOpen(.main, in: unused) == "docker|unused")
    let main = shown.main
    presenter.setPending([
        PendingIgnore(
            thingID: main.id, name: main.name, when: main.when, kind: main.kind, location: main.location,
            pressedAt: Date(timeIntervalSince1970: 0), findingKeys: main.findingKeys, state: .toWrite)
    ])
    let pending = try #require(presenter.dockerGroup("docker"))
    #expect(pending.main.id != main.id)
    #expect(dockerShownOpen(.main, in: pending) == pending.main.id)
}

// One entry is open at a time. An entry that the person opened stays open,
// one that they closed stays closed, and an open entry that leaves the group
// (ignored or fixed) gives its place to the main entry.
@MainActor
@Test func anOpenEntryThatLeavesOpensTheMainEntry() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let unused = "docker|unused"
    #expect(dockerShownOpen(.entry(unused), in: shown) == unused)
    #expect(dockerShownOpen(.none, in: shown) == nil)
    #expect(dockerShownOpen(.entry("docker|containers|gone:1"), in: shown) == shown.main.id)
}

// A check from the group view whose entry is fixed or left the list takes
// its row away; its result shows at the top of the view, so the press is
// never answered by nothing. A result of an entry that still shows stays
// under that entry, and a check that still runs shows in its button.
@MainActor
@Test func aCheckWhoseEntryLeftShowsItsResultAtTheTop() throws {
    let shown = try #require(try dockerFixture().dockerGroup("docker"))
    let web = try #require(shown.entries.first { $0.id == "docker|containers|web:1" })
    let gone = try JSONDecoder().decode(
        Thing.self, from: JSONSerialization.data(withJSONObject: dockerEntryJSON(id: "docker|containers|gone:1")))
    let fixed = CheckState.done(.fixed, name: "gone:1", imagesLeft: nil)
    let left = CheckState.done(.leftList, name: "gone:1", imagesLeft: nil)
    #expect(dockerLostResult(checked: gone, in: shown, state: fixed) == fixed)
    #expect(dockerLostResult(checked: gone, in: shown, state: left) == left)
    #expect(dockerLostResult(checked: gone, in: shown, state: .checking(name: "gone:1")) == nil)
    #expect(dockerLostResult(checked: web, in: shown, state: fixed) == nil)
    #expect(dockerLostResult(checked: nil, in: shown, state: fixed) == nil)
}
