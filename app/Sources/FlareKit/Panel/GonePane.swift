import SwiftUI

// The pane of a gone result (Part B row 18; R734, M13): the update that the
// person chose left the list, and no row is selected until the person
// presses "Next" or selects a row. The header of the update shows when the
// app kept it as it was shown (`Presenter.lastShown`), as the pane of a held
// fixed result shows its snapshot (`#fixed`); then the words of
// `goneResult` (`paneGone`). The pane puts the action bar of `goneActions`
// under it, with the small note between them. Its "Check again" runs as from
// the old gone view, with no tab, so its result shows here and is not held
// (R734).

/// GonePane is the pane of an update that the last scan no longer lists.
struct GonePane: View {
    /// The update as the person last saw it, or nil when the app never saw
    /// it listed.
    let shown: Thing?
    let results: [PaneResult]

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                if let shown {
                    // A gone update has no editor button: its pane shows
                    // only what happened, so a repo keeps its Dependabot
                    // link of `paneLinks`.
                    PaneHeader(thing: shown, eyebrow: nil, links: paneLinks(shown))
                }
                ForEach(Array(results.enumerated()), id: \.offset) { _, result in
                    CheckBanner(result: result)
                }
            }
            // The prototype's padding of 22 and 24, less the margins of
            // the fades (`scrollEdgeFade`), which hold the rest of it.
            .padding(.top, 22 - ScrollFade.topHeight)
            .padding(.horizontal, 24)
            .padding(.bottom, 24 - ScrollFade.bottomHeight)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .scrollEdgeFade()
    }
}
