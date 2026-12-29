import AppKit
import SwiftUI

// The sections of the Docker group in the pane (plan of the two-part panel,
// Task 6; prototype `dockerHTML`, the state #docker; Part B rows 9, 23, 24,
// 25 and 35). They take the place of "How to fix" and of the flaws of the
// group (`paneBody`). The sections come in the order of `dockerSections`
// (R569): the Dockerfiles of each repo with the images built from it, the
// containers, the images built on this Mac, the packages with no fix, the
// other images and the unused images, each entry one row; then the one row of
// the FROM lines that Flare cannot check, or the line that Docker is not
// running, which both stay in view (hide-only-on-evidence); then the ignored
// entries with "Show again". One entry is open at a time, at first the main
// entry (R697, M8), and the open entry shows its commands with Copy and "In
// <folder>", its steps, its own "Ignore" and "Check again", the result of a
// check of it, and its flaws in place (M18, M19). The view state (the open
// entry, the entry of the last check, the row of the images that Flare
// cannot check) is `PanelModel.docker`, so the pane only draws it and asks
// for changes. No button runs a command: a command only copies, with the
// folder to run it in (R562).
//
// A group has at most a few dozen entries, so the rows are a plain stack;
// only a closed entry is one row, and the flaw rows of an open entry are lazy
// (`FlawList`).

/// DockerPane is the body of the pane of the Docker group.
struct DockerPane: View {
    let group: ShownDockerGroup
    /// The view state of the pane (`PanelModel.dockerState(of:)`).
    let docker: DockerViewState
    /// The state of the check of each entry that has one, by its ID
    /// (`CheckController.state(for:)`). It is a value, so the pane draws
    /// again when a check changes.
    let checks: [Thing.ID: CheckState]
    /// The ignored entries of the group (`Presenter.dockerIgnoredRows`).
    let ignored: [IgnoredRow]
    /// True when "Flare never runs a command." closes the sections
    /// (`paneBody`).
    let neverRuns: Bool
    /// The time of a result under an entry; a render test fixes it.
    let now: Date
    /// True with a check controller, for the "Check again" of an entry.
    let canCheck: Bool
    /// Keeps a new view state of the pane.
    let setState: (DockerViewState) -> Void
    /// Ignores one entry; nil hides its "Ignore", for a panel with no
    /// controller. The group itself is never ignored (M2).
    let ignore: ((Thing) -> Void)?
    /// Checks one entry (`pressEntryCheck`).
    let checkAgain: (Thing) -> Void
    /// "Show again" of an ignored entry; nil hides it.
    let showAgain: ((IgnoredRow) -> Void)?
    /// Brings the view with this ID into sight.
    let reveal: (String) -> Void
    /// The engine's sentence of a code (`Presenter.sentence(for:)`), for the
    /// reason of an open entry (`dockerEntryReason`).
    let sentence: (String) -> String?
    /// Advisories from the last scan, for quiet links on mixed Docker entries.
    var advisories: [Advisory] = []
    /// Opens the Advisories list focused on a matching advisory key.
    var openAdvisory: (Advisory.ID) -> Void = { _ in }

    /// entryID names the head row of an entry, for `reveal`. The scroll
    /// brings the row into sight and not the whole open entry: an open entry
    /// is often taller than the pane, and a scroll to all of it would push
    /// the header and the reason box out of sight, also when the row was in
    /// sight already.
    static func entryID(_ id: Thing.ID) -> String {
        "panel-docker-entry-\(id)"
    }

