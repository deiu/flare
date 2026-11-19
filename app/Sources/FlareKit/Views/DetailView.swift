import SwiftUI

// The detail view of one thing (app stages design, section 4, stage 1; board
// D, "Detail: Chrome"; stage 1 polish plan, Task 3). It shows only what the
// engine gives: the reason with its plain sentence, the effort, the action
// with its steps and command, for a repo the commands of its other actions,
// and then what the update fixes, flaw by flaw; a repo with a fix plan shows the
// plan in place of its actions. Vulnerability IDs show only in the flaw
// rows. The open button of an app opens the app, the App Store (R737) or
// System Settings, which is not a fix command (owner, stage 1 polish, point
// 3). A repo has its own
// buttons in that place: an editor with Dependabot in its menu, and the agent
// prompt (repo fix plan design, section 4.0; R698). Every command has "Copy", the commands of an
// action and of a plan alike (owner decision, 2026-11-10; before it only the
// commands of a plan had it). Every thing with no plan, a repo from an older
// engine too, has "Copy prompt" under its fix, with one generic prompt for
// any agent (ruling R666), except an app, macOS and Safari, whose update the
// person does in the app, in the App Store or in Software Update (rulings
// R736 and R737). Stage 1 has no
// "Not relevant…" button.

/// DetailView shows one thing. It takes the sentences as a function and not
/// the presenter, so a test can draw it from a small output alone.
public struct DetailView: View {
    let thing: Thing
    let sentence: (String) -> String?
    let back: () -> Void
    let showFlaws: () -> Void
    let exists: (String) -> Bool
    /// Opens the folded notes and override snippets of the open plan steps
    /// at first; only the render tests set it.
    let foldsOpen: Bool
    /// The open step of each plan folder at first, or nil for the first step
    /// of each (R698); only the render tests set it.
    let planSteps: PlanStepFolds?
    let chooser: EditorChooser?
    /// The agent access that the editor button of a repo follows (ruling
    /// R732); nil counts as off, so the button opens the folder.
    let agentAccess: AgentAccessState?
    /// The height that the whole view may take before its lower part
    /// scrolls. The popover gives its own cap; a test that measures the
    /// length of the content gives a very large one.
    let heightCap: CGFloat
    /// Starts a check of the thing; nil hides the button.
    let checkAgain: (() -> Void)?
    /// What the check of this thing says; nil before a press.
    let check: CheckState?

    /// Which folder of the plan is open. The detail view keeps it, and not
    /// the plan section, because the editor button opens that folder.
    @State private var folding = PlanFolding()
    /// The editor list of the place of a repo. Asking macOS for it takes a
    /// Launch Services lookup, so it is made when the view appears and when
    /// the place changes, never in `body`.
    @State private var editors: [EditorApp] = []
    /// True once the editor list was asked for. Until then a repo has no
    /// editor button for a moment, and its Dependabot page must not show as
    /// a link of its own that then moves into the menu (R698).
    @State private var editorsLoaded = false

    /// Makes the detail view of `thing`. `sentence` gives the plain sentence
    /// of a reason or not checked code (the `texts` of the output); `back`
    /// returns to the list that opened it; `showFlaws` opens the list of all
    /// its flaws; `chooser` makes the editor list of a repo, and with none a
    /// repo has no editor button. `agentAccess` is the agent access that the
    /// editor button follows for Claude Desktop (ruling R732). `checkAgain`
    /// starts a check of the thing and `check` is what that check says
    /// (check again design, section 4).
    public init(
        thing: Thing, sentence: @escaping (String) -> String?, back: @escaping () -> Void,
        showFlaws: @escaping () -> Void = {}, chooser: EditorChooser? = nil, agentAccess: AgentAccessState? = nil,
        checkAgain: (() -> Void)? = nil, check: CheckState? = nil
    ) {
        self.init(
            thing: thing, sentence: sentence, back: back, showFlaws: showFlaws,
            exists: { FileManager.default.fileExists(atPath: $0) }, chooser: chooser, agentAccess: agentAccess,
            checkAgain: checkAgain, check: check)
    }

