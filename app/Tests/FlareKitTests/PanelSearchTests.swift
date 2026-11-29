import Foundation
import Testing

@testable import FlareKit

// The search of the two-part panel (plan of the two-part panel, Task 8; M11,
// B10): a part of the name that the row of an update shows, with no regard
// to case, over the three tabs in their order, and the Docker group found by
// its own name or the name of one of its entries; the place is not searched.
// The names are generic, because the fixture's paths are under /tmp
// (inventory-stays-on-the-mac).

/// searchApp makes a generic app of the list. Its place is "Place<N>.app",
/// so no place holds the name of its app, and a search that matched places
/// in place of names would find nothing here. An app with no name has the
/// title of its action in its row (`panelRowName`).
private func searchApp(
    _ id: String, name: String, place: String? = nil, when: String, title: String? = nil
) -> [String: Any] {
    [
        "id": id, "place": "mac", "kind": "app", "name": name,
        "location": place ?? "/Applications/Place\(id.count).app", "when": when,
        "reason": ["code": "security_fix", "label": "Security fix"], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": title ?? "Update \(name)", "steps": ["Open it, then update it."]],
        "flaws": 1, "critical": 0,
    ]
}

/// searchPresenter shows the Docker fixture (its group "Docker images" in
/// the Urgent tab, with the entries "web:1" in the containers "api, api-old",
/// "worker:1" of a Dockerfile and "db:1") and generic apps in each tab, in
/// the engine's order: "Example Chat" is in the place "Talk.app", an app
/// with no name shows "Update Example Viewer" in its row, and in the Low tab
/// "Example Zeta" comes before "Example Alpha".
@MainActor
func searchPresenter() throws -> Presenter {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    things += [
        searchApp("app|notes", name: "Example Notes", when: "today"),
        searchApp("app|chat", name: "Example Chat", place: "/Applications/Talk.app", when: "today"),
        searchApp("app|editor", name: "Example Editor", when: "this_week"),
        searchApp("app|viewer", name: "", when: "this_week", title: "Update Example Viewer"),
        searchApp("app|zeta", name: "Example Zeta", when: "later"),
        searchApp("app|alpha", name: "Example Alpha", when: "later"),
    ]
    json["things"] = things
    let output = try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
    let presenter = Presenter()
    presenter.apply(.output(output), now: output.generated.addingTimeInterval(60))
    return presenter
}

@MainActor
@Test(arguments: [
    "name", "not the place", "the row of a thing with no name", "case", "the group by its own name",
    "an entry finds the group", "no match", "empty query", "tab order",
])
func theSearchFindsUpdatesByTheNameOfTheirRow(row: String) throws {
    let presenter = try searchPresenter()
    func found(_ query: String) -> [String] {
        panelSearch(query, tabs: presenter.screen.tabs, thing: presenter.thing, groups: presenter.dockerGroup)
            .map { "\($0.tab.title): \($0.ids.joined(separator: " "))" }
    }
    switch row {
    case "name":
        #expect(found("Notes") == ["Urgent: app|notes"])
    case "not the place":
        // "Talk" is only in the place of "Example Chat", and "api-old" only
        // in the place of a Docker entry (its containers).
        #expect(found("Talk").isEmpty)
        #expect(found("api-old").isEmpty)
    case "the row of a thing with no name":
        #expect(found("Viewer") == ["High: app|viewer"])
    case "case":
        #expect(found("eXAMPLE eDITOR") == ["High: app|editor"])
    case "the group by its own name":
        // No entry has "Docker" in its name.
        #expect(found("Docker") == ["Urgent: docker"])
    case "an entry finds the group":
        #expect(found("worker") == ["Urgent: docker"])
        #expect(found("db:1") == ["Urgent: docker"])
    case "no match":
        #expect(found("nothing like this").isEmpty)
        guard case .noMatch(let total) = presenter.panelSearchList("nothing like this") else {
            Issue.record("a search with no match must say so")
            return
        }
        // Every update of the three tabs; the group counts as one.
        #expect(total == 7)
    case "empty query":
        #expect(found("").isEmpty)
        #expect(found("   ").isEmpty)
        for query in [nil, "", "   "] as [String?] {
            guard case .off = presenter.panelSearchList(query) else {
                Issue.record("an empty search must show the list of the tab: \(String(describing: query))")
                continue
            }
        }
    default:
        // Urgent, High, Low, and the engine's order inside a tab, not the
        // order of the names.
        #expect(
            found("example") == [
                "Urgent: app|notes app|chat", "High: app|editor app|viewer", "Low: app|zeta app|alpha",
            ])
        guard case .results(let results) = presenter.panelSearchList("example") else {
            Issue.record("a search with matches must give them")
            return
        }
        #expect(results.map(\.tab) == [.urgent, .high, .low])
    }
}

// The field of the search shows only while the person opened it, in the
// list of updates, while the header offers it; a search left open when the
// scan has no list any more shows again with the next list.
@Test(arguments: ["closed", "open", "the Ignored list", "no search offered"])
func theSearchFieldShowsOnlyInTheListOfUpdates(row: String) {
    let offer = PanelHeaderOffer(search: true, scan: true, ignored: false)
    switch row {
    case "closed":
        #expect(!panelSearchShows(search: nil, list: .updates, offer: offer))
    case "open":
        #expect(panelSearchShows(search: "", list: .updates, offer: offer))
        #expect(panelSearchShows(search: "web", list: .updates, offer: offer))
    case "the Ignored list":
        #expect(!panelSearchShows(search: "web", list: .ignored, offer: offer))
    default:
        let none = PanelHeaderOffer(search: false, scan: true, ignored: false)
        #expect(!panelSearchShows(search: "web", list: .updates, offer: none))
        #expect(!panelSearchShows(search: "web", list: .allClear, offer: offer))
    }
}
