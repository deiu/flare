import Foundation
import Testing

@testable import FlareKit

// The presenter turns scan results into the lists, the icon and the footer of
// the popover (app stages design, stage 1). Outputs are small JSON strings, so
// each test shows only the fields that it is about.

private let now = Date(timeIntervalSince1970: 1_793_000_000)

private func thingJSON(_ id: String, place: String = "mac", when: String = "today", tomorrowUntil: String? = nil) -> String {
    let tomorrow = tomorrowUntil.map { #", "tomorrow_until": "\#($0)""# } ?? ""
    return """
        {"id": "\(id)", "place": "\(place)", "kind": "app", "name": "\(id)", "location": "/Applications",
         "when": "\(when)", "reason": {"code": "may_be_behind", "label": "Behind"}, "not_sure": false,
         "effort": {"code": "quick", "label": "Quick"}, "action": {"type": "update", "title": "Update"},
         "flaws": 1, "critical": 0\(tomorrow)}
        """
}

private func ignoredJSON(_ id: String, when: String = "today", at: Date = now) -> String {
    """
    {"id": "\(id)", "place": "mac", "kind": "app", "name": "\(id)", "location": "/Applications",
     "when": "\(when)", "ignored_at": "\(at.formatted(.iso8601))", "by_agent": false}
    """
}

private func output(
    things: [String] = [], feedGenerated: Date? = nil, failedAreas: [String] = [],
    notChecked: [String] = [], errors: [String] = [], generated: String = "2026-11-04T12:00:00Z",
    feedExpires: Date? = nil, ignored: [String] = [], progress: String = "{}", check: String? = nil
) throws -> ScanOutput {
    let feed = (feedGenerated.map { #", "feed_generated": "\#($0.formatted(.iso8601))""# } ?? "")
        + (feedExpires.map { #", "feed_expires": "\#($0.formatted(.iso8601))""# } ?? "")
    let areas = failedAreas.map { "\"\($0)\"" }.joined(separator: ",")
    let checked = notChecked.map {
        #"{"kind": "image", "name": "n", "location": "l", "reason": "\#($0)"}"#
    }.joined(separator: ",")
    let errs = errors.map { "\"\($0)\"" }.joined(separator: ",")
    let json = """
        {"schema": 4, "generated": "\(generated)", "things": [\(things.joined(separator: ","))],
         "texts": {"may_be_behind": "It may be behind."}, "failed_areas": [\(areas)],
         "not_checked": [\(checked)], "errors": [\(errs)], "ignored": [\(ignored.joined(separator: ","))],
         "progress": \(progress)\(feed)\(check.map { #", "check": \#($0)"# } ?? "")}
        """
    return try decodeScanOutput(Data(json.utf8))
}

@MainActor
private func shown(_ out: ScanOutput) -> Presenter {
    let presenter = Presenter()
    presenter.apply(.output(out), now: now)
    return presenter
}

private let day: TimeInterval = 86_400

@MainActor
@Test func beforeTheFirstResultTheStateIsFirstScan() {
    let presenter = Presenter()
    #expect(presenter.screen.state == .firstScan)
    #expect(presenter.screen.icon == .noResult)
}

// Ruling R424: the icon is dim exactly while the screen has no scan result
// to show (first scan, needs update); with a result it is idle or marked.
@MainActor
@Test(arguments: ["failed before a result", "needs update after a result", "result with nothing today", "result with today"])
func theIconIsDimOnlyWithoutAResult(row: String) throws {
    let presenter = Presenter()
    let want: IconState
    switch row {
    case "failed before a result":
        presenter.apply(.failed("boom"), now: now)
        want = .noResult
    case "needs update after a result":
        presenter.apply(.output(try output(things: [thingJSON("a")])), now: now)
        presenter.apply(.needsUpdate(schema: 5), now: now)
        want = .noResult
    case "result with nothing today":
        presenter.apply(.output(try output(things: [thingJSON("w", when: "this_week")])), now: now)
        want = .idle
    default:
        presenter.applySaved(.output(try output(things: [thingJSON("a")])), now: now)
        want = .attention(count: 1)
    }
    #expect(presenter.screen.icon == want, "\(row)")
}

// The engine's `when` decides the tab, and each tab keeps the engine order
// (ruling R542). A time word that this app does not know, from a newer
// engine, goes to Low, so the thing still shows and never gives a false all
// clear (ruling R131, doubt-means-not-sure).
@MainActor
@Test func eachThingGoesToTheTabOfItsWhen() throws {
    let presenter = shown(try output(things: [
        thingJSON("w1", when: "this_week"), thingJSON("a"), thingJSON("x", when: "someday"),
        thingJSON("l", when: "later"), thingJSON("b", place: "code"), thingJSON("w2", when: "this_week"),
    ]))
    #expect(presenter.screen.state == .things)
    #expect(presenter.screen.tabs == [.urgent: ["a", "b"], .high: ["w1", "w2"], .low: ["x", "l"]])
}

@MainActor
@Test func noThingsIsAllClear() throws {
    let presenter = shown(try output())
    #expect(presenter.screen.state == .allClear)
    #expect(presenter.screen.tabs == [.urgent: [], .high: [], .low: []])
}

// Ruling R551: the icon counts the Urgent things shown, in every place, and
// not those of High or Low.
@MainActor
@Test func theIconCountsTheUrgentThingsShown() throws {
    let presenter = shown(try output(things: [
        thingJSON("a"), thingJSON("b", place: "code"), thingJSON("c", when: "later"), thingJSON("w", when: "this_week"),
    ]))
    #expect(presenter.screen.icon == .attention(count: 2))
}

// A thing put aside until tomorrow stays out of every tab and out of the
// icon count until its time has come (rulings R110 and R136); one whose time
// has passed shows again.
@MainActor
@Test func aTomorrowThingStaysOutOfEveryTab() throws {
    let later = (now + 3600).formatted(.iso8601)
    let past = (now - 3600).formatted(.iso8601)
    let presenter = shown(try output(things: [
        thingJSON("hidden", tomorrowUntil: later), thingJSON("due", tomorrowUntil: past),
        thingJSON("w", when: "this_week", tomorrowUntil: later), thingJSON("l", when: "later", tomorrowUntil: later),
    ]))
    #expect(presenter.screen.tabs == [.urgent: ["due"], .high: [], .low: []])
    #expect(presenter.screen.icon == .attention(count: 1))
}

/// TabRow is one row of the tab rule: two results, the person's choice
/// between them (nil for none), and the tab that must show after the second.
/// Each result is the IDs of Urgent, High and Low.
struct TabRow: Sendable, CustomTestStringConvertible {
    let name: String
    let first: [[String]]
    let choice: UrgencyTab?
    let second: [[String]]
    let want: UrgencyTab
    var testDescription: String { name }
}

@MainActor
private func tabOutput(_ tabs: [[String]]) throws -> ScanOutput {
    let words = ["today", "this_week", "later"]
    return try output(things: zip(words, tabs).flatMap { when, ids in ids.map { thingJSON($0, when: when) } })
}

// Ruling R542 and Review Focus 4: the popover opens on the most urgent tab
// with things; the person's choice holds until a result brings a thing ID
// that the tab did not have to a tab more urgent than the shown one. The
// comparison is per tab, so a thing that moves up from a less urgent tab is
// new in its new tab.
@MainActor
@Test(arguments: [
    TabRow(name: "no choice opens the most urgent tab with things",
           first: [[], [], []], choice: nil, second: [[], ["h"], ["l"]], want: .high),
    TabRow(name: "nothing anywhere opens Urgent",
           first: [[], ["h"], []], choice: nil, second: [[], [], []], want: .urgent),
    TabRow(name: "the choice holds when only a less urgent tab changes",
           first: [["a"], ["h"], ["l"]], choice: .high, second: [["a"], ["h"], ["l", "l2"]], want: .high),
    TabRow(name: "a new thing in a more urgent tab clears the choice",
           first: [[], ["h"], ["l"]], choice: .low, second: [[], ["h", "h2"], ["l"]], want: .high),
    TabRow(name: "a thing that moves to a more urgent tab clears the choice",
           first: [["a"], ["h"], []], choice: .high, second: [["a", "h"], [], []], want: .urgent),
    TabRow(name: "the same things in the more urgent tab keep the choice",
           first: [["a", "b"], ["h"], ["l"]], choice: .low, second: [["b"], ["h"], ["l"]], want: .low),
    TabRow(name: "the chosen tab empties and stays",
           first: [["a"], ["h"], ["l"]], choice: .high, second: [["a"], [], ["l"]], want: .high),
])
func theShownTabFollowsTheRuleOfR542(row: TabRow) throws {
    let presenter = Presenter()
    presenter.applySaved(.output(try tabOutput(row.first)), now: now)
    if let choice = row.choice { presenter.chooseTab(choice) }
    presenter.apply(.output(try tabOutput(row.second)), now: now)
    #expect(presenter.shownTab == row.want)
}

// The saved result and the first result of a launch count as new (ruling
// R542): with no choice of the person, they show the most urgent tab with
// things, whatever the presenter showed before.
@MainActor
@Test func theFirstResultOpensTheMostUrgentTabWithThings() throws {
    let presenter = Presenter()
    presenter.applySaved(.output(try tabOutput([[], [], ["l"]])), now: now)
    #expect(presenter.shownTab == .low)
}

// A click on a summary can start Flare and ask for the High tab before the
// first result comes (R788). The presenter had no tabs before that result,
// so every Urgent thing would count as new and clear the choice; the person
// made it, so the first result keeps it. Both first results count: the saved
// output, and a scan after `last` found none.
@MainActor
@Test(arguments: [true, false])
func aTabChosenBeforeTheFirstResultHolds(saved: Bool) throws {
    let presenter = Presenter()
    presenter.chooseTab(.high)
    let first = try tabOutput([["a"], ["h"], []])
    if saved {
        presenter.applySaved(.output(first), now: now)
    } else {
        presenter.applySaved(.noSavedScan, now: now)
        presenter.apply(.output(first), now: now)
    }
    #expect(presenter.shownTab == .high)
    // The rule of R542 holds again from the next result: a new Urgent thing
    // clears the choice.
    presenter.apply(.output(try tabOutput([["a", "b"], ["h"], []])), now: now)
    #expect(presenter.shownTab == .urgent)
}

// An engine that the app cannot read drops the screen (`.needsUpdate`). A
// choice made before it is about a screen that is gone, so it must not hold
// over the next output that the app can read.
@MainActor
@Test func aChoiceBeforeAnUnreadableOutputDoesNotHold() throws {
    let presenter = Presenter()
    presenter.applySaved(.output(try tabOutput([[], ["h"], []])), now: now)
    presenter.chooseTab(.high)
    presenter.apply(.needsUpdate(schema: 99), now: now)
    presenter.apply(.output(try tabOutput([["a"], ["h"], []])), now: now)
    #expect(presenter.shownTab == .urgent)
}

/// PendingRow is one row of the pending filter: the state of an entry for
/// the Urgent thing "a", which the output also lists as ignored.
struct PendingRow: Sendable, CustomTestStringConvertible {
    let name: String
    let state: PendingIgnore.State
    let hidden: Bool
    let early: Bool
    var testDescription: String { name }
}

private func pendingEntry(_ id: String, when: String = "today", _ state: PendingIgnore.State) -> PendingIgnore {
    PendingIgnore(
        thingID: id, name: id, when: when, kind: "app", location: "/Applications", pressedAt: now,
        findingKeys: [], state: state)
}

// Ruling R547 and the controller's ruling for setPending: an entry that
// waits to write or was written hides its thing from the tabs, the count and
// the icon; an entry that asks the thing back hides nothing and takes the
// thing out of the ignored list. Entries given before the first result hide
// their things in it, because the app gives them before the saved result
// comes (Review Focus 1).
@MainActor
@Test(arguments: [
    PendingRow(name: "toWrite hides the thing", state: .toWrite, hidden: true, early: false),
    PendingRow(name: "written hides the thing", state: .written(at: now), hidden: true, early: false),
    PendingRow(name: "toRemove hides nothing", state: .toRemove, hidden: false, early: false),
    PendingRow(name: "removed hides nothing", state: .removed(at: now), hidden: false, early: false),
    PendingRow(name: "an entry given before the first result hides the thing", state: .toWrite, hidden: true, early: true),
])
func aPendingIgnoreLeavesTheTabsTheCountAndTheIcon(row: PendingRow) throws {
    let out = try output(things: [thingJSON("a"), thingJSON("b")], ignored: [ignoredJSON("a")])
    let presenter = Presenter()
    if row.early { presenter.setPending([pendingEntry("a", row.state)]) }
    presenter.apply(.output(out), now: now)
    if !row.early { presenter.setPending([pendingEntry("a", row.state)]) }
    let screen = presenter.screen
    #expect(screen.tabs[.urgent] == (row.hidden ? ["b"] : ["a", "b"]))
    #expect(screen.icon == .attention(count: row.hidden ? 1 : 2))
    #expect(presenter.progress?.total == (row.hidden ? 1 : 2))
    #expect(screen.ignored.map(\.id) == (row.hidden ? ["a"] : []))
    presenter.setPending([])
    #expect(presenter.screen.tabs[.urgent] == ["a", "b"])
}

// An Ignore is not a scan result: the tab stays, also when its last thing
// leaves, and the scan state and the footer stay (rulings R542 and R547). A
// stepped card whose thing the person ignores stays at its place and shows
// the thing after it.
@MainActor
@Test func anIgnoreKeepsTheTabTheScanStateAndTheCardPlace() throws {
    let presenter = shown(try output(things: [
        thingJSON("a"), thingJSON("b"), thingJSON("c"), thingJSON("h", when: "this_week"),
    ]))
    presenter.stepCard(.next)
    presenter.apply(.failed("boom"), now: now)
    presenter.scanStarted()
    presenter.setPending([pendingEntry("b", .toWrite)])
    #expect(presenter.stepper(for: .urgent).current == "c")
    #expect(presenter.stepper(for: .urgent).position == "2 of 2")
    presenter.setPending([pendingEntry("a", .toWrite), pendingEntry("b", .toWrite), pendingEntry("c", .written(at: now))])
    #expect(presenter.shownTab == .urgent)
    #expect(presenter.screen.state == .things)
    #expect(presenter.screen.icon == .idle)
    #expect(presenter.screen.scanning)
    #expect(presenter.screen.footerError == Presenter.scanFailedLine)
    #expect(presenter.screen.footerErrorDetail == "boom")
}

/// ProgressRow is one row of the progress line rule.
struct ProgressRow: Sendable, CustomTestStringConvertible {
    let name: String
    let shownUrgent: Int
    let progress: String
    let ignored: [String]
    let pending: [PendingIgnore]
    let want: UrgentProgress?
    var testDescription: String { name }
}

// Ruling R548: N is the engine's `done` of every place, M the Urgent things
// shown plus N, and K the ignores of Urgent things of the local day, from
// the output and the pending entries, each thing once. A thing that the
// person asked back is not ignored, as in the ignored list.
@MainActor
@Test(arguments: [
    ProgressRow(name: "no Urgent thing and nothing done gives nil",
                shownUrgent: 0, progress: "{}", ignored: [], pending: [], want: nil),
    ProgressRow(name: "2 done and 1 shown gives 2 of 3",
                shownUrgent: 1, progress: #"{"mac": {"done": 1, "left": 0}, "code": {"done": 1, "left": 1}}"#,
                ignored: [], pending: [], want: UrgentProgress(fixed: 2, total: 3, ignoredToday: 0)),
    ProgressRow(name: "an ignore today and one yesterday give ignoredToday 1",
                shownUrgent: 1, progress: "{}", ignored: [ignoredJSON("t"), ignoredJSON("y", at: now - 86_400)],
                pending: [], want: UrgentProgress(fixed: 0, total: 1, ignoredToday: 1)),
    ProgressRow(name: "an ignore of a High thing today does not count",
                shownUrgent: 1, progress: "{}", ignored: [ignoredJSON("h", when: "this_week")],
                pending: [pendingEntry("w", when: "this_week", .toWrite)],
                want: UrgentProgress(fixed: 0, total: 1, ignoredToday: 0)),
    ProgressRow(name: "a pending Urgent entry counts in it",
                shownUrgent: 1, progress: "{}", ignored: [], pending: [pendingEntry("p", .written(at: now))],
                want: UrgentProgress(fixed: 0, total: 1, ignoredToday: 1)),
    ProgressRow(name: "a thing ignored in the output and pending counts once",
                shownUrgent: 1, progress: "{}", ignored: [ignoredJSON("t")], pending: [pendingEntry("t", .written(at: now))],
                want: UrgentProgress(fixed: 0, total: 1, ignoredToday: 1)),
    ProgressRow(name: "a thing asked back does not count",
                shownUrgent: 1, progress: "{}", ignored: [ignoredJSON("t")], pending: [pendingEntry("t", .removed(at: now))],
                want: UrgentProgress(fixed: 0, total: 1, ignoredToday: 0)),
])
func theProgressCountsOnlyUrgentThings(row: ProgressRow) throws {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = .gmt
    let out = try output(ignored: row.ignored, progress: row.progress)
    let got = urgentProgress(output: out, shownUrgent: row.shownUrgent, pending: row.pending, now: now, calendar: calendar)
    #expect(got == row.want)
}

// Docker off is no footer warning and never hides one (controller ruling
// of 2026-11-16 on R693): on a Mac where Docker is off for weeks, old data,
// a failed part and "Notifications are off" must still reach the bottom
// line. The rows go from a real output through the presenter to the line.
@MainActor
@Test(arguments: [
    ("old data wins over Docker off", 10.0, ["mac"], MacNotificationsLine.allowed,
     BottomMessage.data(words: "The vulnerability data is 10 days old", part: .top)),
    ("a failed part wins over Docker off", 1.0, ["mac"], .allowed,
     .data(words: "Part of the scan failed", part: .failedAreas)),
    ("notifications off wins over Docker off", 1.0, [], .needed(.turnOn), .notificationsOff(.turnOn)),
    ("Docker off alone", 1.0, [], .allowed, .dockerOff(.learnMore)),
] as [(String, Double, [String], MacNotificationsLine, BottomMessage)])
func dockerOffComesLastOnTheBottomLine(
    name: String, feedDays: Double, failed: [String], notifications: MacNotificationsLine, want: BottomMessage
) throws {
    let presenter = shown(try output(
        feedGenerated: now - feedDays * day, failedAreas: failed, notChecked: ["docker_not_running"]))
    let message = bottomMessage(
        note: nil, screen: presenter.screen, mainView: true, notifications: notifications, notice: false)
    #expect(message == want, "\(name)")
}

// The Chrome data folder that Flare cannot read is no warning (R709), but
// the presenter gives the reasons of the not checked list to the screen,
// so the bottom line can show its note last (R712).
@MainActor
@Test func aChromeFolderThatFlareCannotReadReachesTheBottomLine() throws {
    let presenter = shown(try output(notChecked: ["browser_data_not_readable"]))
    #expect(presenter.screen.footerWarning == nil)
    let message = bottomMessage(
        note: nil, screen: presenter.screen, mainView: true, notifications: .allowed, notice: false)
    #expect(
        message == .notChecked(
            words: BottomLineWords.chromeNotChecked, part: .notChecked(reason: "browser_data_not_readable"),
            access: .learnMore))
}

@MainActor
@Test func oldFeedWarnsAfterThreeDays() throws {
    let exactly = shown(try output(feedGenerated: now - 3 * day))
    #expect(exactly.screen.footerWarning == nil)
    let old = shown(try output(feedGenerated: now - 5.5 * day))
    #expect(old.screen.footerWarning == "The vulnerability data is 5 days old")
    let justOver = shown(try output(feedGenerated: now - 3 * day - 1))
    #expect(justOver.screen.footerWarning == "The vulnerability data is 3 days old")
}

// An expired feed is old data in the footer too, also before 3 days, so the
// footer warns at the same rule as the Health tab's light and age line
// (rulings R263 and R318). Before 3 days the words say that the data is
// outdated, because an age such as "less than a day old" warns about
// nothing (a short `manifest_valid_for`, R315). After 3 days the age words
// stay. An end still to come changes nothing.
@MainActor
@Test(arguments: [
    ("a feed 2 days old that expired an hour ago", 2.0, -1.0, "The vulnerability data is outdated"),
    ("a feed half a day old that expired an hour ago", 0.5, -1.0, "The vulnerability data is outdated"),
    ("a feed 4 days old that expired 2 days ago", 4.0, -48.0, "The vulnerability data is 4 days old"),
    ("a feed 2 days old that expires in an hour", 2.0, 1.0, nil),
] as [(String, Double, Double, String?)])
func anExpiredFeedWarnsAsOldData(name: String, feedDays: Double, expiresIn: Double, warning: String?) throws {
    let presenter = shown(
        try output(feedGenerated: now - feedDays * day, feedExpires: now + expiresIn * 3_600))
    #expect(presenter.screen.footerWarning == warning, "\(name)")
}

@MainActor
@Test func aFailedAreaWarns() throws {
    let presenter = shown(try output(failedAreas: ["docker"]))
    #expect(presenter.screen.footerWarning == "Part of the scan failed")
}

// The footer link opens the Health tab at the part that the footer line is
// about (R676), in the order of the warnings: the owner saw "Docker was not
// running" and landed in another group of the not checked list. Docker off
// is no footer warning now (controller ruling of 2026-11-16 on R693), so
// its line carries its own part (eachMessageCarriesWhatItsButtonNeeds).
@MainActor
@Test(arguments: [
    ("Docker off leaves the link to old data", 10.0, ["mac"], ["linked_worktree", "docker_not_running"], false,
     HealthPart.top),
    ("old data opens the Last scan section", 5.0, ["mac"], ["linked_worktree"], false, .top),
    ("a failed area opens the parts that failed", 1.0, ["mac"], ["linked_worktree"], false, .failedAreas),
    ("no warning opens the top", 1.0, [], ["linked_worktree"], false, .top),
    ("a footer error opens the Last scan section, where it shows", 1.0, [], ["docker_not_running"], true, .top),
] as [(String, Double, [String], [String], Bool, HealthPart)])
func theFooterLinkOpensThePartThatTheFooterNames(
    name: String, feedDays: Double, failed: [String], notChecked: [String], scanFailed: Bool, want: HealthPart
) throws {
    let presenter = shown(
        try output(feedGenerated: now - feedDays * day, failedAreas: failed, notChecked: notChecked))
    if scanFailed {
        presenter.apply(.failed("The engine stopped with exit code 1."), now: now)
    }
    #expect(footerPart(presenter.screen) == want, "\(name)")
}

// A part that the page no longer shows gives the top, so the tab never
// opens where an earlier visit left the scroll (R676).
@Test(arguments: [
    ("a group on the page", HealthPart.notChecked(reason: "docker_not_running"), ["docker_not_running"], [String](),
     HealthPart.notChecked(reason: "docker_not_running")),
    ("a group that a new scan removed", .notChecked(reason: "docker_not_running"), ["linked_worktree"], [], .top),
    ("the parts that failed on the page", .failedAreas, [], ["mac"], .failedAreas),
    ("parts that no longer failed", .failedAreas, ["linked_worktree"], [], .top),
] as [(String, HealthPart, [String], [String], HealthPart)])
func aPartThatThePageDoesNotShowGivesTheTop(
    name: String, part: HealthPart, notChecked: [String], failed: [String], want: HealthPart
) throws {
    let page = healthPage(try output(failedAreas: failed, notChecked: notChecked))
    #expect(shownPart(part, on: page) == want, "\(name)")
}

@MainActor
@Test func errorLinesAloneDoNotWarn() throws {
    let presenter = shown(try output(errors: ["one source was slow"]))
    #expect(presenter.screen.footerWarning == nil)
}

@MainActor
@Test func aFailureKeepsTheLastResult() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed("boom"), now: now)
    #expect(presenter.screen.footerError == Presenter.scanFailedLine)
    #expect(presenter.screen.tabs[.urgent] == ["a"])
    #expect(presenter.output != nil)
    presenter.apply(.output(try output(things: [thingJSON("a")])), now: now)
    #expect(presenter.screen.footerError == nil)
    #expect(presenter.screen.footerErrorDetail == nil)
}

// A failed scan says so in one short line, because the bottom line of the
// popover has room for one, and its raw text goes to the Health tab, where
// "Learn more" opens (R693). A locked scan says what happens in its own
// words and has no raw text. The raw text stays with the line through every
// later step that keeps the line: an Ignore, a check and a missed
// notification.
@MainActor
@Test func aFailedScanSaysItInShortAndKeepsTheRawText() throws {
    let message = "feedsync: read manifest: open /Volumes/feed/manifest.json: no such file or directory"
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed(message), now: now)
    #expect(presenter.screen.footerError == Presenter.scanFailedLine)
    #expect(presenter.screen.footerErrorDetail == message)
    presenter.setPending([pendingEntry("a", .toWrite)])
    #expect(presenter.screen.footerErrorDetail == message)
    presenter.apply(.output(try output(things: [thingJSON("a")], check: #"{"area": "mac"}"#)), now: now)
    #expect(presenter.screen.footerErrorDetail == message)
    presenter.notificationFailed()
    #expect(presenter.screen.footerError?.hasPrefix(String(Presenter.scanFailedLine.dropLast())) == true)
    #expect(presenter.screen.footerErrorDetail == message)
    presenter.apply(.locked, now: now)
    #expect(presenter.screen.footerError != nil)
    #expect(presenter.screen.footerErrorDetail == nil)
}

// A check is not the retry of a failed or locked full scan: that retry still
// waits, so the footer keeps its error until a full scan gives an output.
@MainActor
@Test func aCheckKeepsTheFooterErrorOfTheLastFullScan() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed("boom"), now: now)
    presenter.apply(.output(try output(things: [thingJSON("a")], check: #"{"area": "mac"}"#)), now: now)
    #expect(presenter.screen.footerError == Presenter.scanFailedLine)
    #expect(presenter.screen.laterScanGaveNoOutput)
    presenter.apply(.output(try output(things: [thingJSON("a")])), now: now)
    #expect(presenter.screen.footerError == nil)
    #expect(!presenter.screen.laterScanGaveNoOutput)
}

@MainActor
@Test func aFailureBeforeAnyResultStaysFirstScan() {
    let presenter = Presenter()
    presenter.apply(.failed("boom"), now: now)
    #expect(presenter.screen.state == .firstScan)
    #expect(presenter.screen.footerError == Presenter.scanFailedLine)
}

@MainActor
@Test func lockedSaysAScanRunsElsewhere() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.locked, now: now)
    #expect(presenter.screen.footerError == "A scan is running elsewhere. Flare tries again in 5 minutes.")
    #expect(presenter.screen.tabs[.urgent] == ["a"])
}

@MainActor
@Test func anUnknownSchemaNeedsAnUpdate() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed("boom"), now: now)
    presenter.apply(.needsUpdate(schema: 5), now: now)
    #expect(presenter.screen.state == .needsUpdate)
    #expect(presenter.output == nil)
    #expect(presenter.screen.footerError == nil)
    #expect(presenter.screen.tabs == Screen.emptyTabs)
}

// Rulings R187 and R209: a notification that the engine recorded and the
// person may not have seen gets a footer error until the next output. After
// a failed scan, the scan's own error stays in front, because it says what
// to fix. A post that failed after an output has the words of R187, which
// the ruling fixes. After a scan with no output the engine usually recorded
// nothing, so that footer must not claim the R187 failure.
@MainActor
@Test(arguments: ["output", "failed", "needsUpdate"])
func aMissedNotificationShowsInTheFooterUntilTheNextOutput(kind: String) throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    let result: ScanResult =
        switch kind {
        case "output": .output(try output(things: [thingJSON("a")]))
        case "failed": .failed("Flare could not read the scan result")
        default: .needsUpdate(schema: 5)
        }
    presenter.apply(result, now: now)
    let before = presenter.screen.footerError
    presenter.notificationFailed()
    let footer = try #require(presenter.screen.footerError, "\(kind)")
    #expect(footer != before, "\(kind)")
    if let before {
        #expect(footer.hasPrefix(before), "\(kind): the scan's error must stay in front")
    }
    let postFailed = "Flare could not show a notification. Open Flare to see what is new."
    if kind == "output" {
        #expect(footer == postFailed)
    } else {
        #expect(!footer.contains("could not show"), "\(kind): a scan with no output may have recorded nothing")
    }
    if kind == "needsUpdate" {
        #expect(presenter.screen.state == .needsUpdate)
    }
    presenter.apply(.output(try output(things: [thingJSON("a")])), now: now)
    #expect(presenter.screen.footerError == nil, "\(kind)")
}

