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
// the list shows its gone result (`GonePane`), or the update as it was shown
// while the check that took it off the list still runs, and an empty tab its
// calm block (`CalmPane`), and a state with no list its own block (the
// notice, the first scan, an engine that needs an update, all clear; M21,
// R804). The presses that act run through
// `Present/PanelPresses.swift`; each press on the shown update makes its row
// the person's choice first (`PanePress` in the environment, R810).
// The small note of an Ignore is under every state, above the action bar
// (O6), else at the bottom of the pane (B14). A repo with a fix plan shows
// its plan in place of "How to fix" (`paneBody`, `PlanPane`), and every repo
// has its editor button in the header. The Docker group shows its sections
// and entries in place of "How to fix" and the flaws (`DockerPane`), and a
// group with no entry left to show says so (`paneShown`). The status view
// (plan Task 11, `StatusPane.swift`) and Settings (R838, `SettingsPane.swift`)
// each take the place of all of these while they show, with their own bar,
// and the note of an Ignore stays above it.

/// Pane is the right part of the panel.
struct Pane: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    /// What the pane shows (`PanelSight.pane`): the update of the row that
    /// the list marks in its tab, or the preview of the search in the tab of
    /// the result, with the held result that it may show.
    let sight: PaneSight
    /// The time of the updated box ("Updated to <version> <time>") and of a
    /// gone result; a render test fixes it.
    let now: Date
    let exists: (String) -> Bool
    let agents: [AgentApp]
    let pickAgent: (AgentApp) -> Void
    /// Makes the editor list of a repo for its editor button; nil gives no
    /// editor button.
    let chooser: EditorChooser?
    /// Runs "Check again" and keeps its results; nil gives no "Check again".
    let checks: CheckController?
    /// Runs Ignore, Undo and Show again and gives the small note; nil gives
    /// no "Ignore".
    let ignore: IgnoreController?
    /// Runs local Ignore, Undo and Show again for Network items; nil hides
    /// "Ignore" on Network panes.
    let networkIgnore: NetworkIgnoreController?
    /// Shows another tab, for the way out of an empty tab.
    let choose: (UrgencyTab) -> Void
    /// The notice of a bundle with no engine, which the pane shows in place
    /// of everything (Part B row 1), or nil.
    let notice: String?
    /// True when the all clear block speaks of the Mac only (R746).
    let noCodeFolders: Bool
    /// The key state of the panel; the action bar and the note add their
    /// own buttons to it (Task 8).
    let keys: PanelKeyState
    /// The open request of Return in the focused search field, which the
    /// action bar of its pane answers (`ActionBar`), and the answer.
    let submit: PanelSubmit?
    let answered: (Int) -> Void
    /// The editor list of each place of a repo while the panel shows
    /// (`EditorLists`). It lives above the identity of the selection, so a
    /// return to a repo does not ask macOS again.
    @Binding var editorLists: EditorLists
    /// Starts a scan, for "Scan Now" of the status view.
    var scanNow: () -> Void = {}
    /// Where the app keeps the reasons of the last scan, for the fact "Why
    /// the last scan ran" of the status view; nil shows none.
    var reasonStore: (any ChoiceStore)? = nil
    /// What the tabs of Settings need from the app (`SettingsParts`); nil
    /// shows only Sources and About.
    var settings: SettingsParts? = nil
    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.panelReduceMotion) private var renderReduceMotion

    /// Reduce motion, or the stand-in of a render test (`panelReduceMotion`).
    private var reduceMotion: Bool { renderReduceMotion ?? systemReduceMotion }

    private var shown: PaneShown { sight.shown }
    private var tab: UrgencyTab { sight.tab }
    private var held: HeldCard? { sight.held }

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
        .background(Theme.ink1)
    }

    @ViewBuilder private var content: some View {
        VStack(spacing: 0) {
            switch shown {
            case .update(let thing), .checking(let thing):
                updatePane(thing, offer: offer(shown))
            case .advisory(let advisory):
                AdvisoryPane(advisory: advisory)
                note
            case .networkItem(let item):
                NetworkPane(
                    item: item, now: now, networkIgnore: networkIgnore, agents: agents, pickAgent: pickAgent,
                    review: presenter.reviewConnections, showRules: { model.openNetworkSettings(showExceptions: true) },
                    protectionState: presenter.protectionState, rules: presenter.protection.rules,
                    decide: presenter.protection.decide)
                    .id(item.id)
                note
            case .networkEmpty:
                NetworkEmptyPane(state: presenter.protectionState, showRules: { model.openNetworkSettings() })
                NetworkSmallNoteSlot(networkIgnore: networkIgnore)
                note
            case .networkSettings:
                NetworkSettingsPane(
                    state: presenter.protectionState, rules: presenter.protection.rules,
                    requestExtension: presenter.protection.requestExtension,
                    apply: presenter.protection.setMode, remove: presenter.protection.remove, close: model.closeSettings,
                    showExceptions: model.showNetworkExceptions)
            case .gone(let id):
                gonePane(id)
            case .noDockerEntryLeft:
                // Every entry of the group is ignored or put aside; they are
                // in the Ignored list, and "Next" goes on when the row left.
                CalmPane(
                    title: NoDockerEntryWords.title,
                    ignored: ignoredLinkCount(presenter.ignoredCount), openIgnored: model.showIgnored)
                note
                let actions = bar(shown)
                if !actions.isEmpty {
                    ActionBar(
                        actions: actions, press: press, keys: keys, row: panelSubmitKey(sight), submit: submit,
                        answered: answered)
                }
            case .empty(let empty):
                let tabs = presenter.screen.tabs
                CalmPane(
                    tab: empty, link: emptyTabLink(from: empty, tabs: tabs).map { ($0, tabs[$0]?.count ?? 0) },
                    advisories: advisoriesLinkCount(presenter.advisoryCount),
                    ignored: ignoredLinkCount(presenter.ignoredCount), choose: choose,
                    openAdvisories: { pressAdvisories(model: model, checks: checks) },
                    openIgnored: model.showIgnored)
                note
            case .notice:
                NoticePane(notice: notice ?? "")
                note
            case .firstScan:
                FirstScanPane(screen: presenter.screen)
                note
            case .needsUpdate:
                NeedsUpdatePane()
                note
            case .allClear:
                AllClearPane(
                    ignoredCount: presenter.ignoredCount, advisoryCount: presenter.advisoryCount,
                    noCodeFolders: noCodeFolders,
                    openAdvisories: { pressAdvisories(model: model, checks: checks) })
                note
            case .nothing:
                Spacer(minLength: 0)
                note
            case .status:
                statusPane
            case .settings:
                settingsPane
            }
        }
    }

    // MARK: One update

    /// offer gives what the pane of `shown` offers (`Presenter.paneOffer`).
    private func offer(_ shown: PaneShown) -> PaneOffer {
        presenter.paneOffer(for: shown, canIgnore: ignore != nil, canCheck: checks != nil)
    }

    /// bar gives the action bar of `shown` (`Presenter.paneBar`), the one
    /// rule that the bar draws and its keys read.
    private func bar(_ shown: PaneShown) -> PanelActions {
        presenter.paneBar(
            shown, held: held, checks: checks, canIgnore: ignore != nil,
            end: { thing, group in
                cardEndButton(
                    for: thing, prompt: cardPromptThing(thing, groupMain: group?.main), exists: exists, agents: agents)
            }, reduceMotion: reduceMotion, now: now, notice: notice != nil)
    }

    /// press runs a press of the action bar on what the pane shows
    /// (`pressBar`), the function that the keys of the bar run too, with the
    /// effect of an end button.
    private func press(_ press: PanelBarPress, _ effect: () -> Void) {
        pressBar(
            press, pane: sight, model: model, checks: checks, ignore: ignore, presenter: presenter, now: now,
            effect: effect, copy: Opener.copy, notice: notice)
    }

    /// updatePane is the pane of one update, with what it may offer
    /// (`offer`). The update that the pane keeps while its check runs
    /// (`PaneOffer.kept`, `PaneShown.checking`) shows its group as it was
    /// shown.
    @ViewBuilder private func updatePane(_ thing: Thing, offer: PaneOffer) -> some View {
        let group = presenter.paneDockerGroup(thing, kept: offer.kept, now: now)
        let check = panelShownCheck(thing: thing, groupMain: group?.main, held: held) { checks?.state(for: $0) }
        let parts = paneParts(check: check, flaws: thing.flaws)
        let id = sight.row(showing: thing)
        let result = paneTopResult(
            check: check, thing: thing, group: group, docker: model.dockerState(of: id),
            state: { checks?.state(for: $0) }, now: now)
        // The reader adds no layout of its own; a step of the plan that
        // opens, an entry of the Docker group that the person opens, and the
        // entry of a click on a notification ask it to bring their row into
        // sight.
        ScrollViewReader { proxy in
            ScrollView {
                UpdateContent(
                    presenter: presenter, model: model, thing: thing, row: id, tab: tab, group: group,
                    eyebrow: paneEyebrow(tab: tab, index: sight.rows.firstIndex(of: id), check: check),
                    result: result, parts: parts, now: now, chooser: chooser, checks: checks,
                    // The entries of the Docker group offer "Ignore" and
                    // "Check again" by the same rule as the bar.
                    ignore: offer.ignore ? ignore : nil, entryCheck: offer.entryCheck,
                    editorLists: $editorLists, reveal: { proxy.scrollTo($0) }
                )
                // The prototype's padding of 22 and 24, less the margins of
                // the fades (`scrollEdgeFade`), which hold the rest of it.
                .padding(.top, 22 - ScrollFade.topHeight)
                .padding(.horizontal, 24)
                .padding(.bottom, 24 - ScrollFade.bottomHeight)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollEdgeFade()
            // The pane starts at its top each time it shows for a selection,
            // at the first open after a launch and when a row is selected
            // (R837, the owner's report of 2026-12-01: "when starting the
            // app, the lists should always scroll to the top"). So it has no
            // scroll at its first appear. The main entry of the Docker group
            // is still open at first (R697, R797), and it can be out of sight
            // below. A scroll to it at the appear left the header and the
            // reason box out of sight, and a fix for the launch only would
            // not do, because each selection is a new view (the `.id`
            // below). A move of the content between the panel and the window
            // is no new view, so the person's scroll of the pane comes along
            // (R827, point 2).
            //
            // A click on a notification of an entry opens it in the pane of
            // the group (M15, `settleAndShow`), which may show already, or
            // show first with the click, so the click asks for a scroll
            // (`PanelModel.reveal`): `initial: true` takes a request that
            // came before this pane showed. The pane says when it has
            // scrolled. The person's own toggle never asks: it scrolls by
            // itself after the entry opens.
            .onChange(of: model.reveal, initial: true) { _, reveal in
                guard let reveal, reveal.row == id else { return }
                if let group, let entry = dockerShownOpen(reveal.open, in: group) {
                    proxy.scrollTo(DockerPane.entryID(entry))
                }
                model.revealed()
            }
        }
        // Each selection has its own scroll and its own view state (the open
        // plan folder, the editor list), so neither comes back on another
        // update, nor later on this one.
        .id(id)
        .environment(\.panePress, panePress)
        note
        let prompt = cardPromptThing(thing, groupMain: group?.main)
        let actions = bar(shown)
        if !actions.isEmpty {
            ActionBar(
                actions: actions, prompt: prompt, press: press, keys: keys, row: panelSubmitKey(sight), submit: submit,
                answered: answered, pickAgent: pickAgent)
                // Each update has its own bar, so the "Copied" of one update
                // never shows on the next.
                .id(thing.id)
        }
    }

    // MARK: The status view

    /// statusPane is the status view (plan Task 11): the rows of
    /// `statusViewRows`, the rows that show open (`statusShownRows`) and the
    /// asked part to bring into sight (`statusAsk`), then the note and the
    /// bar of `statusBar`. The page and the reasons are read at the draw, so
    /// the view shows the output of the moment.
    @ViewBuilder private var statusPane: some View {
        let page = healthPage(presenter.output)
        let screen = presenter.screen
        let state = model.status ?? StatusViewState()
        StatusPane(
            rows: statusViewRows(
                page: page, screen: screen, reason: reasonStore.flatMap(ScanReasonRecord.load(from:)), now: now,
                notice: notice),
            open: statusShownRows(state, page: page, scanFailed: screen.scanFailed),
            asked: state.asked,
            scroll: state.asked.map { statusAsk($0, page: page, scanFailed: screen.scanFailed).scroll } ?? nil,
            toggle: { row in pressStatusRow(row, model: model, presenter: presenter) },
            revealed: { statusRevealed(model: model, presenter: presenter) })
        note
        ActionBar(
            actions: bar(.status), press: press, keys: keys, row: nil, submit: submit, answered: answered,
            scanNow: scanNow)
            // The bar of the status view has its own "Copied".
            .id("status")
    }

    // MARK: Settings

    /// settingsPane is Settings in the pane (R838, point 6): the strip and
    /// the selected tab (`SettingsPane`), then the note of an Ignore and the
    /// bar of `settingsBar`, with "Done", as the status view has them.
    @ViewBuilder private var settingsPane: some View {
        SettingsPane(model: model, parts: settings, networkSettings: networkSettingsAction)
        note
        ActionBar(actions: bar(.settings), press: press, keys: keys, row: nil, submit: submit, answered: answered)
            .id("settings")
    }

    private var networkSettingsAction: (() -> Void)? {
        guard notice == nil else { return nil }
        return {
            checks?.dismissHeld()
            model.openNetworkSettings()
        }
    }

    // MARK: A gone result

    @ViewBuilder private func gonePane(_ id: Thing.ID) -> some View {
        let kept = presenter.lastShown(id)
        let result = presenter.paneGoneResult(id, checks: checks)
        GonePane(shown: kept?.thing, results: paneGone(result, shown: kept?.thing, now: now))
        note
        // A gone result always has "Next", its way out (R808). Its "Check
        // again" runs as from the old gone view, against the update as it
        // was shown, with no tab, so its result shows in this pane and is
        // not held (R734, `pressGoneCheck`). Its "Show again" runs through
        // the press of the bar too (`pressBar`).
        ActionBar(
            actions: bar(.gone(id)), press: press, keys: keys, row: panelSubmitKey(sight), submit: submit,
            answered: answered)
    }

    // MARK: The note

    /// The small note of an Ignore, under the content of every state.
    private var note: some View {
        SmallNoteSlot(ignore: ignore, undo: undo, keys: keys)
    }

    /// undo takes back the ignore that the note names, then selects its
    /// update, or the group row of a Docker entry, again when the shown tab
    /// lists it (`pressUndo`, R550).
    private func undo(_ id: Thing.ID) {
        guard let ignore else { return }
        Task { await pressUndo(id, model: model, checks: checks, ignore: ignore, presenter: presenter) }
    }

    /// panePress is the press helper of the pane, which commits a preview
    /// of the search and makes the row of the pane the person's choice
    /// before a press acts (`pressPane`).
    private var panePress: PanePress {
        PanePress.claiming(pane: sight, model: model, checks: checks, presenter: presenter)
    }
}

