import Foundation

// The small decisions of the pane that the old card of the main view made
// and that the pane keeps: which steps of a Docker entry show, the prompt
// that the pane copies, the main button of its action bar, and the label
// over its title (spec 3.4, O2). Their names still say "card", because the
// pane took them over from the card whole. They hold no view code, so a test
// reads them without drawing.

/// The one step of a Docker entry whose fix is to read the advisory
/// (`check_advisory`, R464 and R562), in place of the engine's step, which
/// names the advisory by its ID or its link, which the lists never show
/// (R544). Without it the open entry would show no step at all and tell the
/// person nothing to do (controller ruling on Task 5). It points to the
/// flaws of the open entry, which show under its fix in the panel, each row
/// with its advisory (M18); the "Details" view that the old words named is
/// gone (O1, B15).
let dockerAdvisoryStep = "Read the advisory of the flaw below: it says which version fixes the flaw."

/// dockerEntrySteps gives the steps of a Docker entry that the open entry of
/// the Docker pane shows: the visible steps (R544), and for an advisory to
/// read the one plain step dockerAdvisoryStep.
func dockerEntrySteps(_ entry: Thing) -> [String] {
    entry.action.type == "check_advisory" ? [dockerAdvisoryStep] : visibleSteps(entry)
}

private func showsSteps(_ thing: Thing) -> Bool { thing.action.type != "check_advisory" }

/// isVisibleStep says whether a step of a Docker entry may show in the open
/// entry of the Docker pane. The old main view never showed a vulnerability
/// ID (spec 2), and the steps of an entry keep that rule, so a text that
/// names a flaw of the thing or holds a link is left out (R544); the flaws
/// under the entry show the IDs.
func isVisibleStep(_ text: String, _ thing: Thing) -> Bool {
    !text.contains("://") && !thing.flawList.map(\.id).filter { !$0.isEmpty }.contains(where: text.contains)
}

/// visibleSteps gives the action steps of a thing that the open entry of the
/// Docker pane shows: none for a `check_advisory` action, whose step names the advisory,
/// and none that name a flaw or hold a link (ruling R544).
func visibleSteps(_ thing: Thing) -> [String] {
    showsSteps(thing) ? thing.action.steps.filter { isVisibleStep($0, thing) } : []
}

/// showsIgnore says whether the action bar of a thing has an Ignore button.
/// The Docker group has none (ruling R571, M2): an Ignore of the group would
/// hide every entry at once, and the engine refuses it. Ignore acts on one
/// entry, in the Docker pane.
func showsIgnore(_ thing: Thing) -> Bool {
    thing.kind != dockerGroupKind
}

/// cardPromptThing gives the thing whose prompt the action bar copies. The
/// pane of the Docker group shows the reason and the fix of the group's main
/// entry first (R571, R749), so the bar copies the prompt of that entry
/// (owner, 2026-11-17). Every other pane copies the prompt of its own thing.
/// With no main entry the group stays, and it has no prompt.
func cardPromptThing(_ thing: Thing, groupMain: Thing?) -> Thing {
    thing.kind == dockerGroupKind ? groupMain ?? thing : thing
}

/// cardCopiesPrompt says whether the action bar of `thing` has "Copy prompt"
/// (owner, 2026-11-12): the repo plan prompt for a repo with a fix plan, else
/// the generic prompt (ruling R666). The Docker group has neither, because
/// its entries are its updates; its pane passes its main entry here
/// (cardPromptThing). An app, macOS and Safari have neither (R736). It is
/// true exactly when cardPrompt is not nil.
func cardCopiesPrompt(_ thing: Thing) -> Bool {
    showsPlan(thing)
        ? Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name) : copiesFixPrompt(thing)
}

