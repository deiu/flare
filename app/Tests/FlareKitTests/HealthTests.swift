import Foundation
import Testing

@testable import FlareKit

// The Health page (app stages 3 and 4 plan, Task 18; ruling R196) shows what
// the engine output says about the scan itself: the failed areas, every
// error line and the inputs that Flare did not check, grouped by reason.
// Outputs are built from JSON, so each test shows only the fields that it is
// about, and the decode of an unknown reason code is part of the test.

/// healthOutput is an output with the given health fields and no things.
/// It goes through JSONSerialization, so an error line with quotes or a
/// path with spaces reaches the decode as the engine would write it.
private func healthOutput(
    failedAreas: [String] = [], errors: [String] = [], notChecked: [[String: String]] = [],
    texts: [String: String] = [:], feedGenerated: String? = nil, stale: [String: String] = [:],
    feedExpires: String? = nil, feedChecked: String? = nil, feedSource: String? = nil
) throws -> ScanOutput {
    var json: [String: Any] = [
        "schema": 4, "generated": "2026-11-04T12:00:00Z", "things": [],
        "failed_areas": failedAreas, "errors": errors, "not_checked": notChecked, "texts": texts,
        "stale": stale,
    ]
    // The engine leaves each feed field out when it does not know it
    // (omitempty), so a nil leaves the key out of the JSON.
    let feed = [
        "feed_generated": feedGenerated, "feed_expires": feedExpires, "feed_checked": feedChecked,
        "feed_source": feedSource,
    ]
    for (key, value) in feed {
        if let value {
            json[key] = value
        }
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// entry is one not checked input as the engine writes it.
private func entry(_ name: String, _ reason: String, location: String = "/Applications") -> [String: String] {
    ["kind": "app", "name": name, "version": "1.0", "location": location, "reason": reason]
}

@Test func healthListsEveryErrorLineAsWritten() throws {
    // The lines name the file and the cause in the engine's words; the page
    // keeps their order, their duplicates and every character.
    let lines = [
        #"code: /Users/me/dev/my app/package-lock.json: unexpected end of JSON input"#,
        #"docker: image "web:latest": manifest unknown"#,
        #"code: /Users/me/dev/my app/package-lock.json: unexpected end of JSON input"#,
        #"mac: /Applications/Odd App.app/Contents/Info.plist: not a property list"#,
    ]
    let page = healthPage(try healthOutput(errors: lines))
    #expect(page.errors == lines)
    #expect(!page.isClear)
}

@Test func notCheckedEntriesAreGroupedByReasonWithTheirSentence() throws {
    let output = try healthOutput(
        notChecked: [
            entry("com.example.one", "not_in_mapping"),
            entry("web:latest", "docker_not_running", location: "docker"),
            entry("com.example.two", "not_in_mapping"),
        ],
        texts: [
            "not_in_mapping": "Flare does not know this app.",
            "docker_not_running": "Docker was not running.",
        ])
    let page = healthPage(output)
    // One group per code, in the order in which the engine first gives it,
    // and each group keeps its items in the engine's order.
    #expect(page.notChecked.map(\.reason) == ["not_in_mapping", "docker_not_running"])
    #expect(page.notChecked.map(\.sentence) == ["Flare does not know this app.", "Docker was not running."])
    #expect(page.notChecked.map(\.known) == [true, true])
    #expect(page.notChecked[0].items.map(\.name) == ["com.example.one", "com.example.two"])
    #expect(page.notChecked[1].items == [output.notChecked[1]])
    #expect(!page.isClear)
}

// The engine gives a FROM line that it cannot check once for each stage of
// the Dockerfile (NotChecked.Stage), so one ref in two stages comes twice.
// The person sees the line once, because the app shows no stage.
@Test func aFromLineOfTwoStagesIsListedOnce() throws {
    var first = entry("node:16-alpine", "image_not_pulled", location: "/Users/me/app/Dockerfile")
    first["kind"] = "base_image"
    var second = first
    second["stage"] = "1"
    // Two other inputs that the app reads as equal, such as two versions of
    // one app, both stay.
    var newer = entry("com.example.one", "image_not_pulled")
    newer["version"] = "2.0"
    let page = healthPage(try healthOutput(notChecked: [
        first, second, entry("com.example.one", "image_not_pulled"), newer,
    ]))
    #expect(page.notChecked.map(\.reason) == ["image_not_pulled"])
    #expect(page.notChecked[0].items.map(\.name) == ["node:16-alpine", "com.example.one", "com.example.one"])
}

@Test func aReasonWithoutASentenceGetsTheGeneralOne() throws {
    // A code that this app has never seen, from a newer engine: the output
    // still decodes, and the group shows with the general sentence.
    let output = try healthOutput(
        notChecked: [entry("/Users/me/gone", "folder_not_found", location: "/Users/me/gone")],
        texts: ["not_in_mapping": "Flare does not know this app."])
    let page = healthPage(output)
    #expect(page.notChecked.map(\.reason) == ["folder_not_found"])
    #expect(page.notChecked.map(\.sentence) == [HealthPage.generalSentence])
    #expect(page.notChecked.map(\.known) == [false])
    #expect(page.notChecked[0].items.map(\.location) == ["/Users/me/gone"])
}

@Test(arguments: [
    ("mac", "Apps and tools"),
    ("code", "Code"),
    ("docker", "Docker"),
    // An area that a later engine adds still shows, by its code.
    ("printers", "printers"),
])
func aFailedAreaIsNamed(area: String, name: String) throws {
    let page = healthPage(try healthOutput(failedAreas: [area]))
    #expect(page.failedAreas == [name])
    #expect(!page.isClear)
}

@Test func aCleanScanIsClear() throws {
    let output = try healthOutput(feedGenerated: "2026-11-03T01:00:00Z")
    let page = healthPage(output)
    #expect(page.isClear)
    #expect(page.lastScan == output.generated)
    #expect(page.feedGenerated == output.feedGenerated)
}

@Test func noOutputYetSaysSo() {
    // Before the first output, the page knows nothing: it must not say that
    // Flare checked everything.
    let page = healthPage(nil)
    #expect(page.lastScan == nil)
    #expect(!page.isClear)
}

// The age of the data turns warm on the Health page at the same age as the
// footer warning of the popover, so the two never disagree.
@Test(arguments: [
    ("unknown age", nil, false),
    ("two days", 2.0, false),
    ("just over three days", 3.1, true),
    ("ten days", 10.0, true),
] as [(String, Double?, Bool)])
func oldDataIsMarkedAsTheFooterMarksIt(name: String, days: Double?, stale: Bool) {
    let now = Date(timeIntervalSince1970: 1_793_000_000)
    let feed = days.map { now.addingTimeInterval(-$0 * 86_400) }
    #expect(feedAge(feed, now: now).stale == stale, "\(name)")
}

@Test func aShardThatASyncCouldNotUpdateIsNotClear() throws {
    // The engine counts a scan with stale shards as not complete: their
    // records may be old, so a finding may be missing (doubt-means-not-sure).
    let output = try healthOutput(stale: ["npm": "download failed: timeout", "Go": "bad hash"])
    let page = healthPage(output)
    #expect(page.stale == [
        HealthPage.Shard(name: "Go", reason: "bad hash"),
        HealthPage.Shard(name: "npm", reason: "download failed: timeout"),
    ])
    #expect(!page.isClear)
}

