import SwiftUI

// The pane of the panel (prototype `.pane`): the fix of the selected update.
// Its parts scroll as one, 18 points apart, with the prototype's padding of
// 22, 24 and 24 points, and the action bar stays at the bottom, so a pane
// taller than the panel scrolls under it. The parts, in their order: the
// header, the updated box, the reason box, the fix and the flaws. Each part
// shows what a rule of `Present/` gives; Task 4 adds the results of the
// buttons, Task 5 the repo plan and Task 6 the Docker group.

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
    /// The time of the updated box ("Updated to <version> <time>"); a render
    /// test fixes it.
    let now: Date
    let exists: (String) -> Bool
    let claude: EditorApp?
    /// Shows another tab, for the way out of an empty tab.
    let choose: (UrgencyTab) -> Void

    var body: some View {
        VStack(spacing: 0) {
            // A held result shows its thing as `mainCard` gives it: the
            // snapshot of a fixed update, which the output no longer lists.
            if let id = selection,
                let thing = mainCard(held: held, stepperCurrent: id, thing: presenter.thing)?.thing
            {
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        PaneHeader(thing: thing, eyebrow: paneEyebrow(tab: tab, index: rows.firstIndex(of: id)))
                        if let updated = paneUpdated(thing, now: now) {
                            PaneUpdatedBox(box: updated)
                        }
                        ReasonBox(thing: thing, reason: paneReason(thing, sentence: presenter.sentence(for:)))
                        // For now a repo with a plan and the Docker group
                        // show their action here, and a repo its Dependabot
                        // link above; Task 5 (the plan) and Task 6 (the
                        // group) replace this for those two kinds.
                        FixSection(fix: paneFix(thing))
                        FlawList(
                            thing: thing, showsAll: model.allFlaws == thing.id,
                            showAll: { model.showAllFlaws(of: thing.id) },
                            fold: { model.foldFlaws(of: thing.id) })
                    }
                    .padding(.top, 22)
                    .padding(.horizontal, 24)
                    .padding(.bottom, 24)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .id(id)
                let prompt = cardPromptThing(thing, groupMain: presenter.dockerGroup(thing.id)?.main)
                ActionBar(thing: thing, end: cardEndButton(for: thing, prompt: prompt, exists: exists, claude: claude))
            } else if let empty = panelEmptyTab(tab, state: presenter.screen.state, rows: rows) {
                let tabs = presenter.screen.tabs
                CalmPane(
                    tab: empty, link: emptyTabLink(from: empty, tabs: tabs).map { ($0, tabs[$0]?.count ?? 0) },
                    ignored: ignoredLinkCount(presenter.ignoredCount), choose: choose,
                    openIgnored: model.showIgnored)
            } else {
                Spacer(minLength: 0)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(PanelTheme.ink1)
    }
}