    var body: some View {
        let sections = group.sections
        let open = dockerShownOpen(docker.open, in: group)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(dockerSections(sections), id: \.title) { section in
                switch section {
                case .dockerfiles:
                    ForEach(Array(sections.repos.enumerated()), id: \.offset) { _, repo in
                        let titles = dockerRepoTitles(repo)
                        entries(titles.dockerfiles, repo.lines.flatMap(\.entries), open: open)
                        if !repo.built.isEmpty {
                            entries(titles.built, repo.built, open: open)
                        }
                    }
                case .containers: entries(section.title, sections.containers, open: open)
                case .built: entries(section.title, sections.built, open: open)
                case .noFix: entries(section.title, sections.noFix, open: open)
                case .other: entries(section.title, sections.other, open: open)
                case .unused: entries(section.title, sections.unused, open: open)
                case .notChecked:
                    NotCheckedRow(lines: sections.notChecked, isOpen: docker.notCheckedOpen) {
                        var next = docker
                        next.notCheckedOpen.toggle()
                        setState(next)
                    }
                case .dockerOff:
                    DockerOffLine()
                }
            }
            if !ignored.isEmpty {
                DockerHeading(words: "Ignored")
                ForEach(ignored) { row in
                    IgnoredRowLine(row: row, showAgain: showAgain, tab: false)
                        // The row has the inset of the list column; the pane
                        // lines it up with the entries above it.
                        .padding(.horizontal, -8)
                }
            }
            if neverRuns {
                // `t3`, not the prototype's `t4`, which is for marks only in
                // the panel (ThemeTests), as in FixSection.
                Text("Flare never runs a command.")
                    .font(Theme.font(.caption))
                    .foregroundStyle(Theme.t3)
                    .lineBox(.caption)
                    .padding(.top, 12)
            }
        }
    }

    /// entries is one section: its heading and its entries, with a line
    /// between two entries and none under the heading.
    private func entries(_ title: String, _ things: [Thing], open: Thing.ID?) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            DockerHeading(words: title)
            ForEach(Array(things.enumerated()), id: \.element.id) { index, entry in
                entryView(entry, open: open, first: index == 0)
            }
        }
    }

    private func entryView(_ entry: Thing, open: Thing.ID?, first: Bool) -> some View {
        let isOpen = open == entry.id
        return DockerEntryView(
            entry: entry, context: dockerRowContext(of: entry.id, in: group), isOpen: isOpen, first: first,
            reason: isOpen ? dockerEntryReason(entry, group: group, sentence: sentence) : nil,
            check: checks[entry.id], now: now, canCheck: canCheck,
            toggle: {
                // An entry that opens comes into sight, because a taller
                // entry above it can close (`dockerEntryToggle`, R697).
                var next = docker
                next.open = dockerEntryToggle(open: open, entry: entry.id)
                setState(next)
                if !isOpen {
                    let id = Self.entryID(entry.id)
                    Task { @MainActor in reveal(id) }
                }
            },
            ignore: ignore.map { ignore in { ignore(entry) } },
            checkAgain: { checkAgain(entry) },
            advisoryLink: dockerEntryAdvisoryLink(for: entry, advisories: advisories),
            openAdvisory: openAdvisory
        )
    }
}

/// DockerHeading is the small heading of a section (prototype `.dk-sec`).
private struct DockerHeading: View {
    let words: String

    var body: some View {
        Text(words)
            .font(Theme.font(.caption, .semibold))
            .foregroundStyle(Theme.t3)
            .lineBox(.caption)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.top, 14)
            .padding(.bottom, 2)
            .accessibilityAddTraits(.isHeader)
    }
}

