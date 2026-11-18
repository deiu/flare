import SwiftUI

// The Docker group view (Docker group design, section 4, layout A; rulings
// R569 and R571; one entry open at a time since R697, which changes mockup A):
// the count line of the group, then the Dockerfiles of each repo, the
// containers, the images built on this Mac, the packages with no fix, the
// other images and the unused images, each entry a row; then one row of the
// FROM lines that Flare cannot check. A row gives the entry's title, its
// reason and where it is, and its effort; a click opens it in place, with
// its commands, its folder lines, its steps, "Details", "Check again" and
// "Ignore", and closes the entry that was open. The view opens with the
// entry of the group card open (controller ruling on Task 5). No button runs
// a command: a command only copies, with the folder to run it in.

/// DockerGroupView is the body of the group view. The popover gives it the
/// header and the scroll area, as for the list of flaws.
struct DockerGroupView: View {
    let group: ShownDockerGroup
    /// The ignored entries of the group, with "Show again" (R549).
    let ignored: [IgnoredRow]
    /// Opens the detail view of an entry ("Details").
    let openDetail: (Thing.ID) -> Void
    /// Ignores one entry; nil hides the button, for a popover with no
    /// controller. The group itself is never ignored (R571).
    let ignore: ((Thing) -> Void)?
    /// Nil hides "Show again", for a popover with no controller.
    let showAgain: ((IgnoredRow) -> Void)?
    /// Starts a check of one entry, as the detail view of the entry does;
    /// nil hides the button.
    let checkAgain: ((Thing) -> Void)?
    /// What the check of an entry says, by the entry's ID.
    let check: (Thing.ID) -> CheckState?
    /// The open entry, the last check and the row of the images that Flare
    /// cannot check. The popover keeps it in its router, so the view keeps
    /// it across Back (controller ruling on Task 5); a render test gives a
    /// constant.
    @Binding var state: DockerViewState

    /// Makes the view. With no `state` the view starts with the main entry
    /// open and keeps nothing, for a render test.
    init(
        group: ShownDockerGroup, ignored: [IgnoredRow], openDetail: @escaping (Thing.ID) -> Void,
        ignore: ((Thing) -> Void)?, showAgain: ((IgnoredRow) -> Void)?, checkAgain: ((Thing) -> Void)? = nil,
        check: @escaping (Thing.ID) -> CheckState? = { _ in nil },
        state: Binding<DockerViewState> = .constant(DockerViewState())
    ) {
        self.group = group
        self.ignored = ignored
        self.openDetail = openDetail
        self.ignore = ignore
        self.showAgain = showAgain
        self.checkAgain = checkAgain
        self.check = check
        _state = state
    }

    /// shownOpen gives the entry that shows open: the group's main entry at
    /// the start, which is the entry of the card that opened the view
    /// (controller ruling on Task 5, which changes R697's first entry of the
    /// first section), so "in Details" on the card points at an open entry;
    /// an entry that the person opened while it is in the group; the main
    /// entry again when the opened one left (an ignore, a fix); and none
    /// when the person closed it.
    static func shownOpen(_ open: DockerViewState.Open, in group: ShownDockerGroup) -> Thing.ID? {
        switch open {
        case .main: group.main.id
        case .entry(let id): group.entries.contains { $0.id == id } ? id : group.main.id
        case .none: nil
        }
    }

    /// lostResult gives the result of a check from this view whose entry
    /// left the group: it is fixed, or it left the list. Its row and the
    /// result under it are gone then, so the view shows the result at its
    /// top, and the press is never answered by nothing. Any other result
    /// shows under its entry, and a check that runs shows in its button.
    static func lostResult(checked: Thing?, in group: ShownDockerGroup, state: CheckState?) -> CheckState? {
        guard let checked, let state, state.endsTheCard, !group.entries.contains(where: { $0.id == checked.id }) else {
            return nil
        }
        return state
    }