// The tab says "Flare checked everything that it can check." only when
// nothing that Flare knows says otherwise: not after a scan that failed,
// not with old or stale data, and not before an output.
@Test(arguments: [
    ("a clean scan with fresh data", "clean", nil, true),
    ("a later scan failed", "clean", "The scan stopped.", false),
    ("the data is old", "old feed", nil, false),
    ("a shard is stale", "stale", nil, false),
    ("no output", "none", nil, false),
] as [(String, String, String?, Bool)])
func theClearLineShowsOnlyWhenAllIsWell(name: String, output: String, footerError: String?, shows: Bool) throws {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(3_600)
    let page: HealthPage
    switch output {
    case "clean": page = healthPage(try healthOutput(feedGenerated: "2026-11-04T01:00:00Z"))
    case "old feed": page = healthPage(try healthOutput(feedGenerated: "2026-10-30T01:00:00Z"))
    case "stale": page = healthPage(try healthOutput(feedGenerated: "2026-11-04T01:00:00Z", stale: ["npm": "x"]))
    default: page = healthPage(nil)
    }
    #expect(showsClearLine(page: page, footerError: footerError, now: now) == shows, "\(name)")
}

// Before an output, the tab says only what Flare knows (as the popover's
// firstScanMessage, ruling R170): an engine that this app cannot read, no
// scan that ever finished on this Mac, or no result yet.
@Test(arguments: [
    ("the engine output needs an update", Screen.State.needsUpdate, false, HealthPage.updateWords),
    ("the engine has no saved scan", .firstScan, true, HealthPage.noScanWords),
    ("Flare does not know yet", .firstScan, false, HealthPage.noResultWords),
] as [(String, Screen.State, Bool, String)])
func withNoOutputTheTabSaysWhatFlareKnows(name: String, state: Screen.State, noSavedScan: Bool, words: String) {
    var screen = Screen.initial
    screen.state = state
    screen.noSavedScan = noSavedScan
    #expect(noOutputWords(screen) == words, "\(name)")
}

