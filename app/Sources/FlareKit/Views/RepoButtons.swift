import SwiftUI

// The buttons under the title of a repo (repo fix plan design, section 4.0):
// "Open in <Editor> ▾" opens a folder in an editor, and its menu lists the
// other editors and "Open Dependabot on GitHub", which opens the GitHub page
// in the browser (R698); "Copy prompt" puts one prompt for any agent on the
// clipboard. The app never runs a command and never starts an agent (main
// design 6.1): it opens a place or copies text, and the person presses Return.
// With Claude Desktop as the editor, the editor button opens Claude Desktop's
// Code tab in the repo with the prompt of "Copy prompt" filled in, or a short
// one when that is too long for the link, which the person sends (rulings R732
// and R750); "Open in Claude" on the card does the same through the same
// function (claudeCodeOpen), and on the card of a Homebrew tool, a runtime, an
// extension, an image or a Docker entry it opens Claude Code in an empty
// folder that Flare owns (claudeAgentFolder, rulings R760 and R787). What each
// button acts on is decided by plain functions, so a table test checks it
// without drawing anything.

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
/// Claude" on the card makes too, so the two never differ for a repo. Only a
/// repo has this button (repoActions), so only a repo gets the link here: the
/// detail view of every other kind keeps "Copy prompt" under its fix, and
/// the link of a card that is not a repo opens the agent folder of Flare,
/// not a place of the detail view (rulings R760 and R787). It makes the
/// prompt, so a view calls it only on a press.
func editorOpen(for thing: Thing, folder: String, editor: EditorApp) -> EditorOpen {
    editor.id == SystemClaudeDesktop.bundleID && thing.kind == "repo"
        ? claudeCodeOpen(for: thing, fallback: folder) : .folder(folder)
}

/// takesClaudeLink says whether the editor button of a repo can open the
/// Claude link: a repo whose ID and path the short prompt can name
/// (Copied.canNameInLink, the guard of Copied.claudeCodePrompt). The tooltip
/// of the editor button asks it in place of claudeCodeOpen, because it makes
/// no prompt. It gives the same answer as claudeLinkFolder for a repo, and
/// false for every other kind, because only a repo has the editor button
/// (ruling R760).
func takesClaudeLink(_ thing: Thing) -> Bool {
    thing.kind == "repo" && Copied.canNameInLink(thingID: thing.id, folder: thing.location)
}

/// ClaudeLinkPlace is the folder that the Claude link opens Claude Code in
/// for a kind of thing (rulings R750, R760 and R787).
enum ClaudeLinkPlace: Equatable {
    /// The repo folder, its location (ruling R732).
    case repo
    /// The agent folder of Flare (claudeAgentFolder), for every kind with
    /// a link that is not a repo (rulings R760 and R787). A Homebrew tool,
    /// a runtime and an image have no project folder (the location of
    /// Homebrew and of an image is empty, and the one of a runtime is a
    /// word such as "apple"). The location of an extension is the folder
    /// that holds the extensions of its editor or browser, or a Firefox
    /// profile, so it is third-party code or browser data, never a start
    /// folder. A Docker entry gives each command with the folder to run it
    /// in (R562), so its fix needs no start folder either.
    case agentFolder
}

/// claudeAgentFolder gives the folder that the Claude link of every kind
/// except a repo opens Claude Code in (rulings R760 and R787):
/// `<home>/Library/Application Support/Flare/agent`. Claude Code reads the
/// files of its start folder without a question (an instruction file such
/// as CLAUDE.md too), and the home folder holds SSH keys, signing keys and
/// the data of other apps, so the link opens a small empty folder instead.
/// Their fixes need no file there: `brew upgrade`, `softwareupdate`, a
/// runtime command with an absolute path, an image that is rebuilt by its
/// name, a Docker command that needs no folder (`docker pull <ref>`) or
/// that the full prompt gives with its folder (`cd '<folder>' && ...`,
/// dockerCopyText), and an extension that is updated in its editor or
/// browser. It is a sibling of `Flare/engine/` (engineDatabaseURL), so the
/// engine data is outside it too. `home` is the home folder of the person, a
/// parameter so that a test passes a fixed path and never touches the real
/// one. It only names the folder; the press makes it (claudeCardPress).
func claudeAgentFolder(home: String) -> String {
    (home as NSString).appendingPathComponent("Library/Application Support/Flare/agent")
}

/// claudeLinkPlace gives the place of the Claude link for the kind of
/// `thing`, or nil for a kind that gets no link (rulings R760 and R787): a
/// repo opens its own folder, and a Homebrew tool, a runtime, an extension,
/// an image and a Docker entry open the agent folder. An app, macOS and
/// Safari keep their open button (R736). The Docker group gets no place: its
/// card asks with its main entry (cardPromptThing), and a group with no main
/// entry has no prompt.
func claudeLinkPlace(_ thing: Thing) -> ClaudeLinkPlace? {
    switch thing.kind {
    case "repo": .repo
    case "homebrew", "runtime", "extension", "image", "docker_entry": .agentFolder
    default: nil
    }
}

