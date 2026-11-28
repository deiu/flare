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
// (O6), else at the bottom of the pane (B14). Task 5 adds the repo plan and
// Task 6 the Docker group.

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
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                PaneHeader(thing: thing, eyebrow: paneEyebrow(tab: tab, index: rows.firstIndex(of: id), check: check))
                if let result = paneResult(check: check, thing: thing, now: now) {
                    CheckBanner(result: result)
                }
                if parts.fix {
                    ReasonBox(thing: thing, reason: paneReason(thing, sentence: presenter.sentence(for:)))
                    // For now a repo with a plan and the Docker group
                    // show their action here, and a repo its Dependabot
                    // link above; Task 5 (the plan) and Task 6 (the
                    // group) replace this for those two kinds.
                    FixSection(fix: paneFix(thing))
                }
                FlawList(
                    thing: thing, heading: parts.flawsHeading, showsAll: model.allFlaws == thing.id,
                    showAll: { model.showAllFlaws(of: thing.id) },
                    fold: { model.foldFlaws(of: thing.id) })
            }
            .padding(.top, 22)
            .padding(.horizontal, 24)
            .padding(.bottom, 24)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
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
