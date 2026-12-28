import Foundation

// What the editor button of a repo (repo fix plan design, section 4.0) and
// "Open in <Agent>" in the action bar act on (rulings R732, R750, R760 and
// R787). The header of the pane and the action bar draw the buttons. What
// each button acts on is decided by plain functions here, so a table test
// checks it without drawing anything.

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
    let dependabot: URL?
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
/// is the index of the folder that is open in the plan. The prompt is not
/// part of it: "Copy prompt" is only in the action bar now (B5), which
/// decides it with cardEndButton.
func repoActions(for thing: Thing, editors: [EditorApp], open: Int) -> RepoActions? {
    guard let place = repoPlace(for: thing, open: open) else {
        return nil
    }
    return RepoActions(
        folder: place.folder, editor: editors.first, otherEditors: Array(editors.dropFirst()),
        dependabot: thing.dependabotURL)
}

/// editorOpen gives what the editor button opens for `editor` (rulings
/// R732 and R750). `folder` is the place of the button (repoPlace), which
/// every editor opens, and which Claude Desktop opens when no link can be
/// made. Claude Desktop gets claudeCodeOpen, the one decision that "Open in
/// Claude" in the action bar makes too, so the two never differ for a repo.
/// Only a repo has this button (repoActions), so only a repo gets the link
/// here. Every other kind has "Copy prompt" only in the action bar (B5), and
/// its "Open in Claude" there opens the agent folder of Flare (rulings R760
/// and R787). It makes the prompt, so a view calls it only on a press.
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