    // The render tests give the file check, because the apps of their
    // outputs are not on the Mac that runs them, and can open the folds and
    // the steps of a plan, so the picture shows them.
    init(
        thing: Thing, sentence: @escaping (String) -> String?, back: @escaping () -> Void,
        showFlaws: @escaping () -> Void, exists: @escaping (String) -> Bool, foldsOpen: Bool = false,
        planSteps: PlanStepFolds? = nil, chooser: EditorChooser? = nil, agentAccess: AgentAccessState? = nil,
        heightCap: CGFloat = PopoverView.maxScrollHeight, checkAgain: (() -> Void)? = nil, check: CheckState? = nil
    ) {
        self.agentAccess = agentAccess
        self.heightCap = heightCap
        self.checkAgain = checkAgain
        self.check = check
        self.thing = thing
        self.sentence = sentence
        self.back = back
        self.showFlaws = showFlaws
        self.exists = exists
        self.foldsOpen = foldsOpen
        self.planSteps = planSteps
        self.chooser = chooser
    }

    public var body: some View {
        // The top stays in place and only the fix and what the update
        // fixes scroll (owner, 2026-11-10). The scroll area takes
        // the rest of the height cap. Only a top so tall that less than
        // `minScrollHeight` is left makes the view taller than the cap
        // (ruling R532).
        PinnedTop(total: heightCap) {
            pinned
            // The reader adds no layout of its own, so the scroll keeps its
            // ideal height (R662), as in CappedScroll. With no anchor the
            // scroll moves only as far as it must to show a step that opens.
            ScrollViewReader { proxy in
                ScrollView {
                    scrolling(reveal: { proxy.scrollTo($0) })
                }
            }
        }
        .background(Theme.surface)
        .task(id: repoPlace(for: thing, open: folding.openIndex(thing.plan))) {
            await readAccess(for: loadEditors())
        }
        // A new plan starts on its start folder (planStartFolder), as the
        // plan section starts again; an old index could name another folder.
        .onChange(of: thing.plan) { folding = PlanFolding() }
    }

    /// PinnedTop puts the top of the view over the scroll of the rest, and
    /// gives the scroll what the top leaves of `total` (scrollCap), up to
    /// the height of its content. Both heights come from one layout pass.
    /// A stored measure of the top starts at 0, so on the first pass the
    /// view asked for the whole cap and then got shorter, and the popover's
    /// panel could keep the first height (R662).
    private struct PinnedTop: Layout {
        let total: CGFloat

        func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
            guard subviews.count == 2 else { return .zero }
            let ideal = ProposedViewSize(width: proposal.width, height: nil)
            let top = subviews[0].sizeThatFits(ideal)
            // A ScrollView asked for its ideal height answers with the
            // height of its content.
            let scroll = subviews[1].sizeThatFits(ideal)
            let cap = DetailView.scrollCap(total: total, pinned: top.height)
            return CGSize(width: max(top.width, scroll.width), height: top.height + min(max(scroll.height, 1), cap))
        }

