import SwiftUI

// The Docker group view (Docker group design, section 4, layout A; rulings
// R569 and R571): the Dockerfiles of each repo by FROM line, then the
// containers, the images built on this Mac, the packages with no fix, the
// other images and the unused images, then the FROM lines that Flare cannot
// check. Each entry has its commands with Copy and an Ignore of its own. No
// button runs a command: a command only copies, with the folder to run it in.

/// DockerGroupView is the body of the group view. The popover gives it the
/// header and the scroll area, as for the list of flaws.
struct DockerGroupView: View {
    let group: ShownDockerGroup
    /// The ignored entries of the group, with "Show again" (R549).
    let ignored: [IgnoredRow]
    /// Opens the detail view of an entry.
    let open: (Thing.ID) -> Void
    /// Ignores one entry; nil hides the button, for a popover with no
    /// controller. The group itself is never ignored (R571).
    let ignore: ((Thing) -> Void)?
    /// Nil hides "Show again", for a popover with no controller.
    let showAgain: ((IgnoredRow) -> Void)?

    var body: some View {
        let sections = group.sections
        VStack(alignment: .leading, spacing: 0) {
            ForEach(dockerSections(sections), id: \.title) { section in
                switch section {
                case .dockerfiles:
                    DockerTitle(section: section)
                    ForEach(Array(sections.repos.enumerated()), id: \.offset) { _, repo in
                        repoBlock(repo)
                    }
                case .containers: entries(section, sections.containers)
                case .built: entries(section, sections.built)
                case .noFix: entries(section, sections.noFix)
                case .other: entries(section, sections.other)
                case .unused: entries(section, sections.unused)
                case .notChecked:
                    DockerTitle(section: section)
                    ForEach(Array(sections.notChecked.enumerated()), id: \.offset) { _, from in
                        NotCheckedLine(from: from)
                    }
                case .dockerOff:
                    DockerOffLine()
                }
            }
            if !ignored.isEmpty {
                IgnoredSection(title: "Ignored", rows: ignored, showTab: false, showAgain: showAgain)
            }
        }
        .padding(.vertical, 6)
    }

    private func entries(_ section: DockerSection, _ things: [Thing]) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            DockerTitle(section: section)
            ForEach(things, id: \.id) { entryRow($0) }
        }
    }

    /// One repo: its name, each FROM line with its entries, and the images
    /// built from it under "Built on this Mac" (R569).
    private func repoBlock(_ repo: DockerRepo) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(repo.name.isEmpty ? repo.location : repo.name)
                .font(Theme.text(.bodyMedium))
                .foregroundStyle(Theme.soft)
                .lineLimit(1)
                .truncationMode(.middle)
                .padding(.horizontal, 16)
                .padding(.top, 8)
            ForEach(Array(repo.lines.enumerated()), id: \.offset) { _, line in
                HStack(spacing: 6) {
                    Text("FROM \(line.ref)")
                        .font(Theme.text(.code))
                        .foregroundStyle(Theme.muted)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Text(relativeToFolder(line.dockerfile, folder: repo.location))
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 16)
                .padding(.top, 6)
                ForEach(line.entries, id: \.id) { entryRow($0) }
            }
            if !repo.built.isEmpty {
                Text("Built on this Mac")
                    .font(Theme.text(.captionSemibold))
                    .foregroundStyle(Theme.quiet)
                    .padding(.horizontal, 16)
                    .padding(.top, 6)
                ForEach(repo.built, id: \.id) { entryRow($0) }
            }
        }
    }

    private func entryRow(_ entry: Thing) -> some View {
        DockerEntryRow(
            entry: entry, notes: dockerEntryNotes(entry, among: group.entries, dockerOff: group.sections.dockerOff),
            open: { open(entry.id) },
            ignore: ignore.map { ignore in { ignore(entry) } })
    }
}

/// DockerTitle is the small title of a section.
private struct DockerTitle: View {
    let section: DockerSection

    var body: some View {
        Text(section.title)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(Theme.quiet)
            .padding(.horizontal, 16)
            .padding(.top, 12)
            .padding(.bottom, 2)
            .accessibilityAddTraits(.isHeader)
    }
}

