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
    /// the steps that the card left out (R697; words: cardMoreWords). It
    /// counts what the open entry of the group view shows, so never a step
    /// that the main view leaves out (R544).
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
/// thing or holds a link is left out (R544, which the build narrows so); a
/// Docker entry gives one plain step in its place (dockerAdvisoryStep).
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
/// entry (R697, which follows the step cap of R544). With a command: the
/// first command, with its folder line before it when it has a folder
/// (R562), because the group view and the detail view give the commands
/// first; an entry of an engine older than the commands of an entry shows
/// the command of its action. With no command (a tag to move or a copy to
/// wait for (R689), a Compose base file (R707), an advisory to read): its
/// steps up to the line cap of every card, so the card shows the act and
/// not only why. Then one line that counts the commands and the steps that
/// the card left out, which the open entry of the group view shows; with
/// nothing left there is no line (controller ruling on Task 5).
private func dockerCardLines(_ entry: Thing) -> [CardLine] {
    let commands = dockerCommands(of: entry)
    let steps = dockerEntrySteps(entry)
    if let first = commands.first {
        let folder: [CardLine] = first.folder.isEmpty ? [] : [.folder(first.folder)]
        return folder + [.command(text: first.command, copy: first.copy)]
            + moreLine(commands: commands.count - 1, steps: steps.count)
    }
    if !entry.action.command.isEmpty {
        return [.command(text: entry.action.command, copy: ActionBlock.copyText(entry.action))]
            + moreLine(commands: 0, steps: steps.count)
    }
    let shown = steps.prefix(cardLineLimit)
    return shown.enumerated().map { .step(number: $0.offset + 1, text: $0.element) }
        + moreLine(commands: 0, steps: steps.count - shown.count)
}

/// moreLine gives the line of what the card left out, or none when it left
/// out nothing.
private func moreLine(commands: Int, steps: Int) -> [CardLine] {
    commands > 0 || steps > 0 ? [.moreInDetails(commands: commands, steps: steps)] : []
}

/// The one step of a Docker entry whose fix is to read the advisory
/// (`check_advisory`, R464 and R562), in place of the engine's step, which
/// names the advisory by its ID or its link, which the main view never
/// shows (R544). Controller ruling on Task 5: a card that says nothing but
/// "Then 1 more step" tells the person nothing to do.
let dockerAdvisoryStep = "Read the advisory in Details: it says which version fixes the flaw."

/// dockerEntrySteps gives the steps of a Docker entry that the card and the
/// open entry of the group view show: the visible steps (R544), and for an
/// advisory to read the one plain step dockerAdvisoryStep.
func dockerEntrySteps(_ entry: Thing) -> [String] {
    entry.action.type == "check_advisory" ? [dockerAdvisoryStep] : visibleSteps(entry)
}

/// cardMoreWords gives the words of `.moreInDetails` (R697, mockup 5.2:
/// "Then 1 more command and 1 step, in Details."; the plurals are a builder
/// choice), with a part of 0 left out.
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

/// cardTopLabel gives the label of the card's top line, which says only what
/// the tab does not (R704): "Do this first" for the first thing of the
/// Urgent tab, because only that one is the most urgent thing of all, and
/// "Docker images" for the card of the Docker group (R697), because its title
/// names one entry of the group, after "Do this first" when the group is the
/// first Urgent thing. Any other card has no label: the tab above it already
/// names its tab.
func cardTopLabel(tab: UrgencyTab, index: Int, isGroup: Bool = false) -> String? {
    let first = tab == .urgent && index == 0
    guard isGroup else { return first ? cardFirstWords : nil }
    return first ? "\(cardFirstWords) · Docker images" : "Docker images"
}

/// The label of the most urgent thing of all, which the top line draws in
/// the accent (mockup 1.3).
let cardFirstWords = "Do this first"

/// cardTopLine gives the words of the card's top line: the label, then the
/// step position "N of M", as mockups 1.3 and 5.2 join them. The position
/// follows "Do this first" after " · " and a name after ", ", so the dot
/// never stands between "Docker images" and its count. Nil when the line
/// has no words.
func cardTopLine(label: String?, position: String?) -> String? {
    guard let label else { return position }
    guard let position else { return label }
    return label == cardFirstWords ? "\(label) · \(position)" : "\(label), \(position)"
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