        func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
            guard subviews.count == 2 else { return }
            let top = subviews[0].sizeThatFits(ProposedViewSize(width: bounds.width, height: nil)).height
            subviews[0].place(at: bounds.origin, proposal: ProposedViewSize(width: bounds.width, height: top))
            subviews[1].place(
                at: CGPoint(x: bounds.minX, y: bounds.minY + top),
                proposal: ProposedViewSize(width: bounds.width, height: max(bounds.height - top, 0)))
        }
    }

    /// The least height of the scroll area, so a pinned top that grows
    /// (a long title, a long reason) never leaves a strip with no room.
    nonisolated static let minScrollHeight: CGFloat = 120

    /// scrollCap is the height of the scroll area: what is left of `total`
    /// under the pinned top, and never less than `minScrollHeight`.
    nonisolated static func scrollCap(total: CGFloat, pinned: CGFloat) -> CGFloat {
        max(total - pinned, minScrollHeight)
    }

    /// The part that stays: the header, the open button and the link, the
    /// repo buttons, and why the thing is on the list, with the rule that
    /// closes it.
    private var pinned: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            // The open button sits right under the title, so the person can
            // act at once (owner, stage 1 polish), before reading why.
            let target = openTarget(for: thing, exists: exists)
            let notes = releaseNotesLink(for: thing)
            if target != nil || notes != nil || checkAgain != nil {
                HStack(spacing: 12) {
                    if let target {
                        OpenButton(target: target)
                    }
                    Spacer(minLength: 0)
                    if let notes {
                        WebLinkLabel(words: "Release notes", url: notes)
                            .frame(minHeight: 28)
                    }
                    // At the right end of the row, so it is in reach of the
                    // fix that the person has just done (builder).
                    if let checkAgain {
                        CheckAgainButton(checking: check?.isChecking == true, action: checkAgain)
                    }
                }
                .padding(.horizontal, 16)
                .padding(.bottom, check == nil ? 14 : 10)
            }
            // The result is under the row and before the repo buttons, so it
            // is the first thing that the person reads after a press (builder).
            if let check {
                CheckResultView(state: check, thing: thing)
                    .padding(.horizontal, 16)
                    .padding(.bottom, 14)
            }
            if let actions = repoActions(for: thing, editors: editors, open: folding.openIndex(thing.plan)),
                actions.hasButtons
            {
                // The tooltip of the editor button says whether a prompt
                // comes with the open, so the buttons draw again when the
                // access changes.
                AccessFollowing(access: agentAccess) { on in
                    RepoButtons(
                        actions: actions, prompt: prompt,
                        opens: { editorOpen(for: thing, folder: actions.folder, editor: $0, agentAccess: on) },
                        pick: pick, editorsLoaded: editorsLoaded)
                }
                .padding(.horizontal, 16)
                .padding(.bottom, 14)
            }
            Rule()
            why
            Rule()
        }
    }

    /// The part that scrolls: the fix with its closing line, then what the
    /// update fixes. The fix comes first, because it is what the person
    /// opened the view to do (owner, 2026-11-12).
    private func scrolling(reveal: @escaping (String) -> Void) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if Self.showsPlan(thing) {
                // A new scan can change the plan while the view is open; the
                // id gives the section new state then, and the folding starts
                // again (onChange above), so an open folder, step or fold
                // never points at another folder or step.
                PlanSection(
                    thing: thing, folding: $folding, editor: editors.first, foldsOpen: foldsOpen,
                    steps: planSteps, reveal: reveal)
                    .id(thing.plan)
            } else {
                howToFix
                if thing.kind == "repo", !otherActions.isEmpty {
                    otherFixes
                }
                // The button sits under the fix that it copies, and above the
                // line that says Flare runs nothing (ruling R666).
                if copiesFixPrompt(thing) {
                    FixPromptButton { fixPrompt(for: thing) }
                        .padding(.horizontal, 16)
                        .padding(.bottom, 12)
                }
            }
            // The line closes the fix, right under every command that it is
            // about (board D puts it under the command block).
            Text("Flare never runs a command.")
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .padding(.horizontal, 16)
                .padding(.bottom, 14)
            if thing.flaws > 0 {
                Rule()
                FlawsSection(thing: thing, showAll: showFlaws)
            }
        }
    }

    /// loadEditors asks for the editor list of the place of a repo. Any other
    /// thing, or a view with no chooser, has none. It gives the list too,
    /// because a @State that was just set can still read as the old value.
    @discardableResult
    private func loadEditors() -> [EditorApp] {
        guard let chooser, let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            editors = []
            editorsLoaded = true
            return []
        }
        let list = chooser.editors(folder: place.folder, repo: thing.location)
        editors = list
        editorsLoaded = true
        return list
    }

    /// readAccess reads the agent access again when the view of a repo shows
    /// or its place changes, so a change made in a terminal reaches the
    /// editor button (ruling R732). It reads only when Claude Desktop is in
    /// `list`, the editor list of the place, because only that editor uses
    /// the access, and each read runs the engine.
    private func readAccess(for list: [EditorApp]) async {
        guard let agentAccess, list.contains(where: { $0.id == SystemClaudeDesktop.bundleID }) else {
            return
        }
        await agentAccess.refresh()
    }

    /// prompt makes the text of "Copy prompt" from the plan of the repo.
    private func prompt() -> String? {
        Copied.agentPrompt(thingID: thing.id, repoName: thing.name, plan: thing.plan)
    }

    /// pick keeps the editor that the person chose in the menu for this repo,
    /// opens the place with it, as the main part of the button would (with
    /// the prompt of R732 for Claude Desktop), and makes the list again, so
    /// the chosen editor leads. The repo path is the key, because the thing
    /// ID of a repo holds the same path.
    private func pick(_ app: EditorApp) {
        guard let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            return
        }
        chooser?.remember(app, repo: thing.location)
        let open = editorOpen(for: thing, folder: place.folder, editor: app, agentAccess: agentAccess?.on ?? false)
        Task { await Opener.perform(open, with: app, on: WorkspacePlaces()) }
        loadEditors()
    }

    private var header: some View {
        HStack(spacing: 4) {
            BackButton(action: back)
            ThingTile(thing: thing, size: 36)
                .padding(.trailing, 6)
            VStack(alignment: .leading, spacing: 2) {
                RowTitleText(thing: thing, style: .title, lighter: .title)
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                if let about = thing.about {
                    Text(about)
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.soft)
                        // Two lines: the top stays in place, so a long
                        // description would take the room of the scroll.
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let subtitle = detailSubtitle(thing) {
                    Text(subtitle)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                        .lineLimit(2)
                        .truncationMode(.middle)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.leading, 4)
        .padding(.trailing, 12)
        .padding(.top, 8)
        .padding(.bottom, 10)
    }

    /// The reason and the effort: why this thing is on the list. The flaw
    /// counts are in FlawsSection; the main view shows them only as the
    /// chips of the card (R749, which changes board D), never in a row.
    private var why: some View {
        VStack(alignment: .leading, spacing: 10) {
            reasonLine
            if let code = thing.notChecked {
                notCheckedLine(code)
            }
            IconLine(symbol: "clock", color: Theme.quiet) {
                Text(thing.effort.label)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.muted)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
    }

    /// The reason line: the label, then the detail when the engine gives
    /// one (why a reachable thing is reachable), then the plain sentence of
    /// the reason code (plan task 6).
    private var reasonLine: some View {
        let colors = Self.reasonColors(thing)
        let color = colors.label
        return IconLine(symbol: Self.reasonSymbol(thing.reason.code), color: colors.glyph) {
            VStack(alignment: .leading, spacing: 3) {
                if let detail = thing.detail, !detail.isEmpty {
                    Text("\(Text("\(thing.reason.label):").font(Theme.text(.smallMedium)).foregroundStyle(color)) \(Text(detail).foregroundStyle(Theme.soft))")
                        .font(Theme.text(.small))
                } else {
                    Text(thing.reason.label)
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(color)
                }
                if let text = sentence(thing.reason.code) {
                    Text(text)
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.muted)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// reasonColors gives the glyph and the words of the reason line. The
    /// doubt color is only for the glyph of a doubt row; the words keep the
    /// color of their code, because text uses only the text colors (R690).
    static func reasonColors(_ thing: Thing) -> (glyph: Color, label: Color) {
        let label = ReasonColor.of(thing.reason.code)
        return (thing.notSure ? Theme.notSure : label, label)
    }

    /// A thing whose place Flare did not check in this scan says so with the
    /// sentence of its code, because its list may be missing items.
    private func notCheckedLine(_ code: String) -> some View {
        IconLine(symbol: "eye.slash", color: Theme.notSure) {
            VStack(alignment: .leading, spacing: 3) {
                Text("Not checked in the last scan")
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(Theme.soft)
                if let text = sentence(code) {
                    Text(text)
                        .font(Theme.text(.small))
                        .foregroundStyle(Theme.muted)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var howToFix: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("How to fix")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ActionBlock(action: thing.action, commands: dockerCommands(of: thing))
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 12)
    }

    /// A repo lists the commands of its other actions (app stages design,
    /// stage 1), for example one command per dependency next to "Update the
    /// dependencies of web".
    private var otherFixes: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Other fixes")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ForEach(Array(otherActions.enumerated()), id: \.offset) { _, action in
                ActionBlock(action: action)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 12)
    }

    private var otherActions: [Action] {
        Self.otherActions(of: thing)
    }

    /// otherActions gives the actions of the thing other than its main one.
    /// The engine lists the main action in `actions` too. The generic prompt
    /// asks it as well, so the prompt holds the actions that the view shows.
    nonisolated static func otherActions(of thing: Thing) -> [Action] {
        thing.actions.filter {
            !($0.type == thing.action.type && $0.title == thing.action.title && $0.command == thing.action.command)
        }
    }

    /// showsPlan says whether the detail view shows the fix plan in place of
    /// the action block (repo fix plan design, section 4.0): only for a repo
    /// with a plan. A repo from an older engine has no plan and keeps its
    /// action blocks (with the generic prompt under them, R666); a plan on
    /// any other kind is not a repo plan, so it is
    /// not shown. The card of the main view asks it too (cardDetails,
    /// cardCopiesPrompt and cardPrompt), so the
    /// card and the detail view never disagree on what a plan is; it reads
    /// only the thing, so it needs no actor.
    nonisolated static func showsPlan(_ thing: Thing) -> Bool {
        thing.kind == "repo" && !thing.plan.isEmpty
    }

    /// reasonSymbol gives the small glyph in front of the reason line. An
    /// unknown code gets the plain info glyph.
    static func reasonSymbol(_ code: String) -> String {
        switch code {
        case "exploited": "bolt"
        case "malicious": "xmark.octagon"
        case "reachable": "globe"
        case "critical", "critical_dev": "exclamationmark.triangle"
        case "may_be_behind": "questionmark.circle"
        case "out_of_support": "calendar"
        default: "info.circle"
        }
    }
}

/// ActionBlock is one action: its title, its numbered steps and its command
/// in a code block with a Copy button (CodeBlock), when the engine gives them.
struct ActionBlock: View {
    let action: Action
    /// The commands of a Docker entry, each with its folder. With them the
    /// block shows these in place of the single command of the action
    /// (ruling R562); every other action has none.
    var commands: [DockerCommandLine] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(action.title)
                .font(Theme.text(.bodyMedium))
                .foregroundStyle(Theme.text)
                .fixedSize(horizontal: false, vertical: true)
            // A Docker entry gives its commands first and its steps after
            // them (ruling R562); every other action keeps its order.
            if commands.isEmpty {
                numberedSteps
                if !action.command.isEmpty {
                    CodeBlock(
                        text: action.command, copyText: Self.copyText(action), moreWords: "Show the full command")
                }
            } else {
                ForEach(Array(commands.enumerated()), id: \.offset) { _, line in
                    DockerCommandBlock(line: line)
                }
                numberedSteps
            }
        }
    }

    private var numberedSteps: some View {
        ForEach(Array(action.steps.enumerated()), id: \.offset) { index, step in
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text("\(index + 1)")
                    .font(Theme.text(.captionSemibold))
                    .foregroundStyle(Theme.soft)
                    .frame(width: 20, height: 20)
                    .background(Circle().fill(Theme.softFill))
                    .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
                Text(step)
                    .font(Theme.text(.body))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// copyText is what Copy gives for the command of `action`: the command
    /// as the engine gives it, or nil when it holds a control character,
    /// which a terminal takes as a key when it is pasted (rulings R247 and
    /// R291). The command still shows, with no Copy button.
    nonisolated static func copyText(_ action: Action) -> String? {
        guard !action.command.isEmpty, !Copied.holdsControl(action.command) else {
            return nil
        }
        return action.command
    }
}

/// IconLine is a line of the detail view with a small glyph in a 36 point
/// column, so the text of every line starts at one edge (board D).
struct IconLine<Content: View>: View {
    let symbol: String
    let color: Color
    @ViewBuilder let content: () -> Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: symbol)
                .font(.system(size: 12))
                .foregroundStyle(color)
                .frame(width: 36)
            content()
            Spacer(minLength: 0)
        }
    }
}

/// OpenButton is the main button under the title of the detail view: it
/// opens the app, the App Store for an app that came from it (R737), or
/// System Settings at Software Update, so the person can act at once (owner,
/// stage 1 polish). It is as wide as its words and 28
/// points high (R691). It runs no command.
struct OpenButton: View {
    let target: OpenTarget

    var body: some View {
        Button { target.open() } label: {
            HStack(spacing: 6) {
                Image(systemName: target == .softwareUpdate ? "gear" : "arrow.up.forward.app")
                    .font(.system(size: 11, weight: .semibold))
                Text(target.label)
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
        }
        .buttonStyle(FlareButtonStyle(.main))
    }
}

/// BackButton returns to the view before; a 44 point target, as on board D.
struct BackButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "chevron.left")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(Theme.muted)
                .frame(width: 44, height: 44)
                // The fill is 28 points, as the gear's, inside the target
                // of 44 points.
                .hoverFill(radius: 7, inset: 8)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help("Back")
        .accessibilityLabel("Back")
    }
}