/// PanePress runs a press of the pane that has no press function of its own
/// (the main button, "Copy" of a command, a plan folder or step that opens,
/// a row of "Other fixes", the editor button, a link, a fold, each press of
/// the Docker pane) after it commits a preview of the search and makes the
/// row of the shown update the person's choice (`pressPane`, R810, each press
/// claims its row). The pane
/// puts it in the environment of the update that it shows, so the boxes deep
/// in the pane call it before their effect. With no pane, as in the gone
/// pane, it only runs the effect.
struct PanePress: Sendable {
    let run: @MainActor @Sendable (() -> Void) -> Void

    @MainActor func callAsFunction(_ effect: () -> Void) {
        run(effect)
    }

    /// claiming gives the press helper that the pane puts in the
    /// environment of the update that it shows (`pane`): every press of the
    /// list in the comment above, and every link, fold and menu item of the
    /// pane (`MoreLink`, the links of the header and of a package, the flaw
    /// rows and their menu, the Dependabot item), calls it.
    @MainActor static func claiming(
        pane: PaneSight, model: PanelModel, checks: CheckController?, presenter: Presenter
    ) -> PanePress {
        PanePress { effect in pressPane(pane: pane, model: model, checks: checks, presenter: presenter, effect) }
    }
}

extension EnvironmentValues {
    /// The press helper of the pane of the shown update (`PanePress`).
    @Entry var panePress = PanePress { $0() }
}

