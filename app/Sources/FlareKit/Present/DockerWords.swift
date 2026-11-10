import Foundation

// The words of the Docker group that the app makes itself (Docker group
// design, section 4). The engine gives the counts; the app says them.

/// dockerSummaryLine gives the short line of the group row: "3 Dockerfiles
/// in 2 repos · 1 running container · 2 unused images" (spec 4). A part
/// with a count of 0 is left out, and a count of 1 takes the singular. The
/// stopped containers are a part of their own, after the running ones: a
/// stopped container uses its image too (spec 6, point 6), and a Mac with
/// only stopped containers must not get a line that names none (builder
/// ruling on Task 10). With every count at 0 the line is "".
func dockerSummaryLine(_ s: DockerSummary) -> String {
    var parts: [String] = []
    if s.dockerfiles > 0 {
        var part = counted(s.dockerfiles, "Dockerfile")
        if s.repos > 0 {
            part += " in " + counted(s.repos, "repo")
        }
        parts.append(part)
    }
    if s.running > 0 {
        parts.append(counted(s.running, "running container"))
    }
    if s.stopped > 0 {
        parts.append(counted(s.stopped, "stopped container"))
    }
    if s.unusedImages > 0 {
        parts.append(counted(s.unusedImages, "unused image"))
    }
    return parts.joined(separator: " · ")
}

/// counted gives "1 repo" or "2 repos". Every noun of the line takes a
/// plain "s".
private func counted(_ n: Int, _ noun: String) -> String {
    "\(n) \(noun)\(n == 1 ? "" : "s")"
}
