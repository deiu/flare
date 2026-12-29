import Foundation

// Rules and copy for the Advisories view: findings with no upgrade to run
// (unverified, or confirmed with no upgrade target) and excluded from
// `things`. Views read these pure rules and never reclassify findings or
// inspect raw strings on their own.

/// Fixed wording shared by the Advisories list, neutral detail pane and all
/// clear state.
enum AdvisoryCopy {
    static let listNote = "Nothing to update yet. Flare checks again when the data changes."
    static let readAdvisory = "Read advisory"
    static let viewAdvisories = "View advisories"

    /// advisoryHeading is the heading of the flaws in the pane of an item.
    static func advisoryHeading(count: Int) -> String {
        count == 1 ? "Advisory" : "Advisories"
    }

    /// reasonTitle is the short label in the advisory reason box: a confirmed
    /// flaw with no upgrade target yet, or doubt about the match (the safe
    /// default when older outputs omit `confirmed`).
    static func reasonTitle(confirmed: Bool) -> String {
        confirmed ? "No upgrade target yet" : "Not sure if this affects you"
    }

    static func allClearLine(count: Int) -> String {
        if count == 1 {
            return "Flare is watching 1 advisory."
        }
        return "Flare is watching \(count) advisories."
    }
}

/// AdvisoryGroup is one area section in the Advisories list (Code, Mac,
/// Docker, or any future area the engine reports).
struct AdvisoryGroup: Identifiable {
    let id: String
    let title: String
    let advisories: [Advisory]
}

/// advisoriesLinkCount gives the number for the quiet "Advisories N" link, or
/// nil when there are no advisories to show.
func advisoriesLinkCount(_ count: Int) -> Int? {
    count > 0 ? count : nil
}

/// The preferred display order of known areas in the Advisories list.
private let advisoryAreaOrder = ["code", "mac", "docker"]

/// advisoryAreaKey normalises an area code for grouping.
func advisoryAreaKey(_ area: String) -> String {
    let clean = area.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    return clean.isEmpty ? "other" : clean
}

/// advisoryAreaTitle gives the section heading for an advisory area code.
func advisoryAreaTitle(_ area: String) -> String {
    switch advisoryAreaKey(area) {
    case "code": "Code"
    case "mac": "Mac"
    case "docker": "Docker"
    case "other": "Other"
    case let other: other.prefix(1).uppercased() + other.dropFirst()
    }
}

/// advisoryTileKind maps an advisory area to the generic `GlyphTile` kind so
/// advisory rows and headers use neutral area tiles without inventing colors.
func advisoryTileKind(for area: String) -> String {
    switch advisoryAreaKey(area) {
    case "code": "repo"
    case "mac": "runtime"
    case "docker": "docker"
    default: "app"
    }
}

/// advisoryFlawCount is the number of flaws in the items, which is the number
/// of advisories that the counts and links name.
func advisoryFlawCount(_ advisories: [Advisory]) -> Int {
    advisories.reduce(0) { $0 + $1.flaws.count }
}

/// advisoryGroups buckets advisories by area in deterministic order (Code,
/// Mac, Docker, then any unknown area in first-seen order), omitting empty
/// groups and preserving the engine's order inside each area.
func advisoryGroups(_ advisories: [Advisory]) -> [AdvisoryGroup] {
    var byArea: [String: [Advisory]] = [:]
    var extraOrder: [String] = []
    for advisory in advisories {
        let key = advisoryAreaKey(advisory.area)
        if byArea[key] == nil, !advisoryAreaOrder.contains(key) {
            extraOrder.append(key)
        }
        byArea[key, default: []].append(advisory)
    }
    return (advisoryAreaOrder + extraOrder).compactMap { key in
        guard let list = byArea[key], !list.isEmpty else { return nil }
        return AdvisoryGroup(id: key, title: advisoryAreaTitle(key), advisories: list)
    }
}

/// AdvisorySearchList is what the Advisories list shows while the search
/// field is open.
enum AdvisorySearchList {
    case off
    case results([AdvisoryGroup])
    case noMatch

    /// Ordered keys across all matching area groups.
    var keys: [Advisory.ID] {
        switch self {
        case .results(let groups): groups.flatMap { $0.advisories.map(\.key) }
        case .off, .noMatch: []
        }
    }
}

/// advisorySearchMatches says whether an advisory item matches the search
/// words: every space-separated word must appear, ignoring case, in its name,
/// context, location, or in the title or ID of one of its flaws.
func advisorySearchMatches(_ advisory: Advisory, query: String) -> Bool {
    let words = query.split(whereSeparator: \.isWhitespace).map(String.init)
    guard !words.isEmpty else { return true }
    let fields = [advisory.name, advisory.context, advisory.location]
        + advisory.flaws.flatMap { [$0.flaw.title, $0.flaw.id] }
    return words.allSatisfy { word in
        fields.contains { $0.localizedCaseInsensitiveContains(word) }
    }
}

/// advisorySearchList gives the filtered area groups for `query`, or `.off`
/// when the query has no non-space characters.
func advisorySearchList(_ query: String?, advisories: [Advisory]) -> AdvisorySearchList {
    guard let query, !query.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else {
        return .off
    }
    let matched = advisories.filter { advisorySearchMatches($0, query: query) }
    let groups = advisoryGroups(matched)
    return groups.isEmpty ? .noMatch : .results(groups)
}