/// UpdateContent is the part of the pane of one update that scrolls: the
/// header, the result block, the reason box, the body (`paneBody`: the fix
/// plan of a repo, else "How to fix") and the flaws. It holds the view state
/// of a repo that the header and the plan share, as the old detail view held
/// it: the open folder of the plan (`PlanFolding`), because the editor button
/// opens that folder (`repoPlace`), and the editor list; and the open rows
/// of "Other fixes" (`OtherFixFolds`). The pane gives it the identity of the
/// selection, so the state starts again for each selected update and never
/// comes back later.
private struct UpdateContent: View {
    @ObservedObject var presenter: Presenter
    @ObservedObject var model: PanelModel
    let thing: Thing
    /// The selected row of the list, the key of the view state of the
    /// Docker group's pane (`PanelModel.dockerState(of:)`).
    let row: Thing.ID
    /// The tab of the list, the tab of a press of an entry.
    let tab: UrgencyTab
    /// The Docker group as it shows, when `thing` is the group.
    let group: ShownDockerGroup?
    let eyebrow: String?
    let result: PaneResult?
    let parts: PaneParts
    let now: Date
    let chooser: EditorChooser?
    let checks: CheckController?
    let ignore: IgnoreController?
    /// The entries of the Docker group offer "Check again" (`PaneOffer`).
    let entryCheck: Bool
    /// The editor lists that the pane keeps for each place (`EditorLists`).
    @Binding var editorLists: EditorLists
    let reveal: (String) -> Void