// Old data has a cause, and the tab names it (ruling R297). A scan that
// finished in time read the feed's manifest, so the feed time in its output
// is the newest feed that its publisher made, and only the publisher can
// make it newer. A scan that is overdue, or a later scan that gave no output
// (it failed, or met the lock), says nothing about the publisher: the sync
// may be what failed. A stale shard means that the sync failed for part of
// the data. In those cases a scan can help. Fresh data needs no cause, and
// healthProblems gives a stale shard on fresh data its own row.
@Test(arguments: [
    ("fresh data after a recent scan", 1.0, 2.0, false, false, "none"),
    ("a stale shard on fresh data", 1.0, 2.0, true, false, "none"),
    ("fresh data and a later scan that failed", 1.0, 2.0, false, true, "none"),
    ("no feed time", nil, 2.0, false, false, "none"),
    ("no output", nil, nil, false, false, "none"),
    ("an old feed after a recent scan", 6.0, 2.0, false, false, "publisher"),
    ("an old feed after a scan just inside the scan interval", 6.0, -1.0, false, false, "publisher"),
    ("an old feed and a stale shard after a recent scan", 6.0, 2.0, true, false, "publisher and parts"),
    ("an old feed and a later scan that gave no output", 6.0, 2.0, false, true, "no scan"),
    ("an old feed, a stale shard and a later scan that gave no output", 6.0, 2.0, true, true, "no scan"),
    ("old data and no scan just past the scan interval", 6.0, 1.0, false, false, "no scan"),
    ("old data and no scan for 5 days", 6.0, 120.0, false, false, "no scan"),
    ("old data, no scan for 5 days and a stale shard", 6.0, 120.0, true, false, "no scan"),
] as [(String, Double?, Double?, Bool, Bool, String)])
func oldDataSaysWhyItIsOld(
    name: String, feedDays: Double?, scanHours: Double?, stale: Bool, laterNoOutput: Bool, expect: String
) throws {
    let page: HealthPage
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    if let scanHours {
        let generated = try healthOutput().generated
        // -1 and 1 stand for one minute inside and one minute past the
        // overdue limit of the header, so the rows follow that limit.
        let age: TimeInterval =
            switch scanHours {
            case -1: Screen.overdueAfter - 60
            case 1: Screen.overdueAfter + 60
            default: scanHours * 3_600
            }
        now = generated.addingTimeInterval(age)
        let feed = feedDays.map {
            ISO8601DateFormatter().string(from: now.addingTimeInterval(-$0 * Presenter.secondsPerDay))
        }
        page = healthPage(try healthOutput(feedGenerated: feed, stale: stale ? ["npm": "download failed"] : [:]))
    } else {
        page = healthPage(nil)
    }
    let causes = dataCauses(page: page, laterScanGaveNoOutput: laterNoOutput, now: now)
    switch expect {
    case "publisher":
        #expect(causes == [.feedNotPublished(published: try #require(page.feedGenerated), checked: try #require(page.lastScan))], "\(name)")
    case "publisher and parts":
        #expect(causes == [.feedNotPublished(published: try #require(page.feedGenerated), checked: try #require(page.lastScan)), .partsNotUpdated], "\(name)")
    case "no scan":
        #expect(causes == [.notScannedSince(try #require(page.lastScan))], "\(name)")
    default:
        #expect(causes == [], "\(name)")
    }
}

// The presenter remembers that a scan after the shown output gave no
// output, because the Health tab must not blame the feed's publisher then
// (ruling R297). A new output clears it.
@MainActor
@Test(arguments: [
    ("a scan that failed", "failed", true),
    ("a scan that met the lock", "locked", true),
    ("a failed scan, then an output", "failed then output", false),
] as [(String, String, Bool)])
func theScreenRemembersALaterScanWithNoOutput(name: String, results: String, flag: Bool) throws {
    let presenter = Presenter()
    let output = try healthOutput()
    let now = output.generated.addingTimeInterval(3_600)
    presenter.apply(.output(output), now: now)
    #expect(!presenter.screen.laterScanGaveNoOutput, "\(name)")
    switch results {
    case "locked": presenter.apply(.locked, now: now)
    default: presenter.apply(.failed("feedsync: read manifest: offline"), now: now)
    }
    if results == "failed then output" {
        presenter.apply(.output(output), now: now)
    }
    #expect(presenter.screen.laterScanGaveNoOutput == flag, "\(name)")
}

// The light next to "Last scan" (ruling R309) says how fresh the data of
// the shown output is. Red is the old data of R263, which also wins over an
// overdue scan, so the light never says less than the warm age line.
// Yellow is data that is a day old, a scan that is overdue or gave no
// output later, or a shard that the sync could not update. Without an
// output or a feed time, Flare cannot back a color, so there is no light.
@Test(arguments: [
    ("fresh data after a recent scan", 0.5, 2.0, false, false, Freshness.fresh),
    ("data just under a day old", 0.99, 2.0, false, false, .fresh),
    ("data 1 day old", 1.0, 2.0, false, false, .aging),
    ("data 2 days old", 2.0, 2.0, false, false, .aging),
    ("fresh data and a scan just past the scan interval", 0.5, 1.0, false, false, .aging),
    ("fresh data and a scan just inside the scan interval", 0.5, -1.0, false, false, .fresh),
    ("fresh data and a later scan that gave no output", 0.5, 2.0, false, true, .aging),
    ("fresh data and a stale shard", 0.5, 2.0, true, false, .aging),
    ("data older than the limit after a recent scan", 6.0, 2.0, false, false, .stale),
    ("data older than the limit and no scan for 5 days", 6.0, 120.0, true, true, .stale),
    ("no feed time", nil, 2.0, false, false, nil),
    ("no output", nil, nil, false, false, nil),
] as [(String, Double?, Double?, Bool, Bool, Freshness?)])
func theLightSaysHowFreshTheDataIs(
    name: String, feedDays: Double?, scanHours: Double?, stale: Bool, laterNoOutput: Bool, light: Freshness?
) throws {
    let page: HealthPage
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    if let scanHours {
        let generated = try healthOutput().generated
        // -1 and 1 stand for one minute inside and one minute past the
        // overdue limit of the header, as in oldDataSaysWhyItIsOld.
        let age: TimeInterval =
            switch scanHours {
            case -1: Screen.overdueAfter - 60
            case 1: Screen.overdueAfter + 60
            default: scanHours * 3_600
            }
        now = generated.addingTimeInterval(age)
        let feed = feedDays.map {
            ISO8601DateFormatter().string(from: now.addingTimeInterval(-$0 * Presenter.secondsPerDay))
        }
        page = healthPage(try healthOutput(feedGenerated: feed, stale: stale ? ["npm": "download failed"] : [:]))
    } else {
        page = healthPage(nil)
    }
    #expect(freshness(page: page, laterScanGaveNoOutput: laterNoOutput, now: now) == light, "\(name)")
}

