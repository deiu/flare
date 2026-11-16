import Foundation

// The words of the rows of the Docker group view (R697): the second line of
// an entry row, and the one row of the images that Flare cannot check. The
// words of the entries themselves stay in DockerWords.swift, which the Docker
// pull advice owns; this file only joins them for a row.

/// dockerRowContext gives the parts of the second line of the row of entry
/// `id`, after its reason word: a FROM line by its ref and its Dockerfile
/// (the section heading names the repo), a package with no fix by the images
/// that hold it ("in db:1"), the unused images by their names, and any other
/// entry by its notes (dockerEntryNotes: a build stage, a Compose line that
/// no container runs, its containers, the entries that also use its images).
/// A FROM line entry adds its notes after its line. The notes keep their
/// capitals, because their words belong to DockerWords. A list of images
/// names three and counts the rest, so the row stays short and still says
/// how much it holds; the open entry's command names them all.
func dockerRowContext(of id: Thing.ID, in group: ShownDockerGroup) -> [String] {
    guard let entry = group.entries.first(where: { $0.id == id }), let docker = entry.dockerEntry else { return [] }
    var parts: [String] = []
    for repo in group.sections.repos {
        for line in repo.lines where line.entries.contains(where: { $0.id == id }) {
            parts += ["FROM \(line.ref)", relativeToFolder(line.dockerfile, folder: repo.location)]
        }
    }
    let notes = dockerEntryNotes(entry, among: group.entries, dockerOff: group.sections.dockerOff)
    switch docker.entry {
    // The images of a package with no fix are the images that the "Also
    // used by" note names by their entries, so the row says them once.
    case "no_fix" where !docker.images.isEmpty:
        parts.append("in " + imageList(docker.images))
    case "unused" where !docker.images.isEmpty:
        parts.append(imageList(docker.images))
        parts += notes
    default:
        parts += notes
    }
    return parts
}

/// imageList names at most three images and counts the rest.
private func imageList(_ images: [String]) -> String {
    let shown = images.prefix(3).joined(separator: ", ")
    return images.count > 3 ? "\(shown) and \(images.count - 3) more" : shown
}

/// notCheckedRowWords gives the words of the one row of the FROM lines that
/// Flare cannot check (R697; the plural is a builder choice). It counts
/// images, so one ref in two Dockerfiles is one image; the open row lists
/// each line.
func notCheckedRowWords(_ lines: [DockerFrom]) -> String {
    let count = Set(lines.map(\.ref)).count
    return "\(count) image\(count == 1 ? "" : "s") that Flare cannot check"
}
