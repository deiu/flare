import Foundation
import Testing

@testable import FlareKit

// Pure rules and panel walks for Advisories: grouping by area, safe external
// URL filtering, mixed-item quiet links, all-clear wording without an
// up-to-date claim, search in Advisories, selection preservation across mode
// switches and scan refreshes, keyboard navigation, and empty action bar.

private let advisoriesNow = Date(timeIntervalSince1970: 1_795_858_800)

private func advisoryJSON(
    key: String, thingID: String = "", area: String = "code", name: String = "path-router",
    version: String = "2.8.1", location: String = "package-lock.json", context: String = "atlas-web",
    reason: String = "The advisory does not list a fixed version yet.",
    flawID: String = "CVE-2026-1001", flawTitle: String = "Path traversal in path-router",
    url: String = "https://example.com/advisory/1001", confirmed: Bool? = nil
) -> [String: Any] {
    var flaw: [String: Any] = [
        "flaw": ["id": flawID, "title": flawTitle, "level": "high", "url": url],
        "reason": reason,
    ]
    if let confirmed { flaw["confirmed"] = confirmed }
    return [
        "key": key, "thing_id": thingID, "area": area, "name": name, "version": version,
        "location": location, "context": context, "flaws": [flaw],
    ]
}

private func makeAdvisory(
    key: String, thingID: String = "", area: String = "code", name: String = "path-router",
    version: String = "2.8.1", location: String = "package-lock.json", context: String = "atlas-web",
    reason: String = "The advisory does not list a fixed version yet.",
    flawID: String = "CVE-2026-1001", flawTitle: String = "Path traversal in path-router",
    url: String = "https://example.com/advisory/1001", confirmed: Bool? = nil
) throws -> Advisory {
    let data = try JSONSerialization.data(
        withJSONObject: advisoryJSON(
            key: key, thingID: thingID, area: area, name: name, version: version, location: location,
            context: context, reason: reason, flawID: flawID, flawTitle: flawTitle, url: url,
            confirmed: confirmed))
    return try JSONDecoder().decode(Advisory.self, from: data)
}

private func advisoryThingJSON(
    _ id: String, kind: String = "repo", name: String = "atlas-web", when: String = "today"
) -> [String: Any] {
    [
        "id": id, "place": kind == "repo" ? "code" : "mac", "kind": kind, "name": name,
        "location": kind == "repo" ? "/Users/example/dev/\(name)" : "/Applications/\(name).app",
        "when": when, "reason": ["code": "security_fix", "label": "Security fix"], "not_sure": false,
        "effort": ["code": "update", "label": "Update"],
        "action": ["type": "update_app", "title": "Update \(name)", "steps": [String]()],
        "flaws": 1, "critical": 0, "finding_keys": ["k|\(id)"],
    ]
}

private func advisoryOutput(
    things: [[String: Any]] = [], advisories: [[String: Any]] = [], ignored: [[String: Any]] = []
) throws -> ScanOutput {
    let body: [String: Any] = [
        "schema": 4, "generated": "2026-11-28T09:39:00Z",
        "things": things, "advisories": advisories, "ignored": ignored,
    ]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: body))
}

@Test func advisoriesGroupByAreaInCodeMacDockerOrderAndKeepUnknownAreas() throws {
    let items = [
        try makeAdvisory(key: "d1", area: "docker", name: "libssl", context: "api:latest"),
        try makeAdvisory(key: "c1", area: "code", name: "path-router", context: "atlas-web"),
        try makeAdvisory(key: "x1", area: "cloud", name: "agent", context: "cluster"),
        try makeAdvisory(key: "m1", area: "mac", name: "maple-cli", context: "Maple CLI"),
        try makeAdvisory(key: "c2", area: "code", name: "yaml-mini", context: "atlas-web"),
    ]
    let groups = advisoryGroups(items)
    #expect(groups.map(\.title) == ["Code", "Mac", "Docker", "Cloud"])
    #expect(groups.map { $0.advisories.map(\.key) } == [["c1", "c2"], ["m1"], ["d1"], ["x1"]])
}

