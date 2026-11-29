import Foundation

// The small decisions of the card of the main view that are not its details
// block (CardDetails.swift): which steps the views other than the detail
// view may show, the button at the end of the card, and the words of the
// card label and of the link under "Then" (spec 3.4 and 3.5, ruling R543).
// The card shows no step and no command since R749; the group view still
// shows the steps of a Docker entry. They hold no view code, so a test reads
// them without drawing.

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
/// the group view shows: the visible steps (R544), and for an advisory to
/// read the one plain step dockerAdvisoryStep.
func dockerEntrySteps(_ entry: Thing) -> [String] {
    entry.action.type == "check_advisory" ? [dockerAdvisoryStep] : visibleSteps(entry)
}

private func showsSteps(_ thing: Thing) -> Bool { thing.action.type != "check_advisory" }

/// isVisibleStep says whether a step, or a fix title on the card (R749), may
/// show in a view that is not the detail view: the main view never shows a
/// vulnerability ID (spec 2), so a text that names a flaw of the thing or
/// holds a link is left out (R544).
func isVisibleStep(_ text: String, _ thing: Thing) -> Bool {
    !text.contains("://") && !thing.flawList.map(\.id).filter { !$0.isEmpty }.contains(where: text.contains)
}

/// visibleSteps gives the action steps of a thing that the group view
/// shows: none for a `check_advisory` action, whose step names the advisory,
/// and none that name a flaw or hold a link (ruling R544).
func visibleSteps(_ thing: Thing) -> [String] {
    showsSteps(thing) ? thing.action.steps.filter { isVisibleStep($0, thing) } : []
}

/// showsIgnore says whether the card of a thing has an Ignore button. The
/// Docker group has none (ruling R571): an Ignore of the group would hide
/// every entry at once, and the engine refuses it. Ignore acts on one entry,
/// in the group view.
func showsIgnore(_ thing: Thing) -> Bool {
    thing.kind != dockerGroupKind
}

/// cardPromptThing gives the thing whose prompt the card copies. The card of
/// the Docker group says the words and the details of the group's main
/// entry (R571, R749), so it copies the prompt of that entry, which the entry's
/// own detail view gives too (owner, 2026-11-17). Every other card copies
/// the prompt of its own thing. With no main entry the group stays, and it
/// has no prompt.
func cardPromptThing(_ thing: Thing, groupMain: Thing?) -> Thing {
    thing.kind == dockerGroupKind ? groupMain ?? thing : thing
}

/// cardCopiesPrompt says whether the card of `thing` has "Copy prompt"
/// (owner, 2026-11-12). The card gives the prompt that the detail view of
/// the thing gives: the repo plan prompt for a repo with a fix plan, else the
/// generic prompt (ruling R666). The Docker group has neither, because its
/// entries are its updates; its card passes its main entry here
/// (cardPromptThing). An app, macOS and Safari have neither (R736). It is
/// true exactly when cardPrompt is not nil.
func cardCopiesPrompt(_ thing: Thing) -> Bool {
    showsPlan(thing)
        ? Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name) : copiesFixPrompt(thing)
}

/// cardPrompt gives the text of "Copy prompt" on the card of `thing`, or nil
/// when the card has no such button (cardCopiesPrompt). It is the full
/// prompt that the Claude link holds when it fits (claudeCodeOpen, ruling
/// R750), so "Copy prompt" and "Open in Claude" give the same text.
func cardPrompt(for thing: Thing) -> String? {
    showsPlan(thing)
        ? Copied.agentPrompt(thingID: thing.id, repoName: thing.name, plan: thing.plan) : fixPrompt(for: thing)
}

/// CardOpenWords are the fixed words of the open button of the card (rulings
/// R736 and R737). The card is narrow and an app name can be long, so the
/// button never names the app; its tooltip does (CardEndButton.help).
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

/// CardEndButton is the button at the right end of the button row of the
/// card (rulings R736, R737, R750, R760 and R787).
enum CardEndButton: Equatable {
    /// Opens the app, the App Store or Software Update, where the person
    /// does the update.
    case open(CardOpenWords, OpenTarget)
    /// "Open in Claude" (rulings R750, R760 and R787): opens Claude
    /// Desktop's Code tab, the app of the first value, with the prompt filled
    /// in, in the folder that the second value names (the repo, or the agent
    /// folder of every other kind with a link), and its menu holds "Copy
    /// prompt". The values are only the app and the kind of folder, so
    /// nothing is made on a draw: claudeCodeOpen makes the prompt and the
    /// link on a press.
    case openInClaude(EditorApp, ClaudeLinkPlace)
    /// "Copy prompt" (owner, 2026-11-12), for a fix that an agent can help
    /// with.
    case copyPrompt
    /// Neither: an app whose bundle is gone, or a thing with no prompt.
    case none

