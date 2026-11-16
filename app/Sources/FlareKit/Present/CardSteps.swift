import Foundation

// The fix steps on the card of the main view (popover redesign, spec 3.4;
// ruling R544; for the Docker group, R697), and the words of the card label
// and of the link under "Then" (spec 3.4 and 3.5, ruling R543). They hold no
// view code, so a test reads them without drawing.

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
    /// The folder that the next command of a Docker entry runs in. Its Copy
    /// gives the cd line, so the folder shows as a line of its own and the
    /// block keeps the command whole.
    case folder(String)
    /// The one line of the Docker group card that counts the commands and
    /// the steps that only Details shows (R697; words: cardMoreWords).
    case moreInDetails(commands: Int, steps: Int)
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
/// list longer than the limit is cut there and ends with `.more`. The Docker
/// group, and an entry of it that a check holds on the card, follow
/// dockerCardLines.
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
    if let group {
        return dockerCardLines(group.main)
    }
    // An entry is on the card only when a check from the group card holds
    // it (R674), and it keeps the lines of the group card, so the card does
    // not grow by the check.
    if thing.kind == "docker_entry" {
        return dockerCardLines(thing)
    }
    var lines: [CardLine] = []
    var number = 0
    let steps = visibleSteps(thing)
    func step(_ text: String) {
        number += 1
        lines.append(.step(number: number, text: text))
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
    } else {
        steps.forEach(step)
        if !thing.action.command.isEmpty {
            lines.append(.command(text: thing.action.command, copy: ActionBlock.copyText(thing.action)))
        }
    }
    guard lines.count > cardLineLimit else { return lines }
    return Array(lines.prefix(cardLineLimit)) + [.more]
}

/// dockerCardLines gives the lines of the Docker group card for its main
/// entry (R697, which follows the step cap of R544): the first command, with
/// its folder line before it when it has a folder (R562), then one line that
/// counts the commands and the steps that Details holds. The group view and
/// the detail view give the commands first and the steps after them (R562),
/// so the first command comes first here too. An entry with no command (a
/// tag to move, a copy to wait for (R689), a Compose base file (R707)) shows
/// its first step in its place, so the card never shows no fix; an entry of
/// an engine older than the commands of an entry shows the command of its
/// action. The line counts every step of the action, also those that the
/// card may not show (a step that names a flaw), because Details shows
/// them all.
private func dockerCardLines(_ entry: Thing) -> [CardLine] {
    let commands = dockerCommands(of: entry)
    let steps = entry.action.steps
    var lines: [CardLine] = []
    var commandsShown = 0
    var stepsShown = 0
    if let first = commands.first {
        if !first.folder.isEmpty {
            lines.append(.folder(first.folder))
        }
        lines.append(.command(text: first.command, copy: first.copy))
        commandsShown = 1
    } else if !entry.action.command.isEmpty {
        lines.append(.command(text: entry.action.command, copy: ActionBlock.copyText(entry.action)))
        commandsShown = 1
    } else if let step = visibleSteps(entry).first {
        lines.append(.step(number: 1, text: step))
        stepsShown = 1
    }
    let moreCommands = max(commands.count - commandsShown, 0)
    let moreSteps = steps.count - stepsShown
    if moreCommands > 0 || moreSteps > 0 {
        lines.append(.moreInDetails(commands: moreCommands, steps: moreSteps))
    }
    return lines
}

/// cardMoreWords gives the words of `.moreInDetails` (R697; the singulars
/// are a builder choice): "Then 1 more command and 2 steps, in Details.", with
/// a part of 0 left out.
func cardMoreWords(commands: Int, steps: Int) -> String {
    var parts: [String] = []
    if commands > 0 {
        parts.append("\(commands) more command\(commands == 1 ? "" : "s")")
    }
    if steps > 0 {
        parts.append(commands > 0 ? "\(steps) step\(steps == 1 ? "" : "s")" : "\(steps) more step\(steps == 1 ? "" : "s")")
    }
    return "Then \(parts.joined(separator: " and ")), in Details."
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

/// cardCopiesPrompt says whether the card of `thing` has "Copy prompt"
/// (owner, 2026-11-12). The card gives the prompt that the detail view of
/// the thing gives: the repo plan prompt for a repo with a fix plan, else the
/// generic prompt (ruling R666). The Docker group has neither, because its
/// entries are its updates. It is true exactly when cardPrompt is not nil.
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

/// cardLabel gives the small label over the title of the card (spec 3.4):
/// "Do this first" only for the first thing of the Urgent tab, because only
/// that one is the most urgent thing of all; else the tab's name. The card of
/// the Docker group says "Docker images" in place of the tab's name, after
/// "Do this first" when it is the first Urgent thing (R697), because its
/// title names one entry of the group. Task 12 adds the step position.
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