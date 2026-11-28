import Foundation

// What the detail view shows of the fix of a thing, and what its generic
// "Copy prompt" copies (ruling R666): the plan or the action blocks, the
// other actions, the text of each Copy and the prompt. The card asks the
// same rules (cardDetails, cardCopiesPrompt and cardPrompt), so the card and
// the detail view agree. They read only the thing, so a table test checks
// them without drawing anything.

/// showsPlan says whether the detail view shows the fix plan in place of
/// the action block (repo fix plan design, section 4.0): only for a repo
/// with a plan. A repo from an older engine has no plan and keeps its
/// action blocks (with the generic prompt under them, R666); a plan on
/// any other kind is not a repo plan, so it is
/// not shown. The card of the main view asks it too (cardDetails,
/// cardCopiesPrompt and cardPrompt), so the
/// card and the detail view never disagree on what a plan is; it reads
/// only the thing, so it needs no actor.
func showsPlan(_ thing: Thing) -> Bool {
    thing.kind == "repo" && !thing.plan.isEmpty
}

/// otherActions gives the actions of the thing other than its main one.
/// The engine lists the main action in `actions` too. The generic prompt
/// asks it as well, so the prompt holds the actions that the view shows.
func otherActions(of thing: Thing) -> [Action] {
    thing.actions.filter {
        !($0.type == thing.action.type && $0.title == thing.action.title && $0.command == thing.action.command)
    }
}

/// actionCopyText is what Copy gives for the command of `action`: the command
/// as the engine gives it, or nil when it holds a control character,
/// which a terminal takes as a key when it is pasted (rulings R247 and
/// R291). The command still shows, with no Copy button.
func actionCopyText(_ action: Action) -> String? {
    guard !action.command.isEmpty, !Copied.holdsControl(action.command) else {
        return nil
    }
    return action.command
}

/// copiesFixPrompt says whether the detail view of `thing` shows the generic
/// "Copy prompt" under its fix (ruling R666). A repo with a fix plan has its
/// own prompt under the title, and the Docker group has its own view, so
/// neither gets it. An app, macOS and Safari get none (ruling R736, owner,
/// 2026-11-18): the person does their update in the app or in Software
/// Update, so no step is for an agent, and the open button under the title
/// is the way to act. A thing whose ID or name holds a control character gets
/// none, because the prompt names both (ruling R291); fixPrompt is nil then
/// too, so the button never copies nothing. The card asks this rule too
/// (cardCopiesPrompt), so the card and the detail view agree.
func copiesFixPrompt(_ thing: Thing) -> Bool {
    thing.kind != dockerGroupKind && !updatesInAnApp.contains(thing.kind) && !showsPlan(thing)
        && Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name)
}

/// The kinds whose update is done in an app or in Software Update, with no
/// step for an agent (ruling R736).
private let updatesInAnApp: Set<String> = ["app", "macos", "safari"]

/// fixPromptActions gives the actions that the detail view shows under "How
/// to fix" and "Other fixes", with the text of each Copy button, as
/// ActionBlock draws them. A Docker entry with commands gives the copy line
/// of each one, with its folder (ruling R562), and not the command of its
/// action, which is the first of them. Any other action gives the text of
/// its one Copy button. A command with no Copy button (a control character,
/// R291) gives no line.
func fixPromptActions(of thing: Thing) -> [FixPromptAction] {
    let docker = dockerCommands(of: thing)
    let main: FixPromptAction
    if docker.isEmpty {
        main = FixPromptAction(
            title: thing.action.title, steps: thing.action.steps, runs: [actionCopyText(thing.action)].compactMap { $0 })
    } else {
        main = FixPromptAction(
            title: thing.action.title, steps: thing.action.steps, runs: docker.compactMap(\.copy), runsFirst: true)
    }
    guard thing.kind == "repo" else {
        return [main]
    }
    return [main] + otherActions(of: thing).map {
        FixPromptAction(title: $0.title, steps: $0.steps, runs: [actionCopyText($0)].compactMap { $0 })
    }
}

/// fixPrompt gives the generic prompt of `thing`, or nil when the view shows
/// no button for it (copiesFixPrompt). The count of the flaws is the length
/// of the flaw list, which holds every flaw once, as "Show all N flaws" does.
func fixPrompt(for thing: Thing) -> String? {
    guard copiesFixPrompt(thing) else {
        return nil
    }
    return Copied.fixPrompt(
        thingID: thing.id, name: thing.name, location: thing.location, actions: fixPromptActions(of: thing),
        flawIDs: thing.flawList.map(\.id), flawCount: thing.flawList.count)
}
