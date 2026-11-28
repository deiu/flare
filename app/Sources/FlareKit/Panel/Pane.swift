import SwiftUI

// The pane of the panel (prototype `.pane`): the fix of the selected update.
// Its parts scroll as one, 18 points apart, with the prototype's padding of
// 22, 24 and 24 points, and the action bar stays at the bottom. In Task 1 it
// draws the pane of one app; Task 3 adds the other parts and Task 4 the
// results of the buttons.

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
                        ReasonBox(thing: thing, sentence: presenter.sentence(for: thing.reason.code))
                        FixSection(thing: thing)
                        FlawList(thing: thing)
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