/// DockerEntryRow is one entry: its action title with its sign and short
/// effort (a click opens the detail of the entry), the quiet notes, each
/// command in a block with Copy and its folder, and "Ignore" for this entry.
struct DockerEntryRow: View {
    let entry: Thing
    let notes: [String]
    let open: () -> Void
    let ignore: (() -> Void)?

    @State private var hovering = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            // With no note, "Ignore" takes the line of the title when it
            // fits, so it adds no line; else it has a line of its own.
            if notes.isEmpty, let ignore {
                ViewThatFits(in: .horizontal) {
                    titleRow(ignore: ignore)
                    VStack(alignment: .leading, spacing: 6) {
                        titleRow(ignore: nil)
                        HStack {
                            Spacer(minLength: 0)
                            ignoreButton(ignore)
                        }
                    }
                }
            } else {
                titleRow(ignore: nil)
                if !notes.isEmpty || ignore != nil {
                    HStack(alignment: .bottom, spacing: 8) {
                        VStack(alignment: .leading, spacing: 2) {
                            ForEach(notes, id: \.self) { note in
                                Text(note)
                                    .font(Theme.text(.caption))
                                    .foregroundStyle(Theme.quiet)
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        Spacer(minLength: 0)
                        if let ignore { ignoreButton(ignore) }
                    }
                }
            }
            ForEach(Array(dockerCommands(of: entry).enumerated()), id: \.offset) { _, line in
                DockerCommandBlock(line: line)
            }
            // The steps come after the commands (ruling R562): the pull
            // before the step that starts the container again.
            ForEach(Array(visibleSteps(entry).enumerated()), id: \.offset) { _, step in
                Text(step)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, 8)
        .padding(.bottom, 6)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovering ? Theme.hover : .clear))
        .padding(.horizontal, 8)
    }

    private func titleRow(ignore: (() -> Void)?) -> some View {
        HStack(alignment: .center, spacing: 8) {
            Button(action: open) {
                HStack(alignment: .top, spacing: 8) {
                    Text(entry.action.title)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.text)
                        .lineLimit(2)
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 8)
                    SignLabel(sign: ReasonSign.of(entry))
                    Text(shortEffort(entry.effort))
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(1)
                        .fixedSize()
                    Chevron()
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovering = $0 }
            .help("Show this entry")
            if let ignore { ignoreButton(ignore) }
        }
        .padding(.top, 6)
    }

    private func ignoreButton(_ ignore: @escaping () -> Void) -> some View {
        Button(action: ignore) {
            Text("Ignore")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.soft)
                .padding(.horizontal, 10)
                .frame(minHeight: 24)
                .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Theme.softFill))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .help("Hide this entry until you show it again")
        .accessibilityLabel("Ignore \(entry.action.title)")
    }
}

/// DockerCommandBlock is one command of an entry in a block with Copy, with
/// "In <folder>" above it when it has a folder. Copy gives the cd line of
/// that folder (ruling R562), because the command names bare file names.
struct DockerCommandBlock: View {
    let line: DockerCommandLine

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            if !line.folder.isEmpty {
                Text("In \(line.folder)")
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .fixedSize(horizontal: false, vertical: true)
            }
            CodeBlock(
                text: line.command, copyText: line.copy, moreWords: "Show the full command",
                copiedWords: "Copied. Paste it into a terminal.")
        }
    }
}

/// NotCheckedLine is a FROM line whose image is not on this Mac, with the
/// `docker pull` that lets the next scan check it (ruling R565). A ref that
/// the engine gave no command for shows with none.
private struct NotCheckedLine: View {
    let from: DockerFrom

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Text("FROM \(from.ref)")
                    .font(Theme.text(.code))
                    .foregroundStyle(Theme.soft)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(relativeToFolder(from.dockerfile, folder: from.repo))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 0)
            }
            if !from.command.isEmpty {
                CodeBlock(
                    text: from.command, copyText: Copied.holdsControl(from.command) ? nil : from.command,
                    moreWords: "Show the full command", copiedWords: "Copied. Paste it into a terminal.")
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 6)
    }
}

/// DockerOffLine says that Docker is not running, in place of the FROM lines
/// that Flare cannot check, which it cannot tell then (ruling R565).
private struct DockerOffLine: View {
    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "eye.slash")
                .font(.system(size: 12))
                .foregroundStyle(Theme.notSure)
            Text(DockerSection.dockerOff.title)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.notSure)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}