// The feed times of a newer engine (feed hosting design, section 5.3;
// ruling R318) replace the guess of R297 with what the engine knows:
// `feed_checked` is when a sync last read a valid manifest, and
// `feed_expires` is the signed end of the feed. Causes still show only for
// old data, and an expired feed is old data, also before 3 days. A read
// that is past the scan interval says when Flare last read the feed, also
// when a later scan saved an output without a sync. A later scan that
// gave no output keeps the words of R297, because it may have missed a
// newer feed. The rows of oldDataSaysWhyItIsOld are the outputs without
// these fields, and they keep the causes of R297. Hours count back from the
// time of the draw, with -1 and 1 as in hoursAgo; the expiry counts forward.
@Test(arguments: [
    ("an expired feed read 2 hours ago", 2.0, -1.0, 2.0, 2.0, false, false, "expired"),
    ("an expired feed read just inside the scan interval", 2.0, -1.0, -1.0, -1.0, false, false, "expired"),
    ("an expired feed and a stale shard", 2.0, -1.0, 2.0, 2.0, true, false, "expired and parts"),
    ("an expired feed with no read time", 2.0, -1.0, nil, 2.0, false, false, "expired"),
    ("an expired feed read an hour before a scan without a sync", 2.0, -1.0, 3.0, 2.0, false, false, "expired"),
    ("an expired feed not read just past the scan interval", 2.0, -1.0, 1.0, 1.0, false, false, "not read"),
    ("an expired feed not read for 5 days and a stale shard", 6.0, -48.0, 120.0, 120.0, true, false, "not read"),
    ("an old feed that a scan without a sync saved", 6.0, nil, 120.0, 2.0, false, false, "not read"),
    ("an expired feed and a later scan that gave no output", 2.0, -1.0, 2.0, 2.0, false, true, "no scan"),
    ("an old feed that has not expired, read 2 hours ago", 6.0, 24.0, 2.0, 2.0, false, false, "publisher"),
    ("a feed 2 days old that has not expired", 2.0, 1.0, 2.0, 2.0, false, false, "none"),
    ("fresh data not read for a day", 1.2, 20.0, 26.0, 26.0, false, false, "none"),
] as [(String, Double, Double?, Double?, Double, Bool, Bool, String)])
func theFeedTimesSayWhyTheDataIsOld(
    name: String, feedDays: Double, expiresIn: Double?, readHours: Double?, scanHours: Double, stale: Bool,
    laterNoOutput: Bool, expect: String
) throws {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(hoursAgo(scanHours))
    let iso = { (date: Date) in ISO8601DateFormatter().string(from: date) }
    let page = healthPage(
        try healthOutput(
            feedGenerated: iso(now.addingTimeInterval(-feedDays * Presenter.secondsPerDay)),
            stale: stale ? ["npm": "download failed"] : [:],
            feedExpires: expiresIn.map { iso(now.addingTimeInterval($0 * 3_600)) },
            feedChecked: readHours.map { iso(now.addingTimeInterval(-hoursAgo($0))) }))
    let causes = dataCauses(page: page, laterScanGaveNoOutput: laterNoOutput, now: now)
    let published = try #require(page.feedGenerated)
    // The words name the read, or the scan that saved the output when it
    // came first: the engine reads the feed after the inventory, seconds to
    // minutes after the scan starts. Without a read time, that scan read the feed, as in R297.
    let read = min(page.feedChecked ?? generated, generated)
    switch expect {
    case "expired":
        let expires = try #require(page.feedExpires)
        #expect(causes == [.feedExpired(expires: expires, published: published, checked: read)], "\(name)")
    case "expired and parts":
        let expires = try #require(page.feedExpires)
        #expect(
            causes == [.feedExpired(expires: expires, published: published, checked: read), .partsNotUpdated],
            "\(name)")
    case "not read":
        #expect(causes == [.feedNotRead(since: try #require(page.feedChecked))], "\(name)")
    case "no scan":
        #expect(causes == [.notScannedSince(generated)], "\(name)")
    case "publisher":
        #expect(causes == [.feedNotPublished(published: published, checked: read)], "\(name)")
    default:
        #expect(causes == [], "\(name)")
    }
}

/// hoursAgo turns the hours of a row into seconds; -1 and 1 stand for one
/// minute inside and one minute past the overdue limit of the header, so
/// the rows follow that limit.
private func hoursAgo(_ hours: Double) -> TimeInterval {
    switch hours {
    case -1: Screen.overdueAfter - 60
    case 1: Screen.overdueAfter + 60
    default: hours * 3_600
    }
}

