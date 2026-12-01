import SwiftUI

// The header of the pane (prototype `.p-head`): the 44 point tile, the
// eyebrow, the title, the description line, the subtitle and the links. The
// words are placed by `paneHeaderWords`: a short title (the title of the
// action, or the name for a repo, R172, and for an advisory to read, R830),
// a subtitle that names the thing once (`detailSubtitle`, M10, or the place
// alone under a name; for the Docker group its name and its summary line),
// the description `Thing.about` (Part B row 31), and the
// eyebrow comes from `paneEyebrow` ("Do this first" only on the first Urgent
// row, O2). The links come from `paneLinks` and open only web pages, in the
// default browser. A repo has its editor button among them (Task 5): "Open in
// <Editor>" with the menu of the other editors and "Open Dependabot on
// GitHub", as the old repo buttons have it (R698); with no editor, the
// "Dependabot" link of `paneLinks` stays.

/// PaneHeader is the top of the pane of one update.
struct PaneHeader: View {
    let thing: Thing
    /// The label over the title (`paneEyebrow`), or nil for none.
    let eyebrow: String?
    /// The links of the header (`paneLinks`).
    let links: [PaneLink]
    /// The editor button of a repo, or nil when the repo has no editor, the
    /// list is not loaded yet, or the thing is not a repo.
    var editor: PaneEditor? = nil
    /// The shown Docker group when `thing` is the group, for the summary
    /// line of its subtitle (`paneHeaderWords`).
    var group: ShownDockerGroup? = nil

