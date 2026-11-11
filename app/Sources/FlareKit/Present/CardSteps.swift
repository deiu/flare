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
/// thing or holds a link is left out (R544, which the build narrows so). "View finding" opens the detail view, which
/// keeps those steps. A command is never left out: it is what the person
/// copies, and the engine gives no command that names a flaw.
func cardLines(_ thing: Thing, group: ShownDockerGroup? = nil) -> [CardLine] {
    // The group card shows the summary of the entries that show and then
    // the lines of its main entry (ruling R571), cut as any card.
    if let group {
        let summary = dockerSummaryLine(group.sections.summary)
        return (summary.isEmpty ? [] : [.summary(summary)]) + cardLines(group.main)
    }
    var lines: [CardLine] = []
    var number = 0
    let showsSteps = thing.action.type != "check_advisory"
    let flawIDs = thing.flawList.map(\.id).filter { !$0.isEmpty }
    func step(_ text: String) {
        guard showsSteps, !text.contains("://"), !flawIDs.contains(where: text.contains) else { return }
        number += 1
        lines.append(.step(number: number, text: text))
    }
    if DetailView.showsPlan(thing) {
        for folder in thing.plan {
            for (planStep, copies) in zip(folder.steps, planCopyLines(folder)) {
                step(planStep.title)
                for (command, copy) in zip(planStep.commands, copies) {
                    lines.append(.command(text: command, copy: copy))
                }
            }
        }
    } else {
        thing.action.steps.forEach(step)
        // A Docker entry has its own commands, each with the folder to run
        // it in, in place of the one command of its action (ruling R562).
        let docker = dockerCommands(of: thing)
        if !docker.isEmpty {
            for command in docker {
                if !command.folder.isEmpty {
                    lines.append(.folder(command.folder))
                }
                lines.append(.command(text: command.command, copy: command.copy))
            }
        } else if !thing.action.command.isEmpty {
            lines.append(.command(text: thing.action.command, copy: ActionBlock.copyText(thing.action)))
        }
    }
    guard lines.count > cardLineLimit else { return lines }
    return Array(lines.prefix(cardLineLimit)) + [.more]
}

/// showsIgnore says whether the card of a thing has an Ignore button. The
/// Docker group has none (ruling R571): an Ignore of the group would hide
/// every entry at once, and the engine refuses it. Ignore acts on one entry,
/// in the group view.
func showsIgnore(_ thing: Thing) -> Bool {
    thing.kind != dockerGroupKind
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
