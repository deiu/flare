import Foundation

// The fix steps on the card of the main view (popover redesign, spec 3.4;
// ruling R544), and the words of the card label and of the link under
// "Then" (spec 3.4 and 3.5, ruling R543). They hold no view code, so a test
// reads them without drawing.

/// CardLine is one line of the steps on the card.
enum CardLine: Equatable {
    /// A step, with its number on the card.
    case step(number: Int, text: String)
    /// A command in a code block. `copy` is what Copy gives, or nil when the
    /// line is not safe to paste, and the block then has no Copy (ruling
    /// R291).
    case command(text: String, copy: String?)
    /// The quiet "…" line that says the detail view has more.
    case more
    /// The summary line of the Docker group (ruling R571), before the lines
    /// of its main entry.
    case summary(String)
    /// The folder that the next command of a Docker entry runs in. Its Copy
    /// gives the cd line, so the folder shows as a line of its own and the
    /// block keeps the command whole.
    case folder(String)
}

/// The most step lines that the card shows (ruling R544). More would push
/// "Then" under the fold of a 13 inch screen, and the whole plan is one
/// click away in the detail view.
let cardLineLimit = 4

/// cardLines gives the step lines of the card of `thing` (ruling R544). A
/// repo with a plan shows its plan, as the detail view does
/// (`DetailView.showsPlan`): folder by folder, each step title and then the
/// commands of that step, each copied as the cd line of its folder
/// (`planCopyLines`), because a command of a monorepo folder must run in
/// that folder. Any other thing shows its action steps and then its command,
/// copied as the detail view copies it (`ActionBlock.copyText`). The step
/// numbers go on across the folders, so the card never shows "1." twice. A
/// list longer than the limit is cut there and ends with `.more`.
///
/// The main view never shows a vulnerability ID (spec 2), and the engine's
/// advisory step names the advisory by its ID or its link
/// (`advisoryStep` in internal/finding/actions.go). So a `check_advisory`
/// action shows no step at all, and any other step that names a flaw of the
/// thing or holds a link is left out (R544, which the build narrows so).
/// "Details" (tooltip "View finding") opens the detail view, which keeps
/// those steps. A command is never left out: it is what the person copies,
/// and the engine gives no command that names a flaw.
func cardLines(_ thing: Thing, group: ShownDockerGroup? = nil) -> [CardLine] {
    // The group card shows the summary of the entries that show and then
    // the lines of its main entry (ruling R571), cut as any card.
    if let group {
        let summary = dockerSummaryLine(group.sections.summary, dockerOff: group.sections.dockerOff)
        return (summary.isEmpty ? [] : [.summary(summary)]) + cardLines(group.main)
    }
    var lines: [CardLine] = []
    var number = 0
    let steps = visibleSteps(thing)
    func step(_ text: String) {
        number += 1
        lines.append(.step(number: number, text: text))
    }
    // A Docker entry gives its commands first and its steps after them
    // (ruling R562): the pull comes before the step that starts the
    // container again. Every other thing keeps the order of the redesign.
    let docker = dockerCommands(of: thing)
    func dockerLines() {
        for command in docker {
            if !command.folder.isEmpty {
                lines.append(.folder(command.folder))
            }
            lines.append(.command(text: command.command, copy: command.copy))
        }
    }
    if DetailView.showsPlan(thing) {
        for folder in thing.plan {
            for (planStep, copies) in zip(folder.steps, planCopyLines(folder)) {
                if showsSteps(thing) && isVisibleStep(planStep.title, thing) { step(planStep.title) }
                for (command, copy) in zip(planStep.commands, copies) {
                    lines.append(.command(text: command, copy: copy))
                }
            }
        }
    } else if !docker.isEmpty {
        dockerLines()
        steps.forEach(step)
    } else {
        steps.forEach(step)
        if !thing.action.command.isEmpty {
            lines.append(.command(text: thing.action.command, copy: ActionBlock.copyText(thing.action)))
        }
    }
    guard lines.count > cardLineLimit else { return lines }
    var kept = Array(lines.prefix(cardLineLimit))
    // A folder line stays with its command: with the command cut off, the
    // folder would name nothing.
    if case .folder = kept.last { kept.removeLast() }
    return kept + [.more]
}

