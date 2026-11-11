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
// the data. In those cases "Scan now" can help. Fresh data needs no cause,
// and a stale shard on fresh data has its own part ("Data not updated").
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
    // "Scan now" shows only when a scan can help: never for a feed that
    // only its publisher can make newer.
    #expect(offersScanNow(causes) == (expect == "no scan" || expect == "publisher and parts"), "\(name)")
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
    // A scan finds the same expired feed, so "Scan now" shows only for a
    // read that failed, a later scan with no output or a stale shard.
    #expect(offersScanNow(causes) == ["not read", "no scan", "expired and parts"].contains(expect), "\(name)")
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

// The Health tab names why the last scan ran, but only for the scan that the
// app saved the reasons with: a scan from a terminal or an agent has another
// time and shows no reason.
@Test(arguments: [
    ("the same time gives the words in order", true, [ScanReason.code, .feed], "Reason: new feed data, a repo changed"),
    ("another time gives none", false, [.feed], nil),
    ("no record gives none", true, nil, nil),
] as [(String, Bool, [ScanReason]?, String?)])
func theReasonLineShowsOnlyForTheScanItWasSavedWith(
    row: String, sameTime: Bool, reasons: [ScanReason]?, line: String?
) {
    let scan = Date(timeIntervalSince1970: 1_793_000_000)
    let record = reasons.map { ScanReasonRecord(generated: sameTime ? scan : scan.addingTimeInterval(60), reasons: $0) }
    #expect(reasonLine(record, lastScan: scan) == line, "\(row)")
}

@Test func aRecordSavedAndLoadedWithAFractionOfASecondStillEqualsTheScanTime() {
    let scan = Date(timeIntervalSince1970: 1_793_000_000.123456)
    let store = DictStore()
    ScanReasonRecord(generated: scan, reasons: [.docker]).save(to: store)
    let loaded = ScanReasonRecord.load(from: store)
    #expect(reasonLine(loaded, lastScan: scan) == "Reason: Docker")
}

@Test func theSwitchIsOnUntilThePersonTurnsItOff() {
    let store = DictStore()
    #expect(EventScanSetting.isOn(in: store))
    EventScanSetting.set(false, in: store)
    #expect(!EventScanSetting.isOn(in: store))
    EventScanSetting.set(true, in: store)
    #expect(EventScanSetting.isOn(in: store))
}