@Test(arguments: [
    ("https link", "https://example.com/advisory/1", true),
    ("http link", "http://example.com/advisory/1", true),
    ("empty", "", false),
    ("file scheme", "file:///etc/passwd", false),
    ("javascript scheme", "javascript:alert(1)", false),
    ("missing host", "https:///no-host", false),
])
func advisoryURLOnlyAllowsSafeWebLinks(label: String, raw: String, allowed: Bool) throws {
    let advisory = try makeAdvisory(key: "a1", url: raw)
    #expect((advisoryURL(advisory.flaws[0]) != nil) == allowed, "\(label)")
}

@MainActor
@Test func anItemCountsEachFlawAndSearchesEveryFlaw() throws {
    var raw = advisoryJSON(key: "zoom", name: "zoom.us", flawID: "CVE-2026-2001", flawTitle: "First flaw")
    var second = raw["flaws"] as! [[String: Any]]
    second.append([
        "flaw": ["id": "CVE-2026-2002", "title": "Second flaw in the installer", "level": "high",
                 "url": "https://example.com/advisory/2002"],
        "reason": "The advisory does not list a fixed version yet.",
    ])
    raw["flaws"] = second
    let item = try JSONDecoder().decode(Advisory.self, from: JSONSerialization.data(withJSONObject: raw))
    #expect(item.flaws.count == 2)
    #expect(advisoryFlawCount([item]) == 2)
    #expect(advisorySearchMatches(item, query: "installer"))
    #expect(advisorySearchMatches(item, query: "CVE-2026-2002"))
    #expect(!advisorySearchMatches(item, query: "missing-word"))

    let presenter = Presenter()
    let output = try advisoryOutput(advisories: [raw])
    presenter.apply(.output(output), now: advisoriesNow)
    #expect(presenter.advisoryCount == 1)
}

@Test func allClearWithAdvisoriesNeverClaimsUpToDateAndHidesShieldArt() {
    let single = allClearWords(ignoredCount: 0, advisoryCount: 1, noCodeFolders: false)
    #expect(single.title == "Nothing to fix right now")
    #expect(single.line == "Flare is watching 1 advisory.")
    #expect(single.line?.localizedCaseInsensitiveContains("up to date") != true)
    #expect(allClearShowsArt(ignoredCount: 0, advisoryCount: 1) == false)

    let plural = allClearWords(ignoredCount: 2, advisoryCount: 4, noCodeFolders: true)
    #expect(plural.title == "Nothing to fix right now")
    #expect(plural.line == "Flare is watching 4 advisories.")
    #expect(allClearShowsArt(ignoredCount: 2, advisoryCount: 4) == false)

    // With neither advisories nor ignored updates, the normal art and words hold.
    #expect(allClearShowsArt(ignoredCount: 0, advisoryCount: 0) == true)
}

@Test func advisoryReasonTitleDefaultsToDoubtWhenConfirmedIsOmitted() throws {
    let omitted = try makeAdvisory(key: "a1")
    let omittedFlaw = try #require(omitted.flaws.first)
    #expect(omittedFlaw.confirmed == false)
    #expect(AdvisoryCopy.reasonTitle(confirmed: omittedFlaw.confirmed) == "Not sure if this affects you")

    let confirmed = try makeAdvisory(key: "a2", confirmed: true)
    let confirmedFlaw = try #require(confirmed.flaws.first)
    #expect(confirmedFlaw.confirmed == true)
    #expect(AdvisoryCopy.reasonTitle(confirmed: confirmedFlaw.confirmed) == "No upgrade target yet")
}