// An expired feed is old data (ruling R318): the light is red, the age line
// warm and the clear line gone, also when the feed is less than 3 days old,
// so the light, the age line and the causes agree. Before 3 days the age
// line says that the data is outdated, as the popover footer does, because
// an age such as "less than a day old" warns about nothing. An expiry still
// to come changes nothing.
@Test(arguments: [
    ("a feed 1.5 days old that expired an hour ago", 1.5, -1.0, Freshness.stale, true),
    ("a feed half a day old that expired an hour ago", 0.5, -1.0, .stale, true),
    ("a feed 4 days old that expired 2 days ago", 4.0, -48.0, .stale, true),
    ("a feed 2 days old that expires in an hour", 2.0, 1.0, .aging, false),
    ("a feed half a day old that expires in 40 hours", 0.5, 40.0, .fresh, false),
] as [(String, Double, Double, Freshness, Bool)])
func anExpiredFeedIsOldData(name: String, feedDays: Double, expiresIn: Double, light: Freshness, old: Bool) throws {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(2 * 3_600)
    let iso = { (date: Date) in ISO8601DateFormatter().string(from: date) }
    let page = healthPage(
        try healthOutput(
            feedGenerated: iso(now.addingTimeInterval(-feedDays * Presenter.secondsPerDay)),
            feedExpires: iso(now.addingTimeInterval(expiresIn * 3_600)), feedChecked: iso(generated)))
    #expect(freshness(page: page, laterScanGaveNoOutput: false, now: now) == light, "\(name)")
    #expect(dataIsOld(page, now: now) == old, "\(name)")
    #expect(showsClearLine(page: page, footerError: nil, now: now) == !old, "\(name)")
    // The age words name the expiry only when the age alone is not old.
    let age = feedAge(page.feedGenerated, now: now)
    let expiredWords = old && !age.stale
    #expect((dataAgeWords(page, now: now) == HealthPage.expiredWords) == expiredWords, "\(name)")
    if !expiredWords {
        #expect(dataAgeWords(page, now: now) == age.words, "\(name)")
    }
}

// The light turns yellow when the last read of the feed is overdue, also
// when a later scan without a sync saved the output, so the light agrees
// with feedNotRead before the data is old. -1 and 1 are as in hoursAgo.
@Test(arguments: [
    ("a read just inside the scan interval", -1.0, Freshness.fresh),
    ("a read just past the scan interval", 1.0, .aging),
    ("no read time", nil, .fresh),
] as [(String, Double?, Freshness)])
func aLateReadOfTheFeedTurnsTheLightYellow(name: String, readHours: Double?, light: Freshness) throws {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(2 * 3_600)
    let iso = { (date: Date) in ISO8601DateFormatter().string(from: date) }
    let page = healthPage(
        try healthOutput(
            feedGenerated: iso(now.addingTimeInterval(-0.5 * Presenter.secondsPerDay)),
            feedChecked: readHours.map { iso(now.addingTimeInterval(-hoursAgo($0))) }))
    #expect(freshness(page: page, laterScanGaveNoOutput: false, now: now) == light, "\(name)")
}

// The line under the age line says where the data comes from (ruling
// R317): the host of a feed on the network, or a folder on this Mac, never
// a path. An output without the field, from an older engine, has no line.
@Test(arguments: [
    ("a host with a port", "127.0.0.1:8787", "Feed: 127.0.0.1:8787"),
    ("a host", "feed.example.org", "Feed: feed.example.org"),
    ("a folder", "folder", HealthPage.folderFeedWords),
    ("an empty source", "", nil),
    ("no source", nil, nil),
] as [(String, String?, String?)])
func theFeedLineNamesTheHostOrAFolder(name: String, source: String?, line: String?) throws {
    let page = healthPage(try healthOutput(feedGenerated: "2026-11-04T01:00:00Z", feedSource: source))
    #expect(feedLine(page) == line, "\(name)")
}

// The Health tab says why the last scan ran, but only for the scan that the
// app saved the reasons with: a scan from a terminal or an agent has another
// time and shows no reason. The words are the value of a row, so the first
// one starts with a capital.
@Test(arguments: [
    ("the same time gives the words in order", true, [ScanReason.code, .feed], "New feed data, a repo changed"),
    ("another time gives none", false, [.feed], nil),
    ("no record gives none", true, nil, nil),
] as [(String, Bool, [ScanReason]?, String?)])
func theReasonLineShowsOnlyForTheScanItWasSavedWith(
    row: String, sameTime: Bool, reasons: [ScanReason]?, line: String?
) {
    let scan = Date(timeIntervalSince1970: 1_793_000_000)
    let record = reasons.map { ScanReasonRecord(generated: sameTime ? scan : scan.addingTimeInterval(60), reasons: $0) }
    #expect(reasonWords(record, lastScan: scan) == line, "\(row)")
}

