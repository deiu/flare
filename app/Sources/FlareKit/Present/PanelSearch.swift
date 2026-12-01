import Foundation

// The search of the two-part panel (plan of the two-part panel, Task 8; M11,
// B10). As in the prototype, the search looks at the names of every update
// of the three tabs, the name that each row shows, and not at places: the
// words under the results say "Flare searches the names of all N updates".
// The results show in one list with the tab names as headings (B10), not in
// the reason groups of a tab, because a person who searches looks for one
// update by name and not by urgency. The search has its own selection, the
// preview (B10): at each change of the query it is the first result, as the
// prototype's `selectFirst`, and up, down and a click move it in the results.
// The preview is no selection of a tab: browsing changes no tab, no
// selection, no held result and no kept pane, so Escape goes back to the tab
// and its selection as they were. The first press that acts on the previewed
// update makes it the selection of its tab, closes the search, then acts
// (`commitPreview`), so every rule of R810 holds for the action.

/// panelSearch gives the updates that match `query`, by tab: a match is a
/// part of the name that the row of an update shows (`panelRowName`, so a
/// thing with no name is found by the words of its row), with no regard to
/// case. The Docker group is one row: it matches when its own name matches,
/// or the name of one of the entries that show (`groups`, B10), because a
/// person searches for the image and not for the word "Docker". The tabs come
/// in the order Urgent, High, Low, and the rows of a tab in the order of the
/// engine (`tabs`); a tab with no match is left out. A query of only spaces
/// is empty, and an empty query gives nothing.
func panelSearch(
    _ query: String, tabs: [UrgencyTab: [Thing.ID]], thing: (Thing.ID) -> Thing?,
    groups: (Thing.ID) -> ShownDockerGroup?
) -> [(tab: UrgencyTab, ids: [Thing.ID])] {
    let words = query.trimmingCharacters(in: .whitespaces)
    guard !words.isEmpty else { return [] }
    func matches(_ thing: Thing) -> Bool {
        panelRowName(thing).range(of: words, options: .caseInsensitive) != nil
    }
    return UrgencyTab.allCases.compactMap { tab in
        let ids = (tabs[tab] ?? []).filter { id in
            guard let found = thing(id) else { return false }
            return matches(found) || groups(id)?.entries.contains(where: matches) == true
        }
        return ids.isEmpty ? nil : (tab, ids)
    }
}

/// PanelSearchList is what the list shows for the search.
enum PanelSearchList {
    /// No search, or a search with an empty query: the list of the tab, as
    /// the prototype shows it under an empty field.
    case off
    /// The results, by tab.
    case results([(tab: UrgencyTab, ids: [Thing.ID])])
    /// Nothing matches: "No update has this name", with the count of all
    /// the updates that the search looked at (`total`).
    case noMatch(total: Int)
}

/// panelSearchList gives what the list shows for the search `query` (nil
/// while the search does not show): the results, or the words of no match
/// with the count of the updates of every tab, or the list of the tab for an
/// empty query.
func panelSearchList(
    _ query: String?, tabs: [UrgencyTab: [Thing.ID]], thing: (Thing.ID) -> Thing?,
    groups: (Thing.ID) -> ShownDockerGroup?
) -> PanelSearchList {
    guard let query, !query.trimmingCharacters(in: .whitespaces).isEmpty else { return .off }
    let results = panelSearch(query, tabs: tabs, thing: thing, groups: groups)
    return results.isEmpty ? .noMatch(total: tabs.values.reduce(0) { $0 + $1.count }) : .results(results)
}

extension Presenter {
    /// panelSearchList gives what the list shows for `query` over the
    /// updates of the shown scan, with the entries of the Docker group that
    /// show.
    func panelSearchList(_ query: String?) -> PanelSearchList {
        FlareKit.panelSearchList(query, tabs: screen.tabs, thing: thing, groups: dockerGroup)
    }
}

/// panelPreview gives the result that the search previews in `list`: the
/// pick (the first result of the words, `typeSearch`, or the result that the
/// person picked with up, down or a click) while it is still a result, else
/// the first result, and nil when the list shows no result (no search, an
/// empty query, or no match). A scan that adds a result above the pick does
/// not move the preview; a scan that takes the picked update out of the
/// results shows the first result, and `settlePanel` then makes that result
/// the pick, so a later scan neither moves it nor brings the old pick back.
func panelPreview(_ pick: Thing.ID?, in list: PanelSearchList) -> PanelKeyRow? {
    guard case .results(let results) = list else { return nil }
    let rows = results.flatMap { result in result.ids.map { PanelKeyRow(tab: result.tab, id: $0, result: true) } }
    return rows.first { $0.id == pick } ?? rows.first
}

/// panelSearchShows says whether the search field shows: the person opened
/// the search (`search`), the list column shows the updates, and the header
/// offers the search (`panelHeaderOffer`, only while the scan lists updates).
/// A search that is open when the scan has no list any more (the last update
/// was fixed) stays open in the model and shows again with the next list,
/// so no view has to close it.
func panelSearchShows(search: String?, list: PanelList, offer: PanelHeaderOffer) -> Bool {
    search != nil && list == .updates && offer.search
}

/// PanelSearchWords are the words of the search, from the prototype.
enum PanelSearchWords {
    /// The words in the empty field.
    static let placeholder = "Search every update"
    /// The title of a search that found nothing.
    static let noMatch = "No update has this name"
    /// The hint at the right side of the field: Escape closes the search,
    /// which also empties it (`pressEscape`, `PanelModel.closeSearch`), so
    /// "close" is the true word, not "clear".
    static let escapeHint = "Esc to close"

    /// The line under the title of a search that found nothing. The
    /// prototype says "all N updates"; for one update that is not English,
    /// so it names the one update.
    static func searched(_ total: Int) -> String {
        total == 1
            ? "Flare searches the name of 1 update." : "Flare searches the names of all \(total) updates."
    }
}