    /// The press helper of the pane (`PanePress`), which every press here
    /// calls first.
    @Environment(\.panePress) private var panePress
    /// Which folder of the plan is open.
    @State private var folding = PlanFolding()
    /// Which rows of "Other fixes" are open (`OtherFixFolds`, whose choice
    /// counts only for the other fixes that it was made for, so no view
    /// resets it when a scan changes them).
    @State private var otherFixes = OtherFixFolds()
    /// The editor list of the place of a repo. Asking macOS for it takes a
    /// Launch Services lookup, so it is made after the pane shows and when
    /// the place changes, never in `body`, and the pane keeps it for each
    /// place (`editorLists`).
    @State private var editors: [EditorApp] = []
    /// True once the editor list was asked for, so the "Dependabot" link of
    /// a repo with an editor never shows for a moment and then moves into
    /// the menu (`paneLinks`).
    @State private var editorsLoaded = false

    var body: some View {
        let open = folding.openIndex(thing.plan)
        let actions = repoActions(for: thing, editors: editors, open: open)
        let fixBody = paneBody(thing, group: group)
        VStack(alignment: .leading, spacing: 18) {
            PaneHeader(
                thing: thing, eyebrow: eyebrow,
                links: paneLinks(thing, editor: actions?.editor, editorsLoaded: editorsLoaded),
                editor: actions.flatMap(paneEditor), group: group)
            if let result {
                CheckBanner(result: result)
            }
            if parts.fix {
                let reason = paneReasonThing(thing, group: group)
                ReasonBox(thing: reason, reason: paneReason(reason, sentence: presenter.sentence(for:)))
                switch fixBody {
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
                    FixSection(fix: fix, folds: $otherFixes)
                case .docker(let neverRuns):
                    if let group {
                        dockerPane(group, neverRuns: neverRuns)
                    }
                }
            }
            if fixBody.showsFlaws {
                FlawList(
                    thing: thing, heading: parts.flawsHeading, showsAll: model.allFlaws == thing.id,
                    showAll: { panePress { model.showAllFlaws(of: thing.id) } },
                    fold: { panePress { model.foldFlaws(of: thing.id) } })
            }
            if parts.fix, let advisoryLink = mixedAdvisoryLink {
                ThingAdvisoryLinkRow(link: advisoryLink) { key in
                    pressAdvisories(selecting: key, model: model, checks: checks)
                }
            }
        }
        .task(id: repoPlace(for: thing, open: open)) {
            loadEditors()
        }
        // A new plan starts on its start folder (planStartFolder), as the
        // plan starts again; an old index could name another folder.
        .onChange(of: thing.plan) { folding = PlanFolding() }
    }