@Test func aRecordSavedAndLoadedWithAFractionOfASecondStillEqualsTheScanTime() {
    let scan = Date(timeIntervalSince1970: 1_793_000_000.123456)
    let store = DictStore()
    ScanReasonRecord(generated: scan, reasons: [.docker]).save(to: store)
    let loaded = ScanReasonRecord.load(from: store)
    #expect(reasonWords(loaded, lastScan: scan) == "Docker")
}

@Test func theSwitchIsOnUntilThePersonTurnsItOff() {
    let store = DictStore()
    #expect(EventScanSetting.isOn(in: store))
    EventScanSetting.set(false, in: store)
    #expect(!EventScanSetting.isOn(in: store))
    EventScanSetting.set(true, in: store)
    #expect(EventScanSetting.isOn(in: store))
}

/// verdictCase gives the page of one row of the verdict and problem tests,
/// 2 hours after a scan on data `feedDays` old, and the time to read it at.
private func verdictCase(
    feedDays: Double, failedAreas: [String] = [], errors: [String] = [], stale: [String: String] = [:]
) throws -> (output: ScanOutput, now: Date) {
    let generated = try healthOutput().generated
    let now = generated.addingTimeInterval(2 * 3_600)
    let feed = ISO8601DateFormatter().string(from: now.addingTimeInterval(-feedDays * Presenter.secondsPerDay))
    let output = try healthOutput(failedAreas: failedAreas, errors: errors, feedGenerated: feed, stale: stale)
    return (output, now)
}

// The verdict (R701, with the controller's ruling of the Task 9 review)
// keeps the three lights of R309. "Flare needs attention" when the light is
// red, when an area failed (a part of the Mac was not checked), or when no
// output exists; else "Flare is working", also with error lines, because the
// owner's Mac has an error line on every scan (R73). Under "Flare is
// working" the count line says "N notes below." and never that Flare can
// miss a flaw; under "Flare needs attention" it says so, except when every
// row is about a notification that Flare could not show. A real failed scan
// (the raw text in `footerErrorDetail`) needs attention too, so Health
// agrees with the bottom line's "The last scan failed."; a locked scan and a
// notification that Flare could not show do not (controller ruling of
// 2026-11-16 on R701).
@Test(arguments: [
    ("green and no problem", 0.5, [String](), [String](), false, String?.none, Freshness?.some(.fresh),
     "Flare is working", String?.none),
    ("yellow and no problem", 2.0, [], [], false, nil, .aging, "Flare is working", nil),
    ("green with error lines only", 0.5, [], ["code: x: bad"], false, nil, .fresh, "Flare is working",
     "1 note below."),
    ("yellow with a stale shard and error lines", 0.5, [], ["code: x: bad"], true, nil, .aging,
     "Flare is working", "2 notes below."),
    ("red: old data", 6.0, [], [], false, nil, .stale, "Flare needs attention",
     "1 problem. Flare can miss a recent flaw."),
    ("green with a failed area", 0.5, ["docker"], [], false, nil, .fresh, "Flare needs attention",
     "1 problem. Flare can miss a recent flaw."),
    ("green with a failed area and errors", 0.5, ["docker"], ["code: x: bad"], false, nil, .fresh,
     "Flare needs attention", "2 problems. Flare can miss a recent flaw."),
    ("no output", nil, [], [], false, nil, nil, "Flare needs attention", nil),
    ("no output and a notification not shown", nil, [], [], false, Presenter.notShownLine, nil,
     "Flare needs attention", "1 problem."),
    ("no output and a failed scan", nil, [], [], false, Presenter.scanFailedLine, nil, "Flare needs attention",
     "1 problem. Flare can miss a recent flaw."),
    ("green and a failed scan", 0.5, [], [], false, Presenter.scanFailedLine, .fresh, "Flare needs attention",
     "1 problem. Flare can miss a recent flaw."),
    ("green with error lines and a failed scan", 0.5, [], ["code: x: bad"], false, Presenter.scanFailedLine, .fresh,
     "Flare needs attention", "2 problems. Flare can miss a recent flaw."),
    ("green and a locked scan", 0.5, [], [], false, lockedLine, .fresh, "Flare is working", "1 note below."),
    ("green and a notification not shown", 0.5, [], [], false, Presenter.notShownLine, .fresh, "Flare is working",
     "1 note below."),
] as [(String, Double?, [String], [String], Bool, String?, Freshness?, String, String?)])
func theVerdictFollowsTheLightAndTheProblems(
    name: String, feedDays: Double?, failedAreas: [String], errors: [String], stale: Bool, footer: String?,
    light: Freshness?, words: String, line: String?
) throws {
    var page = healthPage(nil)
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    if let feedDays {
        let made = try verdictCase(
            feedDays: feedDays, failedAreas: failedAreas, errors: errors, stale: stale ? ["npm": "x"] : [:])
        page = healthPage(made.output)
        now = made.now
    }
    var screen = Screen.initial
    screen.footerError = footer
    // Only a failed scan has a raw text (Presenter.apply(.failed)).
    screen.footerErrorDetail = footer == Presenter.scanFailedLine ? "feedsync: read manifest: offline" : nil
    let problems = healthProblems(page: page, screen: screen, now: now)
    let verdict = healthVerdict(
        page: page, problems: problems, laterScanGaveNoOutput: false, scanFailed: screen.scanFailed, now: now)
    #expect(verdict.light == light, "\(name)")
    #expect(verdict.words == words, "\(name)")
    #expect(verdict.line == line, "\(name)")
    // The heading of the group of rows follows the verdict, so it agrees
    // with the count line: notes under "Flare is working".
    #expect(verdict.heading == (words == "Flare is working" ? "Notes" : "Problems"), "\(name)")
}