/// AgentLinkPlace is the folder context of an agent fix link for a kind of
/// thing (rulings R750, R760 and R787).
enum AgentLinkPlace: Equatable {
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

/// claudeAgentFolder gives the folder that folder-taking agent links (Claude
/// Desktop and Codex) open in for every kind except a repo (rulings R760 and
/// R787): `<home>/Library/Application Support/Flare/agent`. An agent reads
/// the files of its start folder without a question (an instruction file such
/// as CLAUDE.md or AGENTS.md too), and the home folder holds SSH keys, signing
/// keys and the data of other apps, so the link opens a small empty folder
/// instead. Their fixes need no file there: `brew upgrade`, `softwareupdate`,
/// a runtime command with an absolute path, an image that is rebuilt by its
/// name, a Docker command that needs no folder (`docker pull <ref>`) or
/// that the full prompt gives with its folder (`cd '<folder>' && ...`,
/// dockerCopyText), and an extension that is updated in its editor or
/// browser. It is a sibling of `Flare/engine/` (engineDatabaseURL), so the
/// engine data is outside it too. `home` is the home folder of the person, a
/// parameter so that a test passes a fixed path and never touches the real
/// one. It only names the folder; the press makes it (agentCardPress).
func claudeAgentFolder(home: String) -> String {
    (home as NSString).appendingPathComponent("Library/Application Support/Flare/agent")
}

/// agentLinkPlace gives the place of an agent link for the kind of `thing`,
/// or nil for a kind that gets no link (rulings R760 and R787): a repo opens
/// its own folder, and a Homebrew tool, a runtime, an extension, an image and
/// a Docker entry use the agent folder. An app, macOS and Safari keep their
/// open button (R736). The Docker group gets no place: its action bar asks
/// with its main entry (cardPromptThing), and a group with no main entry has
/// no prompt.
func agentLinkPlace(_ thing: Thing) -> AgentLinkPlace? {
    switch thing.kind {
    case "repo": .repo
    case "homebrew", "runtime", "extension", "image", "docker_entry": .agentFolder
    default: nil
    }
}

/// agentLinkFolder gives the folder that an agent link uses for `thing`, or
/// nil when the thing gets no link: a kind with no place (agentLinkPlace), or
/// an ID or a folder that the short prompt cannot name (Copied.canNameInLink:
/// an empty ID or a control character, ruling R291; a folder that is not an
/// absolute path, ClaudeLink.takes). The folder is the repo, or the agent
/// folder under `home` (claudeAgentFolder). `home` is the home folder of the
/// person, a parameter so that a test passes a fixed path and never reads the
/// real one. It makes no prompt and checks only the path, never the disk, so
/// the action bar asks it on a draw.
func agentLinkFolder(for thing: Thing, home: String) -> String? {
    guard let place = agentLinkPlace(thing) else {
        return nil
    }
    let folder = place == .repo ? thing.location : claudeAgentFolder(home: home)
    return Copied.canNameInLink(thingID: thing.id, folder: folder) ? folder : nil
}

/// claudeCodeOpen gives what a press for Claude Desktop opens (rulings R750,
/// R760 and R787): the link that opens its Code tab in the folder of
/// agentLinkFolder with the full prompt of "Copy prompt" (cardPrompt: the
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
/// press: the editor button passes the open plan folder; the action bar
/// passes nil,
/// and the fallback is then the link folder (the repo, or the agent folder).
/// The prompt is made here, so a view calls it only on a press.
func claudeCodeOpen(for thing: Thing, fallback: String? = nil, home: String = NSHomeDirectory()) -> EditorOpen {
    guard let folder = agentLinkFolder(for: thing, home: home) else {
        return .folder(fallback ?? thing.location)
    }
    let fallback = fallback ?? folder
    if let full = cardPrompt(for: thing), let link = ClaudeLink.code(prompt: full, folder: folder) {
        return .claudeCode(link, fallback: fallback)
    }
    let short =
        agentLinkPlace(thing) == .repo
        ? Copied.claudeCodePrompt(thingID: thing.id, folder: folder)
        : Copied.claudeCodeUpdatePrompt(thingID: thing.id, folder: folder)
    if let short, let link = ClaudeLink.code(prompt: short, folder: folder) {
        return .claudeCode(link, fallback: fallback)
    }
    return .folder(fallback)
}

/// AgentPress is what a press of "Open in <Agent>" in the action bar does.
enum AgentPress: Equatable {
    /// Open the prompt deeplink with the chosen agent app; when macOS cannot
    /// open the link, open `fallbackFolder` if non-nil, else copy
    /// `copyFallback` and show "Copied".
    case openLink(URL, fallbackFolder: String?, copyFallback: String?)
    /// Open this folder with the agent app (when no link could be built).
    case openFolder(String)
    /// Copy this prompt and show "Copied": the agent folder could not be made,
    /// or no link could be built.
    case copy(String)
    /// Nothing: the thing has no prompt, or its folder is a path that a link
    /// may not open; the action bar then has no such button.
    case nothing
}

/// agentCardPress gives what a press of "Open in <Agent>" in the action bar
/// of `thing` does for `agent` (rulings R750, R760 and R787). `thing` is the
/// thing whose prompt the bar copies (cardPromptThing): for the Docker group
/// its main entry. Only agents whose link takes a folder (Claude Desktop and
/// Codex) create the empty agent folder on disk for non-repo fixes; Grok Build
/// and Cursor take only `text` and touch no disk. When the agent folder cannot
/// be made, the press copies the full prompt (cardPrompt) and opens nothing,
/// so the person still has the prompt. Each agent puts the full prompt in its
/// deeplink when it fits, and falls back to the short MCP prompt when the full
/// prompt exceeds that agent's URL length cap.
func agentCardPress(
    for thing: Thing, agent: AgentApp, home: String = NSHomeDirectory(),
    folders: some FolderMaking = DiskFolders()
) -> AgentPress {
    guard let place = agentLinkPlace(thing), let folder = agentLinkFolder(for: thing, home: home) else {
        return .nothing
    }
    if agent.kind.takesFolderInLink && place == .agentFolder {
        do {
            try folders.makeFolder(folder)
        } catch {
            return cardPrompt(for: thing).map(AgentPress.copy) ?? .nothing
        }
    }
    let full = cardPrompt(for: thing)
    let short =
        place == .repo
        ? Copied.claudeCodePrompt(thingID: thing.id, folder: folder, agentName: agent.name)
        : Copied.claudeCodeUpdatePrompt(thingID: thing.id, folder: folder, agentName: agent.name)
    switch agent.kind {
    case .claudeDesktop:
        if let full, let link = ClaudeLink.code(prompt: full, folder: folder) {
            return .openLink(link, fallbackFolder: folder, copyFallback: nil)
        }
        if let short, let link = ClaudeLink.code(prompt: short, folder: folder) {
            return .openLink(link, fallbackFolder: folder, copyFallback: nil)
        }
        return .openFolder(folder)
    case .codex:
        if let full, let link = CodexLink.newThread(prompt: full, folder: folder) {
            return .openLink(link, fallbackFolder: nil, copyFallback: full)
        }
        if let short, let link = CodexLink.newThread(prompt: short, folder: folder) {
            return .openLink(link, fallbackFolder: nil, copyFallback: full ?? short)
        }
        return full.map(AgentPress.copy) ?? .nothing
    case .grokBuild, .cursor:
        let fallbackFolder: String? = place == .repo ? folder : nil
        let copyFallback: String? = place == .repo ? nil : (full ?? short)
        if let full, let link = CursorPromptLink.prompt(full) {
            return .openLink(link, fallbackFolder: fallbackFolder, copyFallback: copyFallback)
        }
        if let short, let link = CursorPromptLink.prompt(short) {
            return .openLink(link, fallbackFolder: fallbackFolder, copyFallback: copyFallback)
        }
        return place == .repo ? .openFolder(folder) : (full.map(AgentPress.copy) ?? .nothing)
    }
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

/// EditorLists keeps the editor list of each place of a repo while the
/// panel shows. `EditorChooser.editors` asks Launch Services and Spotlight on
/// the main thread, and the pane makes its view state again for each
/// selected update, so with the keys up and down the person passes many
/// repos in a second; each place is read once. A pick of an editor clears
/// every list, because `EditorChooser.remember` also keeps the pick as the
/// last choice, which leads the list of every place. An open of the panel
/// clears every list too, because the person can install or remove an
/// editor while the panel is closed.
struct EditorLists {
    /// The key of one list: the folder that the button opens and the repo
    /// whose remembered choice leads.
    private struct Key: Hashable {
        let folder: String
        let repo: String
    }

    private var lists: [Key: [EditorApp]] = [:]

    /// editors gives the list of `folder` in `repo`, read with `read` only
    /// when no list of that place is kept.
    mutating func editors(folder: String, repo: String, read: (String, String) -> [EditorApp]) -> [EditorApp] {
        let key = Key(folder: folder, repo: repo)
        if let kept = lists[key] { return kept }
        let list = read(folder, repo)
        lists[key] = list
        return list
    }

    /// clear forgets every list: at a pick of an editor and at an open of
    /// the panel.
    mutating func clear() {
        lists = [:]
    }
}
