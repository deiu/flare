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
