import SwiftUI

// The buttons under the title of a repo (repo fix plan design, section 4.0):
// "Open in <Editor> ▾" opens a folder in an editor, and its menu lists the
// other editors and "Open Dependabot on GitHub", which opens the GitHub page
// in the browser (R698); "Copy prompt" puts one prompt for any agent on the
// clipboard. The app never runs a command and never starts
// an agent (main design 6.1): it opens a place or copies text, and the person
// presses Return. With Claude Desktop as the editor, the editor button opens
// Claude Desktop's Code tab in the repo with the prompt of "Copy prompt"
// filled in, or a short one when that is too long for the link, which the
// person sends (rulings R732 and R750); "Open in Claude" on the card does the
// same through the same function (claudeCodeOpen). What each button acts on
// is decided by plain functions, so a table test checks it without drawing
// anything.

/// RepoPlace is the folder that "Open in <Editor>" opens.
struct RepoPlace: Hashable {
    let folder: String
}

/// RepoActions is what the buttons of a repo act on.
struct RepoActions: Equatable {
    let folder: String
    /// The editor of the main part of the button; nil hides the button,
    /// because a button that opens nothing would look broken.
    let editor: EditorApp?
    /// The editors of the menu, in the order of the editor list.
    let otherEditors: [EditorApp]
    /// True shows "Copy prompt". The prompt itself is made only on a press,
    /// because a plan can hold hundreds of packages and the view draws often.
    let copiesPrompt: Bool
    let dependabot: URL?

    /// hasButtons says whether the row has any button to show.
    var hasButtons: Bool {
        editor != nil || copiesPrompt || dependabot != nil
    }
}

/// openPlanFolder gives the folder of the plan whose steps show. A new scan
/// can make the plan shorter than the index that was open, so an index past
/// the end gives the folder that opens at first (planStartFolder), as the
/// plan section does.
func openPlanFolder(of thing: Thing, open: Int) -> PlanFolder? {
    let index = thing.plan.indices.contains(open) ? open : planStartFolder(thing.plan)
    return thing.plan.indices.contains(index) ? thing.plan[index] : nil
}

/// repoPlace gives the place that the editor button of a repo opens: the
/// open folder of the plan, or the repo when it has no plan. Any other kind
/// gives nil.
func repoPlace(for thing: Thing, open: Int) -> RepoPlace? {
    guard thing.kind == "repo" else {
        return nil
    }
    return RepoPlace(folder: openPlanFolder(of: thing, open: open)?.folder ?? thing.location)
}

/// repoActions gives what the buttons of a repo act on, or nil for any other
/// kind. `editors` is the editor list of the place, the best first; `open`
/// is the index of the folder that is open in the plan. A repo with no plan
/// gets no "Copy prompt" here, because this prompt would promise a plan that
/// it does not hold; it gets the generic prompt under its fix instead
/// (copiesFixPrompt, ruling R666). A repo whose path holds a control
/// character gets neither, because each prompt names it (ruling R291).
func repoActions(for thing: Thing, editors: [EditorApp], open: Int) -> RepoActions? {
    guard let place = repoPlace(for: thing, open: open) else {
        return nil
    }
    return RepoActions(
        folder: place.folder, editor: editors.first, otherEditors: Array(editors.dropFirst()),
        copiesPrompt: !thing.plan.isEmpty && Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name),
        dependabot: thing.dependabotURL)
}

/// editorOpen gives what the editor button opens for `editor` (rulings
/// R732 and R750). `folder` is the place of the button (repoPlace), which
/// every editor opens, and which Claude Desktop opens when no link can be
/// made. Claude Desktop gets claudeCodeOpen, the one decision that "Open in
/// Claude" on the card makes too, so the two never differ. It makes the
/// prompt, so a view calls it only on a press.
func editorOpen(for thing: Thing, folder: String, editor: EditorApp) -> EditorOpen {
    editor.id == SystemClaudeDesktop.bundleID ? claudeCodeOpen(for: thing, fallback: folder) : .folder(folder)
}

/// takesClaudeLink says whether a press for `thing` can open the Claude
/// link: a repo whose ID and path the short prompt can name
/// (Copied.canNameInLink, the guard of Copied.claudeCodePrompt).
/// claudeCodeOpen asks it first, and the card and the tooltip of the editor
/// button ask it in place of claudeCodeOpen, because it makes no prompt. Only a repo gets the
/// link: its location is the folder that Claude Code opens in, and a link
/// with another folder or none was not checked (ruling R750).
func takesClaudeLink(_ thing: Thing) -> Bool {
    thing.kind == "repo" && Copied.canNameInLink(thingID: thing.id, folder: thing.location)
}