@Test func mixedItemsLinkToTheirMatchingAdvisoriesWithoutDuplicatingOpenDockerEntry() throws {
    let output = try advisoryOutput(
        things: [
            advisoryThingJSON("repo|/Users/example/dev/atlas-web", kind: "repo", name: "atlas-web"),
            advisoryThingJSON("app|/Applications/Notes.app", kind: "app", name: "Notes"),
        ],
        advisories: [
            advisoryJSON(key: "c1", thingID: "repo|/Users/example/dev/atlas-web", area: "code", name: "path-router"),
            advisoryJSON(key: "c2", thingID: "repo|/Users/example/dev/atlas-web", area: "code", name: "yaml-mini"),
        ])
    let repo = try #require(output.things.first { $0.kind == "repo" })
    let app = try #require(output.things.first { $0.kind == "app" })

    let repoLink = try #require(thingAdvisoryLink(for: repo, advisories: output.advisories))
    #expect(repoLink.count == 2)
    #expect(repoLink.firstKey == "c1")
    #expect(repoLink.words == "2 advisories in this project")
    #expect(thingAdvisoryLink(for: app, advisories: output.advisories) == nil)

    // Docker group: open entry owns all matches -> no duplicate group link;
    // when another entry is open, the group link surfaces the closed entry's advisory.
    let dockerURL = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let dockerOut = try decodeScanOutput(Data(contentsOf: dockerURL))
    let dockerThing = try #require(dockerOut.things.first { $0.kind == dockerGroupKind })
    let dockerGroup = try #require(dockerThing.docker)
    let shownGroup = try #require(shownDockerGroup(dockerGroup, hidden: [], now: advisoriesNow))
    #expect(shownGroup.entries.count >= 2)
    let firstEntry = shownGroup.entries[0]
    let secondEntry = shownGroup.entries[1]
    let dockerAdv = [try makeAdvisory(key: "dk1", thingID: firstEntry.id, area: "docker", name: "libssl")]

    let entryLink = try #require(dockerEntryAdvisoryLink(for: firstEntry, advisories: dockerAdv))
    #expect(entryLink.firstKey == "dk1")
    #expect(dockerEntryAdvisoryLink(for: secondEntry, advisories: dockerAdv) == nil)

    #expect(
        dockerGroupAdvisoryLink(
            for: dockerThing, group: shownGroup, openEntry: firstEntry.id, advisories: dockerAdv) == nil)
    let groupLink = try #require(
        dockerGroupAdvisoryLink(
            for: dockerThing, group: shownGroup, openEntry: secondEntry.id, advisories: dockerAdv))
    #expect(groupLink.count == 1)
    #expect(groupLink.firstKey == "dk1")
}