/// DockerEntryView is one entry (prototype `.entry`). Closed, it is one row: the
/// title in full, a second line with the reason word in the tone of the
/// reason and where the entry is (`dockerRowContext`), the short effort and a
/// chevron; a click opens it in place. Open, it adds its fix, its buttons,
/// the result of a check of it and its flaws. The title and the second line
/// wrap, so no word is cut (R697).
private struct DockerEntryView: View {
    let entry: Thing
    let context: [String]
    let isOpen: Bool
    /// True for the first entry under a heading, which has no line above it.
    let first: Bool
    /// The reason parts of the open entry (`dockerEntryReason`), or nil.
    let reason: PaneReason?
    let check: CheckState?
    let now: Date
    let canCheck: Bool
    let toggle: () -> Void
    let ignore: (() -> Void)?
    let checkAgain: () -> Void
    let advisoryLink: ThingAdvisoryLink?
    let openAdvisory: (Advisory.ID) -> Void
    @State private var hovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle) {
                head
            }
            .buttonStyle(.plain)
            // The ID is on the row inside the entry. A scroll to the same ID
            // on the entry itself (the direct child of the ForEach, whose
            // identity is the entry ID) did not move the pane to an entry far
            // down (R697); a scroll to this row did. The old group view used
            // the entry ID itself, which is the identity of the ForEach.
            .id(DockerPane.entryID(entry.id))
            .onHover { hovered = $0 }
            .help(isOpen ? "Hide the fix of this entry" : "Show the fix of this entry")
            .accessibilityValue(isOpen ? "expanded" : "collapsed")
            if isOpen {
                DockerEntryBody(
                    entry: entry, reason: reason, check: check, now: now, canCheck: canCheck, ignore: ignore,
                    checkAgain: checkAgain, advisoryLink: advisoryLink, openAdvisory: openAdvisory)
            }
        }
        .overlay(alignment: .top) {
            if !first {
                Rectangle().fill(Theme.line).frame(height: 1)
            }
        }
    }

    private var head: some View {
        HStack(alignment: .top, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                Text(entry.action.title)
                    .font(Theme.font(.body, .medium))
                    .foregroundStyle(Theme.t1)
                    .lineBox(.body)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                secondLine
                    .lineBox(.caption)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            // The effort keeps a place of its own at the right, only as wide
            // as its words: a short one keeps its words whole and leaves the
            // rest of the row to the title and the second line, and a long
            // label of a code that this app does not know wraps in at most
            // 130 points, so it never takes the room of the title. A frame
            // with only a largest width would take all 130 points always.
            let effort = shortEffort(entry.effort)
            Text(effort)
                .font(Theme.font(.caption))
                .foregroundStyle(Theme.t3)
                .lineBox(.caption)
                .multilineTextAlignment(.trailing)
                .fixedSize(horizontal: false, vertical: true)
                .frame(width: Self.effortWidth(effort), alignment: .trailing)
                .padding(.top, 1)
            // The arrow changes its glyph and does not turn, so nothing
            // turns with Reduce motion on.
            Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                .font(.system(size: 10, weight: .semibold))
                .foregroundStyle(hovered ? Theme.t2 : Theme.t4)
                .frame(width: 12, height: 18)
                .accessibilityHidden(true)
        }
        .padding(.top, 9)
        .padding(.bottom, 9)
        .background(
            RoundedRectangle(cornerRadius: 6, style: .continuous)
                .fill(hovered ? Theme.hover : .clear)
                .padding(.top, 1)
                .padding(.horizontal, -6)
        )
        .contentShape(Rectangle())
    }

    /// effortWidth is the width of the words of an effort in the font of
    /// the row, and at most 130 points, where a long label wraps.
    static func effortWidth(_ words: String) -> CGFloat {
        let font = NSFont.systemFont(ofSize: PanelTextSize.caption.points)
        let width = (words as NSString).size(withAttributes: [.font: font]).width
        return min(ceil(width) + 1, 130)
    }

    /// The reason word in the tone of the reason (only a threat has a color,
    /// O7), then where the entry is, in one text, so that a long line wraps
    /// under its start.
    private var secondLine: Text {
        let sign = ReasonSign.of(entry)
        let rest = context.isEmpty ? "" : " · " + context.joined(separator: " · ")
        let color: Color
        switch dockerReasonWordInk(entry) {
        case .tone(let tone): color = tone.words
        case .t2: color = Theme.t2
        }
        return Text(
            "\(Text(sign.words).font(Theme.font(.caption, .semibold)).foregroundStyle(color))\(Text(rest).font(Theme.font(.caption)).foregroundStyle(Theme.t3))"
        )
    }
}

