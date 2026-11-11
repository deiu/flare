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