@MainActor
@Test func advisoriesModeSupportsKeysSearchLooksSelectionPreservationAndRefresh() throws {
    let presenter = Presenter()
    let model = PanelModel()
    let first = try advisoryOutput(
        things: [
            advisoryThingJSON("repo|web", kind: "repo", name: "atlas-web", when: "today"),
            advisoryThingJSON("app|mail", kind: "app", name: "Mail", when: "this_week"),
        ],
        advisories: [
            advisoryJSON(key: "d1", thingID: "docker|api", area: "docker", name: "openssl", context: "api:latest"),
            advisoryJSON(key: "c1", thingID: "repo|web", area: "code", name: "path-router", context: "atlas-web"),
            advisoryJSON(key: "m1", thingID: "mac|maple", area: "mac", name: "maple-cli", context: "Maple CLI"),
        ])
    presenter.apply(.output(first), now: advisoriesNow)
    settlePanel(model, presenter: presenter)
    model.select("app|mail", in: .high)

    // Entering Advisories from a mixed item jumps to its advisory and leaves
    // the tab selections intact.
    pressAdvisories(selecting: "m1", model: model, checks: nil)
    var sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.list == .advisories)
    #expect(sight.selectedAdvisory == "m1")
    #expect(sight.offer.search == true)
    #expect(sight.offer.advisories == true)
    if case .advisory(let shown) = sight.pane.shown {
        #expect(shown.key == "m1")
    } else {
        Issue.record("expected advisory pane for m1")
    }
    // Advisory pane has no action bar and no submit key.
    let bar = presenter.paneBar(
        sight.pane.shown, held: nil, checks: nil, canIgnore: true,
        end: { _, _ in .none }, reduceMotion: false, now: advisoriesNow)
    #expect(bar.isEmpty)
    #expect(panelSubmitKey(sight.pane) == nil)
    let barKeys = sight.keys.bar(bar)
    #expect(!PanelCommand.ignore.isEnabled(barKeys))
    #expect(!PanelCommand.checkAgain.isEnabled(barKeys))
    #expect(!PanelCommand.mainButton.isEnabled(barKeys))

    // Up and Down step in grouped order: Code (c1), Mac (m1), Docker (d1).
    pressKey(.up, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.selectedAdvisory == "c1")

    pressKey(.down, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    pressKey(.down, sight: presenter.panelSight(model: model, held: nil, notice: false), model: model, checks: nil,
             presenter: presenter, effects: PanelKeyEffects())
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.selectedAdvisory == "d1")

    // Search inside Advisories stays in Advisories, filters groups, and
    // Escape closes search before leaving Advisories, restoring selection.
    pressKey(.search, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    typeSearch("maple", model: model, presenter: presenter)
    sight = presenter.panelSight(model: model, held: nil, notice: false, searchFocused: true)
    #expect(sight.list == .advisories)
    #expect(sight.searchShows == true)
    #expect(sight.selectedAdvisory == "m1")

    typeSearch("no-such-pkg", model: model, presenter: presenter)
    sight = presenter.panelSight(model: model, held: nil, notice: false, searchFocused: true)
    #expect(sight.keyRows.isEmpty)
    if case .nothing = sight.pane.shown {} else { Issue.record("expected empty pane for unmatched advisory search") }

    // Escape closes search -> returns to full Advisories with d1 still selected.
    pressKey(.escape, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.list == .advisories)
    #expect(sight.searchShows == false)
    #expect(sight.selectedAdvisory == "d1")

    // Status and Settings cover Advisories cleanly; Escape unwinds in order.
    pressStatusItem(model: model)
    pressSettingsItem(model: model)
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.settingsShows == true)
    #expect(sight.selectedAdvisory == nil)
    pressKey(.escape, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    #expect(sight.settingsShows == false)
    #expect(sight.list == .advisories)
    #expect(sight.selectedAdvisory == "d1")

    // Leaving panel preserves Advisories mode and selectedAdvisory.
    leavePanel(model: model, checks: nil)
    #expect(model.mode == .advisories)
    #expect(model.selectedAdvisory == "d1")

    // Refresh that removes d1 steps to its neighbour (m1); refresh with 0
    // advisories leaves Advisories automatically back to updates.
    let withoutD1 = try advisoryOutput(
        things: [
            advisoryThingJSON("repo|web", kind: "repo", name: "atlas-web", when: "today"),
            advisoryThingJSON("app|mail", kind: "app", name: "Mail", when: "this_week"),
        ],
        advisories: [
            advisoryJSON(key: "c1", thingID: "repo|web", area: "code", name: "path-router", context: "atlas-web"),
            advisoryJSON(key: "m1", thingID: "mac|maple", area: "mac", name: "maple-cli", context: "Maple CLI"),
        ])
    presenter.apply(.output(withoutD1), now: advisoriesNow)
    settlePanel(model, presenter: presenter)
    #expect(model.mode == .advisories)
    #expect(model.selectedAdvisory == "m1")

    // Escape leaves Advisories back to Updates with tab selections preserved.
    sight = presenter.panelSight(model: model, held: nil, notice: false)
    pressKey(.escape, sight: sight, model: model, checks: nil, presenter: presenter, effects: PanelKeyEffects())
    #expect(model.mode == .updates)
    #expect(model.selected[.urgent] == "repo|web")
    #expect(model.selected[.high] == "app|mail")

    // Re-enter Advisories, then a scan clears all advisories -> exits back to updates.
    pressAdvisories(model: model, checks: nil)
    #expect(model.mode == .advisories)
    let none = try advisoryOutput(
        things: [advisoryThingJSON("repo|web", kind: "repo", name: "atlas-web", when: "today")],
        advisories: [])
    presenter.apply(.output(none), now: advisoriesNow)
    settlePanel(model, presenter: presenter)
    #expect(model.mode == .updates)
    #expect(model.selectedAdvisory == nil)
}