// "Scan now" shows that a scan runs from its start until its result.
// Every kind of result ends it, or a failed or locked scan would leave the
// button disabled until the next scan.
@MainActor
@Test(arguments: ["output", "locked", "failed", "needsUpdate"])
func everyResultEndsTheScanningState(kind: String) throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.scanStarted()
    #expect(presenter.screen.scanning)
    // A scan that runs keeps the last answer on screen, and the icon shows
    // no scan state (app stages design, section 4).
    #expect(presenter.screen.tabs[.urgent] == ["a"])
    #expect(presenter.screen.icon == .attention(count: 1))

    let result: ScanResult =
        switch kind {
        case "output": .output(try output())
        case "locked": .locked
        case "failed": .failed("boom")
        default: .needsUpdate(schema: 5)
        }
    presenter.apply(result, now: now)
    #expect(!presenter.screen.scanning)
}

// At launch the app shows the output that the last scan saved (`flare-engine
// last`) while its own scan runs. It must show exactly as the same output
// from a scan does: the lists, the icon, the header time from its own
// `generated` time and the warm time when it is old.
@MainActor
@Test func aSavedOutputShowsAsAScanResult() throws {
    let out = try output(things: [thingJSON("a"), thingJSON("w", when: "this_week")])
    let presenter = Presenter()
    presenter.applySaved(.output(out), now: now)
    #expect(presenter.screen == shown(out).screen)
    #expect(presenter.screen.lastScan == out.generated)
    #expect(presenter.thing("a") != nil)
}