/// The footer error of a locked scan, as the presenter sets it.
private let lockedLine = "A scan is running elsewhere. Flare tries again in 5 minutes."

// The verdict reads the failed scan from the presenter's own screen: after
// a scan that failed, Health says "Flare needs attention" while the bottom
// line says "The last scan failed.", and a lock after it, which clears the
// raw text, gives "Flare is working" again (controller ruling of 2026-11-16
// on R701). The technical details say the same verdict as the tab.
@MainActor
@Test func aFailedScanNeedsAttentionAndALockDoesNot() throws {
    let (output, now) = try verdictCase(feedDays: 0.5)
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    let page = healthPage(output)
    func verdict() -> HealthVerdict {
        let screen = presenter.screen
        return healthVerdict(
            page: page, problems: healthProblems(page: page, screen: screen, now: now),
            laterScanGaveNoOutput: screen.laterScanGaveNoOutput, scanFailed: screen.scanFailed, now: now)
    }
    #expect(verdict().words == HealthVerdict.working)
    presenter.apply(.failed("feedsync: read manifest: offline"), now: now)
    #expect(verdict().words == HealthVerdict.attention)
    #expect(verdict().heading == "Problems")
    #expect(technicalDetails(page: page, screen: presenter.screen, now: now).contains("Verdict: Flare needs attention"))
    presenter.apply(.locked, now: now)
    #expect(verdict().words == HealthVerdict.working)
}

// "Scan Now" shows only when a scan can help (R297, kept by the controller's
// ruling of the Task 9 review): a failed area, a failed or missing scan, no
// recent scan, or old data whose cause a scan can fix. Never on a clean
// page, never when only the feed's publisher can help, and not for error
// lines alone or a notification that Flare could not show.
@Test(arguments: [
    ("a clean page", 0.5, 2.0, [String](), [String](), false, String?.none, false),
    ("error lines alone", 0.5, 2.0, [], ["code: x: bad"], false, nil, false),
    ("old data that only the publisher can fix", 6.0, 2.0, [], [], false, nil, false),
    ("old data and error lines", 6.0, 2.0, [], ["code: x: bad"], false, nil, false),
    ("a notification not shown", 0.5, 2.0, [], [], false, Presenter.notShownLine, false),
    ("a failed area", 0.5, 2.0, ["docker"], [], false, nil, true),
    ("a stale shard", 0.5, 2.0, [], [], true, nil, true),
    ("old data and a stale shard", 6.0, 2.0, [], [], true, nil, true),
    ("a later scan that failed", 0.5, 2.0, [], [], false, Presenter.scanFailedLine, true),
    ("no recent scan", 0.5, 30.0, [], [], false, nil, true),
    ("old data and no recent scan", 6.0, 30.0, [], [], false, nil, true),
    ("no output", nil, 2.0, [], [], false, nil, true),
] as [(String, Double?, Double, [String], [String], Bool, String?, Bool)])
func scanNowShowsOnlyWhenAScanCanHelp(
    name: String, feedDays: Double?, scanHours: Double, failedAreas: [String], errors: [String], stale: Bool,
    footer: String?, shows: Bool
) throws {
    var page = healthPage(nil)
    var now = Date(timeIntervalSince1970: 1_793_000_000)
    if let feedDays {
        let generated = try healthOutput().generated
        now = generated.addingTimeInterval(scanHours * 3_600)
        let feed = ISO8601DateFormatter().string(from: now.addingTimeInterval(-feedDays * Presenter.secondsPerDay))
        page = healthPage(
            try healthOutput(
                failedAreas: failedAreas, errors: errors, feedGenerated: feed, stale: stale ? ["npm": "x"] : [:]))
    }
    var screen = Screen.initial
    screen.footerError = footer
    screen.laterScanGaveNoOutput = footer == Presenter.scanFailedLine
    let problems = healthProblems(page: page, screen: screen, now: now)
    #expect(offersScanNow(page: page, problems: problems, now: now) == shows, "\(name)")
}

/// ProblemTag is the kind of a problem row without its values, so a row of
/// the table names the kinds in order.
private enum ProblemTag: Equatable {
    case data, partFailed, errors, lastScanFailed
}

private func tag(_ kind: HealthProblemKind) -> ProblemTag {
    switch kind {
    case .data: .data
    case .partFailed: .partFailed
    case .errors: .errors
    case .lastScanFailed: .lastScanFailed
    }
}