    /// The tooltip of the button. An app's names the app, with the verb of
    /// the detail view's open button, because the words of the card do not.
    var help: String? {
        switch self {
        case .open(_, .softwareUpdate): "Open Software Update in System Settings"
        case .open(_, let target): target.label
        case .openInClaude(_, .repo): claudeOpenWords
        case .openInClaude(_, .agentFolder): claudeAgentFolderOpenWords
        case .copyPrompt: "Copy a prompt for your agent"
        case .none: nil
        }
    }

    /// The VoiceOver label of the button. The open button says the label of
    /// its target ("Open <name>", "Switch to <name>", "Open <name> in the
    /// App Store", "Open Software Update"), because its short words do not say what opens; "Open
    /// in Claude" says that Claude Code opens (with the repo for a repo),
    /// because "Claude" alone does not say which part of the app opens; "Copy
    /// prompt" speaks its own words (CopyLabel), so it gives nil.
    var spokenLabel: String? {
        switch self {
        case .open(_, let target): target.label
        case .openInClaude(_, .repo): "Open the repo in Claude Code"
        case .openInClaude(_, .agentFolder): "Open in Claude Code"
        case .copyPrompt, .none: nil
        }
    }
}

/// cardEndButton gives the button at the right end of the card of `thing`
/// (ruling R736, owner, 2026-11-18). The update of an app, of macOS and of
/// Safari is done in the app, in the App Store (R737) or in Software Update,
/// so a prompt for an agent does not help there, and the card opens the
/// place of the update instead, as the detail view's open button does
/// (openTarget). Every other card copies the prompt of `prompt`, the thing
/// whose prompt the card copies (cardPromptThing: the main entry for the
/// Docker group). It gets "Open in Claude" when `claude`, Claude Desktop as
/// the popover found it, is not nil, `prompt` has a link place (a repo, a
/// Homebrew tool, a runtime, an extension, an image or a Docker entry,
/// claudeLinkPlace) and a link can open its folder (claudeLinkFolder: the
/// repo, or the agent folder under `home`; rulings R750, R760 and R787).
/// The link is decided on `prompt` and not on `thing`, because the press
/// opens the prompt of `prompt` (claudeCardPress in CardButtons), so the
/// button and the press always agree; that is how the Docker group card
/// gets the link of its main entry. The open button stays on `thing`. The
/// check reads only the path; the press makes the agent folder. With no
/// Claude Desktop, or a folder that a link may not open, the card keeps
/// "Copy prompt". A Docker group with no main entry and an app whose bundle
/// is gone have neither: they have no prompt (cardCopiesPrompt). `exists` is
/// the file check of openTarget. `home` is the home folder of the person, a
/// parameter so that a test never reads the real one.
func cardEndButton(
    for thing: Thing, prompt: Thing, exists: (String) -> Bool, claude: EditorApp? = nil,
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
    if let claude, let place = claudeLinkPlace(prompt), claudeLinkFolder(for: prompt, home: home) != nil {
        return .openInClaude(claude, place)
    }
    return .copyPrompt
}

/// cardLabel gives the small label over the title of the card (spec 3.4):
/// "Do this first" only for the first thing of the Urgent tab, because only
/// that one is the most urgent thing of all; else the tab's name. The card of
/// the Docker group says "Docker images" in place of the tab's name, after
/// "Do this first" when it is the first Urgent thing (R697), because its
/// title names one entry of the group.
func cardLabel(tab: UrgencyTab, index: Int, isGroup: Bool = false) -> String {
    let first = tab == .urgent && index == 0
    guard isGroup else { return first ? "Do this first" : tab.title }
    return first ? "Do this first · Docker images" : "Docker images"
}

/// isDockerCard says whether a card shows the Docker group: the group, or an
/// entry of it that a check from the group card holds (R674). No other card
/// shows an entry.
func isDockerCard(_ thing: Thing) -> Bool {
    thing.kind == dockerGroupKind || thing.kind == "docker_entry"
}

/// thenLinkWords gives the words of the link under "Then" (ruling R543).
/// With no thing after the rows the link still shows, as "See the whole
/// list ›", because the whole list is also where the ignored things are.
func thenLinkWords(moreAfter: Int) -> String {
    moreAfter == 0 ? "See the whole list ›" : "\(moreAfter) more after these ›"
}
