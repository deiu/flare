import SwiftUI

// The button row of a repo (repo fix plan design, section 4.0; mockup 4.1,
// R698): "Open in <Editor> ▾" opens a folder in an editor, and its menu
// lists the other editors and "Open Dependabot on GitHub", which opens the
// GitHub page in the browser; the "Check again" icon checks the repo again;
// "Copy prompt" puts one prompt for any agent on the clipboard. The app never
// runs a command and never starts an agent (main design 6.1): it opens a
// place or copies text, and the person presses Return. What each button acts
// on is decided by plain functions, so a table test checks it without
// drawing anything.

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

/// RepoButtons is the button row of a repo, after the statements of its
/// detail view (mockup 4.1): the editor button, the "Check again" icon, and
/// "Copy prompt" at the right. The editor button is the main button of the
/// view and is as wide as its words; Dependabot is in its menu (R698). When
/// the row does not fit the popover, "Copy prompt" folds to its icon first,
/// as the card does after a copy (R704), and only then does the name of the
/// editor give way, so no other word is cut.
struct RepoButtons: View {
    let actions: RepoActions
    /// Makes the text of "Copy prompt". It is called only on a press. It is
    /// nil only when the repo cannot be named, and then the button does not
    /// show (repoActions).
    let prompt: () -> String?
    /// Called with the editor that the person picks in the menu.
    let pick: (EditorApp) -> Void
    /// Starts a check of the repo; nil hides the icon.
    let checkAgain: (() -> Void)?
    /// True while the check runs, so the icon turns.
    let checking: Bool
    /// False until the detail view asked for the editor list; the row then
    /// cannot yet tell a repo with no editor from one whose list is coming.
    let editorsLoaded: Bool
    /// Told after the editor button opens the folder, so the card of the
    /// repo offers "Check again" in words (R704). A pick in the menu goes
    /// through `pick`, which tells it too.
    let opened: () -> Void

    private var copied = CopiedFlag(for: .seconds(2))

    init(
        actions: RepoActions, prompt: @escaping () -> String?, pick: @escaping (EditorApp) -> Void,
        checkAgain: (() -> Void)? = nil, checking: Bool = false, editorsLoaded: Bool = true,
        opened: @escaping () -> Void = {}
    ) {
        self.actions = actions
        self.prompt = prompt
        self.pick = pick
        self.checkAgain = checkAgain
        self.checking = checking
        self.editorsLoaded = editorsLoaded
        self.opened = opened
    }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            row(promptWords: true, editorGivesWay: false)
            row(promptWords: false, editorGivesWay: false)
            row(promptWords: false, editorGivesWay: true)
        }
    }

    private func row(promptWords: Bool, editorGivesWay: Bool) -> some View {
        HStack(spacing: 8) {
            if let editor = actions.editor {
                EditorButton(
                    editor: editor, items: editorMenuItems(actions), givesWay: editorGivesWay,
                    // NSWorkspace can report the result of the open in a
                    // completion handler, but Flare passes none and does not
                    // wait, so no "Opened" shows.
                    open: {
                        // Only an open that went out starts the fix (R704).
                        if Opener.open(actions.folder, with: editor) { opened() }
                    }, pick: pick)
            }
            if let checkAgain {
                CheckAgainButton(checking: checking, action: checkAgain)
                    .fixedSize()
            }
            // With no editor there is no menu, so the Dependabot page keeps a
            // link of its own in the row (builder).
            if actions.editor == nil, editorsLoaded, let url = actions.dependabot {
                WebLinkLabel(words: "Dependabot", url: url)
                    .frame(minHeight: 28)
            }
            Spacer(minLength: 0)
            if actions.copiesPrompt {
                copyPrompt(words: promptWords)
                    .fixedSize()
            }
        }
    }

    @ViewBuilder
    private func copyPrompt(words: Bool) -> some View {
        let press = {
            if let text = prompt() {
                Opener.copy(text)
                copied.show()
            }
        }
        if words {
            SoftButton(symbol: "sparkles", words: "Copy prompt", isOn: copied.isOn, action: press)
        } else {
            Button(action: press) {
                Image(systemName: copied.isOn ? "checkmark" : "sparkles")
                    .font(.system(size: 12, weight: .medium))
                    .frame(width: 28)
            }
            .buttonStyle(FlareButtonStyle(.neutral, iconOnly: true))
            .help("Copy prompt")
            .accessibilityLabel(copied.isOn ? CopyLabel.copied : "Copy prompt")
        }
    }
}

/// EditorButton is the split button "Open in <Editor> ▾", the main button of
/// the detail view of a repo: the main part opens the folder in the best
/// editor, and the arrow opens the menu of the other editors and the
/// Dependabot page (R698). It is 28 points high and as wide as its words
/// (redesign proposal 4.3). With an empty menu, it has no arrow.
struct EditorButton: View {
    let editor: EditorApp
    let items: [EditorMenuItem]
    /// True lets the name of the editor shorten in the middle, as the last
    /// way to fit the row; else the button keeps all its words.
    var givesWay = false
    let open: () -> Void
    let pick: (EditorApp) -> Void

    @Environment(\.openURL) private var openURL

    var body: some View {
        HStack(spacing: 0) {
            Button(action: open) {
                Text("Open in \(editor.name)")
                    .font(Theme.text(.smallMedium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .fixedSize(horizontal: !givesWay, vertical: false)
                    .padding(.leading, 12)
                    .padding(.trailing, items.isEmpty ? 12 : 8)
                    .frame(minHeight: 28)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if !items.isEmpty {
                Rectangle()
                    .fill(Theme.onAccent.opacity(0.3))
                    .frame(width: 1, height: 16)
                Menu {
                    menuContent
                } label: {
                    Image(systemName: "chevron.down")
                        .font(.system(size: 10, weight: .bold))
                        .frame(width: 26, height: 28)
                        .contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .help(menuWords)
                .accessibilityLabel(menuWords)
            }
        }
        .foregroundStyle(Theme.onAccent)
        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.accent))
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

    /// The words of the arrow, for the tooltip and VoiceOver: what its menu
    /// holds, since an arrow has no words.
    private var menuWords: String {
        let hasEditors = items.contains { if case .editor = $0 { true } else { false } }
        let hasDependabot = items.contains { if case .dependabot = $0 { true } else { false } }
        switch (hasEditors, hasDependabot) {
        case (true, true): return "Other editors and Dependabot"
        case (false, true): return "Dependabot"
        default: return "Other editors"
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
