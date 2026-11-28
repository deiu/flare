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
    let exists: (String) -> Bool
    let claude: EditorApp?

    var body: some View {
        let tab = presenter.shownTab
        let ids = presenter.screen.tabs[tab] ?? []
        VStack(spacing: 0) {
            if let id = model.selected[tab], let thing = presenter.thing(id) {
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        PaneHeader(thing: thing, eyebrow: paneEyebrow(tab: tab, index: ids.firstIndex(of: id)))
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
            } else {
                Spacer(minLength: 0)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(PanelTheme.ink1)
    }
}