private func showsSteps(_ thing: Thing) -> Bool { thing.action.type != "check_advisory" }

/// isVisibleStep says whether a step may show in a view that is not the
/// detail view: the main view never shows a vulnerability ID (spec 2), so a
/// step that names a flaw of the thing or holds a link is left out (R544).
private func isVisibleStep(_ text: String, _ thing: Thing) -> Bool {
    !text.contains("://") && !thing.flawList.map(\.id).filter { !$0.isEmpty }.contains(where: text.contains)
}

/// visibleSteps gives the action steps of a thing that the card and the
/// group view show: none for a `check_advisory` action, whose step names the
/// advisory, and none that name a flaw or hold a link (ruling R544).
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
/// the Docker group says the words and the commands of the group's main
/// entry (R571), so it copies the prompt of that entry, which the entry's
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
    DetailView.showsPlan(thing)
        ? Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name) : copiesFixPrompt(thing)
}

/// cardPrompt gives the text of "Copy prompt" on the card of `thing`, or nil
/// when the card has no such button (cardCopiesPrompt).
func cardPrompt(for thing: Thing) -> String? {
    DetailView.showsPlan(thing)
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
/// card (rulings R736 and R737).
enum CardEndButton: Equatable {
    /// Opens the app, the App Store or Software Update, where the person
    /// does the update.
    case open(CardOpenWords, OpenTarget)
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
        case .copyPrompt: "Copy a prompt for your agent"
        case .none: nil
        }
    }

    /// The VoiceOver label of the button. The open button says the label of
    /// its target ("Open <name>", "Switch to <name>", "Open <name> in the
    /// App Store", "Open Software Update"), because its short words do not say what opens; "Copy
    /// prompt" speaks its own words (CopyLabel), so it gives nil.
    var spokenLabel: String? {
        if case .open(_, let target) = self { target.label } else { nil }
    }
}

/// cardEndButton gives the button at the right end of the card of `thing`
/// (ruling R736, owner, 2026-11-18). The update of an app, of macOS and of
/// Safari is done in the app, in the App Store (R737) or in Software Update,
/// so a prompt for an agent does not help there, and the card opens the
/// place of the update instead, as the detail view's open button does
/// (openTarget). Every other thing
/// keeps "Copy prompt" of `prompt`, the thing whose prompt the card copies
/// (cardPromptThing). An app whose bundle is gone has neither: copiesFixPrompt
/// gives no prompt for its kind. `exists` is the file check of openTarget.
func cardEndButton(for thing: Thing, prompt: Thing, exists: (String) -> Bool) -> CardEndButton {
    if let target = openTarget(for: thing, exists: exists) {
        let words: CardOpenWords
        switch target {
        case .softwareUpdate: words = .openSettings
        case .app: words = waitsForRelaunch(thing) ? .switchToApp : .openApp
        case .appStore: words = .openAppStore
        }
        return .open(words, target)
    }
    return cardCopiesPrompt(prompt) ? .copyPrompt : .none
}

/// cardLabel gives the small label over the title of the card (spec 3.4):
/// "Do this first" only for the first thing of the Urgent tab, because only
/// that one is the most urgent thing of all; else the tab's name.
func cardLabel(tab: UrgencyTab, index: Int) -> String {
    tab == .urgent && index == 0 ? "Do this first" : tab.title
}

/// thenLinkWords gives the words of the link under "Then" (ruling R543).
/// With no thing after the rows the link still shows, as "See the whole
/// list ›", because the whole list is also where the ignored things are.
func thenLinkWords(moreAfter: Int) -> String {
    moreAfter == 0 ? "See the whole list ›" : "\(moreAfter) more after these ›"
}