// The saved output is older than the result of any scan of this run, so it
// never replaces a result that holds an answer: an output, or an unknown
// schema. A failure or a lock holds no answer, so the saved output still
// shows, and the footer keeps the error of that scan.
@MainActor
@Test(arguments: ["output", "needsUpdate", "failed", "locked"])
func aSavedOutputNeverReplacesANewerResult(kind: String) throws {
    let presenter = Presenter()
    let result: ScanResult =
        switch kind {
        case "output": .output(try output(things: [thingJSON("new")]))
        case "needsUpdate": .needsUpdate(schema: 5)
        case "failed": .failed("boom")
        default: .locked
        }
    presenter.apply(result, now: now)
    let before = presenter.screen
    presenter.applySaved(.output(try output(things: [thingJSON("old")])), now: now)
    switch kind {
    case "output", "needsUpdate":
        #expect(presenter.screen == before, "\(kind)")
        #expect(presenter.thing("old") == nil, "\(kind)")
    default:
        #expect(presenter.screen.tabs[.urgent] == ["old"], "\(kind)")
        #expect(presenter.screen.footerError == before.footerError, "\(kind)")
        #expect(presenter.screen.footerErrorDetail == before.footerErrorDetail, "\(kind)")
    }
}

// The app starts its first scan at the same time as `last`, so the scan
// usually runs before the saved output comes. The header must still show
// that it runs next to the saved time, until that scan gives its result.
@MainActor
@Test func aSavedOutputKeepsAScanThatRuns() throws {
    let out = try output(things: [thingJSON("a")])
    let presenter = Presenter()
    presenter.scanStarted()
    presenter.applySaved(.output(out), now: now)
    #expect(presenter.screen.scanning)
    #expect(presenter.screen.lastScan == out.generated)
}

