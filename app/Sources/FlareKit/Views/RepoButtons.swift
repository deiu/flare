import SwiftUI

// The buttons under the title of a repo (repo fix plan design, section 4.0):
// "Open in <Editor> ▾" opens a folder in an editor, "Copy prompt" puts one
// prompt for any agent on the clipboard, and "Dependabot ↗" opens the
// GitHub page in the browser. The app never runs a command and never starts
// an agent (main design 6.1): it opens a place or copies text, and the person
// presses Return. What each button acts on is decided by plain functions, so
// a table test checks it without drawing anything.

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
/// the end gives the first folder, which is the one that opens at first.
func openPlanFolder(of thing: Thing, open: Int) -> PlanFolder? {
    thing.plan.indices.contains(open) ? thing.plan[open] : thing.plan.first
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

/// RepoButtons is the row of buttons under the title of a repo: the editor
/// button on its own line at the full width, as the open button of an app,
/// then "Copy prompt" and "Dependabot ↗".
struct RepoButtons: View {
    let actions: RepoActions
    /// Makes the text of "Copy prompt". It is called only on a press. It is
    /// nil only when the repo cannot be named, and then the button does not
    /// show (repoActions).
    let prompt: () -> String?
    /// Called with the editor that the person picks in the menu.
    let pick: (EditorApp) -> Void

    /// The copied line shows for 4 seconds, long enough to switch to the
    /// agent and read it.
    private var copied = CopiedFlag(for: .seconds(4))

    init(actions: RepoActions, prompt: @escaping () -> String?, pick: @escaping (EditorApp) -> Void) {
        self.actions = actions
        self.prompt = prompt
        self.pick = pick
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let editor = actions.editor {
                EditorButton(
                    editor: editor, others: actions.otherEditors,
                    // NSWorkspace can report the result of the open in a
                    // completion handler, but Flare passes none and does not
                    // wait, so no "Opened" shows.
                    open: { _ = Opener.open(actions.folder, with: editor) }, pick: pick)
            }
            if actions.copiesPrompt || actions.dependabot != nil {
                HStack(spacing: 12) {
                    if actions.copiesPrompt {
                        SoftButton(symbol: "sparkles", words: "Copy prompt") {
                            if let text = prompt() {
                                Opener.copy(text)
                                copied.show()
                            }
                        }
                    }
                    Spacer(minLength: 0)
                    if let url = actions.dependabot {
                        WebLinkLabel(words: "Dependabot", url: url)
                            .frame(minHeight: 28)
                    }
                }
            }
            if copied.isOn {
                CopiedLine(words: "Copied. Paste it into your agent.")
            }
        }
    }
}

/// EditorButton is the split button "Open in <Editor> ▾": the main part
/// opens the folder in the best editor, and the arrow lists the other
/// editors. It has the accent fill of the open button of an app, because it
/// is the main act of the view. With no other editor, it has no arrow.
struct EditorButton: View {
    let editor: EditorApp
    let others: [EditorApp]
    let open: () -> Void
    let pick: (EditorApp) -> Void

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
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if !others.isEmpty {
                Rectangle()
                    .fill(Theme.onAccent.opacity(0.3))
                    .frame(width: 1, height: 22)
                Menu {
                    ForEach(others) { app in
                        Button(editorMenuName(app, among: [editor] + others)) { pick(app) }
                    }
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
                .accessibilityLabel("Other editors")
            }
        }
        .foregroundStyle(Theme.onAccent)
        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Theme.accent))
    }
}

/// SoftButton is a quiet button with a glyph, for an act that is not the
/// main one; its target is 32 points high.
struct SoftButton: View {
    let symbol: String
    let words: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: symbol)
                    .font(.system(size: 11, weight: .semibold))
                Text(words)
                    .font(Theme.text(.smallMedium))
            }
            .foregroundStyle(Theme.accent)
            .padding(.horizontal, 10)
            .frame(minHeight: 32)
            .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// CopiedFlag is the state of a copied line: on after a click, and off
/// again after `duration`. The Copy of a command and "Copy prompt" share it,
/// so both treat a second click the same way.
struct CopiedFlag: DynamicProperty {
    let duration: Duration
    @State private var on = false
    @State private var reset: Task<Void, Never>?

    init(for duration: Duration) {
        self.duration = duration
    }

    /// isOn says whether the copied line shows.
    var isOn: Bool { on }

    /// show turns the line on and starts the time again. A second click
    /// cancels the timer of the first, so an older timer never hides the
    /// line of a newer click.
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

/// CopiedLine is the short line that says what was copied and where to
/// paste it, so the person knows the next step.
struct CopiedLine: View {
    let words: String

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: "checkmark")
                .font(.system(size: 9, weight: .bold))
            Text(words)
                .font(Theme.text(.captionSemibold))
        }
        .foregroundStyle(Theme.accent)
        .fixedSize(horizontal: false, vertical: true)
    }
}
