import Foundation

// The words of the rows of the Docker pane (R697): the second line of an
// entry row, and the one row of the images that Flare cannot check. The
// words of the entries themselves stay in DockerWords.swift, which the Docker
// pull advice owns; this file only joins them for a row. It also decides
// which entry of the pane shows open, and where the result of a check of an
// entry that left shows.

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

/// dockerShownOpen gives the entry that shows open: the group's main entry at
/// the start, whose reason the reason box at the top of the pane shows
/// (controller ruling on Task 5, which changes R697's first entry of the
/// first section; the old card named that entry too, and its "Details"
/// opened it); an entry that the person opened while it is in the group; the main
/// entry again when the opened one left (an ignore, a fix); and none
/// when the person closed it.
func dockerShownOpen(_ open: DockerViewState.Open, in group: ShownDockerGroup) -> Thing.ID? {
    switch open {
    case .main: group.main.id
    case .entry(let id): group.entries.contains { $0.id == id } ? id : group.main.id
    case .none: nil
    }
}

/// dockerLostResult gives the result of a check of an entry in the Docker
/// pane whose entry left the group: it is fixed, or it left the list. Its
/// row and the result under it are gone then, so the pane shows the result
/// at its top (`paneTopResult`), and the press is never answered by nothing. Any other result
/// shows under its entry, and a check that runs shows in its button.
func dockerLostResult(checked: Thing?, in group: ShownDockerGroup, state: CheckState?) -> CheckState? {
    guard let checked, let state, state.endsTheCard, !group.entries.contains(where: { $0.id == checked.id }) else {
        return nil
    }
    return state
}

/// DockerViewState is the state of the pane of the Docker group (R697). It
/// lives in `PanelModel` and not in the view, because a click on a
/// notification opens an entry (`PanelModel.revealEntry`, M15).
public struct DockerViewState {
    /// Which entry is open: the group's main entry, whose reason the reason
    /// box of the pane shows (R697, controller ruling 1), an entry that the person opened,
    /// or none after the person closed the open one.
    public enum Open: Equatable {
        case main
        case entry(Thing.ID)
        case none
    }

    public var open: Open
    /// The entry of the last press of "Check again" in the view, so that its
    /// result still shows when its row leaves (dockerLostResult).
    public var checked: Thing?
    /// True while the row of the images that Flare cannot check is open.
    public var notCheckedOpen: Bool

    public init(open: Open = .main, checked: Thing? = nil, notCheckedOpen: Bool = false) {
        self.open = open
        self.checked = checked
        self.notCheckedOpen = notCheckedOpen
    }
}