// The app scans at least once a day, so a last scan more than 24 hours 30
// minutes old means that a scan was missed, and the header time turns warm.
@MainActor
@Test(arguments: [
    (24.5 * 3_600, false),
    (24.5 * 3_600 + 1, true),
] as [(TimeInterval, Bool)])
func theLastScanIsOverdueAfterADayAndAHalfHour(age: TimeInterval, overdue: Bool) throws {
    let presenter = shown(try output())
    let lastScan = try #require(presenter.screen.lastScan)
    #expect(presenter.screen.scanIsOverdue(now: lastScan + age) == overdue)
}

@MainActor
@Test func lookupsReadTheLastOutput() throws {
    let presenter = shown(try output(things: [thingJSON("a")], generated: "2026-11-04T12:00:00Z"))
    #expect(presenter.thing("a")?.name == "a")
    #expect(presenter.thing("zzz") == nil)
    #expect(presenter.sentence(for: "may_be_behind") == "It may be behind.")
    #expect(presenter.sentence(for: "nope") == nil)
    #expect(presenter.screen.lastScan == presenter.output?.generated)
}

@MainActor
@Test func theFixtureShowsAScreen() throws {
    let data = try Data(contentsOf: engineOutputFixture())
    let presenter = shown(try decodeScanOutput(data))
    let screen = presenter.screen
    // The fixture has two Today repos, one This week repo and three Later
    // things. The Command Line Tools Python, its one Mac thing near the top
    // before, is Later since R667. The tools repo, whose only critical flaw
    // is in a dev dependency, is This week since R668.
    let today = presenter.output!.things.filter { $0.when == "today" }.map(\.id)
    let week = presenter.output!.things.filter { $0.when == "this_week" }.map(\.id)
    #expect(screen.state == .things)
    #expect(screen.tabs[.urgent] == today)
    #expect(week.count == 1)
    #expect(screen.tabs[.high] == week)
    #expect(screen.tabs[.low]?.count == 3)
    #expect(screen.icon == .attention(count: 2))
    #expect(presenter.shownTab == .urgent)
}

