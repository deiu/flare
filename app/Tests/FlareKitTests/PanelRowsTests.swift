import Foundation
import Testing

@testable import FlareKit

// The small rules of the rows and the pane of the two-part panel: the tone of
// a reason (O7, B6), the label over the title of the pane (O2), and the rules
// of the list column (Task 2): the groups with a held result in its place,
// the end of a row, the progress line, the Ignored rows and the empty tab.

/// reasonThing makes a thing with this reason code and doubt.
private func reasonThing(
    _ code: String, notSure: Bool = false, id: String = "x", kind: String = "app", effort: String = "update"
) throws -> Thing {
    let json = """
        {"id": "\(id)", "place": "mac", "kind": "\(kind)", "name": "Example", "location": "/Applications/Example.app",
         "when": "today", "reason": {"code": "\(code)", "label": "words of \(code)"}, "not_sure": \(notSure),
         "effort": {"code": "\(effort)", "label": "words"},
         "action": {"type": "update_app", "title": "Update Example"}, "flaws": 1, "critical": 0}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

/// Item names one thing of a table row: its ID, its reason code and its kind.
private struct Item: Sendable {
    let id: String
    let code: String
    var kind = "app"

    func thing() throws -> Thing { try reasonThing(code, id: id, kind: kind) }
}

private func item(_ id: String, _ code: String, kind: String = "app") -> Item {
    Item(id: id, code: code, kind: kind)
}

@Test(arguments: [
    ("exploited", "exploited", false, PanelTone.attack),
    ("malicious", "malicious", false, .attack),
    ("critical", "critical", false, .critical),
    ("a critical flaw in a dev dependency", "critical_dev", false, .critical),
    ("reachable", "reachable", false, .calm),
    ("a thing in doubt with an exploited code", "exploited", true, .calm),
    ("an unknown code", "something_new", false, .calm),
])
func onlyAThreatGivesTheReasonAColor(name: String, code: String, notSure: Bool, want: PanelTone) throws {
    #expect(panelTone(of: try reasonThing(code, notSure: notSure)) == want, "\(name)")
}

@Test(arguments: [
    ("the first row of the Urgent tab", UrgencyTab.urgent, 0 as Int?, cardLabel(tab: .urgent, index: 0) as String?),
    ("the second row of the Urgent tab", .urgent, 1, nil),
    ("the first row of the High tab", .high, 0, nil),
    ("a thing that the Urgent tab does not list", .urgent, nil, nil),
])
func onlyTheFirstUrgentRowHasTheEyebrow(name: String, tab: UrgencyTab, index: Int?, want: String?) {
    #expect(paneEyebrow(tab: tab, index: index) == want, "\(name)")
}

// The heading of a group takes the tone of the group's sign code (O7, B6),
// not of the engine code of its first thing. `onlyAThreatGivesTheReasonAColor`
// holds the mapping of each code; these rows show only that the group decides:
// a thing in doubt is in the calm "Not sure" group whatever its engine code,
// and a plain group of a threat keeps its color.
@Test(arguments: [
    ("the group of an exploited thing", "exploited", false, PanelTone.attack),
    ("the Not sure group of an exploited thing", "exploited", true, .calm),
])
func onlyTheThreatHeadingsHaveAColor(name: String, code: String, notSure: Bool, want: PanelTone) throws {
    let groups = wholeListGroups([try reasonThing(code, notSure: notSure)])
    #expect(groups.count == 1, "\(name)")
    #expect(panelTone(of: try #require(groups.first)) == want, "\(name)")
}

/// Held names a held result of a table row: its snapshot, the tab of the
/// press, its outcome, and its ID when it differs from the ID of the
/// snapshot (a result under a new ID).
private struct Held: Sendable {
    let item: Item
    var tab = UrgencyTab.urgent
    var outcome = CheckOutcome.fixed
    var id: String? = nil

    func card() throws -> HeldCard {
        let snapshot = try item.thing()
        return HeldCard(id: id ?? snapshot.id, snapshot: snapshot, outcome: outcome, tab: tab)
    }
}

/// press is a press of "Check again" on `row`, which checked `checked`.
private func press(
    _ row: String, at index: Int?, checked: String? = nil, tab: UrgencyTab = .urgent
) -> PanelPress {
    PanelPress(tab: tab, row: row, checked: checked ?? row, index: index)
}

/// GroupRow is one row of the table of `panelGroups`.
private struct GroupRow: Sendable, CustomTestStringConvertible {
    let name: String
    var tab = UrgencyTab.urgent
    var state = Screen.State.things
    let things: [Item]
    var held: Held? = nil
    var press: PanelPress? = nil
    /// The IDs of each group, in order.
    let want: [[Thing.ID]]

    var testDescription: String { name }
}

// The engine order and the order of the groups differ in most rows (an
// exploited thing after a critical one), so a put back into the engine order,
// at the first place or at the last place, fails.
private let groupRows: [GroupRow] = [
    GroupRow(
        name: "no held result changes nothing",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        want: [["a", "b"], ["x"]]),
    GroupRow(
        name: "a fixed thing at index 2 comes back at index 2 of the groups",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited"), item("d", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("c", at: 2),
        want: [["a", "b", "c", "d"], ["x"]]),
    GroupRow(
        name: "a held thing comes back at its place inside a group that starts later",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited"), item("z", "critical")],
        held: Held(item: item("y", "critical")), press: press("y", at: 3),
        want: [["a", "b"], ["x", "y", "z"]]),
    GroupRow(
        name: "a place before its group gives the start of its group",
        things: [item("a", "exploited"), item("b", "exploited"), item("x", "critical")],
        held: Held(item: item("y", "critical")), press: press("y", at: 0),
        want: [["a", "b"], ["y", "x"]]),
    GroupRow(
        name: "a held thing whose group left comes back as a group of its own at its place",
        things: [item("a", "exploited"), item("e", "critical"), item("f", "reachable")],
        held: Held(item: item("c", "malicious")), press: press("c", at: 1),
        want: [["a"], ["c"], ["e"], ["f"]]),
    GroupRow(
        name: "a thing that left the list comes back at its place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .leftList), press: press("c", at: 1),
        want: [["a", "c", "b"]]),
    GroupRow(
        name: "a thing that is not fixed and moved to another tab comes back at its place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 2)), press: press("c", at: 1),
        want: [["a", "c", "b"]]),
    GroupRow(
        name: "a held thing with no press goes last in its group",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a press of another tab is no place",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0, tab: .high),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a press of another check is no place",
        things: [item("a", "exploited"), item("x", "critical"), item("b", "exploited")],
        held: Held(item: item("c", "exploited")), press: press("z", at: 0),
        want: [["a", "b", "c"], ["x"]]),
    GroupRow(
        name: "a held result of another tab changes nothing",
        tab: .high, things: [item("h1", "reachable"), item("h2", "security_fix")],
        held: Held(item: item("c", "reachable")), press: press("c", at: 0),
        want: [["h1"], ["h2"]]),
    GroupRow(
        name: "a held thing that is still listed is not added twice",
        things: [item("a", "exploited"), item("c", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1)), press: press("c", at: 0),
        want: [["a", "c"]]),
    GroupRow(
        name: "a result under a new ID that the tab lists adds nothing",
        things: [item("a", "exploited"), item("c2", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), press: press("c", at: 1),
        want: [["a", "c2"]]),
    GroupRow(
        name: "a result under a new ID that the tab does not list comes back under that ID, with no place",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), press: press("c", at: 1),
        want: [["a", "b", "c2"]]),
    GroupRow(
        name: "no held row comes back over an engine that needs an update",
        state: .needsUpdate, things: [],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0),
        want: []),
    GroupRow(
        name: "a held row comes back over the all clear state",
        state: .allClear, things: [],
        held: Held(item: item("c", "exploited")), press: press("c", at: 0),
        want: [["c"]]),
    GroupRow(
        name: "a held Docker entry keeps the group row",
        things: [item("a", "exploited"), item("docker", "exploited", kind: "docker"), item("x", "critical")],
        held: Held(item: item("entry", "exploited", kind: "docker_entry")),
        press: press("docker", at: 1, checked: "entry"),
        want: [["a", "docker"], ["x"]]),
    GroupRow(
        name: "a held Docker entry whose group left comes back at the place of the group row",
        things: [item("a", "exploited"), item("b", "exploited")],
        held: Held(item: item("entry", "exploited", kind: "docker_entry")),
        press: press("docker", at: 1, checked: "entry"),
        want: [["a", "entry", "b"]]),
]

@Test(arguments: groupRows)
private func theGroupsPutTheHeldThingBackAtItsPlace(row: GroupRow) throws {
    let things = try row.things.map { try $0.thing() }
    let groups = panelGroups(
        tab: row.tab, things: things, held: try row.held?.card(), press: row.press, state: row.state)
    #expect(groups.map(\.ids) == row.want)
}

/// SelectionRow is one row of the table of `panelSelection`.
private struct SelectionRow: Sendable, CustomTestStringConvertible {
    let name: String
    var tab = UrgencyTab.urgent
    var state = Screen.State.things
    let selected: Thing.ID?
    var held: Held? = nil
    let rows: [Thing.ID]
    let want: Thing.ID?

    var testDescription: String { name }
}

// While a held result draws, its row is the selection of its tab (R800).
private let selectionRows: [SelectionRow] = [
    SelectionRow(name: "no held result gives the model's selection", selected: "b", rows: ["a", "b"], want: "b"),
    SelectionRow(
        name: "a held result of this tab is the selection", selected: "d",
        held: Held(item: item("c", "exploited")), rows: ["a", "c", "d"], want: "c"),
    SelectionRow(
        name: "a held result under a new ID selects the row of that ID", selected: "a",
        held: Held(item: item("c", "exploited"), outcome: .notFixed(count: 1), id: "c2"), rows: ["a", "c2"],
        want: "c2"),
    SelectionRow(
        name: "a held result of another tab leaves the selection of this tab", tab: .high, selected: "h1",
        held: Held(item: item("c", "exploited")), rows: ["h1", "c"], want: "h1"),
    SelectionRow(
        name: "a held result over an engine that needs an update is no selection", state: .needsUpdate,
        selected: nil, held: Held(item: item("c", "exploited")), rows: ["c"], want: nil),
    SelectionRow(
        name: "a held Docker entry whose group row is listed keeps the group row", selected: "docker",
        held: Held(item: item("entry", "exploited", kind: "docker_entry")), rows: ["a", "docker"], want: "docker"),
]

@Test(arguments: selectionRows)
private func aHeldResultIsTheSelectionOfItsTab(row: SelectionRow) throws {
    let selection = panelSelection(
        tab: row.tab, selected: row.selected, held: try row.held?.card(), state: row.state, rows: row.rows)
    #expect(selection == row.want)
}

// A row never reads blank: a thing with no name shows the words of
// `rowTitle`, as the old rows do.
@Test(arguments: [
    ("a thing with a name shows its name", "Example", "Example"),
    ("a thing with no name shows its title", "", "Update Example"),
])
func aRowShowsItsNameOrItsTitle(name: String, thingName: String, want: String) throws {
    let json = """
        {"id": "x", "place": "mac", "kind": "app", "name": "\(thingName)", "location": "",
         "when": "today", "reason": {"code": "exploited", "label": "words"}, "not_sure": false,
         "effort": {"code": "update", "label": "words"},
         "action": {"type": "update_app", "title": "Update Example"}, "flaws": 1, "critical": 0}
        """
    let thing = try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
    #expect(panelRowName(thing) == want, "\(name)")
}

// The end of a row: the short effort of the thing, or of the main entry for
// the Docker group (R571), and "Fixed" only on the row of a held fixed thing,
// which is the row of `held.id`, not of the ID of its snapshot.
@Test(arguments: [
    ("a thing shows its short effort", "app", nil as String?, nil as CheckOutcome?, "x", "x", PanelRowEnd.effort("A few min")),
    ("the Docker group shows the effort of its main entry", "docker", "pull", nil, "x", "x", .effort("Pull")),
    ("the row of a held fixed thing says Fixed", "app", nil, .fixed, "x", "x", .fixed),
    ("a held thing that is not fixed keeps its effort", "app", nil, .notFixed(count: 2), "x", "x", .effort("A few min")),
    ("a held fixed Docker entry does not mark the group row", "docker", "pull", .fixed, "entry", "entry", .effort("Pull")),
    ("the row of the held ID says Fixed, also when the snapshot has another ID", "app", nil, .fixed, "x", "old", .fixed),
    ("the row of the snapshot ID of a result under a new ID keeps its effort", "app", nil, .fixed, "new", "x", .effort("A few min")),
])
func eachRowEndsWithItsEffortOrFixed(
    name: String, kind: String, mainEffort: String?, outcome: CheckOutcome?, heldID: String, snapshotID: String,
    want: PanelRowEnd
) throws {
    let thing = try reasonThing("exploited", id: "x", kind: kind)
    let main = try mainEffort.map { try reasonThing("exploited", id: "entry", kind: "docker_entry", effort: $0) }
    let held = try outcome.map { outcome in
        let snapshot = try reasonThing("exploited", id: snapshotID, kind: heldID == "entry" ? "docker_entry" : kind)
        return HeldCard(id: heldID, snapshot: snapshot, outcome: outcome, tab: .urgent)
    }
    #expect(panelRowEnd(thing, main: main, held: held) == want, "\(name)")
}

// The progress line shows only on the Urgent tab, and only with news (R548,
// R694).
@Test(arguments: [
    ("the Urgent tab with a fixed thing", UrgencyTab.urgent, UrgentProgress(fixed: 1, total: 4, ignoredToday: 0) as UrgentProgress?, true),
    ("the Urgent tab with a thing ignored today", .urgent, UrgentProgress(fixed: 0, total: 4, ignoredToday: 1), true),
    ("the Urgent tab with no news", .urgent, UrgentProgress(fixed: 0, total: 4, ignoredToday: 0), false),
    ("the High tab with a fixed thing", .high, UrgentProgress(fixed: 1, total: 4, ignoredToday: 0), false),
    ("no progress", .urgent, nil, false),
])
func theProgressLineShowsOnlyOnTheUrgentTabWithNews(
    name: String, tab: UrgencyTab, progress: UrgentProgress?, shows: Bool
) {
    #expect(panelProgress(tab: tab, progress: progress) == (shows ? progress : nil), "\(name)")
}

// The words and the bar of the progress line (R548). The words are the
// contract of the line, so the test reads them.
@Test(arguments: [
    ("fixed only", UrgentProgress(fixed: 3, total: 19, ignoredToday: 0), "3 of 19 fixed", 3.0 / 19),
    ("fixed and ignored", UrgentProgress(fixed: 3, total: 19, ignoredToday: 2), "3 of 19 fixed · 2 ignored", 3.0 / 19),
    ("no total", UrgentProgress(fixed: 0, total: 0, ignoredToday: 1), "0 of 0 fixed · 1 ignored", 0),
])
func theProgressLineSaysWhatIsFixedAndIgnored(name: String, progress: UrgentProgress, words: String, fraction: Double) {
    #expect(progress.words == words, "\(name)")
    #expect(progress.fraction == fraction, "\(name)")
}

// The second line of an Ignored row: its tab, and "by your agent" (M11).
@Test(arguments: [
    ("an Urgent row that the person ignored", "today", false, "Urgent"),
    ("a High row that the agent ignored", "this_week", true, "High · by your agent"),
    ("a row of a time word that this app does not know", "someday", false, "Low"),
])
func anIgnoredRowSaysItsTabAndTheAgent(name: String, when: String, byAgent: Bool, want: String) {
    let row = IgnoredRow(
        id: "x", name: "Example", kind: "app", location: "", when: when, byAgent: byAgent, pending: false)
    #expect(ignoredRowNote(row) == want, "\(name)")
}

// "Ignored N" shows only with an ignored thing (R549).
@Test(arguments: [("nothing ignored", 0, nil as Int?), ("three ignored", 3, 3)])
func theIgnoredLinkShowsOnlyWithAnIgnoredThing(name: String, count: Int, want: Int?) {
    #expect(ignoredLinkCount(count) == want, "\(name)")
}

// The calm block of an empty tab shows only for an empty tab of a list
// (Part B row 40); the other states have their own blocks (Task 7).
@Test(arguments: [
    ("an empty tab of a list", Screen.State.things, [Thing.ID](), UrgencyTab.high as UrgencyTab?),
    ("a tab with rows", .things, ["a"], nil),
    ("all clear", .allClear, [], nil),
    ("the first scan", .firstScan, [], nil),
    ("an engine that needs an update", .needsUpdate, [], nil),
])
func onlyAnEmptyTabOfAListGivesTheCalmBlock(name: String, state: Screen.State, rows: [Thing.ID], want: UrgencyTab?) {
    #expect(panelEmptyTab(.high, state: state, rows: rows) == want, "\(name)")
}

// MARK: The pane of one update (Task 3)

/// paneThing makes a thing from the base fields of an app, with `fields`
/// put over them, so a row names only what it is about.
private func paneThing(_ fields: [String: Any]) throws -> Thing {
    var body: [String: Any] = [
        "id": "x", "place": "mac", "kind": "app", "name": "Example", "location": "/Applications/Example.app",
        "when": "today", "reason": ["code": "exploited", "label": "Used in real attacks"], "not_sure": false,
        "effort": ["code": "update", "label": "Update, a few min"],
        "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": [String]()],
        "flaws": 1, "critical": 0,
    ]
    body.merge(fields) { _, new in new }
    // The output decoder reads the dates of the engine, which a plain
    // decoder of one thing does not.
    let output: [String: Any] = ["schema": 4, "generated": "2027-01-15T09:00:00Z", "things": [body]]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: output)).things[0]
}

/// paneFlaw makes one flaw of a flaw list.
private func paneFlaw(
    _ id: String, level: String = "high", exploited: Bool = false, likely: Bool = false, malicious: Bool = false,
    notSure: Bool = false, url: String = "", fixed: String = "2.0", fixedIn: String = ""
) -> [String: Any] {
    ["id": id, "title": "Flaw \(id)", "level": level, "exploited": exploited, "likely": likely,
     "malicious": malicious, "not_sure": notSure, "url": url, "fixed": fixed, "fixed_in": fixedIn]
}

// The dashed tile of doubt reads the reason sign, as the tone does: the
// engine's mark of doubt and the code that always means doubt both give it,
// and a certain thing never does (Part B row 14).
@Test(arguments: [
    ("a certain thing", "exploited", false, false),
    ("a thing that the engine marks not sure", "exploited", true, true),
    ("the code may_be_behind with no mark", "may_be_behind", false, true),
])
func onlyAThingInDoubtHasTheDashedTile(name: String, code: String, notSure: Bool, want: Bool) throws {
    let thing = try paneThing(["reason": ["code": code, "label": "words"], "not_sure": notSure])
    #expect(panelInDoubt(thing) == want, "\(name)")
}

// The links of the header: the release notes of an app only (R515), and
// the Dependabot page of a repo only (Part B rows 29 and 30). The words are
// the contract of the links, so the test reads them.
@Test(arguments: [
    ("an app with release notes", "app", true, false, ["Release notes"]),
    ("an app with no release notes", "app", false, false, []),
    ("a runtime with release notes", "runtime", true, false, []),
    ("an app with a Dependabot page", "app", false, true, []),
    ("a repo with release notes and a Dependabot page", "repo", true, true, ["Dependabot"]),
    ("a repo with no Dependabot page", "repo", false, false, []),
])
func theHeaderLinksAreTheReleaseNotesOfAnAppAndDependabotOfARepo(
    name: String, kind: String, notes: Bool, dependabot: Bool, want: [String]
) throws {
    var fields: [String: Any] = ["kind": kind]
    if notes { fields["release_notes_url"] = "https://example.com/notes" }
    if dependabot { fields["dependabot_url"] = "https://example.com/dependabot" }
    let links = paneLinks(try paneThing(fields))
    #expect(links.map(\.words) == want, "\(name)")
    let urls = links.map(\.url.absoluteString)
    #expect(
        urls == want.map { $0 == "Dependabot" ? "https://example.com/dependabot" : "https://example.com/notes" },
        "\(name)")
}

// The reason box: the engine's sentence of the reason, the detail only when
// it says something, and the not checked line with the sentence of its own
// code (Part B rows 16 and 27). The two codes have different sentences, so a
// swapped pair fails.
@Test(arguments: [
    ("a reason with its sentence", "exploited", nil as String?, nil as String?, "S-exploited" as String?, nil as String?, false, nil as String?),
    ("a reason with no sentence", "brand_new", nil, nil, nil, nil, false, nil),
    ("an empty detail shows no line", "exploited", "", nil, "S-exploited", nil, false, nil),
    ("a detail", "exploited", "A process listens on port 3000.", nil, "S-exploited", "A process listens on port 3000.", false, nil),
    ("a place that was not checked", "exploited", nil, "unreadable", "S-exploited", nil, true, "S-unreadable"),
    ("a place that was not checked with no sentence", "exploited", nil, "other_code", "S-exploited", nil, true, nil),
])
func theReasonBoxSaysItsSentenceDetailAndWhatWasNotChecked(
    name: String, code: String, detail: String?, notChecked: String?, sentence: String?, wantDetail: String?,
    wantNotChecked: Bool, notCheckedSentence: String?
) throws {
    var fields: [String: Any] = ["reason": ["code": code, "label": "Label of \(code)"]]
    if let detail { fields["detail"] = detail }
    if let notChecked { fields["not_checked"] = notChecked }
    let texts = ["exploited": "S-exploited", "unreadable": "S-unreadable"]
    let reason = paneReason(try paneThing(fields), sentence: { texts[$0] })
    #expect(reason.label == "Label of \(code)", "\(name)")
    #expect(reason.sentence == sentence, "\(name)")
    #expect(reason.detail == wantDetail, "\(name)")
    #expect((reason.notChecked != nil) == wantNotChecked, "\(name)")
    #expect(reason.notChecked?.sentence == notCheckedSentence, "\(name)")
}

/// FixWant is what a row of the fix test expects: the main title, the
/// count of steps, the commands with their copy text, whether the commands
/// come first, the titles of the other fixes with their command counts, and
/// the line of commands.
private struct FixWant: Sendable {
    var title: String? = nil
    var steps = 0
    var commands: [String] = []
    var copies: [String?] = []
    var folders: [String] = []
    var commandsFirst = false
    var others: [String] = []
    var otherCommands: [Int] = []
    var neverRuns = false
    var empty = false
}

/// FixRow is one row of the fix test: the fields of the thing as JSON text,
/// because a dictionary of Any cannot cross into a test argument.
private struct FixRow: Sendable, CustomTestStringConvertible {
    let name: String
    let fields: Data
    let want: FixWant

    init(_ name: String, _ fields: [String: Any], _ want: FixWant) {
        self.name = name
        self.fields = (try? JSONSerialization.data(withJSONObject: fields)) ?? Data()
        self.want = want
    }

    var testDescription: String { name }
}

// The fix of the pane (plan, Task 3; Part B row 36): every step of the main
// action, its command with the text of its Copy, the commands of a Docker
// entry first with their folders (R562), the other actions of every kind,
// and the line "Flare never runs a command." only when a block has a
// command.
private let fixRows: [FixRow] = [
    FixRow("an app with steps and no command", [
        "action": ["type": "update_app", "title": "Update Example to 2.0", "steps": ["Open it.", "Update it."]],
    ], FixWant(steps: 2)),
    FixRow("a tool with one command", [
        "kind": "homebrew", "name": "node",
        "action": ["type": "brew_upgrade", "title": "Update node to 26.3.1", "command": "brew upgrade node"],
    ], FixWant(commands: ["brew upgrade node"], copies: ["brew upgrade node"], folders: [""], neverRuns: true)),
    FixRow("a command with a control character shows with no Copy", [
        "action": ["type": "brew_upgrade", "title": "Update Example to 2.0", "command": "brew upgrade\u{7}node"],
    ], FixWant(commands: ["brew upgrade\u{7}node"], copies: [nil], folders: [""], neverRuns: true)),
    FixRow("a Homebrew group with another fix", [
        "kind": "homebrew", "name": "Homebrew",
        "action": ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
        "actions": [
            ["type": "brew_upgrade", "title": "Upgrade Homebrew packages", "command": "brew upgrade node"],
            ["type": "brew_upgrade", "title": "Upgrade node to 20.12.2", "command": "brew upgrade node"],
        ],
    ], FixWant(
        commands: ["brew upgrade node"], copies: ["brew upgrade node"], folders: [""],
        others: ["Upgrade node to 20.12.2"], otherCommands: [1], neverRuns: true)),
    FixRow("a runtime whose other fix has steps only", [
        "kind": "runtime", "name": "node 16",
        "action": ["type": "update_app", "title": "Update node to 16.20.2", "steps": ["Install 16.20.2."]],
        "actions": [
            ["type": "update_app", "title": "Update node to 16.20.2", "steps": ["Install 16.20.2."]],
            ["type": "update_app", "title": "Update node to 22.9.0", "steps": ["Install 22.9.0."]],
            ["type": "check_advisory", "title": "Read the advisory", "steps": ["Read it."]],
        ],
    ], FixWant(steps: 1, others: ["Update node to 22.9.0", "Read the advisory"], otherCommands: [0, 0])),
    FixRow("a repo with no plan names its action, which its title does not say", [
        "kind": "repo", "name": "web", "place": "code", "location": "/Users/example/dev/web",
        "action": ["type": "bump_dependency", "title": "Update the dependencies of web"],
        "actions": [
            ["type": "bump_dependency", "title": "Update the dependencies of web"],
            ["type": "bump_dependency", "title": "Update lodash to 4.17.21", "command": "npm install 'lodash@4.17.21'"],
        ],
    ], FixWant(
        title: "Update the dependencies of web", others: ["Update lodash to 4.17.21"], otherCommands: [1],
        neverRuns: true)),
    FixRow("a Docker entry gives its commands first, with their folders", [
        "kind": "docker_entry", "name": "worker:1", "place": "code",
        "action": ["type": "rebuild_image", "title": "Pull worker:1 again", "command": "docker compose pull",
                   "steps": ["Start the containers again."]],
        "docker_entry": ["entry": "compose", "commands": [
            ["folder": "/tmp/example/app", "command": "docker compose pull"],
            ["folder": "", "command": "docker image prune"],
        ]],
    ], FixWant(
        steps: 1, commands: ["docker compose pull", "docker image prune"],
        copies: ["cd '/tmp/example/app' && docker compose pull", "docker image prune"],
        folders: ["/tmp/example/app", ""], commandsFirst: true, neverRuns: true)),
    FixRow("an action with nothing to show", [
        "action": ["type": "update_app", "title": "Update Example to 2.0"],
    ], FixWant(empty: true)),
]

@Test(arguments: fixRows)
private func thePaneShowsEveryFixWithItsCommands(row: FixRow) throws {
    let (name, want) = (row.name, row.want)
    let fields = try #require(try JSONSerialization.jsonObject(with: row.fields) as? [String: Any])
    let fix = paneFix(try paneThing(fields))
    #expect(fix.main.title == want.title, "\(name)")
    #expect(fix.main.steps.count == want.steps, "\(name)")
    #expect(fix.main.commands.map(\.command) == want.commands, "\(name)")
    #expect(fix.main.commands.map(\.copy) == want.copies, "\(name)")
    #expect(fix.main.commands.map(\.folder) == want.folders, "\(name)")
    #expect(fix.main.commandsFirst == want.commandsFirst, "\(name)")
    #expect(fix.others.map(\.title) == want.others.map { Optional($0) }, "\(name)")
    #expect(fix.others.map(\.commands.count) == want.otherCommands, "\(name)")
    #expect(fix.neverRuns == want.neverRuns, "\(name)")
    #expect(fix.isEmpty == want.empty, "\(name)")
}

// The updated box with no check (Part B row 22): only a thing that was
// updated has it; it lists the first 5 flaws that stay open with "and N
// more", and has the look of doubt when a flaw is not sure. A thing that
// was not updated has none, also with a flaw in doubt (`updateNote` gives a
// note with no title only to a check).
@Test(arguments: [
    ("a thing that was not updated, with a flaw in doubt", false, 3, 1, nil as Bool?, 0, nil as Int?),
    ("an updated thing with 7 sure flaws", true, 7, 0, true, 5, 2),
    ("an updated thing with 3 flaws, one in doubt", true, 3, 1, false, 3, nil),
    ("an updated thing with no flaw list", true, 0, 0, false, 0, nil),
    ("an updated thing with exactly 5 sure flaws", true, 5, 0, true, 5, nil),
])
func anUpdatedThingShowsItsBoxWithNoCheck(
    name: String, updated: Bool, flaws: Int, doubtful: Int, sure: Bool?, listed: Int, more: Int?
) throws {
    let now = try #require(ISO8601DateFormatter().date(from: "2027-01-15T09:00:00Z"))
    // The first flaws carry each tag, so the rows of the box show which
    // tags they say: all of them, in the order of `flawTags` (R807).
    var fields: [String: Any] = [
        "flaws": max(flaws, 4),
        "flaw_list": (0..<flaws).map {
            paneFlaw(
                "CVE-\($0)", exploited: $0 == 0 || $0 == 2, likely: $0 == 1 || $0 == 2, malicious: $0 == 2,
                notSure: $0 >= flaws - doubtful)
        },
    ]
    if updated {
        fields["version"] = "2.0"
        fields["updated_from"] = "1.9"
        fields["updated_at"] = "2027-01-15T07:00:00Z"
    }
    let box = paneUpdated(try paneThing(fields), now: now)
    #expect(box?.note.sure == sure, "\(name)")
    #expect(box?.note.title?.hasPrefix("Updated to 2.0") ?? !updated, "\(name)")
    #expect((box?.rows ?? []).map(\.flaw.id) == (0..<listed).map { "CVE-\($0)" }, "\(name)")
    let tags: [[FlawTag]] = [[.exploited], [.likely], [.malicious, .exploited], [], []]
    #expect((box?.rows ?? []).map(\.tags) == Array(tags.prefix(listed)), "\(name)")
    #expect(box?.more == more, "\(name)")
}

// The flaws fold after 5 (M19, R802): the first 5 and "Show all N flaws",
// which counts every flaw, then every flaw and "Show the first 5", which
// folds them again, as the prototype has it. The words are the contract of
// the link, so the test reads them.
@Test(arguments: [
    ("no flaw", 0, false, 0, nil as String?),
    ("3 flaws", 3, false, 3, nil),
    ("5 flaws have no link", 5, false, 5, nil),
    ("5 flaws unfolded have no link", 5, true, 5, nil),
    ("6 flaws folded", 6, false, 5, "Show all 6 flaws"),
    ("6 flaws unfolded", 6, true, 6, "Show the first 5"),
    ("60 flaws folded", 60, false, 5, "Show all 60 flaws"),
    ("60 flaws unfolded", 60, true, 60, "Show the first 5"),
])
func theFlawsFoldAfterFiveAndFoldBack(name: String, total: Int, showAll: Bool, count: Int, words: String?) {
    let shown = paneFlawsShown(total: total, showAll: showAll)
    #expect(shown.count == count, "\(name)")
    #expect(shown.link?.words == words, "\(name)")
}

// A long command of the pane (`paneCommandIsLong`): more than 4 lines by its
// line ends, or more characters than 4 lines of the widest line can hold
// (4 x 52 = 208), which always wraps past 4 lines. A shorter command shows
// whole, so the box never hides text without a button.
@Test(arguments: [
    ("a short command", "brew upgrade node", false),
    ("4 lines", "a\nb\nc\nd", false),
    ("5 lines", "a\nb\nc\nd\ne", true),
    ("5 lines with an empty last line", "a\nb\nc\nd\n", true),
    ("208 characters, just under the count", String(repeating: "a ", count: 104), false),
    ("209 characters, just over the count", String(repeating: "a ", count: 104) + "b", true),
])
func aCommandOfThePaneIsLongPastFourLines(name: String, command: String, want: Bool) {
    #expect(paneCommandIsLong(command) == want, "\(name)")
}

// The tags of a flaw row, in today's order: a used flaw does not also say
// that it is likely to be used (Part B row 37).
@Test(arguments: [
    ("a plain flaw", false, false, false, [FlawTag]()),
    ("a flaw likely to be used soon", false, true, false, [.likely]),
    ("a used flaw that was likely", true, true, false, [.exploited]),
    ("a malicious package", false, false, true, [.malicious]),
    ("a malicious package that is used", true, false, true, [.malicious, .exploited]),
    ("a malicious package that is likely", false, true, true, [.malicious, .likely]),
    ("a malicious package that is used and was likely", true, true, true, [.malicious, .exploited]),
])
func eachFlawRowSaysItsTagsInTodaysOrder(
    name: String, exploited: Bool, likely: Bool, malicious: Bool, want: [FlawTag]
) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", exploited: exploited, likely: likely, malicious: malicious)]])
    #expect(flawTags(thing.flawList[0]) == want, "\(name)")
}

// The square of a flaw row: the attack color first, then the level, and the
// dashed outline of a level that is not rated or not known.
@Test(arguments: [
    ("a used critical flaw", "critical", true, false, FlawMark.attack),
    ("a malicious package with no level", "unknown", false, true, .attack),
    ("a critical flaw", "critical", false, false, .critical),
    ("a high flaw", "high", false, false, .high),
    ("a medium flaw", "medium", false, false, .quiet),
    ("a low flaw", "low", false, false, .quiet),
    ("a flaw that is not rated", "unknown", false, false, .unrated),
    ("a level of a newer engine", "severe", false, false, .unrated),
])
func eachFlawHasTheSquareOfItsLevel(name: String, level: String, exploited: Bool, malicious: Bool, want: FlawMark) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", level: level, exploited: exploited, malicious: malicious)]])
    #expect(flawMark(thing.flawList[0]) == want, "\(name)")
}

// The tooltip of a flaw row holds what the row may leave out: the title, the
// fix in words (with the browser of a host browser's flaw) and the web
// address; a link that is not a web page adds no line.
@Test(arguments: [
    ("a flaw with a web advisory", "https://example.com/a/F", "", ["Flaw F", "fixed in 2.0", "https://example.com/a/F"]),
    ("a flaw whose advisory is not a web page", "file:///etc/hosts", "", ["Flaw F", "fixed in 2.0"]),
    ("a flaw of a host browser", "", "Chrome", ["Flaw F", "fixed in Chrome 2.0"]),
])
func theTooltipOfAFlawHoldsItsTitleFixAndAddress(name: String, url: String, fixedIn: String, want: [String]) throws {
    let thing = try paneThing(["flaw_list": [paneFlaw("F", url: url, fixedIn: fixedIn)]])
    #expect(flawTooltip(thing.flawList[0]).split(separator: "\n").map(String.init) == want, "\(name)")
}