/// claudeCodeOpen gives what a press for Claude Desktop opens (ruling R750):
/// the link that opens its Code tab in the repo with the full prompt of
/// "Copy prompt" (cardPrompt: the plan prompt of a repo with a plan, else
/// the generic prompt, with or without agent access, because the full prompt
/// works with no Flare tools), else, when that prompt is too long for the
/// link (ClaudeLink.maxEncodedPrompt) or the repo has none, the link with the
/// short prompt, which asks the Flare tools for the plan. A thing that
/// cannot take a link (takesClaudeLink) gives the folder `fallback`, and so
/// does a link that cannot be made. The link opens in the repo folder and
/// not in the open plan folder, because the prompt holds the whole plan,
/// whose folders are under the repo (ruling R732); `fallback` is the place
/// of the press. The prompt is made here, so a view calls it only on a
/// press.
func claudeCodeOpen(for thing: Thing, fallback: String) -> EditorOpen {
    guard takesClaudeLink(thing) else {
        return .folder(fallback)
    }
    let folder = thing.location
    if let full = cardPrompt(for: thing), let link = ClaudeLink.code(prompt: full, folder: folder) {
        return .claudeCode(link, fallback: fallback)
    }
    if let short = Copied.claudeCodePrompt(thingID: thing.id, folder: folder),
        let link = ClaudeLink.code(prompt: short, folder: folder)
    {
        return .claudeCode(link, fallback: fallback)
    }
    return .folder(fallback)
}

/// editorMenuName gives the name of an editor in the menu. Two apps with the
/// same name (two copies of one editor, or two editors that share a name)
/// get the folder that holds each, so the person can tell them apart. `all`
/// is the whole editor list, the main button too, because a menu row named
/// as the main button would look like the same app.
func editorMenuName(_ app: EditorApp, among all: [EditorApp]) -> String {
    let sameName = all.filter { $0.name.localizedCaseInsensitiveCompare(app.name) == .orderedSame }
    guard sameName.count > 1 else {
        return app.name
    }
    let parent = (app.url.deletingLastPathComponent().path as NSString).abbreviatingWithTildeInPath
    return "\(app.name) (\(parent))"
}

/// planCopyLines gives the line that each Copy of a folder gives: the cd line
/// of the folder of the step, never of the repo root, because the commands of
/// a monorepo folder must run in that folder. `of` picks the commands or the
/// optional checks of each step, which run in the same folder. A line is nil
/// when the folder holds a control character, and that command then has no
/// Copy (ruling R291).
func planCopyLines(_ folder: PlanFolder, of lines: KeyPath<PlanStep, [String]> = \.commands) -> [[String?]] {
    folder.steps.map { step in
        step[keyPath: lines].map { Copied.commandLine(folder: folder.folder, command: $0) }
    }
}

/// RepoButtons is the row of buttons under the title of a repo: the editor
/// button on its own line at the full width, as the open button of an app,
/// with Dependabot in its menu (R698), then "Copy prompt". A repo with no
/// editor has no menu, so its Dependabot page keeps a link in the row.
struct RepoButtons: View {
    let actions: RepoActions
    /// Makes the text of "Copy prompt". It is called only on a press. It is
    /// nil only when the repo cannot be named, and then the button does not
    /// show (repoActions).
    let prompt: () -> String?
    /// Gives what the main part of the editor button opens for an editor
    /// (editorOpen). It makes the prompt, so the view calls it only on a
    /// press.
    let opens: (EditorApp) -> EditorOpen
    /// True when Claude Desktop fills a prompt for this repo
    /// (takesClaudeLink), for the tooltip of the editor button, which must
    /// not make the prompt on a draw.
    let fillsPrompt: Bool
    /// Called with the editor that the person picks in the menu.
    let pick: (EditorApp) -> Void
    /// False until the detail view asked for the editor list; the row then
    /// cannot yet tell a repo with no editor from one whose list is coming,
    /// so it shows no Dependabot link that would then move into the menu.
    let editorsLoaded: Bool

    private var copied = CopiedFlag(for: .seconds(2))

    init(
        actions: RepoActions, prompt: @escaping () -> String?, opens: @escaping (EditorApp) -> EditorOpen,
        fillsPrompt: Bool, pick: @escaping (EditorApp) -> Void, editorsLoaded: Bool = true
    ) {
        self.actions = actions
        self.prompt = prompt
        self.opens = opens
        self.fillsPrompt = fillsPrompt
        self.pick = pick
        self.editorsLoaded = editorsLoaded
    }

    /// dependabotLink is the Dependabot page that the row shows as a link of
    /// its own: only with no editor button, whose menu holds it otherwise.
    private var dependabotLink: URL? {
        actions.editor == nil && editorsLoaded ? actions.dependabot : nil
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let editor = actions.editor {
                EditorButton(
                    editor: editor, items: editorMenuItems(actions),
                    help: editorHelp(editor: editor, fillsPrompt: fillsPrompt),
                    // No "Opened" shows: the open of a folder reports
                    // nothing, and the open of a link waits for macOS only
                    // to fall back to the folder.
                    open: {
                        let open = opens(editor)
                        Task { await Opener.perform(open, with: editor, on: WorkspacePlaces()) }
                    }, pick: pick)
            }
            if actions.copiesPrompt || dependabotLink != nil {
                HStack(spacing: 12) {
                    if actions.copiesPrompt {
                        SoftButton(symbol: "sparkles", words: "Copy prompt", isOn: copied.isOn) {
                            if let text = prompt() {
                                Opener.copy(text)
                                copied.show()
                            }
                        }
                        .help("Copy a prompt for your agent")
                    }
                    Spacer(minLength: 0)
                    if let url = dependabotLink {
                        WebLinkLabel(words: "Dependabot", url: url)
                            .frame(minHeight: 28)
                    }
                }
            }
        }
    }
}