/// DockerEntryBody is the open part of an entry: its fix (`dockerEntryFix`:
/// the commands first, each with "In <folder>" and Copy, then the steps), its
/// own "Ignore" and "Check again" (the buttons of `panelActions`, with no end
/// button), the result of a check of it (`dockerEntryResult`), and its flaws
/// (`FlawList`: the first 5, then "Show all N flaws", M18, M19). Whether its
/// flaws are unfolded is the state of this body: it lives while the entry is
/// open, so another entry that opens, or this one opened again, shows them
/// folded, as the flaws of a selection that changes (`PanelModel.allFlaws`).
private struct DockerEntryBody: View {
    let entry: Thing
    let reason: PaneReason?
    let check: CheckState?
    let now: Date
    let canCheck: Bool
    let ignore: (() -> Void)?
    let checkAgain: () -> Void
    let advisoryLink: ThingAdvisoryLink?
    let openAdvisory: (Advisory.ID) -> Void
    @State private var showsAllFlaws = false
    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.panelReduceMotion) private var renderReduceMotion
    /// Makes the group row the person's choice before "Show all N flaws"
    /// unfolds the flaws of the entry (`PanePress`, R810).
    @Environment(\.panePress) private var press

    var body: some View {
        let fix = dockerEntryFix(entry)
        let buttons = panelActions(
            thing: entry, check: check, canIgnore: ignore != nil, canCheck: canCheck, end: .none,
            reduceMotion: renderReduceMotion ?? systemReduceMotion
        ).left
        VStack(alignment: .leading, spacing: 12) {
            if let reason {
                reasonNote(reason)
            }
            if !fix.isEmpty {
                FixBlock(block: fix, place: .dockerEntry)
            }
            if !buttons.isEmpty {
                HStack(spacing: 6) {
                    ForEach(Array(buttons.enumerated()), id: \.offset) { _, button in
                        EntryButton(button: button, ignore: ignore ?? {}, checkAgain: checkAgain)
                    }
                }
            }
            if let result = dockerEntryResult(check, entry: entry, now: now) {
                CheckBanner(result: result)
            }
            FlawList(
                thing: entry, heading: paneParts(check: check, flaws: entry.flaws).flawsHeading,
                showsAll: showsAllFlaws, showAll: { press { showsAllFlaws = true } }, fold: { showsAllFlaws = false }
            )
            .padding(.top, 4)
            if let advisoryLink {
                ThingAdvisoryLinkRow(link: advisoryLink, open: openAdvisory)
            }
        }
        .padding(.top, 2)
        .padding(.bottom, 16)
    }

    /// The reason of an entry that is not the main entry, in the plain look
    /// of a note and not in a second box of its tone: the sentence (`t2`),
    /// the detail (`t3`) and the not checked line, as in the reason box.
    private func reasonNote(_ reason: PaneReason) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            if let sentence = reason.sentence {
                noteLine(sentence, color: Theme.t2)
            }
            if let detail = reason.detail {
                noteLine(detail, color: Theme.t3)
            }
            if let notChecked = reason.notChecked {
                PaneNotCheckedLine(notChecked: notChecked)
                    .padding(.top, 6)
            }
        }
    }

    private func noteLine(_ words: String, color: Color) -> some View {
        Text(words)
            .font(Theme.font(.small))
            .foregroundStyle(color)
            .lineBox(.small)
            .fixedSize(horizontal: false, vertical: true)
            .textSelection(.enabled)
    }
}

/// EntryButton is a button of an open entry, in the look of a small button
/// of a row (prototype `.btn` of `.entry-tools`): "Ignore", "Check again",
/// or the ring and "Checking…" with no press while the check runs.
private struct EntryButton: View {
    let button: PanelLeftButton
    let ignore: () -> Void
    let checkAgain: () -> Void

    var body: some View {
        switch button {
        case .ignore:
            Button(action: ignore) { label("Ignore", symbol: "eye.slash") }
                .buttonStyle(PanelSmallButtonStyle())
                .help("Ignore this entry")
        case .checkAgain:
            Button(action: checkAgain) { label(CheckWords.checkAgain, symbol: "arrow.clockwise") }
                .buttonStyle(PanelSmallButtonStyle())
                .help("Check this entry again")
        case .checking(let turns):
            // The check runs: the ring and the words, with no press, as the
            // action bar shows it; the ring stands still with Reduce motion
            // on (R674).
            HStack(spacing: 5) {
                ScanRing(size: 11, lineWidth: 1.6, turning: turns)
                    .frame(width: 13)
                Text(CheckAgainLook.checkingWords)
            }
            .font(Theme.font(.caption, .semibold))
            .foregroundStyle(Theme.t2)
            .padding(.horizontal, 9)
            .frame(height: 24)
            .accessibilityElement(children: .combine)
        case .showAgain, .copyDetails:
            // An entry has neither: "Show again" is in the list of its
            // ignored entries, and the details are the status view's.
            EmptyView()
        }
    }