/// cardPrompt gives the text of "Copy prompt" in the action bar of `thing`,
/// or nil when the bar has no such button (cardCopiesPrompt). It is the full
/// prompt that the Claude link holds when it fits (claudeCodeOpen, ruling
/// R750), so "Copy prompt" and "Open in Claude" give the same text.
func cardPrompt(for thing: Thing) -> String? {
    showsPlan(thing)
        ? Copied.agentPrompt(thingID: thing.id, repoName: thing.name, plan: thing.plan) : fixPrompt(for: thing)
}

/// CardOpenWords are the fixed words of the open button of the action bar
/// (rulings R736 and R737). The old card was narrow and an app name can be
/// long, so the button never names the app; its tooltip does
/// (CardEndButton.help).
enum CardOpenWords: Equatable {
    /// An app whose update is not waiting for a relaunch.
    case openApp
    /// An app whose effort is relaunch: it runs, and the update waits for a
    /// relaunch in the app, so the press only brings it forward (openTarget).
    case switchToApp
    /// An app from the Mac App Store, whose update is done in the App Store
    /// (R737).
    case openAppStore
    /// macOS and Safari, whose update is in Software Update.
    case openSettings

    var words: String {
        switch self {
        case .openApp: "Open app"
        case .switchToApp: "Switch to app"
        case .openAppStore: "Open App Store"
        case .openSettings: "Open Settings"
        }
    }
}

/// CardEndButton is the main button of the action bar, at its right end
/// (rulings R736, R737, R750, R760 and R787).
enum CardEndButton: Equatable {
    /// Opens the app, the App Store or Software Update, where the person
    /// does the update.
    case open(CardOpenWords, OpenTarget)
    /// "Open in <Agent>" (rulings R750, R760 and R787): opens the leading
    /// installed desktop agent app with the fix prompt pre-filled, and its
    /// menu holds the other installed agent apps and "Copy prompt". The values
    /// are only the agent apps and the kind of folder, so nothing is made on a
    /// draw: `agentCardPress` makes the prompt and the link on a press.
    case openInAgent(AgentApp, others: [AgentApp], place: AgentLinkPlace)
    /// "Copy prompt" (owner, 2026-11-12), for a fix that an agent can help
    /// with.
    case copyPrompt
    /// Neither: an app whose bundle is gone, or a thing with no prompt.
    case none

    /// The tooltip of the button. An app's names the app, with the verb of
    /// the old detail view's open button, because the words of the button do
    /// not.
    var help: String? {
        switch self {
        case .open(_, .softwareUpdate): "Open Software Update in System Settings"
        case .open(_, let target): target.label
        case .openInAgent(let agent, _, let place): agentOpenHelp(agent: agent, place: place)
        case .copyPrompt: "Copy a prompt for your agent"
        case .none: nil
        }
    }

    /// The VoiceOver label of the button. The open button says the label of
    /// its target ("Open <name>", "Switch to <name>", "Open <name> in the
    /// App Store", "Open Software Update"), because its short words do not say
    /// what opens; "Open in Claude" says that Claude Code opens (with the repo
    /// for a repo), because "Claude" alone does not say which part of the app
    /// opens; Codex on a repo says the repo opens; "Copy prompt" speaks its
    /// own words (CopyLabel), so it gives nil.
    var spokenLabel: String? {
        switch self {
        case .open(_, let target): target.label
        case .openInAgent(let agent, _, let place): agentSpokenLabel(agent: agent, place: place)
        case .copyPrompt, .none: nil
        }
    }
}

/// agentOpenHelp gives the tooltip of "Open in <Agent>". Folder-taking agents
/// (Claude Desktop and Codex) state whether the repo or the empty Flare folder
/// opens; prompt-only agents (Grok Build and Cursor) state only that a prompt
/// opens, so Flare never claims more than the deeplink does.
private func agentOpenHelp(agent: AgentApp, place: AgentLinkPlace) -> String {
    switch (agent.kind, place) {
    case (.claudeDesktop, .repo): claudeOpenWords
    case (.claudeDesktop, .agentFolder): claudeAgentFolderOpenWords
    case (.codex, .repo):
        "Open the repo in \(agent.name) with a prompt about the fix plan. "
            + "\(agent.name) sends nothing until you press Return."
    case (.codex, .agentFolder):
        "Open \(agent.name) in an empty Flare folder with a prompt about the fix. "
            + "\(agent.name) sends nothing until you press Return."
    case (.grokBuild, .repo), (.cursor, .repo):
        "Open \(agent.name) with a prompt about the fix plan. "
            + "\(agent.name) sends nothing until you press Return."
    case (.grokBuild, .agentFolder), (.cursor, .agentFolder):
        "Open \(agent.name) with a prompt about the fix. "
            + "\(agent.name) sends nothing until you press Return."
    }
}