/// advisoryPreview gives the advisory key shown while searching advisories:
/// `pick` while it still matches, else the first matching advisory, or nil
/// when nothing matches.
func advisoryPreview(_ pick: Advisory.ID?, in list: AdvisorySearchList) -> Advisory.ID? {
    let keys = list.keys
    if let pick, keys.contains(pick) { return pick }
    return keys.first
}

/// advisoryTitle gives the primary label of an advisory row and pane header,
/// falling back cleanly so a row is never blank if a field is empty.
func advisoryTitle(_ advisory: Advisory) -> String {
    if !advisory.name.isEmpty { return advisory.name }
    if !advisory.context.isEmpty { return advisory.context }
    return advisory.flaws.first?.flaw.id ?? ""
}

/// advisoryRowContext gives the quiet trailing context of an advisory row
/// (for example the repo name), or nil when it is empty or duplicates the row
/// title.
func advisoryRowContext(_ advisory: Advisory) -> String? {
    guard !advisory.context.isEmpty, advisory.context != advisoryTitle(advisory) else { return nil }
    return advisory.context
}

/// advisorySubtitle gives the header subtitle of the advisory pane: the
/// context (when distinct from the title) and installed version joined by a
/// middle dot, or nil when both are empty.
func advisorySubtitle(_ advisory: Advisory) -> String? {
    var parts: [String] = []
    if let context = advisoryRowContext(advisory) {
        parts.append(context)
    }
    if !advisory.version.isEmpty {
        parts.append(advisory.version)
    }
    return parts.isEmpty ? nil : parts.joined(separator: " · ")
}

/// AdvisoryFact is one installed-detail row in the neutral advisory pane.
struct AdvisoryFact: Equatable, Identifiable {
    let id: String
    let label: String
    let value: String
}

/// advisoryFacts gives the installed details shown in the advisory pane,
/// omitting any field the engine did not populate.
func advisoryFacts(_ advisory: Advisory) -> [AdvisoryFact] {
    var facts: [AdvisoryFact] = []
    if !advisory.version.isEmpty {
        facts.append(AdvisoryFact(id: "version", label: "Installed version", value: advisory.version))
    }
    if !advisory.location.isEmpty {
        facts.append(AdvisoryFact(id: "location", label: "Found in", value: advisory.location))
    }
    return facts
}

/// advisoryURL validates the flaw's advisory URL through the same safe http(s)
/// check as flaw links (`webLink`), so non-web schemes never open.
func advisoryURL(_ item: AdvisoryFlaw) -> URL? {
    webLink(item.flaw.url)
}

/// ThingAdvisoryLink is the quiet link on a mixed update pane that jumps
/// straight to that item's advisories.
struct ThingAdvisoryLink: Equatable {
    let count: Int
    let firstKey: Advisory.ID
    let words: String
}

/// thingAdvisoryLink gives the quiet link for a non-Docker update whose
/// `thing.id` also has advisories, or nil when it has none.
func thingAdvisoryLink(for thing: Thing, advisories: [Advisory]) -> ThingAdvisoryLink? {
    guard thing.kind != dockerGroupKind else { return nil }
    let matches = advisories.filter { $0.thingID == thing.id }
    guard let first = matches.first else { return nil }
    let count = advisoryFlawCount(matches)
    let noun = count == 1 ? "advisory" : "advisories"
    let place: String
    switch thing.kind {
    case "repo": place = "in this project"
    case "app": place = "for this app"
    default: place = "for this item"
    }
    return ThingAdvisoryLink(count: count, firstKey: first.key, words: "\(count) \(noun) \(place)")
}

/// dockerEntryAdvisoryLink gives the quiet link inside an open Docker entry
/// when advisories share its entry ID.
func dockerEntryAdvisoryLink(for entry: Thing, advisories: [Advisory]) -> ThingAdvisoryLink? {
    let matches = advisories.filter { $0.thingID == entry.id }
    guard let first = matches.first else { return nil }
    let count = advisoryFlawCount(matches)
    let noun = count == 1 ? "advisory" : "advisories"
    return ThingAdvisoryLink(count: count, firstKey: first.key, words: "\(count) \(noun) for this item")
}

/// dockerGroupAdvisoryLink gives a group-level quiet link for the Docker
/// group pane when entries (or the group itself) have advisories that are not
/// already all shown inside the currently open entry.
func dockerGroupAdvisoryLink(
    for thing: Thing, group: ShownDockerGroup, openEntry: Thing.ID?, advisories: [Advisory]
) -> ThingAdvisoryLink? {
    let entryIDs = Set(group.entries.map(\.id))
    let groupMatches = advisories.filter { $0.thingID == thing.id || entryIDs.contains($0.thingID) }
    guard let first = groupMatches.first else { return nil }
    if let openEntry {
        let openCount = advisoryFlawCount(groupMatches.filter { $0.thingID == openEntry })
        if openCount == advisoryFlawCount(groupMatches) { return nil }
    }
    let count = advisoryFlawCount(groupMatches)
    let noun = count == 1 ? "advisory" : "advisories"
    return ThingAdvisoryLink(count: count, firstKey: first.key, words: "\(count) \(noun) in these Docker items")
}
