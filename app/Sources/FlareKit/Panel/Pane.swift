import SwiftUI

// The pane of the panel (prototype `.pane`): the fix of the selected update.
// Its parts scroll as one, 18 points apart, with the prototype's padding of
// 22, 24 and 24 points, and the action bar stays at the bottom, so a pane
// taller than the panel scrolls under it. The parts, in their order: the
// header, the result block (the result of "Check again", or the updated box
// with no check), the reason box, the fix and the flaws; `paneParts` says
// which of them a result leaves (a fixed result keeps only its flaws, under
// "Fixed N flaws"). Each part shows what a rule of `Present/` gives, and
// `paneShown` says what the pane shows: a selection of the person that left
// the list shows its gone result (`GonePane`), and an empty tab its calm
// block (`CalmPane`). The presses that act run through `Present/PanelPresses.swift`.
// The small note of an Ignore is under every state, above the action bar
// (O6), else at the bottom of the pane (B14). A repo with a fix plan shows
// its plan in place of "How to fix" (`paneBody`, `PlanPane`), and every repo
// has its editor button in the header; Task 6 adds the Docker group.

/// Pane is the right part of the panel.
struct Pane: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    /// The tab of the list (`cardTab`) and its flat row order, the same
    /// that the list column draws.
    let tab: UrgencyTab
    let rows: [Thing.ID]
    /// The selected row (`panelSelection`), the same that the list marks.
    let selection: Thing.ID?
    let held: HeldCard?
    /// The time of the updated box ("Updated to <version> <time>") and of a
    /// gone result; a render test fixes it.
    let now: Date
    let exists: (String) -> Bool
    let claude: EditorApp?
    /// Makes the editor list of a repo for its editor button; nil gives no
    /// editor button.
    let chooser: EditorChooser?
    /// Runs "Check again" and keeps its results; nil gives no "Check again".
    let checks: CheckController?
    /// Runs Ignore, Undo and Show again and gives the small note; nil gives
    /// no "Ignore".
    let ignore: IgnoreController?
    /// Shows another tab, for the way out of an empty tab.
    let choose: (UrgencyTab) -> Void
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var shown: PaneShown {
        // A held result shows its thing as `mainCard` gives it: the
        // snapshot of a fixed update, which the output no longer lists.
        paneShown(
            tab: tab, selection: selection,
            thing: selection.flatMap { mainCard(held: held, stepperCurrent: $0, thing: presenter.thing)?.thing },
            gone: model.gone[tab]?.id, state: presenter.screen.state, rows: rows)
    }

    var body: some View {
        // The pane reads the state of a check that is not held (the check
        // of a gone result, a result that the person left), which changes no
        // input of this view, so it observes the controller itself.
        Group {
            if let checks {
                PanelCheckObserver(checks: checks) { content }
            } else {
                content
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(PanelTheme.ink1)
    }

    @ViewBuilder private var content: some View {
        VStack(spacing: 0) {
            switch shown {
            case .update(let thing):
                updatePane(thing)
            case .gone(let id):
                gonePane(id)
            case .empty(let empty):
                let tabs = presenter.screen.tabs
                CalmPane(
                    tab: empty, link: emptyTabLink(from: empty, tabs: tabs).map { ($0, tabs[$0]?.count ?? 0) },
                    ignored: ignoredLinkCount(presenter.ignoredCount), choose: choose,
                    openIgnored: model.showIgnored)
                note
            case .nothing:
                Spacer(minLength: 0)
                note
            }
        }
    }

    // MARK: One update

    @ViewBuilder private func updatePane(_ thing: Thing) -> some View {
        let group = presenter.dockerGroup(thing.id)
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: held) { checks?.state(for: $0) }
        let parts = paneParts(check: check, flaws: thing.flaws)
        let id = selection ?? thing.id
        // The reader adds no layout of its own; a step of the plan that
        // opens asks it to bring its row into sight.
        ScrollViewReader { proxy in
            ScrollView {
                UpdateContent(
                    presenter: presenter, model: model, thing: thing,
                    eyebrow: paneEyebrow(tab: tab, index: rows.firstIndex(of: id), check: check),
                    result: paneResult(check: check, thing: thing, now: now), parts: parts, chooser: chooser,
                    reveal: { proxy.scrollTo($0) }
                )
                .padding(.top, 22)
                .padding(.horizontal, 24)
                .padding(.bottom, 24)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        // Each selection has its own scroll and its own view state (the open
        // plan folder, the editor list), so neither comes back on another
        // update, nor later on this one.
        .id(id)
        note
        let prompt = cardPromptThing(thing, groupMain: group?.main)
        let actions = panelActions(
            thing: thing, check: check, canIgnore: ignore != nil, canCheck: checks != nil,
            end: cardEndButton(for: thing, prompt: prompt, exists: exists, claude: claude), reduceMotion: reduceMotion)
        if !actions.isEmpty {
            ActionBar(
                actions: actions, prompt: prompt,
                ignore: {
                    guard let ignore else { return }
                    Task {
                        await pressIgnore(
                            thing, tab: tab, model: model, checks: checks, ignore: ignore, presenter: presenter)
                    }
                },
                checkAgain: {
                    guard let checks else { return }
                    let target = panelCheckTarget(
                        thing: thing, row: id, tab: tab, group: group, output: presenter.output)
                    Task { await pressCheckAgain(target, model: model, checks: checks, presenter: presenter) }
                },
                next: { checks?.dismissHeld() }
            )
            // Each update has its own bar, so the "Copied" of one update
            // never shows on the next.
            .id(thing.id)
        }
    }

    // MARK: A gone result

    @ViewBuilder private func gonePane(_ id: Thing.ID) -> some View {
        let kept = presenter.lastShown(id)
        let result = goneResult(
            id: id, shown: kept, output: presenter.output, askedBack: presenter.askedBack, check: checks?.state(for: id),
            checkDecidedAt: checks?.decidedAt(for: id))
        GonePane(shown: kept?.thing, results: paneGone(result, shown: kept?.thing, now: now))
        note
        // A gone result always has "Next", its way out (R808).
        ActionBar(
            actions: goneActions(result, canShowAgain: ignore != nil, canCheck: checks != nil, reduceMotion: reduceMotion),
            checkAgain: {
                // The check runs as from the old gone view, against the
                // update as it was shown, with no tab, so its result shows
                // in this pane and is not held (R734).
                guard let checks, let kept else { return }
                Task { await checks.check(kept.thing, shownAt: kept.shownAt, tab: nil, group: nil, after: { nil }) }
            },
            showAgain: {
                guard let ignore, case .ignored(_, let item, _) = result else { return }
                Task { await ignore.showAgain(item) }
            },
            next: { model.moveOn(tab: tab) })
    }

    // MARK: The note

    /// The small note of an Ignore, under the content of every state.
    private var note: some View {
        SmallNoteSlot(ignore: ignore, undo: undo)
    }

    /// undo takes back the ignore that the note names, then selects its
    /// update again when the shown tab lists it, as the old popover's `undo`
    /// (R550).
    private func undo(_ id: Thing.ID) {
        guard let ignore else { return }
        Task {
            await ignore.undo(id)
            let shownTab = presenter.shownTab
            model.undone(id, in: shownTab, rows: presenter.screen.tabs[shownTab] ?? [])
        }
    }
}

/// UpdateContent is the part of the pane of one update that scrolls: the
/// header, the result block, the reason box, the body (`paneBody`: the fix
/// plan of a repo, else "How to fix") and the flaws. It holds the view state
/// of a repo that the header and the plan share, as the old detail view held
/// it: the open folder of the plan (`PlanFolding`), because the editor button
/// opens that folder (`repoPlace`), and the editor list. The pane gives it
/// the identity of the selection, so the state starts again for each
/// selected update and never comes back later.
private struct UpdateContent: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    let thing: Thing
    let eyebrow: String?
    let result: PaneResult?
    let parts: PaneParts
    let chooser: EditorChooser?
    let reveal: (String) -> Void

    /// Which folder of the plan is open.
    @State private var folding = PlanFolding()
    /// The editor list of the place of a repo. Asking macOS for it takes a
    /// Launch Services lookup, so it is made after the pane shows and when
    /// the place changes, never in `body`.
    @State private var editors: [EditorApp] = []
    /// True once the editor list was asked for, so the "Dependabot" link of
    /// a repo with an editor never shows for a moment and then moves into
    /// the menu (`paneLinks`).
    @State private var editorsLoaded = false

    var body: some View {
        let open = folding.openIndex(thing.plan)
        let actions = repoActions(for: thing, editors: editors, open: open)
        VStack(alignment: .leading, spacing: 18) {
            PaneHeader(
                thing: thing, eyebrow: eyebrow,
                links: paneLinks(thing, editor: actions?.editor, editorsLoaded: editorsLoaded),
                editor: actions.flatMap(paneEditor))
            if let result {
                CheckBanner(result: result)
            }
            if parts.fix {
                ReasonBox(thing: thing, reason: paneReason(thing, sentence: presenter.sentence(for:)))
                switch paneBody(thing) {
                case .plan(let neverRuns):
                    PlanPane(
                        thing: thing, folding: $folding, editor: editors.first, neverRuns: neverRuns,
                        reveal: reveal
                    )
                    // A new scan can change the plan while the pane shows
                    // it; the identity gives the plan new state then, so an
                    // open step or fold never points at another step.
                    .id(thing.plan)
                case .fix(let fix):
                    FixSection(fix: fix)
                }
            }
            FlawList(
                thing: thing, heading: parts.flawsHeading, showsAll: model.allFlaws == thing.id,
                showAll: { model.showAllFlaws(of: thing.id) },
                fold: { model.foldFlaws(of: thing.id) })
        }
        .task(id: repoPlace(for: thing, open: open)) {
            loadEditors()
        }
        // A new plan starts on its start folder (planStartFolder), as the
        // plan starts again; an old index could name another folder.
        .onChange(of: thing.plan) { folding = PlanFolding() }
    }

    /// paneEditor gives the editor button of a repo with an editor, else
    /// nil. Its presses make the open (`editorOpen`) only on a press,
    /// because the open of Claude Desktop makes the prompt of the plan.
    private func paneEditor(_ actions: RepoActions) -> PaneEditor? {
        guard let editor = actions.editor else { return nil }
        return PaneEditor(
            actions: actions, editor: editor, fillsPrompt: takesClaudeLink(thing),
            open: { app in
                let open = editorOpen(for: thing, folder: actions.folder, editor: app)
                Task { await Opener.perform(open, with: app, on: WorkspacePlaces()) }
            },
            pick: pick)
    }

    /// loadEditors asks for the editor list of the place of a repo. Any other
    /// thing, or a pane with no chooser, has none.
    private func loadEditors() {
        guard let chooser, let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            editors = []
            editorsLoaded = true
            return
        }
        editors = chooser.editors(folder: place.folder, repo: thing.location)
        editorsLoaded = true
    }

    /// pick keeps the editor that the person chose in the menu for this repo,
    /// opens the place with it, as the main part of the button would (with
    /// the prompt of R750 for Claude Desktop), and makes the list again, so
    /// the chosen editor leads. The repo path is the key, because the thing
    /// ID of a repo holds the same path. It is the press of the old detail
    /// view, whose copy goes in the delete task.
    private func pick(_ app: EditorApp) {
        guard let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            return
        }
        chooser?.remember(app, repo: thing.location)
        let open = editorOpen(for: thing, folder: place.folder, editor: app)
        Task { await Opener.perform(open, with: app, on: WorkspacePlaces()) }
        loadEditors()
    }
}
