import SwiftUI

// The detail view of one thing (app stages design, section 4, stage 1; board
// D, "Detail: Chrome"; stage 1 polish plan, Task 3; redesign, R695). It shows
// only what the engine gives. The top is the card's header: the title, the
// line "reason · effort" of the card, the description of an app, and the
// path only where it tells copies apart. Then the column of small glyphs,
// one row for each statement: the plain sentence of the reason with "Release
// notes" at its end, the evidence of the reason, and "Not checked in the
// last scan" (owner, 2026-11-12, narrowed by R695: the effort row and the
// reason words left it, because the header line has them). Then the open
// button and "Check again" (mockups 3.1 and 3.2 put the statements first).
// Then the action with its steps and command, for a repo the commands of
// its other actions, and what the update fixes, flaw by flaw; a repo with a
// fix plan shows the plan in place of its actions. Vulnerability IDs show
// only in the flaw rows. The open button of an app opens the app or System
// Settings, which is not a fix command (owner, stage 1 polish, point 3). A
// repo has its own button row in that place: the editor button with
// Dependabot in its menu, the "Check again" icon and the agent prompt (repo
// fix plan design, section 4.0; mockup 4.1, R698). Every command has "Copy",
// the commands of an action and of a plan alike (owner decision,
// 2026-11-10; before it only the commands of a plan had it). Every thing
// with no plan, a repo from an older engine too, has "Copy prompt" under its
// fix, with one generic prompt for any agent (ruling R666). Stage 1 has no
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
    /// The height that the whole view may take before its lower part
    /// scrolls. The popover gives its own cap; a test that measures the
    /// length of the content gives a very large one.
    let heightCap: CGFloat
    /// Starts a check of the thing; nil hides the button.
    let checkAgain: (() -> Void)?
    /// What the check of this thing says; nil before a press.
    let check: CheckState?
    /// Ignores the thing; nil hides the icon. Only a Docker entry gets it
    /// (R697): its group card has no Ignore, and every other thing has one
    /// on its card.
    let ignore: (() -> Void)?
    /// Called when the open button opens the app, the settings or the folder
    /// of the thing: the person began its fix, so its card offers "Check
    /// again" in words (FixStarts, R704).
    let opened: () -> Void

    /// Which folder of the plan is open. The detail view keeps it, and not
    /// the plan section, because the editor button opens that folder.
    @State private var folding = PlanFolding()
    /// The editor list of the place of a repo. Asking macOS for it takes a
    /// Launch Services lookup, so it is made when the view appears and when
    /// the place changes, never in `body`.
    @State private var editors: [EditorApp] = []
    /// True once the editor list was asked for. Until then a repo has no
    /// editor button for a moment, and its Dependabot page must not show as
    /// a link of its own that then moves into the menu.
    @State private var editorsLoaded = false

    /// Makes the detail view of `thing`. `sentence` gives the plain sentence
    /// of a reason or not checked code (the `texts` of the output); `back`
    /// returns to the list that opened it; `showFlaws` opens the list of all
    /// its flaws; `chooser` makes the editor list of a repo, and with none a
    /// repo has no editor button. `checkAgain` starts a check of the thing and
    /// `check` is what that check says (check again design, section 4).
    /// `ignore` ignores the thing, for a Docker entry (R697). `opened` is
    /// told when the open button opens the thing.
    public init(
        thing: Thing, sentence: @escaping (String) -> String?, back: @escaping () -> Void,
        showFlaws: @escaping () -> Void = {}, chooser: EditorChooser? = nil,
        checkAgain: (() -> Void)? = nil, check: CheckState? = nil, ignore: (() -> Void)? = nil,
        opened: @escaping () -> Void = {}
    ) {
        self.init(
            thing: thing, sentence: sentence, back: back, showFlaws: showFlaws,
            exists: { FileManager.default.fileExists(atPath: $0) }, chooser: chooser,
            checkAgain: checkAgain, check: check, ignore: ignore, opened: opened)
    }

    // The render tests give the file check, because the apps of their
    // outputs are not on the Mac that runs them, and can open the folds and
    // the steps of a plan, so the picture shows them.
    init(
        thing: Thing, sentence: @escaping (String) -> String?, back: @escaping () -> Void,
        showFlaws: @escaping () -> Void, exists: @escaping (String) -> Bool, foldsOpen: Bool = false,
        planSteps: PlanStepFolds? = nil,
        chooser: EditorChooser? = nil, heightCap: CGFloat = PopoverView.maxScrollHeight,
        checkAgain: (() -> Void)? = nil, check: CheckState? = nil, ignore: (() -> Void)? = nil,
        opened: @escaping () -> Void = {}
    ) {
        self.heightCap = heightCap
        self.checkAgain = checkAgain
        self.check = check
        self.ignore = ignore
        self.opened = opened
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
        .task(id: repoPlace(for: thing, open: folding.open)) { loadEditors() }
        // A new plan starts with its first folder open, as the plan section
        // starts again; an old index could name another folder.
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

    /// The part that stays: the header, why the thing is on the list, the
    /// open button with "Check again" or the button row of a repo, the
    /// result of a check, and the rule that closes it.
    private var pinned: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            why
            // The buttons follow the statements, as in mockups 3.1 and 3.2:
            // the header line already says why and how long, so the person
            // still acts after reading two lines.
            let target = openTarget(for: thing, exists: exists)
            // A repo has "Check again" in its own button row, next to the
            // editor button (mockup 4.1), so this row leaves it out.
            let repo = repoActions(for: thing, editors: editors, open: folding.open)
            let rowCheck = repo == nil ? checkAgain : nil
            if target != nil || rowCheck != nil || ignore != nil {
                HStack(spacing: 8) {
                    if let target {
                        OpenButton(target: target, opened: opened)
                    }
                    if let rowCheck {
                        // The open button gives way first, so "Check again"
                        // never loses its words to a long app name.
                        CheckAgainButton(words: true, checking: check?.isChecking == true, action: rowCheck)
                            .fixedSize()
                            .layoutPriority(1)
                    }
                    // A Docker entry has no open button, so no button here
                    // is lavender: its main action is Copy (mockup 5.2).
                    if let ignore {
                        IconButton(symbol: "eye.slash", help: "Ignore", action: ignore)
                    }
                    Spacer(minLength: 0)
                }
                .padding(.horizontal, 16)
                .padding(.bottom, shownResult == nil ? 14 : 10)
            }
            if let repo, repo.hasButtons || checkAgain != nil {
                RepoButtons(
                    actions: repo, prompt: prompt, pick: pick, checkAgain: checkAgain,
                    checking: check?.isChecking == true, editorsLoaded: editorsLoaded, opened: opened)
                    .padding(.horizontal, 16)
                    .padding(.bottom, shownResult == nil ? 14 : 10)
            }
            // The result is under the row that holds "Check again", so it is
            // the first thing that the person reads after a press (builder).
            // While the check runs the button says so, and nothing shows here.
            if let shownResult {
                CheckResultView(state: shownResult, thing: thing, place: .detail, showFlaws: showFlaws)
                    .padding(.horizontal, 16)
                    .padding(.bottom, 14)
            }
            Rule()
        }
    }

    /// The result of a check that the view shows under its buttons: none
    /// while the check runs, because the button says "Checking…" (R695).
    private var shownResult: CheckState? {
        check?.isChecking == true ? nil : check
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
            }
            // The line closes the fix, right under every command that it is
            // about (board D puts it under the command block). The button
            // sits under the fix that it copies (ruling R666), and the line
            // shares its row (R695); with no button the line stands alone.
            HStack(spacing: 10) {
                if copiesFixPrompt(thing) {
                    FixPromptButton { fixPrompt(for: thing) }
                }
                Text("Flare never runs a command.")
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.quiet)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 0)
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 14)
            if thing.flaws > 0 {
                Rule()
                FlawsSection(thing: thing, showAll: showFlaws)
            }
        }
    }

    /// loadEditors asks for the editor list of the place of a repo. Any other
    /// thing, or a view with no chooser, has none.
    private func loadEditors() {
        guard let chooser, let place = repoPlace(for: thing, open: folding.open) else {
            editors = []
            editorsLoaded = true
            return
        }
        editors = chooser.editors(folder: place.folder, repo: thing.location)
        editorsLoaded = true
    }

    /// prompt makes the text of "Copy prompt" from the plan of the repo.
    private func prompt() -> String? {
        Copied.agentPrompt(thingID: thing.id, repoName: thing.name, plan: thing.plan)
    }

    /// pick keeps the editor that the person chose in the menu for this repo,
    /// opens the place with it, as the main part of the button would, and
    /// makes the list again, so the chosen editor leads. The repo path is the
    /// key, because the thing ID of a repo holds the same path.
    private func pick(_ app: EditorApp) {
        guard let place = repoPlace(for: thing, open: folding.open) else {
            return
        }
        chooser?.remember(app, repo: thing.location)
        _ = Opener.open(place.folder, with: app)
        opened()
        loadEditors()
    }

    /// The header of the card (R695): the icon, whose tooltip has the path,
    /// the title, the line "reason · effort", the description of an app and
    /// the path where it tells copies apart. No severity square: the main
    /// view lost it in the popover redesign, and the header line says why.
    private var header: some View {
        HStack(alignment: .top, spacing: 4) {
            BackButton(action: back)
            ThingIcon(thing: thing, size: 36)
                .help(thing.location)
                .padding(.top, 4)
                .padding(.trailing, 6)
            VStack(alignment: .leading, spacing: 3) {
                RowTitleText(thing: thing, style: .title, lighter: .title)
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                DetailReasonLine(thing: thing)
                if let about = thing.about {
                    Text(about)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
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
            .padding(.top, 8)
            Spacer(minLength: 0)
        }
        .padding(.leading, 4)
        .padding(.trailing, 12)
        .padding(.bottom, 10)
    }

    /// The column of small glyphs (owner, 2026-11-12; narrowed by R695): one
    /// row for each statement, each with its whole sentence. The reason
    /// words and the effort are in the header line, so they have no row.
    /// Every statement of evidence and of doubt keeps its row (proposal 5.4,
    /// "Stays in full"); no row has a line limit.
    /// With no statement the column is left out, so it adds no empty space.
    @ViewBuilder private var why: some View {
        let evidence = thing.detail.flatMap { $0.isEmpty ? nil : $0 }
        if hasReasonRow || evidence != nil || thing.notChecked != nil {
            VStack(alignment: .leading, spacing: 8) {
                if hasReasonRow {
                    reasonRow
                }
                if let evidence {
                    // The evidence of the reason (why a reachable thing is
                    // reachable) right under the reason it proves (builder).
                    IconLine(symbol: "info.circle", color: Theme.soft) {
                        Text(Self.sentenceWords(evidence))
                            .font(Theme.text(.small))
                            .foregroundStyle(Theme.muted)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                if let code = thing.notChecked {
                    notCheckedLine(code)
                }
            }
            .padding(.horizontal, 16)
            .padding(.bottom, 12)
        }
    }

    /// The reason row has something to say: the sentence of the reason, or
    /// the release notes link, or both.
    private var hasReasonRow: Bool {
        sentence(thing.reason.code) != nil || releaseNotesLink(for: thing) != nil
    }

    /// The reason row: the glyph and the plain sentence of the reason code,
    /// with "Release notes" at its end as a link, so the link stays in the
    /// part that does not scroll. A reason with no sentence still shows the
    /// link. The row's tooltip names the address of the link, when it has one.
    private var reasonRow: some View {
        let notes = releaseNotesLink(for: thing)
        let colors = Self.reasonColors(thing)
        return IconLine(symbol: Self.reasonSymbol(thing.reason.code), color: colors.glyph) {
            let words = Text(Self.reasonWords(sentence(thing.reason.code), notes: notes))
                .font(Theme.text(.small))
                .foregroundStyle(Theme.muted)
                .tint(Theme.accent)
                .fixedSize(horizontal: false, vertical: true)
            if let notes {
                words.help(notes.absoluteString)
            } else {
                words
            }
        }
    }

    /// reasonWords is the sentence of the reason with the link "Release
    /// notes ↗" at its end. The link is a run of the same text, so it sits
    /// right after the last word and wraps with it; its spaces do not break,
    /// so the words of the link stay together. Only a web link gets here
    /// (releaseNotesURL keeps no other), and macOS opens it in the browser.
    static func reasonWords(_ text: String?, notes: URL?) -> AttributedString {
        var words = AttributedString(text ?? "")
        if let notes {
            var link = AttributedString((text == nil ? "" : " ") + "Release\u{00A0}notes\u{00A0}↗")
            link.link = notes
            link.font = Theme.text(.smallMedium)
            link.foregroundColor = Theme.accent
            words += link
        }
        return words
    }

    /// sentenceWords ends the engine's evidence with a full stop when it has
    /// none, so the row reads as the sentence that it is.
    nonisolated static func sentenceWords(_ text: String) -> String {
        guard let last = text.last, last.isLetter || last.isNumber else { return text }
        return text + "."
    }

    /// reasonColors gives the glyph and the words of the reason line. The
    /// doubt color is only for the glyph of a doubt row; the words keep the
    /// color of their code, because text uses only the text colors (R690).
    static func reasonColors(_ thing: Thing) -> (glyph: Color, label: Color) {
        let label = ReasonColor.of(thing.reason.code)
        return (thing.notSure ? Theme.notSure : label, label)
    }

    /// A thing whose place Flare did not check in this scan says so with the
    /// sentence of its code, because its list may be missing items. The row
    /// says a second fact, so it keeps its own title in the sentence.
    private func notCheckedLine(_ code: String) -> some View {
        IconLine(symbol: "eye.slash", color: Theme.notSure) {
            let title = Text("Not checked in the last scan.").font(Theme.text(.smallMedium)).foregroundStyle(Theme.soft)
            Group {
                if let text = sentence(code) {
                    Text("\(title) \(text)")
                } else {
                    title
                }
            }
            .font(Theme.text(.small))
            .foregroundStyle(Theme.muted)
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var howToFix: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("How to fix")
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.quiet)
            ActionBlock(
                action: thing.action, title: howToFixTitle(thing.action, headerTitle: rowTitle(thing).title),
                commands: dockerCommands(of: thing))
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
                ActionBlock(action: action, title: action.title)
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
    /// not shown. The card of the main view asks it too (cardLines,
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
    /// The title over the steps, or nil for none: the main action leaves out
    /// a title that the header of the view already says (R695).
    let title: String?
    /// The commands of a Docker entry, each with its folder. With them the
    /// block shows these in place of the single command of the action
    /// (ruling R562); every other action has none.
    var commands: [DockerCommandLine] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let title {
                Text(title)
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
            }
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

/// IconLine is a statement row of the detail view: a small glyph in a
/// narrow column at the edge of the text of the view, then the statement,
/// so the text of every row starts at one edge (board D, mockup 3.1).
struct IconLine<Content: View>: View {
    let symbol: String
    let color: Color
    @ViewBuilder let content: () -> Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Image(systemName: symbol)
                .font(.system(size: 12))
                .foregroundStyle(color)
                .frame(width: 16)
                .accessibilityHidden(true)
            content()
            Spacer(minLength: 0)
        }
    }
}

/// DetailReasonLine is the line "reason · effort" under a title: the reason
/// words in the reason color, with no glyph in front (owner, 2026-11-12:
/// "keep only the text"), then "· " and the full effort words. The card and
/// the header of the detail view both draw it, so the two never say it
/// differently (R695). It is one Text, so it wraps as text and never cuts
/// the effort.
struct DetailReasonLine: View {
    let thing: Thing

    var body: some View {
        let sign = ReasonSign.of(thing)
        Text("\(thing.reason.label)\(Text(" · \(thing.effort.label)").foregroundStyle(Theme.muted))")
            .font(Theme.text(.small))
            .foregroundStyle(sign.color)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// OpenButton is the main button of the detail view: it opens the app, or
/// System Settings at Software Update, so the person can act at once
/// (owner, stage 1 polish). It is as wide as its words and 28 points high
/// (R691, R695), with no glyph, as in mockup 3.1. It runs no command.
struct OpenButton: View {
    let target: OpenTarget
    /// Told after the press, so the card of the thing offers "Check again"
    /// in words (R704).
    var opened: () -> Void = {}

    var body: some View {
        Button {
            target.open()
            opened()
        } label: {
            Text(target.label)
                .lineLimit(1)
                .truncationMode(.middle)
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
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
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
    }
}

/// copiesFixPrompt says whether the detail view of `thing` shows the generic
/// "Copy prompt" under its fix (ruling R666). A repo with a fix plan has its
/// own prompt in its button row, and the Docker group has its own view, so
/// neither gets it. A thing whose ID or name holds a control character gets
/// none, because the prompt names both (ruling R291); fixPrompt is nil then
/// too, so the button never copies nothing.
func copiesFixPrompt(_ thing: Thing) -> Bool {
    thing.kind != dockerGroupKind && !DetailView.showsPlan(thing)
        && Copied.canCopyPrompt(thingID: thing.id, repoName: thing.name)
}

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
/// for none: the path of the thing, only where it tells copies apart
/// (detailShowsPath, R695). It never says the name: the title already holds
/// it (rowTitle; ruling R172 for a repo). A thing with no path gives nil,
/// because an empty line would only add height.
func detailSubtitle(_ thing: Thing) -> String? {
    detailShowsPath(thing) && !thing.location.isEmpty ? thing.location : nil
}