/// EditorButton is the split button "Open in <Editor> ▾": the main part
/// opens the folder in the best editor, and the arrow opens the menu of the
/// other editors and the Dependabot page (R698). It has the accent fill of
/// the open button of an app, because it is the main act of the view. With
/// an empty menu, it has no arrow. The words stay "Open in <Editor>" for
/// Claude Desktop too, and the tooltip `help` says whether a prompt comes
/// with the open (rulings R732 and R750).
struct EditorButton: View {
    let editor: EditorApp
    let items: [EditorMenuItem]
    let help: String
    let open: () -> Void
    let pick: (EditorApp) -> Void

    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(spacing: 0) {
            Button(action: open) {
                HStack(spacing: 7) {
                    Image(systemName: "arrow.up.forward.app")
                        .font(.system(size: 13, weight: .semibold))
                    Text("Open in \(editor.name)")
                        .font(Theme.text(.bodyMedium))
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
                .padding(.horizontal, 12)
                .frame(maxWidth: .infinity, minHeight: 40)
                // Each part of the split button lights alone, with the
                // corners of its own side.
                .hoverFill(.main, corners: items.isEmpty ? .all(9) : RectangleCornerRadii(topLeading: 9, bottomLeading: 9))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(help)
            if !items.isEmpty {
                Rectangle()
                    .fill(Theme.onAccent.opacity(0.3))
                    .frame(width: 1, height: 22)
                Menu {
                    menuContent
                } label: {
                    Image(systemName: "chevron.down")
                        .font(.system(size: 11, weight: .bold))
                        .frame(width: 40, height: 40)
                        .contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .hoverFill(.main, corners: RectangleCornerRadii(bottomTrailing: 9, topTrailing: 9))
                .help(menuWords.help)
                .accessibilityLabel(menuWords.label)
            }
        }
        .foregroundStyle(Theme.onAccent)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Theme.accent))
    }

    @ViewBuilder
    private var menuContent: some View {
        let editors = items.compactMap { if case .editor(let app) = $0 { app } else { nil } }
        ForEach(editors) { app in
            Button(editorMenuName(app, among: [editor] + editors)) { pick(app) }
        }
        ForEach(Array(items.enumerated()), id: \.offset) { _, item in
            if case .dependabot(let url) = item {
                if !editors.isEmpty { Divider() }
                // The default browser opens the page; Flare sends nothing.
                Button(EditorMenuItem.dependabotWords) { openURL(url) }
            }
        }
    }

    /// The words of the arrow for VoiceOver and its tooltip: what its menu
    /// holds, since an arrow has no words. VoiceOver gets the short form, as
    /// before Dependabot moved into the menu ("Other editors").
    private var menuWords: (label: String, help: String) {
        let hasEditors = items.contains { if case .editor = $0 { true } else { false } }
        let hasDependabot = items.contains { if case .dependabot = $0 { true } else { false } }
        switch (hasEditors, hasDependabot) {
        case (true, true): return ("Other editors and Dependabot", "Open in another editor, or open Dependabot on GitHub")
        case (false, true): return ("Dependabot", EditorMenuItem.dependabotWords)
        default: return ("Other editors", "Open in another editor")
        }
    }
}

/// SoftButton is a neutral button with a glyph, for an act that is not the
/// main one. With `isOn` its words become "Copied" (R691).
struct SoftButton: View {
    let symbol: String
    let words: String
    var isOn = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            CopyLabel(words: words, symbol: symbol, isOn: isOn)
        }
        .buttonStyle(FlareButtonStyle(.neutral))
    }
}

/// CopiedFlag is the state of a copy button: on after a click, and off
/// again after `duration`, when the button's words go back (R691). The Copy
/// of a command and "Copy prompt" share it, so both treat a second click the
/// same way.
struct CopiedFlag: DynamicProperty {
    let duration: Duration
    @State private var on = false
    @State private var reset: Task<Void, Never>?

    init(for duration: Duration) {
        self.duration = duration
    }

    /// isOn says whether the button shows "Copied".
    var isOn: Bool { on }

    /// show turns the flag on and starts the time again. A second click
    /// cancels the timer of the first, so an older timer never ends the
    /// "Copied" of a newer click.
    @MainActor
    func show() {
        on = true
        reset?.cancel()
        reset = Task { @MainActor in
            try? await Task.sleep(for: duration)
            if !Task.isCancelled {
                on = false
            }
        }
    }
}
