import Foundation

// The words of the Docker group that the app makes itself (Docker group
// design, section 4). The engine gives the counts; the app says them.

/// dockerSummaryLine gives the short line of the group row: "3 Dockerfiles
/// in 2 repos · 1 running container · 2 unused images" (spec 4). A part
/// with a count of 0 is left out, and a count of 1 takes the singular. The
/// stopped containers are a part of their own, after the running ones: a
/// stopped container uses its image too (spec 6, point 6), and a Mac with
/// only stopped containers must not get a line that names none (builder
/// ruling on Task 10). With every count at 0 the line is "". With Docker
/// off the counts of the containers are those of the last scan that saw
/// them, so the line names them with no state ("2 containers"): it must not
/// say that a container runs while Flare cannot see it.
func dockerSummaryLine(_ s: DockerSummary, dockerOff: Bool = false) -> String {
    var parts: [String] = []
    if s.dockerfiles > 0 {
        var part = counted(s.dockerfiles, "Dockerfile")
        if s.repos > 0 {
            part += " in " + counted(s.repos, "repo")
        }
        parts.append(part)
    }
    if dockerOff {
        if s.running + s.stopped > 0 {
            parts.append(counted(s.running + s.stopped, "container"))
        }
    } else {
        if s.running > 0 {
            parts.append(counted(s.running, "running container"))
        }
        if s.stopped > 0 {
            parts.append(counted(s.stopped, "stopped container"))
        }
    }
    if s.unusedImages > 0 {
        parts.append(counted(s.unusedImages, "unused image"))
    }
    return parts.joined(separator: " · ")
}

extension DockerGroup {
    /// containersSeenBefore says that the states of the containers may be
    /// those of an earlier scan: Docker did not run, or this scan did not
    /// check an entry of the containers, as after Docker was removed, when
    /// the engine keeps the entries with no "Docker was not running" entry.
    /// The summary line then names the containers with no state.
    var containersSeenBefore: Bool {
        dockerOff || containers.contains { $0.notChecked != nil }
    }
}

/// counted gives "1 repo" or "2 repos". Every noun of the line takes a
/// plain "s".
private func counted(_ n: Int, _ noun: String) -> String {
    "\(n) \(noun)\(n == 1 ? "" : "s")"
}

/// DockerCommandLine is one command of an entry as a view draws it: the
/// folder to run it in ("" for none), the command, and what Copy gives, or
/// nil when the line is not safe to paste.
struct DockerCommandLine: Equatable {
    let folder: String
    let command: String
    let copy: String?
}

/// dockerCopyText is what Copy gives for a command of an entry (ruling
/// R562): with a folder the whole `cd '<folder>' && <command>` line, because
/// a Compose command names bare file names and must run in its folder, and
/// with none the command as it is. A control character in either part gives
/// nil, because a terminal takes a pasted control character as a key (R291).
func dockerCopyText(_ command: DockerCommand) -> String? {
    guard !command.command.isEmpty, !Copied.holdsControl(command.command) else { return nil }
    return command.folder.isEmpty ? command.command : Copied.commandLine(folder: command.folder, command: command.command)
}

/// dockerCommands gives the commands of a Docker entry, each with its
/// folder. Any other thing, and an entry that an older engine wrote with no
/// commands, has none; the single command of its action shows as for any
/// thing.
func dockerCommands(of thing: Thing) -> [DockerCommandLine] {
    (thing.dockerEntry?.commands ?? []).filter { !$0.command.isEmpty }.map {
        DockerCommandLine(folder: $0.folder, command: $0.command, copy: dockerCopyText($0))
    }
}

/// DockerSection is one section of the Docker pane, in the order of the pane
/// (ruling R569).
enum DockerSection: Equatable {
    case dockerfiles, containers, built, noFix, other, unused
    /// The FROM lines that Flare cannot check, each with its pull command.
    case notChecked
    /// The one line that Docker is not running, in place of that list.
    case dockerOff

    var title: String {
        switch self {
        case .dockerfiles: "Dockerfiles"
        case .containers: "Containers"
        case .built: "Built on this Mac"
        case .noFix: "No fix yet"
        case .other: "Other images"
        case .unused: "Unused images"
        case .notChecked: "Flare cannot check these"
        case .dockerOff: "Docker is not running"
        }
    }
}

/// dockerSections gives the sections of the Docker pane that have something
/// to show, in the order of ruling R569. With Docker off the engine lists no
/// FROM line as not checked, and the pane says that Docker is not running.
func dockerSections(_ group: DockerGroup) -> [DockerSection] {
    var sections: [DockerSection] = []
    if !group.repos.isEmpty { sections.append(.dockerfiles) }
    if !group.containers.isEmpty { sections.append(.containers) }
    if !group.built.isEmpty { sections.append(.built) }
    if !group.noFix.isEmpty { sections.append(.noFix) }
    if !group.other.isEmpty { sections.append(.other) }
    if !group.unused.isEmpty { sections.append(.unused) }
    if group.dockerOff {
        sections.append(.dockerOff)
    } else if !group.notChecked.isEmpty {
        sections.append(.notChecked)
    }
    return sections
}

/// dockerEntryNotes gives the quiet lines under an entry of the Docker pane:
/// a build stage that is not shipped, a Compose line that no container
/// runs, the containers of the entry, and the other entries that use its
/// images, named by their words (`among` holds the entries that show; an ID
/// that is not there is left out). With Docker off, or for an entry that
/// this scan did not check, the state of a container is the one of the last
/// scan that saw it, so it is said in the past.
func dockerEntryNotes(_ entry: Thing, among entries: [Thing], dockerOff: Bool = false) -> [String] {
    guard let docker = entry.dockerEntry else { return [] }
    var notes: [String] = []
    if docker.stage == "build" {
        notes.append("Build stage, not shipped")
    }
    if docker.entry == "compose" {
        notes.append("Not running now")
    }
    if !docker.containers.isEmpty {
        let was = dockerOff || entry.notChecked != nil ? "was " : ""
        notes.append(
            docker.containers.map { "\($0.name) \(was)\($0.state == "running" ? "running" : "stopped")" }
                .joined(separator: ", "))
    }
    if !docker.alsoUsedBy.isEmpty {
        // An entry that does not show (a pending ignore hides it) is left
        // out: its ID ends in "pull" or "tag" and would read as a name.
        let names = docker.alsoUsedBy.compactMap { id in entries.first { $0.id == id }?.name }
        if !names.isEmpty {
            notes.append("Also used by " + names.joined(separator: ", "))
        }
    }
    return notes
}

/// relativeToFolder gives `path` below `folder` without the folder, or the
/// path as it is when it is not below it. The view shows a Dockerfile by
/// the part that its repo does not already say.
func relativeToFolder(_ path: String, folder: String) -> String {
    let prefix = folder.hasSuffix("/") ? folder : folder + "/"
    return !folder.isEmpty && path.hasPrefix(prefix) ? String(path.dropFirst(prefix.count)) : path
}