    var body: some View {
        let sections = group.sections
        let shown = Self.shownOpen(state.open, in: group)
        VStack(alignment: .leading, spacing: 0) {
            // The counts of the group, which the card no longer shows (R697);
            // the row of the whole list keeps them too. With every count at 0
            // there is no line: the rows say the rest.
            let summary = dockerSummaryLine(sections.summary, dockerOff: sections.dockerOff)
            if !summary.isEmpty {
                Text(summary)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 16)
                    .padding(.top, 8)
            }
            if let checked = state.checked,
                let lost = Self.lostResult(checked: checked, in: group, state: check(checked.id))
            {
                CheckResultView(state: lost, thing: checked)
                    .padding(.horizontal, 16)
                    .padding(.top, 10)
            }
            ForEach(dockerSections(sections), id: \.title) { section in
                switch section {
                case .dockerfiles:
                    ForEach(Array(sections.repos.enumerated()), id: \.offset) { _, repo in
                        repoBlock(repo, shown: shown)
                    }
                case .containers: entries(section.title, sections.containers, shown: shown)
                case .built: entries(section.title, sections.built, shown: shown)
                case .noFix: entries(section.title, sections.noFix, shown: shown)
                case .other: entries(section.title, sections.other, shown: shown)
                case .unused: entries(section.title, sections.unused, shown: shown)
                case .notChecked:
                    NotCheckedRow(lines: sections.notChecked, isOpen: $state.notCheckedOpen)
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

    private func entries(_ title: String, _ things: [Thing], shown: Thing.ID?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            DockerTitle(title: title)
            ForEach(things, id: \.id) { entryRow($0, shown: shown) }
        }
    }

    /// One repo: a heading that names it, the entries of its FROM lines (each
    /// row names its line), then the images built from it under "Built on
    /// this Mac" (R569). The heading of mockup 5.1 names the repo, so a row
    /// needs only the line.
    private func repoBlock(_ repo: DockerRepo, shown: Thing.ID?) -> some View {
        let name = repo.name.isEmpty ? repo.location : repo.name
        return VStack(alignment: .leading, spacing: 0) {
            DockerTitle(title: "\(DockerSection.dockerfiles.title) · \(name)")
            ForEach(Array(repo.lines.enumerated()), id: \.offset) { _, line in
                ForEach(line.entries, id: \.id) { entryRow($0, shown: shown) }
            }
            if !repo.built.isEmpty {
                DockerTitle(title: "\(DockerSection.built.title) · \(name)")
                ForEach(repo.built, id: \.id) { entryRow($0, shown: shown) }
            }
        }
    }

    private func entryRow(_ entry: Thing, shown: Thing.ID?) -> some View {
        DockerEntryRow(
            entry: entry, context: dockerRowContext(of: entry.id, in: group), isOpen: shown == entry.id,
            toggle: {
                // One entry is open at a time: a click opens the row and
                // closes the open one, and a click on the open row closes it.
                state.open = Self.shownOpen(state.open, in: group) == entry.id ? .none : .entry(entry.id)
            },
            openDetail: { openDetail(entry.id) },
            ignore: ignore.map { ignore in { ignore(entry) } },
            checkAgain: checkAgain.map { checkAgain in
                {
                    state.checked = entry
                    checkAgain(entry)
                }
            },
            check: check(entry.id)
        )
        // The scroll of the popover brings the open entry into view by this
        // ID when the view shows.
        .id(entry.id)
    }
}

/// DockerTitle is the small title of a section.
private struct DockerTitle: View {
    let title: String

    var body: some View {
        Text(title)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(Theme.quiet)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, 16)
            .padding(.top, 12)
            .padding(.bottom, 2)
            .accessibilityAddTraits(.isHeader)
    }
}

/// DockerEntryRow is one entry (R697). Closed, it is the title in full, a
/// second line with the reason word and where the entry is, and the short
/// effort; a click opens it in place. Open, it adds the commands, each in a
/// block with Copy and "In <folder>" above a command that has a folder, the
/// steps, "Details", "Check again" and "Ignore" for this entry, and the result
/// of a check of it. The title and the second line wrap, so no word is cut.
struct DockerEntryRow: View {
    let entry: Thing
    /// The parts of the second line after the reason (dockerRowContext).
    let context: [String]
    let isOpen: Bool
    let toggle: () -> Void
    let openDetail: () -> Void
    let ignore: (() -> Void)?
    let checkAgain: (() -> Void)?
    let check: CheckState?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle) {
                header
                    // A closed row lights under the pointer as every row of
                    // the app (R733); the open entry already has its fill.
                    .hoverFill(.row, radius: 8, active: !isOpen)
            }
            .buttonStyle(.plain)
            .help(isOpen ? "Hide the fix of this entry" : "Show the fix of this entry")
            .accessibilityValue(isOpen ? "expanded" : "collapsed")
            if isOpen {
                fix
            }
        }
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(isOpen ? Theme.hover : .clear))
        .padding(.horizontal, 8)
    }

    private var header: some View {
        HStack(alignment: .top, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(entry.action.title)
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                secondLine
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .layoutPriority(1)
            // The effort keeps a place of its own at the right; a long word
            // of an unknown code wraps in it whole and never reaches the
            // title.
            let effort = shortEffort(entry.effort)
            Text(effort)
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .multilineTextAlignment(.trailing)
                .fixedSize(horizontal: false, vertical: true)
                .frame(width: Self.effortWidth(effort), alignment: .trailing)
                .padding(.top, 2)
            // The arrow changes its glyph and does not turn, so nothing
            // turns with Reduce motion on (proposal 4.5).
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(Theme.faint)
                .frame(width: 16)
                .padding(.top, 3)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 7)
        .contentShape(Rectangle())
    }

    /// The reason word in its color, then where the entry is, in one text so
    /// that a long line wraps under its start.
    private var secondLine: Text {
        let sign = ReasonSign.of(entry)
        let rest = context.isEmpty ? "" : " · " + context.joined(separator: " · ")
        return Text(
            "\(Text(sign.words).font(Theme.text(.captionSemibold)).foregroundStyle(sign.color))\(Text(rest).font(Theme.text(.caption)).foregroundStyle(Theme.quiet))"
        )
    }

    /// effortWidth is the width of the effort: its words, and at most the
    /// widest column of the whole list, where a longer label wraps. It has no
    /// least width, unlike the one-line rows of the whole list: the title
    /// wraps here, and it keeps the room that a short effort leaves
    /// (controller ruling on Task 5: a name keeps its room).
    static func effortWidth(_ words: String) -> CGFloat {
        min(ThingRowView.measure(words, size: 11, weight: .regular), ThingRowView.effortMaxWidth)
    }

    /// The open part: the commands first and the steps after them (R562),
    /// then the buttons in the order of mockup 5.1, then the line of a check
    /// of the entry.
    private var fix: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(Array(dockerCommands(of: entry).enumerated()), id: \.offset) { _, line in
                DockerCommandBlock(line: line)
            }
            // The steps that the card counts too, with the plain step of an
            // advisory to read (dockerEntrySteps).
            let steps = dockerEntrySteps(entry)
            if !steps.isEmpty {
                VStack(alignment: .leading, spacing: 4) {
                    ForEach(Array(steps.enumerated()), id: \.offset) { index, step in
                        Text("\(index + 1). \(step)")
                            .font(Theme.text(.body))
                            .foregroundStyle(Theme.soft)
                            .fixedSize(horizontal: false, vertical: true)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            HStack(spacing: 6) {
                // Neutral, as in mockup 5.1: the main action of an entry is
                // Copy, and the view has no lavender button.
                Button("Details", action: openDetail)
                    .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                    .help("View finding")
                if let checkAgain {
                    CheckAgainButton(checking: check?.isChecking == true, size: .inRow, action: checkAgain)
                }
                if let ignore {
                    IconButton(symbol: "eye.slash", help: "Ignore", size: .inRow, action: ignore)
                }
                Spacer(minLength: 0)
            }
            // While the check runs the icon shows a spinner and this line
            // says "Checking <name>…"; at its end the line says what the
            // check found.
            if let check {
                CheckResultView(state: check, thing: entry)
            }
        }
        .padding(.horizontal, 8)
        .padding(.top, 2)
        .padding(.bottom, 10)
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
                text: line.command, copyText: line.copy, moreWords: "Show the full command")
        }
    }
}

/// NotCheckedRow is the one row of the FROM lines whose image is not on this
/// Mac (R697). It says how many images it holds, and a click opens their
/// lines in place, each with the `docker pull` that lets the next scan check
/// it (ruling R565).
private struct NotCheckedRow: View {
    let lines: [DockerFrom]
    @Binding var isOpen: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Rule()
                .padding(.top, 8)
            Button {
                isOpen.toggle()
            } label: {
                HStack(alignment: .top, spacing: 10) {
                    Text(notCheckedRowWords(lines))
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                        .font(.system(size: 11, weight: .semibold))
                        .foregroundStyle(Theme.faint)
                        .frame(width: 16)
                        .padding(.top, 3)
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 8)
                .hoverFill(.row, radius: 8)
                .contentShape(Rectangle())
                .padding(.horizontal, 8)
            }
            .buttonStyle(.plain)
            .help(isOpen ? "Hide these images" : "Show these images")
            .accessibilityValue(isOpen ? "expanded" : "collapsed")
            if isOpen {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, from in
                    NotCheckedLine(from: from)
                }
            }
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
                    moreWords: "Show the full command")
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
                .foregroundStyle(Theme.soft)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}
