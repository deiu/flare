import SwiftUI

// The buttons under the title of a repo (repo fix plan design, section 4.0):
// "Open in <Editor> ▾" opens a folder in an editor, "Copy prompt" puts one
// prompt for any agent on the clipboard, and "Dependabot ↗" opens the
// GitHub page in the browser. The app never runs a command and never starts
// an agent (main design 6.1): it opens a place or copies text, and the person
// presses Return. What each button acts on is decided by plain functions, so
// a table test checks it without drawing anything.

/// RepoPlace is the folder that "Open in <Editor>" opens, and the manifest
/// whose default app leads the editor list.
struct RepoPlace: Hashable {
    let folder: String
    /// The manifest of the first direct package of the folder, or nil.
    let manifest: String?
}

/// RepoActions is what the buttons of a repo act on.
struct RepoActions: Equatable {
    let folder: String
    let manifest: String?
    /// The editor of the main part of the button; nil hides the button,
    /// because a button that opens nothing would look broken.
    let editor: EditorApp?
    /// The editors of the menu, in the order of the editor list.
    let otherEditors: [EditorApp]
    /// The text of "Copy prompt"; nil hides the button.
    let prompt: String?
    let dependabot: URL?
    /// The lines that the Copy buttons of the open folder give, one list for
    /// each step and one line for each command of the step.
    let commandLines: [[String]]
}

/// openPlanFolder gives the folder of the plan whose steps show. A new scan
/// can make the plan shorter than the index that was open, so an index past
/// the end gives the first folder, which is the one that opens at first.
func openPlanFolder(of thing: Thing, open: Int) -> PlanFolder? {
    thing.plan.indices.contains(open) ? thing.plan[open] : thing.plan.first
}

/// repoPlace gives the place that the editor button of a repo opens: the
/// open folder of the plan, or the repo when it has no plan. Any other kind
/// gives nil. The manifest lets the app that macOS opens the manifest with
/// lead the list (design section 4.0).
func repoPlace(for thing: Thing, open: Int) -> RepoPlace? {
    guard thing.kind == "repo" else {
        return nil
    }
    guard let folder = openPlanFolder(of: thing, open: open) else {
        return RepoPlace(folder: thing.location, manifest: nil)
    }
    let manifest = folder.steps.lazy.flatMap(\.packages).first { !$0.manifest.isEmpty }?.manifest
    return RepoPlace(folder: folder.folder, manifest: manifest)
}

/// repoActions gives what the buttons of a repo act on, or nil for any other
/// kind. `editors` is the editor list of the place, the best first; `open`
/// is the index of the folder that is open in the plan. A repo with no plan
/// gets no "Copy prompt", because the prompt would promise a plan that it
/// does not hold.
func repoActions(for thing: Thing, editors: [EditorApp], open: Int) -> RepoActions? {
    guard let place = repoPlace(for: thing, open: open) else {
        return nil
    }
    return RepoActions(
        folder: place.folder, manifest: place.manifest, editor: editors.first,
        otherEditors: Array(editors.dropFirst()),
        prompt: thing.plan.isEmpty ? nil : Copied.agentPrompt(thingID: thing.id, repoName: thing.name, plan: thing.plan),
        dependabot: thing.dependabotURL,
        commandLines: openPlanFolder(of: thing, open: open).map(planCopyLines) ?? [])
}

/// planCopyLines gives the line that each Copy of a folder gives: the cd line
/// of the folder of the step, never of the repo root, because the commands of
/// a monorepo folder must run in that folder.
func planCopyLines(_ folder: PlanFolder) -> [[String]] {
    folder.steps.map { step in
        step.commands.map { Copied.commandLine(folder: folder.folder, command: $0) }
    }
}

/// RepoButtons is the row of buttons under the title of a repo: the editor
/// button on its own line at the full width, as the open button of an app,
/// then "Copy prompt" and "Dependabot ↗".
struct RepoButtons: View {
    let actions: RepoActions
    /// Called with the editor that the person picks in the menu.
    let pick: (EditorApp) -> Void

    @State private var promptCopied = false
    @State private var reset: Task<Void, Never>?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let editor = actions.editor {
                EditorButton(
                    editor: editor, others: actions.otherEditors,
                    // Opener.open gives true once the request starts; macOS
                    // tells nothing of a later failure, so no "Opened" shows.
                    open: { _ = Opener.open(actions.folder, with: editor) }, pick: pick)
            }
            if actions.prompt != nil || actions.dependabot != nil {
                HStack(spacing: 12) {
                    if let prompt = actions.prompt {
                        SoftButton(symbol: "doc.on.doc", words: "Copy prompt") { copy(prompt) }
                    }
                    Spacer(minLength: 0)
                    if let url = actions.dependabot {
                        WebLinkLabel(words: "Dependabot", url: url)
                            .frame(minHeight: 28)
                    }
                }
            }
            if promptCopied {
                CopiedLine(words: "Copied. Paste it into your agent.")
            }
        }
    }

    /// copy puts the prompt on the clipboard and shows the copied line for
    /// 4 seconds, long enough to switch to the agent and read it.
    private func copy(_ prompt: String) {
        Opener.copy(prompt)
        promptCopied = true
        // A second click starts the 4 seconds again, so an older timer never
        // hides the line of a newer click.
        reset?.cancel()
        reset = Task { @MainActor in
            try? await Task.sleep(for: .seconds(4))
            if !Task.isCancelled {
                promptCopied = false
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
                        .font(Theme.font(13, .semibold))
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
                    .fill(Theme.ground.opacity(0.3))
                    .frame(width: 1, height: 22)
                Menu {
                    ForEach(others) { app in
                        Button(app.name) { pick(app) }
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
        .foregroundStyle(Theme.ground)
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
                    .font(Theme.font(12, .medium))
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

/// CopiedLine is the short line that says what was copied and where to
/// paste it, so the person knows the next step.
struct CopiedLine: View {
    let words: String

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: "checkmark")
                .font(.system(size: 9, weight: .bold))
            Text(words)
                .font(Theme.font(11, .medium))
        }
        .foregroundStyle(Theme.accent)
        .fixedSize(horizontal: false, vertical: true)
    }
}
