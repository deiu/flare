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

private func output(
    things: [String] = [], feedGenerated: Date? = nil, failedAreas: [String] = [],
    notChecked: [String] = [], errors: [String] = [], generated: String = "2026-11-04T12:00:00Z",
    feedExpires: Date? = nil
) throws -> ScanOutput {
    let feed = (feedGenerated.map { #", "feed_generated": "\#($0.formatted(.iso8601))""# } ?? "")
        + (feedExpires.map { #", "feed_expires": "\#($0.formatted(.iso8601))""# } ?? "")
    let areas = failedAreas.map { "\"\($0)\"" }.joined(separator: ",")
    let checked = notChecked.map {
        #"{"kind": "image", "name": "n", "location": "l", "reason": "\#($0)"}"#
    }.joined(separator: ",")
    let errs = errors.map { "\"\($0)\"" }.joined(separator: ",")
    let json = """
        {"schema": 3, "generated": "\(generated)", "things": [\(things.joined(separator: ","))],
         "texts": {"may_be_behind": "It may be behind."}, "failed_areas": [\(areas)],
         "not_checked": [\(checked)], "errors": [\(errs)]\(feed)}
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
        presenter.apply(.needsUpdate(schema: 4), now: now)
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

@MainActor
@Test func nextUpIsTheFirstTodayThing() throws {
    let presenter = shown(try output(things: [thingJSON("w", when: "this_week"), thingJSON("a"), thingJSON("b")]))
    #expect(presenter.screen.state == .things)
    #expect(presenter.screen.nextUp == "a")
    #expect(presenter.todayRows.mac == ["b"])
    #expect(presenter.screen.thisWeek == ["w"])
}

@MainActor
@Test func nextUpFallsBackToThisWeek() throws {
    let presenter = shown(try output(things: [thingJSON("l", when: "later"), thingJSON("w1", when: "this_week"), thingJSON("w2", when: "this_week")]))
    #expect(presenter.screen.nextUp == "w1")
    #expect(presenter.todayRows.mac.isEmpty)
    #expect(presenter.screen.icon == .idle)
}

@MainActor
@Test func noThingsIsAllClear() throws {
    let presenter = shown(try output())
    #expect(presenter.screen.state == .allClear)
    #expect(presenter.screen.nextUp == nil)
}

@MainActor
@Test func todayIsSplitByPlace() throws {
    let presenter = shown(try output(things: [
        thingJSON("n"), thingJSON("m1"), thingJSON("c1", place: "code"), thingJSON("m2"), thingJSON("c2", place: "code"),
    ]))
    #expect(presenter.screen.nextUp == "n")
    #expect(presenter.todayRows.mac == ["m1", "m2"])
    #expect(presenter.todayRows.code == ["c1", "c2"])
}

@MainActor
@Test func theIconCountsTodayThings() throws {
    let presenter = shown(try output(things: [thingJSON("a"), thingJSON("b", place: "code"), thingJSON("c", when: "later")]))
    #expect(presenter.screen.icon == .attention(count: 2))
}

@MainActor
@Test func aTomorrowThingLeavesToday() throws {
    let later = (now + 3600).formatted(.iso8601)
    let past = (now - 3600).formatted(.iso8601)
    let presenter = shown(try output(things: [
        thingJSON("hidden", tomorrowUntil: later), thingJSON("due", tomorrowUntil: past), thingJSON("w", when: "this_week", tomorrowUntil: later),
    ]))
    #expect(presenter.screen.nextUp == "due")
    #expect(presenter.screen.icon == .attention(count: 1))
    #expect(presenter.screen.thisWeek.isEmpty)
}

// A newer engine may send a time word or a place that this app does not
// know. The thing must still show somewhere, and must not give a false all
// clear (ruling R131, doubt-means-not-sure).
@MainActor
@Test func aThingWithAnUnknownWhenGoesToLater() throws {
    let presenter = shown(try output(things: [thingJSON("x", when: "someday")]))
    let screen = presenter.screen
    #expect(screen.state == .things)
    #expect(screen.nextUp == nil)
    #expect(screen.later == ["x"])
}

// The thing with the unknown place is the second Today thing, because the
// first one is Next up, where the place does not count.
@MainActor
@Test func aTodayThingWithAnUnknownPlaceGoesToOnThisMac() throws {
    let presenter = shown(try output(things: [thingJSON("a"), thingJSON("y", place: "cloud")]))
    let screen = presenter.screen
    #expect(screen.state == .things)
    #expect(screen.nextUp == "a")
    #expect(presenter.todayRows.mac == ["y"])
    #expect(presenter.todayRows.code.isEmpty)
}

@MainActor
@Test func dockerOffIsTheFirstWarning() throws {
    let presenter = shown(try output(
        feedGenerated: now - 10 * day, failedAreas: ["mac"], notChecked: ["docker_not_running"]))
    #expect(presenter.screen.footerWarning == "Docker was not running: images not checked")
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

@MainActor
@Test func errorLinesAloneDoNotWarn() throws {
    let presenter = shown(try output(errors: ["one source was slow"]))
    #expect(presenter.screen.footerWarning == nil)
}

@MainActor
@Test func aFailureKeepsTheLastResult() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed("boom"), now: now)
    #expect(presenter.screen.footerError == "boom")
    #expect(presenter.screen.nextUp == "a")
    #expect(presenter.output != nil)
    presenter.apply(.output(try output(things: [thingJSON("a")])), now: now)
    #expect(presenter.screen.footerError == nil)
}

@MainActor
@Test func aFailureBeforeAnyResultStaysFirstScan() {
    let presenter = Presenter()
    presenter.apply(.failed("boom"), now: now)
    #expect(presenter.screen.state == .firstScan)
    #expect(presenter.screen.footerError == "boom")
}

@MainActor
@Test func lockedSaysAScanRunsElsewhere() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.locked, now: now)
    #expect(presenter.screen.footerError == "A scan is running elsewhere. Flare tries again in 5 minutes.")
    #expect(presenter.screen.nextUp == "a")
}

@MainActor
@Test func anUnknownSchemaNeedsAnUpdate() throws {
    let presenter = shown(try output(things: [thingJSON("a")]))
    presenter.apply(.failed("boom"), now: now)
    presenter.apply(.needsUpdate(schema: 4), now: now)
    #expect(presenter.screen.state == .needsUpdate)
    #expect(presenter.output == nil)
    #expect(presenter.screen.footerError == nil)
    #expect(presenter.screen.nextUp == nil)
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
        default: .needsUpdate(schema: 4)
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

// "Scan now" shows "Scanning…" from the start of a scan until its result.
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
    #expect(presenter.screen.nextUp == "a")
    #expect(presenter.screen.icon == .attention(count: 1))

    let result: ScanResult =
        switch kind {
        case "output": .output(try output())
        case "locked": .locked
        case "failed": .failed("boom")
        default: .needsUpdate(schema: 4)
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
        case "needsUpdate": .needsUpdate(schema: 4)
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
        #expect(presenter.screen.nextUp == "old", "\(kind)")
        #expect(presenter.screen.footerError == before.footerError, "\(kind)")
    }
}

// The app starts its first scan at the same time as `last`, so the scan
// usually runs before the saved output comes. The header must still say
// "Scanning…" next to the saved time, until that scan gives its result.
@MainActor
@Test func aSavedOutputKeepsAScanThatRuns() throws {
    let out = try output(things: [thingJSON("a")])
    let presenter = Presenter()
    presenter.scanStarted()
    presenter.applySaved(.output(out), now: now)
    #expect(presenter.screen.scanning)
    #expect(presenter.screen.lastScan == out.generated)
}

// The app scans every 4 hours, so a last scan more than 4 hours 30 minutes
// old means that a scan was missed, and the header time turns warm.
@MainActor
@Test(arguments: [
    (4.5 * 3_600, false),
    (4.5 * 3_600 + 1, true),
] as [(TimeInterval, Bool)])
func theLastScanIsOverdueAfterFourAndAHalfHours(age: TimeInterval, overdue: Bool) throws {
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
    // The fixture has two Today repos, one This week Mac thing and three
    // Later things, so a real engine output fills every list but Today on
    // this Mac.
    let today = presenter.output!.things.filter { $0.when == "today" }.map(\.id)
    #expect(screen.state == .things)
    #expect(screen.nextUp == today.first)
    #expect(presenter.todayRows.code == Array(today.dropFirst()))
    #expect(presenter.todayRows.mac.isEmpty)
    #expect(screen.thisWeek.count == 1)
    #expect(screen.later.count == 3)
    #expect(screen.icon == .attention(count: 2))
}

// The rows below the card hold Today minus the shown thing, so the card may
// show any Today thing and no thing shows twice or goes missing. The engine
// order is m1, m2 (apps), c1, c2 (code).
@MainActor
@Test(arguments: [
    (0, ["m2"], ["c1", "c2"]),  // the shown thing is the first
    (1, ["m1"], ["c1", "c2"]),  // the shown thing is in apps
    (2, ["m1", "m2"], ["c2"]),  // the shown thing is in code
])
func theRowsHoldTodayMinusTheShownThing(steps: Int, mac: [String], code: [String]) throws {
    let presenter = shown(
        try output(things: [
            thingJSON("m1"), thingJSON("m2"), thingJSON("c1", place: "code"), thingJSON("c2", place: "code"),
        ]))
    for _ in 0..<steps { presenter.stepNextUp(.next) }
    #expect(presenter.todayRows.mac == mac)
    #expect(presenter.todayRows.code == code)
}