    /// Quiet link to advisories for this item (or closed/group Docker entries
    /// whose advisories are not already shown inside the open Docker entry).
    private var mixedAdvisoryLink: ThingAdvisoryLink? {
        if let group {
            let openEntry = dockerShownOpen(model.dockerState(of: row).open, in: group)
            return dockerGroupAdvisoryLink(
                for: thing, group: group, openEntry: openEntry, advisories: presenter.advisories)
        }
        return thingAdvisoryLink(for: thing, advisories: presenter.advisories)
    }

    /// dockerPane gives the sections of the Docker group, with the presses of
    /// an entry, each of which runs through the press helper of the pane
    /// (`PanePress`), which commits a preview of the search and makes the
    /// group row the person's choice first (R810). An entry's "Check again" runs on that entry, with no tab
    /// (`pressEntryCheck`), and its "Ignore" only ignores it, as in the old
    /// group view: the selection stays on the group row while other entries
    /// show, and when the last one goes, the row leaves and the pane says
    /// that no entry is left (`paneShown`).
    private func dockerPane(_ group: ShownDockerGroup, neverRuns: Bool) -> some View {
        let states = dockerCheckStates(group.entries) { checks?.state(for: $0) }
        let row = row
        let tab = tab
        let model = model
        let presenter = presenter
        let panePress = panePress
        return DockerPane(
            group: group, docker: model.dockerState(of: row), checks: states, ignored: presenter.dockerIgnoredRows,
            neverRuns: neverRuns, now: now, canCheck: entryCheck,
            setState: { state in panePress { pressDockerState(state, row: row, model: model) } },
            ignore: ignore.map { ignore in
                { entry in
                    panePress {
                        Task {
                            await pressEntryIgnore(
                                entry, group: row, model: model, checks: checks, ignore: ignore, presenter: presenter)
                        }
                    }
                }
            },
            checkAgain: { entry in
                guard let checks else { return }
                panePress {
                    Task {
                        await pressEntryCheck(
                            entry, group: row, tab: tab, model: model, checks: checks, presenter: presenter)
                    }
                }
            },
            showAgain: ignore.map { ignore in
                { ignored in
                    panePress {
                        Task { await pressShowAgain(ignored, ignore: ignore, presenter: presenter) }
                    }
                }
            },
            reveal: reveal, sentence: presenter.sentence(for:),
            advisories: presenter.advisories,
            openAdvisory: { key in pressAdvisories(selecting: key, model: model, checks: checks) })
    }