// Each kind of problem is one row, in the order data, part, errors, last
// scan, and each row opens to the raw lines of today. Nothing that the tab
// showed before goes away: a stale shard on data that is not old still has
// its row (the old "Data not updated"), and a footer error with no raw text,
// such as a locked scan, still shows its words.
@MainActor
@Test(arguments: [
    "two failed areas", "errors and a failed scan", "a stale shard on fresh data", "every kind on old data",
    "a locked scan",
])
func eachProblemKindIsOneRow(name: String) throws {
    let errors = ["code: /Users/me/dev/shop/package-lock.json: unexpected end of JSON input", #"docker: image "web": bad"#]
    var feedDays = 0.5
    var failedAreas: [String] = []
    var lines: [String] = []
    var stale: [String: String] = [:]
    switch name {
    case "two failed areas": failedAreas = ["mac", "docker"]
    case "errors and a failed scan": lines = errors
    case "a stale shard on fresh data": stale = ["npm": "download failed: connection reset"]
    case "every kind on old data":
        feedDays = 6
        failedAreas = ["docker"]
        lines = errors
    default: break
    }
    let (output, now) = try verdictCase(feedDays: feedDays, failedAreas: failedAreas, errors: lines, stale: stale)
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    switch name {
    case "errors and a failed scan", "every kind on old data":
        presenter.apply(.failed("feedsync: read manifest: offline"), now: now)
    case "a locked scan":
        presenter.apply(.locked, now: now)
    default: break
    }
    let page = healthPage(output)
    let problems = healthProblems(page: page, screen: presenter.screen, now: now)
    switch name {
    case "two failed areas":
        #expect(problems.map { tag($0.kind) } == [.partFailed])
        #expect(problems.first?.detail.count == 2)
    case "errors and a failed scan":
        #expect(problems.map { tag($0.kind) } == [.errors, .lastScanFailed])
        #expect(problems.first?.kind == .errors(count: 2))
        #expect(problems.first?.detail == errors)
        #expect(problems.last?.detail == ["feedsync: read manifest: offline"])
    case "a stale shard on fresh data":
        #expect(problems.map(\.kind) == [.data(.partsNotUpdated)])
        #expect(problems.first?.detail == ["npm: download failed: connection reset"])
    case "every kind on old data":
        // The failed scan after the output means that Flare cannot blame
        // the publisher (R297), so the data row is the scan that did not
        // finish.
        #expect(problems.map { tag($0.kind) } == [.data, .partFailed, .errors, .lastScanFailed])
        #expect(problems.first?.kind == .data(.notScannedSince(try #require(page.lastScan))))
    default:
        #expect(problems.map { tag($0.kind) } == [.lastScanFailed])
        #expect(problems.first?.words == presenter.screen.footerError)
        #expect(problems.first?.detail == [])
    }
}

// No reason code shows as text (R701): a reason with a sentence shows the
// sentence, and one with none, from a newer engine, shows "Other reasons".
// The count of each row is the count of its inputs.
@Test func noReasonCodeShowsAsText() throws {
    let page = healthPage(
        try healthOutput(
            notChecked: [
                entry("com.example.one", "not_in_mapping"), entry("com.example.two", "not_in_mapping"),
                entry("/Users/me/dev/old", "folder_not_found_v2"),
            ],
            texts: ["not_in_mapping": "Flare does not know which reports apply."]))
    let rows = notCheckedRows(page: page, sentence: page.sentence(of:))
    #expect(rows.map(\.reason) == ["not_in_mapping", "folder_not_found_v2"])
    #expect(rows.map(\.words) == ["Flare does not know which reports apply.", "Other reasons"])
    #expect(rows.map(\.count) == [2, 1])
    for row in rows {
        #expect(!row.words.contains(row.reason))
    }
    // Two reasons with no sentence are two "Other reasons" rows, so the
    // second line of such a row gives its count and its code, and the rows
    // can be told apart; a row with a sentence needs no second line.
    #expect(otherReasonsNote(rows[0]) == nil)
    let note = try #require(otherReasonsNote(rows[1]))
    #expect(note.contains("folder_not_found_v2") && note.contains("1"))
}

// "Copy the technical details" gives one text for a report with every raw
// line of the output and the screen, as they came: the error lines, the
// stale shards with their reasons, the raw text of a failed scan, the feed
// source and times, and each input that Flare did not check with its place
// and reason code.
@MainActor
@Test func theTechnicalDetailsHoldEveryRawLine() throws {
    let errors = ["code: /Users/me/dev/my app/package-lock.json: unexpected end of JSON input"]
    let output = try healthOutput(
        failedAreas: ["docker"], errors: errors,
        notChecked: [entry("com.example.tool", "not_in_mapping", location: "/Applications/Tool.app")],
        texts: ["not_in_mapping": "Flare does not know which reports apply."],
        feedGenerated: "2026-10-29T06:00:00Z", stale: ["npm": "download failed: connection reset"],
        feedSource: "feed.example.org")
    let presenter = Presenter()
    let now = output.generated.addingTimeInterval(2 * 3_600)
    presenter.apply(.output(output), now: now)
    presenter.apply(.failed("feedsync: read manifest: offline"), now: now)
    let text = technicalDetails(page: healthPage(output), screen: presenter.screen, now: now)
    for line in errors + [
        "npm: download failed: connection reset", "feedsync: read manifest: offline", "com.example.tool",
        "/Applications/Tool.app", "not_in_mapping", "feed.example.org", "2026-10-29T06:00:00Z", "2026-11-04T12:00:00Z",
    ] {
        #expect(text.contains(line), "missing: \(line)")
    }
}
