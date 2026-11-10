import Foundation

// The Docker group as the main view shows it (Docker group design, section
// 4; ruling R571). The engine gives one group thing whose time word, words
// and counts cover every entry (R568). An Ignore acts on one entry, and a
// pending ignore hides that entry at once, before a scan applies the marks
// (R547), so the app takes the group apart again: the row's tab, the words
// of its card and its counts come only from the entries that still show.

/// The kind of the group thing of the Docker images (ruling R568). It holds
/// every finding key of its entries, so a lookup by key skips it and finds
/// the entry.
let dockerGroupKind = "docker"

/// ShownDockerGroup is the Docker group without the entries that a pending
/// ignore hides or that are put aside with "Tomorrow" until a later time.
public struct ShownDockerGroup: Sendable {
    /// The entries that show, in the order of the group view (ruling R569).
    public let entries: [Thing]
    /// The sections of the group with only the entries that show, and the
    /// summary counted over them; the FROM lines that Flare cannot check
    /// and the Docker not running state stay as the engine gave them.
    public let sections: DockerGroup
    /// The entry whose words the row and the card take: the engine's main
    /// entry while it shows, else the first entry of the most urgent tab.
    public let main: Thing
    /// The flaws of the entries that show, each flaw ID once.
    public let flaws: Int
    public let critical: Int
    public let counts: FlawCounts

    /// The tab of the group row (ruling R571): the most urgent time word of
    /// the entries that show, which is the time word of the main entry.
    public var tab: UrgencyTab { UrgencyTab.of(when: main.when) }
}

/// shownDockerGroup gives the group of `thing` as the main view shows it at
/// `now`, or nil when no entry shows, and the row then hides (ruling R571).
/// `hidden` holds the IDs of the entries that a pending ignore hides.
func shownDockerGroup(_ group: DockerGroup, of thing: Thing, hidden: Set<Thing.ID>, now: Date) -> ShownDockerGroup? {
    // An entry put aside until tomorrow stays out until its time has come,
    // as a thing of the main list does; the engine already took the group's
    // time word from an entry that is not put aside (controller ruling on
    // Task 8), and the app must agree with it.
    let shows = { (entry: Thing) in !hidden.contains(entry.id) && (entry.tomorrowUntil ?? .distantPast) <= now }
    let entries = group.entries.filter(shows)
    let rank = { (entry: Thing) in UrgencyTab.allCases.firstIndex(of: UrgencyTab.of(when: entry.when)) ?? 0 }
    guard let top = entries.map(rank).min() else { return nil }
    // The entries are in the order of the view, not of urgency, so the
    // engine's main entry is found by its action, which the group copies
    // (R568). With no pending ignore this keeps the engine's words; when the
    // main entry hides, the first entry of the most urgent tab takes its
    // place.
    let candidates = entries.filter { rank($0) == top }
    let main = candidates.first { sameAction($0.action, thing.action) } ?? candidates[0]
    let (flaws, counts) = flawCounts(of: entries)
    return ShownDockerGroup(
        entries: entries, sections: group.keeping(shows), main: main, flaws: flaws, critical: counts.critical,
        counts: counts)
}

private func sameAction(_ a: Action, _ b: Action) -> Bool {
    a.type == b.type && a.title == b.title && a.command == b.command
}

/// flawCounts counts the flaws of the entries by flaw ID, each once, with
/// the strongest level and facts that any entry gives it, as the engine
/// counts the group (groupCounts in internal/things/compose.go): one CVE can
/// be in two images.
private func flawCounts(of entries: [Thing]) -> (Int, FlawCounts) {
    let levels = ["unknown": 0, "low": 1, "medium": 2, "high": 3, "critical": 4]
    var byID: [String: (level: String, exploited: Bool, likely: Bool)] = [:]
    for flaw in entries.flatMap(\.flawList) {
        guard var current = byID[flaw.id] else {
            byID[flaw.id] = (flaw.level, flaw.exploited, flaw.likely)
            continue
        }
        if levels[flaw.level, default: 0] > levels[current.level, default: 0] {
            current.level = flaw.level
        }
        current.exploited = current.exploited || flaw.exploited
        current.likely = current.likely || flaw.likely
        byID[flaw.id] = current
    }
    var c = (exploited: 0, likely: 0, critical: 0, high: 0, medium: 0, low: 0, unknown: 0)
    for flaw in byID.values {
        // A flaw used in real attacks is not counted as likely too.
        if flaw.exploited {
            c.exploited += 1
        } else if flaw.likely {
            c.likely += 1
        }
        switch flaw.level {
        case "critical": c.critical += 1
        case "high": c.high += 1
        case "medium": c.medium += 1
        case "low": c.low += 1
        default: c.unknown += 1
        }
    }
    return (
        byID.count,
        FlawCounts(
            exploited: c.exploited, likely: c.likely, critical: c.critical, high: c.high, medium: c.medium,
            low: c.low, unknown: c.unknown)
    )
}

extension DockerGroup {
    /// keeping gives the group with only the entries for which `shows` is
    /// true. A FROM line, or a repo, with no entry left leaves the view, and
    /// the summary is counted again as the engine counts it (dockerGroup in
    /// internal/things/compose.go), so the line of the row never names a
    /// container or an image of a hidden entry.
    func keeping(_ shows: (Thing) -> Bool) -> DockerGroup {
        let repos = repos.compactMap { repo -> DockerRepo? in
            let lines = repo.lines.compactMap { line -> DockerLine? in
                let entries = line.entries.filter(shows)
                return entries.isEmpty
                    ? nil
                    : DockerLine(
                        dockerfile: line.dockerfile, stageID: line.stageID, ref: line.ref, stage: line.stage,
                        entries: entries)
            }
            let built = repo.built.filter(shows)
            return lines.isEmpty && built.isEmpty
                ? nil : DockerRepo(name: repo.name, location: repo.location, lines: lines, built: built)
        }
        let containers = containers.filter(shows)
        let unused = unused.filter(shows)
        var summary = DockerSummary()
        summary.dockerfiles = Set(repos.flatMap { $0.lines.map(\.dockerfile) }).count
        summary.repos = repos.count
        for container in containers.flatMap({ $0.dockerEntry?.containers ?? [] }) {
            if container.state == "running" {
                summary.running += 1
            } else {
                summary.stopped += 1
            }
        }
        summary.unusedImages = unused.reduce(0) { $0 + ($1.dockerEntry?.images.count ?? 0) }
        return DockerGroup(
            summary: summary, repos: repos, containers: containers, built: built.filter(shows),
            noFix: noFix.filter(shows), other: other.filter(shows), unused: unused, notChecked: notChecked,
            dockerOff: dockerOff)
    }
}