/// claudeLinkFolder gives the folder that the Claude link opens for
/// `thing`, or nil when the thing gets no link: a kind with no place
/// (claudeLinkPlace), or an ID or a folder that the short prompt cannot name
/// (Copied.canNameInLink: an empty ID or a control character, ruling R291;
/// a folder that is not an absolute path, ClaudeLink.takes). The folder is
/// the repo, or the agent folder under `home` (claudeAgentFolder). `home` is
/// the home folder of the person, a parameter so that a test passes a fixed
/// path and never reads the real one. It makes no prompt and checks only the
/// path, never the disk, so the card asks it on a draw.
func claudeLinkFolder(for thing: Thing, home: String) -> String? {
    guard let place = claudeLinkPlace(thing) else {
        return nil
    }
    let folder = place == .repo ? thing.location : claudeAgentFolder(home: home)
    return Copied.canNameInLink(thingID: thing.id, folder: folder) ? folder : nil
}

/// claudeCodeOpen gives what a press for Claude Desktop opens (rulings R750,
/// R760 and R787): the link that opens its Code tab in the folder of
/// claudeLinkFolder with the full prompt of "Copy prompt" (cardPrompt: the
/// plan prompt of a repo with a plan, else the generic prompt, with or without
/// agent access, because the full prompt works with no Flare tools), else,
/// when that prompt is too long for the link (ClaudeLink.maxEncodedPrompt) or
/// the thing has none, the link with the short prompt, which asks the Flare
/// tools for the fix: the repo prompt of R732, or for every kind of the agent
/// folder the update prompt, which names only the update ID (R760, R787). A
/// thing with no link folder gives the folder `fallback`, and so does a link
/// that cannot be made. The link of a repo opens in the repo folder and not in
/// the open plan folder, because the prompt holds the whole plan, whose
/// folders are under the repo (ruling R732). `fallback` is the place of the
/// press: the editor button passes the open plan folder; the card passes nil,
/// and the fallback is then the link folder (the repo, or the agent folder).
/// The prompt is made here, so a view calls it only on a press.
func claudeCodeOpen(for thing: Thing, fallback: String? = nil, home: String = NSHomeDirectory()) -> EditorOpen {
    guard let folder = claudeLinkFolder(for: thing, home: home) else {
        return .folder(fallback ?? thing.location)
    }
    let fallback = fallback ?? folder
    if let full = cardPrompt(for: thing), let link = ClaudeLink.code(prompt: full, folder: folder) {
        return .claudeCode(link, fallback: fallback)
    }
    let short =
        claudeLinkPlace(thing) == .repo
        ? Copied.claudeCodePrompt(thingID: thing.id, folder: folder)
        : Copied.claudeCodeUpdatePrompt(thingID: thing.id, folder: folder)
    if let short, let link = ClaudeLink.code(prompt: short, folder: folder) {
        return .claudeCode(link, fallback: fallback)
    }
    return .folder(fallback)
}

/// ClaudePress is what a press of "Open in Claude" on the card does (ruling
/// R760).
enum ClaudePress: Equatable {
    /// Open the link or the folder with Claude Desktop (Opener.perform).
    case open(EditorOpen)
    /// Copy this prompt and show "Copied", as "Copy prompt" in the menu does:
    /// the agent folder could not be made, so no open would work.
    case copy(String)
    /// Nothing: the thing has no prompt, or its agent folder is a path that a
    /// link may not open; the card then has no such button.
    case nothing
}

/// claudeCardPress gives what a press of "Open in Claude" on the card of
/// `thing` does (rulings R750, R760 and R787). `thing` is the thing whose
/// prompt the card copies (cardPromptThing): for the Docker group its main
/// entry. For every kind of the agent folder it first makes the agent folder
/// (claudeAgentFolder) through `folders`, so the folder is made on a press and
/// never on a draw; Flare never writes a file into it, never empties it and
/// never deletes it. When the folder cannot be made, the press copies the full
/// prompt (cardPrompt) and opens nothing, so the person still has the prompt.
/// An agent folder that a link may not open (claudeLinkFolder is nil) gives
/// nothing and makes no folder: the card shows "Copy prompt" then, so no press
/// reaches here. A repo makes no folder: its link opens the repo. Every other
/// press is claudeCodeOpen, with the link folder as the fallback.
func claudeCardPress(
    for thing: Thing, home: String = NSHomeDirectory(), folders: some FolderMaking = DiskFolders()
) -> ClaudePress {
    if claudeLinkPlace(thing) == .agentFolder {
        guard let folder = claudeLinkFolder(for: thing, home: home) else {
            return .nothing
        }
        do {
            try folders.makeFolder(folder)
        } catch {
            return cardPrompt(for: thing).map(ClaudePress.copy) ?? .nothing
        }
    }
    return .open(claudeCodeOpen(for: thing, home: home))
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