/// FixPromptButton is "Copy prompt" under the fix of a thing with no repo
/// fix plan (ruling R666). It copies the generic prompt and shows "Copied"
/// in its button, as the button of a repo does (RepoButtons).
struct FixPromptButton: View {
    /// Makes the prompt. It is called only on a press, as for a repo, so the
    /// view does not build text that nobody copies each time it draws.
    let prompt: () -> String?

    private var copied = CopiedFlag(for: .seconds(2))

    init(prompt: @escaping () -> String?) {
        self.prompt = prompt
    }

    var body: some View {
        SoftButton(symbol: "sparkles", words: "Copy prompt", isOn: copied.isOn) {
            if let text = prompt() {
                Opener.copy(text)
                copied.show()
            }
        }
        .help("Copy a prompt for your agent")
    }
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
    thing.kind != dockerGroupKind && !updatesInAnApp.contains(thing.kind) && !DetailView.showsPlan(thing)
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
            title: thing.action.title, steps: thing.action.steps, runs: [ActionBlock.copyText(thing.action)].compactMap { $0 })
    } else {
        main = FixPromptAction(
            title: thing.action.title, steps: thing.action.steps, runs: docker.compactMap(\.copy), runsFirst: true)
    }
    guard thing.kind == "repo" else {
        return [main]
    }
    return [main] + DetailView.otherActions(of: thing).map {
        FixPromptAction(title: $0.title, steps: $0.steps, runs: [ActionBlock.copyText($0)].compactMap { $0 })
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

/// detailSubtitle gives the line under the title of the detail view, or nil
/// for none: the name and the place of the thing. A repo gives its path
/// only: its title is already its name (rowTitle), and the view must not say
/// the name twice (ruling R172). A repo with no path gives nil, because an
/// empty line would only add height.
func detailSubtitle(_ thing: Thing) -> String? {
    if thing.kind == "repo" {
        return thing.location.isEmpty ? nil : thing.location
    }
    return thing.location.isEmpty ? thing.name : "\(thing.name) · \(thing.location)"
}