    private func label(_ words: String, symbol: String) -> some View {
        HStack(spacing: 5) {
            Image(systemName: symbol)
                .font(.system(size: 10, weight: .semibold))
                .accessibilityHidden(true)
            Text(words)
        }
    }
}

/// NotCheckedRow is the one row of the FROM lines whose image is not on this
/// Mac (R697): how many images it holds, and on a click their lines in place,
/// each with the `docker pull` that lets the next scan check it (R565).
private struct NotCheckedRow: View {
    let lines: [DockerFrom]
    let isOpen: Bool
    let toggle: () -> Void
    @State private var hovered = false

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle) {
                HStack(alignment: .top, spacing: 10) {
                    Text(notCheckedRowWords(lines))
                        .font(Theme.font(.body))
                        .foregroundStyle(Theme.t2)
                        .lineBox(.body)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Image(systemName: isOpen ? "chevron.down" : "chevron.right")
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(hovered ? Theme.t2 : Theme.t4)
                        .frame(width: 12, height: 18)
                        .accessibilityHidden(true)
                }
                .padding(.vertical, 10)
                .background(
                    RoundedRectangle(cornerRadius: 6, style: .continuous)
                        .fill(hovered ? Theme.hover : .clear)
                        .padding(.top, 1)
                        .padding(.horizontal, -6)
                )
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovered = $0 }
            .help(isOpen ? "Hide these images" : "Show these images")
            .accessibilityValue(isOpen ? "expanded" : "collapsed")
            if isOpen {
                VStack(alignment: .leading, spacing: 12) {
                    ForEach(Array(lines.enumerated()), id: \.offset) { _, from in
                        NotCheckedLine(from: from)
                    }
                }
                .padding(.bottom, 12)
            }
        }
        // The line above the row parts it from the entries, as the old view's
        // rule did; it has no heading (R697, controller ruling 3).
        .padding(.top, 10)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1).padding(.top, 10)
        }
    }
}

/// NotCheckedLine is a FROM line whose image is not on this Mac, with its
/// Dockerfile and the `docker pull` that lets the next scan check it (R565).
/// A ref that the engine gave no command for shows with none; a command with
/// a control character has no Copy (`notCheckedCopyText`, R291).
private struct NotCheckedLine: View {
    let from: DockerFrom

    /// The words come from the engine, so they are a String and never the
    /// key of a localized text.
    private var fromWords: String { "FROM " + from.ref }
    private var fromHelp: String { "FROM " + from.ref + " in " + from.dockerfile }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Text(verbatim: fromWords)
                    .font(Theme.mono(.caption))
                    .foregroundStyle(Theme.t2)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .textSelection(.enabled)
                Text(relativeToFolder(from.dockerfile, folder: from.repo))
                    .font(Theme.font(.caption))
                    .foregroundStyle(Theme.t3)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer(minLength: 0)
            }
            .help(fromHelp)
            if !from.command.isEmpty {
                CommandBox(command: from.command, copy: notCheckedCopyText(from), place: .dockerEntry)
            }
        }
    }
}

/// DockerOffLine says that Docker is not running, in place of the FROM lines
/// that Flare cannot check, which it cannot tell then (R565). It stays in
/// view, so the person knows that the images were not checked
/// (hide-only-on-evidence).
private struct DockerOffLine: View {
    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "eye.slash")
                .font(.system(size: 12))
                .foregroundStyle(Theme.t3)
                .accessibilityHidden(true)
            Text(DockerSection.dockerOff.title)
                .font(Theme.font(.small, .medium))
                .foregroundStyle(Theme.t2)
                .lineBox(.small)
            Spacer(minLength: 0)
        }
        .padding(.vertical, 12)
        .padding(.top, 10)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1).padding(.top, 10)
        }
    }
}