private func agentSpokenLabel(agent: AgentApp, place: AgentLinkPlace) -> String {
    switch (agent.kind, place) {
    case (.claudeDesktop, .repo): "Open the repo in Claude Code"
    case (.claudeDesktop, .agentFolder): "Open in Claude Code"
    case (.codex, .repo): "Open the repo in \(agent.name)"
    case (.codex, .agentFolder), (.grokBuild, _), (.cursor, _): "Open in \(agent.name)"
    }
}

/// cardEndButton gives the main button of the action bar of `thing` (ruling
/// R736, owner, 2026-11-18). The update of an app, of macOS and of Safari is
/// done in the app, in the App Store (R737) or in Software Update, so a
/// prompt for an agent does not help there, and the bar opens the place of
/// the update instead, as the old detail view's open button did
/// (openTarget). Every other bar copies the prompt of `prompt`, the thing
/// whose prompt the bar copies (cardPromptThing: the main entry for the
/// Docker group). It gets "Open in <Agent>" when `agents`, the installed
/// desktop agent apps in display order, is not empty, `prompt` has a link
/// place (a repo, a Homebrew tool, a runtime, an extension, an image or a
/// Docker entry, agentLinkPlace) and a link can open its folder
/// (agentLinkFolder: the repo, or the agent folder under `home`; rulings R750,
/// R760 and R787).
/// The link is decided on `prompt` and not on `thing`, because the press
/// opens the prompt of `prompt` (`agentCardPress`), so the
/// button and the press always agree; that is how the pane of the Docker
/// group gets the link of its main entry. The open button stays on `thing`.
/// The check reads only the path; the press makes the agent folder when the
/// chosen agent needs one. With no installed agent app, or a folder that a
/// link may not open, the bar keeps "Copy prompt". A Docker group with no main
/// entry and an app whose bundle is gone have neither: they have no prompt
/// (cardCopiesPrompt). `exists` is the file check of openTarget. `home` is the
/// home folder of the person, a parameter so that a test never reads the real
/// one.
func cardEndButton(
    for thing: Thing, prompt: Thing, exists: (String) -> Bool, agents: [AgentApp] = [],
    home: String = NSHomeDirectory()
) -> CardEndButton {
    if let target = openTarget(for: thing, exists: exists) {
        let words: CardOpenWords
        switch target {
        case .softwareUpdate: words = .openSettings
        case .app: words = waitsForRelaunch(thing) ? .switchToApp : .openApp
        case .appStore: words = .openAppStore
        }
        return .open(words, target)
    }
    guard cardCopiesPrompt(prompt) else {
        return .none
    }
    if let primary = agents.first, let place = agentLinkPlace(prompt),
        agentLinkFolder(for: prompt, home: home) != nil
    {
        return .openInAgent(primary, others: Array(agents.dropFirst()), place: place)
    }
    return .copyPrompt
}

/// cardLabel gives the small label over the title of the pane (spec 3.4,
/// O2): "Do this first" only for the first update of the Urgent tab, because
/// only that one is the most urgent thing of all; else none. The tab name
/// and the "Docker images" label of the old card went with the card, because
/// the tab bar of the panel names the tab and the pane of the Docker group
/// names the group.
func cardLabel(tab: UrgencyTab, index: Int) -> String? {
    tab == .urgent && index == 0 ? "Do this first" : nil
}