// Ruling R549: "Ignored · N ›" counts every ignored thing once: those of the
// output and those that a pending Ignore hides, in every tab. A thing that
// the person asked back is not ignored any more.
@MainActor
@Test(arguments: [
    ("the output alone", [] as [PendingIgnore], 2),
    ("a pending ignore of a new thing adds one", [pendingEntry("c", when: "later", .toWrite)], 3),
    ("a pending ignore of a listed thing adds none", [pendingEntry("a", .written(at: now))], 2),
    ("a thing asked back leaves the count", [pendingEntry("a", .toRemove)], 1),
])
func theIgnoredCountHoldsEachIgnoredThingOnce(name: String, pending: [PendingIgnore], want: Int) throws {
    let presenter = shown(try output(
        things: [thingJSON("c", when: "later")], ignored: [ignoredJSON("a"), ignoredJSON("b", when: "this_week")]))
    presenter.setPending(pending)
    #expect(presenter.ignoredCount == want, "\(name)")
}

/// entryJSON is one entry of the Docker group with its time word and the
/// IDs of its flaws, all high.
private func entryJSON(_ id: String, when: String, flaws: [String] = [], title: String? = nil) -> String {
    let list = flaws.map { #"{"id": "\#($0)", "title": "t", "level": "high"}"# }.joined(separator: ",")
    return """
        {"id": "\(id)", "place": "mac", "kind": "docker_entry", "name": "\(id)", "location": "",
         "when": "\(when)", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull a new copy"}, "action": {"type": "pull", "title": "\(title ?? "Pull " + id)"},
         "flaws": \(flaws.count), "critical": 0, "flaw_list": [\(list)],
         "docker_entry": {"entry": "image", "commands": []}}
        """
}

/// groupJSON is the group thing of the entries, with the time word and the
/// action of its first entry, as the engine gives its main entry's.
private func groupJSON(_ entries: [(id: String, when: String)]) -> String {
    let first = entries[0]
    return """
        {"id": "docker", "place": "mac", "kind": "docker", "name": "Docker images", "location": "",
         "when": "\(first.when)", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull a new copy"}, "action": {"type": "pull", "title": "Pull \(first.id)"},
         "flaws": 0, "critical": 0,
         "docker": {"summary": {}, "repos": [], "containers": [], "built": [], "no_fix": [],
                    "other": [\(entries.map { entryJSON($0.id, when: $0.when) }.joined(separator: ","))],
                    "unused": [], "not_checked": [], "docker_off": false}}
        """
}

/// GroupRowRow is one row of the rule that places the group row.
struct GroupRowRow: Sendable, CustomTestStringConvertible {
    let name: String
    let pending: [String]
    /// The tab of the group row, or nil when it shows in none.
    let tab: UrgencyTab?
    var testDescription: String { name }
}

// Ruling R571: a pending ignore hides one entry, and the group row goes to
// the tab of the most urgent entry that still shows; with none, the row
// hides. The icon counts the row once.
@MainActor
@Test(arguments: [
    GroupRowRow(name: "nothing pending keeps the engine's tab", pending: [], tab: .urgent),
    GroupRowRow(name: "the only Urgent entry pending moves the row to High", pending: ["u"], tab: .high),
    GroupRowRow(name: "every entry pending hides the row", pending: ["u", "h", "l"], tab: nil),
    GroupRowRow(name: "an entry of Low pending keeps the row in Urgent", pending: ["l"], tab: .urgent),
])
func aPendingIgnoreOfAnEntryMovesTheGroupRow(row: GroupRowRow) throws {
    let out = try output(things: [
        groupJSON([("u", "today"), ("h", "this_week"), ("l", "later")]), thingJSON("a", when: "later"),
    ])
    let presenter = shown(out)
    presenter.setPending(row.pending.map { pendingEntry($0, .toWrite) })
    let tabs = presenter.screen.tabs
    #expect(UrgencyTab.allCases.filter { tabs[$0]?.contains("docker") == true } == (row.tab.map { [$0] } ?? []))
    #expect(presenter.screen.icon == (row.tab == .urgent ? .attention(count: 1) : .idle))
    #expect(presenter.dockerGroup("docker")?.tab == row.tab)
}

// Ruling R571 (which changes R548): M of the progress line counts the
// Urgent entries of the group in place of its one row, so that it counts
// the same units as N, the done entries of the engine.
@MainActor
@Test(arguments: [
    ("two Urgent entries count for the one row", [] as [String], UrgentProgress(fixed: 1, total: 4, ignoredToday: 0)),
    ("a pending entry leaves M and counts as ignored", ["u1"], UrgentProgress(fixed: 1, total: 3, ignoredToday: 1)),
])
func theProgressCountsTheEntriesOfTheGroup(name: String, pending: [String], want: UrgentProgress) throws {
    let out = try output(
        things: [groupJSON([("u1", "today"), ("u2", "today"), ("h", "this_week")]), thingJSON("a")],
        progress: #"{"mac": {"done": 1, "left": 3}}"#)
    let presenter = shown(out)
    presenter.setPending(pending.map { pendingEntry($0, .toWrite) })
    #expect(presenter.progress == want, "\(name)")
}

// The card and the row of the group must not count the flaws, containers
// or images of an entry that the person just ignored, nor take its words.
// With nothing pending, the app's count is the engine's.
@MainActor
@Test func aPendingEntryLeavesTheCountsAndTheWordsOfTheGroup() throws {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let presenter = shown(try decodeScanOutput(Data(contentsOf: url)))
    let group = try #require(presenter.thing("docker"))
    let all = try #require(presenter.dockerGroup("docker"))
    #expect(all.flaws == group.flaws)
    #expect(all.critical == group.critical)
    #expect(all.counts == group.counts)
    #expect(all.sections.summary == group.docker?.summary)
    #expect(all.main.id == group.docker?.order.first)
    #expect(all.main.action.title == group.action.title)
    #expect(all.tab == .urgent)

    // Both entries of the musl flaw used in real attacks: the one image of
    // a Dockerfile and the image of the two containers.
    let musl = all.entries.filter { $0.flawList.contains { $0.exploited } }.map(\.id)
    #expect(musl.count == 2)
    presenter.setPending(musl.map { pendingEntry($0, .toWrite) })
    let left = try #require(presenter.dockerGroup("docker"))
    #expect(left.flaws == group.flaws - 1)
    #expect(left.counts.exploited == 0)
    #expect(left.sections.summary.running == 0 && left.sections.summary.stopped == 0)
    #expect(left.sections.summary.unusedImages == 2)
    #expect(left.sections.entries.map(\.id) == left.entries.map(\.id))
    #expect(!left.entries.map(\.id).contains { musl.contains($0) })
    #expect(left.main.when == "this_week")
    #expect(presenter.screen.tabs[.high]?.contains("docker") == true)
}

// The engine's rule of the main entry (R568, as the controller changed it on
// Task 8): the first entry of the engine's order that shows. Two FROM lines
// of one ref in two Dockerfiles have the same action title and differ only
// in their steps, so no compare of actions can tell them apart. The view
// lists a before b; the engine ranks b first.
@MainActor
@Test func theMainEntryIsTheFirstOfTheEnginesOrderThatShows() throws {
    let title = "Pull worker:1 again and rebuild"
    let a = entryJSON("docker|from|/code/a/Dockerfile|0|worker|pull", when: "today", title: title)
    let b = entryJSON("docker|from|/code/b/Dockerfile|0|worker|pull", when: "today", title: title)
    let line = { (df: String, entry: String) in
        #"{"dockerfile": "\#(df)", "stage_id": "0", "ref": "worker:1", "stage": "shipped", "entries": [\#(entry)]}"#
    }
    let group = """
        {"id": "docker", "place": "mac", "kind": "docker", "name": "Docker images", "location": "",
         "when": "today", "reason": {"code": "critical", "label": "Critical"}, "not_sure": false,
         "effort": {"code": "pull", "label": "Pull a new copy"}, "action": {"type": "pull", "title": "\(title)"},
         "flaws": 0, "critical": 0,
         "docker": {"repos": [{"name": "code", "location": "/code",
                               "lines": [\(line("/code/a/Dockerfile", a)), \(line("/code/b/Dockerfile", b))]}],
                    "order": ["docker|from|/code/b/Dockerfile|0|worker|pull", "docker|from|/code/a/Dockerfile|0|worker|pull"]}}
        """
    let presenter = shown(try output(things: [group]))
    #expect(presenter.dockerGroup("docker")?.main.id == "docker|from|/code/b/Dockerfile|0|worker|pull")
    presenter.setPending([pendingEntry("docker|from|/code/b/Dockerfile|0|worker|pull", .toWrite)])
    #expect(presenter.dockerGroup("docker")?.main.id == "docker|from|/code/a/Dockerfile|0|worker|pull")
}