    /// paneEditor gives the editor button of a repo with an editor, else
    /// nil. Its presses make the open (`editorOpen`) only on a press,
    /// because the open of Claude Desktop makes the prompt of the plan.
    private func paneEditor(_ actions: RepoActions) -> PaneEditor? {
        guard let editor = actions.editor else { return nil }
        return PaneEditor(
            actions: actions, editor: editor, fillsPrompt: takesClaudeLink(thing),
            open: { app in
                panePress {
                    let open = editorOpen(for: thing, folder: actions.folder, editor: app)
                    Task { await Opener.perform(open, with: app, on: WorkspacePlaces()) }
                }
            },
            pick: { app in panePress { pick(app) } })
    }

    /// loadEditors asks for the editor list of the place of a repo. Any other
    /// thing, or a pane with no chooser, has none.
    private func loadEditors() {
        guard let chooser, let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            editors = []
            editorsLoaded = true
            return
        }
        editors = editorLists.editors(folder: place.folder, repo: thing.location) { folder, repo in
            chooser.editors(folder: folder, repo: repo)
        }
        editorsLoaded = true
    }

    /// pick keeps the editor that the person chose in the menu for this repo,
    /// opens the place with it, as the main part of the button would (with
    /// the prompt of R750 for Claude Desktop), and makes the list again, so
    /// the chosen editor leads. The repo path is the key, because the thing
    /// ID of a repo holds the same path.
    private func pick(_ app: EditorApp) {
        guard let place = repoPlace(for: thing, open: folding.openIndex(thing.plan)) else {
            return
        }
        chooser?.remember(app, repo: thing.location)
        // The pick leads the list of this repo and, as the last choice, of
        // every place, so no kept list is right any more.
        editorLists.clear()
        let open = editorOpen(for: thing, folder: place.folder, editor: app)
        Task { await Opener.perform(open, with: app, on: WorkspacePlaces()) }
        loadEditors()
    }
}