    var body: some View {
        HStack(alignment: .top, spacing: 14) {
            PaneTile(thing: thing, inDoubt: paneTileInDoubt(thing, group: group))
            VStack(alignment: .leading, spacing: 0) {
                if let eyebrow {
                    Text(eyebrow)
                        .font(Theme.font(.caption, .semibold))
                        .foregroundStyle(Theme.accent)
                        .lineBox(.caption)
                        .padding(.bottom, 2)
                }
                titleText
                    .tracking(-0.2)
                    .lineBox(22, size: .title)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                if let about = thing.about {
                    Text(about)
                        .font(Theme.font(.small))
                        .foregroundStyle(Theme.t2)
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .padding(.top, 3)
                }
                subtitleLine
                    .padding(.top, 3)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    /// The title, with the count beside it in `t3` and the regular weight
    /// (the Docker group: "Docker images · 6", as the old group view's
    /// header), in one text, so a long title wraps with its count.
    private var titleText: Text {
        let title = Text(verbatim: words.title).font(Theme.font(.title, .semibold)).foregroundStyle(Theme.t1)
        guard let count = words.count else { return title }
        let tail = Text(verbatim: " \(count)").font(Theme.font(.title)).foregroundStyle(Theme.t3)
        return Text("\(title)\(tail)")
    }

    /// The title and the subtitle of the pane (`paneHeaderWords`).
    private var words: PaneHeaderWords {
        paneHeaderWords(thing, group: group)
    }

    /// The subtitle with the links at its end, as the prototype's `.p-sub`;
    /// a subtitle too long for one line with the links (a deep path) puts
    /// the links on a line of their own, so neither is cut.
    @ViewBuilder private var subtitleLine: some View {
        let subtitle = words.subtitle
        if !links.isEmpty || editor != nil {
            ViewThatFits(in: .horizontal) {
                HStack(alignment: .firstTextBaseline, spacing: 12) {
                    if let subtitle { subtitleText(subtitle).fixedSize() }
                    linkRow(links)
                }
                VStack(alignment: .leading, spacing: 3) {
                    if let subtitle { subtitleText(subtitle).fixedSize(horizontal: false, vertical: true) }
                    linkRow(links)
                }
            }
        } else if let subtitle {
            subtitleText(subtitle)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func subtitleText(_ words: String) -> some View {
        Text(words)
            .font(Theme.font(.small))
            .foregroundStyle(Theme.t3)
            .lineBox(.small)
            .textSelection(.enabled)
    }

    /// The links on one line. The links keep their size, and only the words
    /// of the editor button give way: a very long editor name is cut in the
    /// middle (its tooltip and VoiceOver keep the whole name), so the row is
    /// never wider than the pane, as the old editor button (review finding
    /// 13).
    private func linkRow(_ links: [PaneLink]) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 12) {
            if let editor {
                PaneEditorButton(editor: editor)
            }
            ForEach(links, id: \.words) { PaneLinkButton(link: $0).fixedSize() }
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

/// PaneTile is the 44 point tile of the header: the app's own icon, else the
/// glyph tile. A thing in doubt (`paneTileInDoubt`) gets a dashed outline,
/// the sign that reads without color that today's tiles have (Part B row 14,
/// doubt-means-not-sure).
private struct PaneTile: View {
    let thing: Thing
    let inDoubt: Bool

    var body: some View {
        ThingIcon(thing: thing, size: 44)
            .overlay {
                if inDoubt {
                    RoundedRectangle(cornerRadius: 13, style: .continuous)
                        .strokeBorder(Theme.t3, style: StrokeStyle(lineWidth: 1.5, dash: [3, 2.5]))
                        .padding(-2)
                        .accessibilityHidden(true)
                }
            }
            .accessibilityHidden(true)
    }
}

/// PaneLinkButton is a link of the header (prototype `.p-sub a`): accent
/// words that are underlined while the pointer is over them. It opens the
/// web page in the default browser, and its tooltip shows the address. It is
/// a button that opens the page through `openURL`, as a `Link` does, so its
/// press makes the row of the pane the person's choice first (`PanePress`,
/// R810, each press claims its row); it keeps the look and, for VoiceOver,
/// the trait of a link.
private struct PaneLinkButton: View {
    let link: PaneLink
    @State private var hovered = false
    @Environment(\.panePress) private var press
    @Environment(\.openURL) private var openURL

    var body: some View {
        Button {
            press { openURL(link.url) }
        } label: {
            Text(link.words)
                .font(Theme.font(.small, .medium))
                .foregroundStyle(Theme.accent)
                .underline(hovered)
                .lineBox(.small)
        }
        .buttonStyle(.plain)
        .accessibilityRemoveTraits(.isButton)
        .accessibilityAddTraits(.isLink)
        .onHover { hovered = $0 }
        .help(link.url.absoluteString)
    }
}

/// PaneEditor is what the editor button of a repo acts on: the editors of
/// `repoActions` (the main one and the ones of the menu, with the Dependabot
/// page), whether Claude Desktop fills a prompt (`takesClaudeLink`, for the
/// tooltip only, because the prompt is made only on a press), and the two
/// presses, which the pane runs.
struct PaneEditor {
    let actions: RepoActions
    /// The editor of the main part; `actions.editor` is never nil here.
    let editor: EditorApp
    let fillsPrompt: Bool
    /// Opens the place of the button with `editor` (`editorOpen`).
    let open: (EditorApp) -> Void
    /// Keeps the editor that the person picked in the menu, and opens the
    /// place with it.
    let pick: (EditorApp) -> Void
}

/// PaneEditorButton is "Open in <Editor>" in the links of the header, with an
/// arrow that opens the menu of `editorMenuItems`: the other editors, then
/// "Open Dependabot on GitHub" (R698). It has the look of the other links of
/// the header (the prototype's "Open in editor"), with today's words, which
/// name the editor. The words stay "Open in <Editor>" for Claude Desktop
/// too, and the tooltip (`editorHelp`) says whether a prompt comes with the
/// open (R732, R750). An empty menu has no arrow.
private struct PaneEditorButton: View {
    let editor: PaneEditor
    @State private var hovered = false
    @Environment(\.openURL) private var openURL
    /// Makes the row of the pane the person's choice before the Dependabot
    /// page opens (`PanePress`); the editor presses claim in the pane.
    @Environment(\.panePress) private var press

    var body: some View {
        let items = editorMenuItems(editor.actions)
        HStack(alignment: .firstTextBaseline, spacing: 2) {
            Button {
                editor.open(editor.editor)
            } label: {
                Text("Open in \(editor.editor.name)")
                    .font(Theme.font(.small, .medium))
                    .foregroundStyle(Theme.accent)
                    .underline(hovered)
                    .lineBox(.small)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .onHover { hovered = $0 }
            .help(editorHelp(editor: editor.editor, fillsPrompt: editor.fillsPrompt))
            .accessibilityLabel("Open in \(editor.editor.name)")
            if !items.isEmpty {
                let words = editorMenuWords(items)
                Menu {
                    menuContent(items)
                } label: {
                    Image(systemName: "chevron.down")
                        .font(.system(size: 9, weight: .bold))
                        .foregroundStyle(Theme.accent)
                        .frame(width: 16, height: 16)
                        .contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
                .help(words.help)
                .accessibilityLabel(words.label)
            }
        }
    }

    /// The other editors, each named so that two apps with one name differ
    /// (`editorMenuName`), then the Dependabot page, which the default
    /// browser opens; Flare sends nothing.
    @ViewBuilder private func menuContent(_ items: [EditorMenuItem]) -> some View {
        let editors = items.compactMap { if case .editor(let app) = $0 { app } else { nil } }
        ForEach(editors) { app in
            Button(editorMenuName(app, among: [editor.editor] + editors)) { editor.pick(app) }
        }
        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
            if case .dependabot(let url) = item {
                if !editors.isEmpty { Divider() }
                Button(EditorMenuItem.dependabotWords) { press { openURL(url) } }
            }
        }
    }
}
