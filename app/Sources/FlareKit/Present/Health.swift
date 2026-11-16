import Foundation

// The Health page (app stages 3 and 4 plan, Task 18; ruling R196): what the
// last scan output says about the scan itself. The popover footer shows one
// warning at most, and error lines alone give none, because the owner's Mac
// always has one (R73); this page shows all of it. It holds no view code and
// never reads the clock, so a test can check it from an output alone.

/// HealthPage is what the Health tab of the Settings window shows.
public struct HealthPage: Sendable, Equatable {
    /// Group is the inputs that Flare did not check for one reason.
    public struct Group: Sendable, Equatable {
        /// The reason code that the engine gave, as it gave it.
        public let reason: String
        /// The plain sentence of the code from the engine's `texts`, or
        /// `HealthPage.generalSentence` when the engine gave none.
        public let sentence: String
        /// True when the sentence is the engine's own. A group with the
        /// general sentence also shows its code, so the person can look it
        /// up.
        public let known: Bool
        public let items: [NotCheckedEntry]
    }

    /// Shard is one part of the feed that the sync could not update.
    public struct Shard: Sendable, Equatable {
        /// The shard as the engine names it, such as "npm".
        public let name: String
        /// Why the sync could not update it, in the engine's words.
        public let reason: String
    }

    /// The time of the scan whose output this page shows; nil before the
    /// first output.
    public let lastScan: Date?
    /// The publish time of the feed that the scan used; nil when the engine
    /// did not know it.
    public let feedGenerated: Date?
    /// The signed end of the feed; nil when the feed has none, or the
    /// engine is older than the field.
    public let feedExpires: Date?
    /// When a sync last read a valid manifest of the feed; nil from an
    /// engine older than the field.
    public let feedChecked: Date?
    /// The host of the feed, or "folder" (ruling R317); nil from an engine
    /// older than the field.
    public let feedSource: String?
    /// The name of each area whose scanner failed as a whole, in the
    /// engine's order.
    public let failedAreas: [String]
    /// The feed shards that the sync could not update, by name. Their
    /// records may be old, so a finding may be missing (doubt-means-not-sure).
    public let stale: [Shard]
    /// Every error line of the scan, as the engine wrote it. The lines name
    /// the file and the cause, so they are never reworded.
    public let errors: [String]
    /// One group per reason code, in the order in which the engine first
    /// gives each code.
    public let notChecked: [Group]

    /// True when the scan reported no failed area, no stale shard, no
    /// error and no input that it could not check. Before the first output
    /// it is false, because Flare cannot say that it checked everything
    /// when it checked nothing.
    public var isClear: Bool {
        lastScan != nil && failedAreas.isEmpty && stale.isEmpty && errors.isEmpty && notChecked.isEmpty
    }

    /// The sentence of a reason code that the engine gave no text for, as a
    /// code that a newer engine adds. The page still lists its items, because
    /// an input that Flare did not check is never left out without a word
    /// (doubt-means-not-sure).
    public static let generalSentence = "Flare could not check these."
    static let clearWords = "Flare checked everything that it can check."
    /// The words before an output, when the engine said that no scan has
    /// finished on this Mac.
    static let noScanWords = "Flare has not finished a scan yet."
    /// The words before an output, when Flare does not know whether a scan
    /// has finished: `last` has not answered, or it failed.
    static let noResultWords = "Flare has no scan result to show yet."
    /// The words when the engine output has a schema that this app cannot
    /// read, as the popover says them.
    static let updateWords = "Flare needs an update. This app cannot read the results of its engine."
    /// The feed line for a feed in a folder on this Mac (ruling R317). The
    /// engine gives the word "folder" and never the path.
    static let folderFeedWords = "Feed: a folder on this Mac"
    /// The age line of a feed that has expired before it is old by age
    /// (ruling R318). The words say "outdated", not "expired", by the
    /// owner's choice (R358). The popover footer says the same without the
    /// period.
    static let expiredWords = "The vulnerability data is outdated."
}

/// dataAgeWords gives the age line of the tab. A feed that expired before
/// the 3 days of R263 says so, because its age can be "less than a day old"
/// with a short `manifest_valid_for` (R315), and those words warn about
/// nothing next to a red light. After 3 days the age says more than the
/// expiry, and the feedExpired cause below gives the date.
func dataAgeWords(_ page: HealthPage, now: Date) -> String {
    dataAgeWords(feedGenerated: page.feedGenerated, feedExpires: page.feedExpires, now: now)
}

/// dataAgeWords is the page's dataAgeWords on the two feed times alone, so
/// the Presenter gives the footer the same words.
func dataAgeWords(feedGenerated: Date?, feedExpires: Date?, now: Date) -> String {
    let age = feedAge(feedGenerated, now: now)
    if !age.stale, feedHasExpired(feedExpires, now: now) {
        return HealthPage.expiredWords
    }
    return age.words
}

/// healthPage makes the Health page of `output`, or the page before the
/// first output when it is nil.
public func healthPage(_ output: ScanOutput?) -> HealthPage {
    guard let output else {
        return HealthPage(
            lastScan: nil, feedGenerated: nil, feedExpires: nil, feedChecked: nil, feedSource: nil, failedAreas: [],
            stale: [], errors: [], notChecked: [])
    }
    // The groups follow the engine's order and not the order of a
    // dictionary, so the page shows the same order on every draw.
    var groups: [HealthPage.Group] = []
    var index: [String: Int] = [:]
    var items: [[NotCheckedEntry]] = []
    for entry in output.notChecked {
        if let at = index[entry.reason] {
            // The engine gives a Docker FROM line that it cannot check once
            // for each stage that names it, and the app shows no stage, so
            // the same line twice would read as a mistake. Only a base image
            // line is merged: other inputs can differ by fields that the app
            // does not read, such as the version, and each must show.
            if entry.kind != "base_image" || !items[at].contains(entry) {
                items[at].append(entry)
            }
        } else {
            index[entry.reason] = items.count
            items.append([entry])
        }
    }
    for list in items {
        let reason = list[0].reason
        let text = output.texts[reason] ?? ""
        groups.append(
            HealthPage.Group(
                reason: reason, sentence: text.isEmpty ? HealthPage.generalSentence : text, known: !text.isEmpty,
                items: list))
    }
    // The engine gives the stale shards as a map; sorted by name, they show
    // in the same order on every draw.
    let stale = output.stale.keys.sorted().map { HealthPage.Shard(name: $0, reason: output.stale[$0] ?? "") }
    return HealthPage(
        lastScan: output.generated, feedGenerated: output.feedGenerated, feedExpires: output.feedExpires,
        feedChecked: output.feedChecked, feedSource: output.feedSource, failedAreas: output.failedAreas.map(areaName),
        stale: stale, errors: output.errors, notChecked: groups)
}

/// HealthPart is a part of the Health tab that the Settings window can
/// open at (R676): the top, which holds the Last scan section with its age
/// line, its causes and the footer error, the parts that failed, or the
/// group of one reason of the inputs that Flare did not check.
public enum HealthPart: Hashable, Sendable {
    case top
    case failedAreas
    case notChecked(reason: String)
}

/// footerPart is the part of the Health tab that the footer line of the
/// popover is about, where its "Learn more" link opens the tab (R676). A
/// footer error shows first in the footer, and the tab shows it in the
/// Last scan section, so it opens at the top; else the warning names its
/// part. With neither, the tab opens at the top.
func footerPart(_ screen: Screen) -> HealthPart {
    if screen.footerError != nil {
        return .top
    }
    return screen.footerWarningPart ?? .top
}

/// shownPart is `part` when the Health tab shows it on `page`, else the
/// top (R676): a scan after the footer line can remove the part, and the
/// tab then opens at its top, not where the scroll happened to be. The
/// parts below the Last scan section show only after a scan, on a page
/// that is not clear.
func shownPart(_ part: HealthPart, on page: HealthPage) -> HealthPart {
    let partsShow = page.lastScan != nil && !page.isClear
    switch part {
    case .top:
        return .top
    case .failedAreas:
        return partsShow && !page.failedAreas.isEmpty ? part : .top
    case .notChecked(let reason):
        return partsShow && page.notChecked.contains { $0.reason == reason } ? part : .top
    }
}

/// showsClearLine tells whether the Health tab may say "Flare checked
/// everything that it can check." It needs a clean page, and also no news
/// that the page does not know: a later scan that failed, or a notification
/// that Flare could not show (the popover's footer error, which "Learn more"
/// sits next to), and old data (dataIsOld). A clean scan on old data could
/// miss what the new data knows.
func showsClearLine(page: HealthPage, footerError: String?, now: Date) -> Bool {
    page.isClear && footerError == nil && !dataIsOld(page, now: now)
}

/// dataIsOld tells whether the tab treats the data as old: older than the
/// footer limit (feedAge, ruling R263), or past the signed end that its
/// publisher gave it (feed hosting design, section 5.3; ruling R318). The
/// age line, the light and the causes all ask this one question, and so
/// does the popover footer (Presenter), so the two places agree on when the
/// data is old, as R263 requires.
func dataIsOld(_ page: HealthPage, now: Date) -> Bool {
    dataIsOld(feedGenerated: page.feedGenerated, feedExpires: page.feedExpires, now: now)
}

/// dataIsOld is the rule of the page's dataIsOld on the two feed times
/// alone, so the Presenter can ask it of an output.
func dataIsOld(feedGenerated: Date?, feedExpires: Date?, now: Date) -> Bool {
    feedAge(feedGenerated, now: now).stale || feedHasExpired(feedExpires, now: now)
}

/// feedHasExpired tells whether the end `expires` of the feed has passed. A
/// feed with no end, such as the frozen test feed, never expires.
func feedHasExpired(_ expires: Date?, now: Date) -> Bool {
    guard let expires else {
        return false
    }
    return expires <= now
}

/// feedLine gives the line under the age line that says where the data
/// comes from (ruling R317), or nil from an engine that does not say. The
/// engine gives a host with its port, or the word "folder" for a folder on
/// this Mac; it never gives a path, so the line never shows one.
func feedLine(_ page: HealthPage) -> String? {
    guard let source = page.feedSource, !source.isEmpty else {
        return nil
    }
    return source == "folder" ? HealthPage.folderFeedWords : "Feed: \(source)"
}

/// noOutputWords says, before an output, only what Flare knows, as the
/// popover's firstScanMessage does (ruling R170): the engine writes a
/// schema that this app cannot read, the engine said that no scan has
/// finished on this Mac, or Flare does not know yet.
func noOutputWords(_ screen: Screen) -> String {
    if screen.state == .needsUpdate {
        return HealthPage.updateWords
    }
    return screen.noSavedScan ? HealthPage.noScanWords : HealthPage.noResultWords
}

/// areaName gives the name of a scan area in the words of the popover. An
/// area that a later engine adds shows by its code, so a failure is never
/// hidden for want of a name.
func areaName(_ area: String) -> String {
    switch area {
    case "mac": "Apps and tools"
    case "code": "Code"
    case "docker": "Docker"
    default: area
    }
}

/// DataCause is one reason why the vulnerability data is old (rulings R297
/// and R318). A sync that fails as a whole fails the scan and leaves no
/// output, so a cause is told from the times in the output, its stale
/// shards and whether a later scan gave no output. An output of an older
/// engine has no time of the last read and no end of the feed; its causes
/// are only the first three, as R297 made them.
enum DataCause: Sendable, Equatable {
    /// The scan at `checked` read the feed, and the newest feed then was
    /// published at `published`. A scan finds the same feed until the
    /// feed's publisher publishes a new one.
    case feedNotPublished(published: Date, checked: Date)
    /// No scan has finished since `since`, or a later scan gave no output,
    /// so the data may be old. The age of the feed says nothing about its
    /// publisher then.
    case notScannedSince(Date)
    /// The last scan could not update some feed shards; the "Data not
    /// updated" part of the tab gives each reason.
    case partsNotUpdated
    /// The feed passed the signed end `expires` that its publisher gave
    /// it, and the read at `checked` found no newer feed than the one
    /// published at `published`. Flare keeps using the data; only the
    /// publisher can make it newer.
    case feedExpired(expires: Date, published: Date, checked: Date)
    /// No sync has read the feed since `since`, the last read that the
    /// engine recorded, so the data may be old and a scan may help.
    case feedNotRead(since: Date)
}

/// dataCauses gives the causes of old data (dataIsOld), or none when the
/// data is not old or its age is not known, so the tab explains exactly the
/// data that its age line marks. The rules, in order:
/// - A last read of the feed (`feedChecked`) past the scan interval
///   (Screen's overdue rule) gives feedNotRead. It also covers an output
///   that a scan with `--no-sync` saved, the case that R297 could not see.
/// - A later scan that failed or met the lock (Screen's flag
///   `laterScanGaveNoOutput`), or a last scan past the scan interval, gives
///   notScannedSince, as in R297: the later scan may have failed in the
///   sync, so Flare does not know then that only the publisher can help.
/// - Else the feed was read in time and found nothing newer. An expired
///   feed gives feedExpired, other old data feedNotPublished, and stale
///   shards add partsNotUpdated.
/// Without `feedChecked`, from an older engine, a scan that finished within
/// the scan interval is taken as one that read the feed, because the app
/// never scans without a sync (R297).
func dataCauses(page: HealthPage, laterScanGaveNoOutput: Bool, now: Date) -> [DataCause] {
    guard let lastScan = page.lastScan, let published = page.feedGenerated, dataIsOld(page, now: now) else {
        return []
    }
    if let read = page.feedChecked, now.timeIntervalSince(read) > Screen.overdueAfter {
        // The stale shards of the shown output are old news then, as below.
        return [.feedNotRead(since: read)]
    }
    if laterScanGaveNoOutput || now.timeIntervalSince(lastScan) > Screen.overdueAfter {
        // The stale shards of the shown output are old news then; the next
        // scan that "Scan now" starts tells them again.
        return [.notScannedSince(lastScan)]
    }
    // The engine sets `generated` when the scan starts and `feedChecked`
    // when its sync reads the manifest, after the inventory: seconds to
    // minutes later. The
    // earlier time keeps the words on the header's "Checked" age for a scan
    // that synced, and gives the true read for an output that a scan
    // without a sync saved later.
    let checked = min(lastScan, page.feedChecked ?? lastScan)
    var causes: [DataCause] = []
    if let expires = page.feedExpires, expires <= now {
        causes.append(.feedExpired(expires: expires, published: published, checked: checked))
    } else {
        causes.append(.feedNotPublished(published: published, checked: checked))
    }
    if !page.stale.isEmpty {
        causes.append(.partsNotUpdated)
    }
    return causes
}

/// offersScanNow tells whether the tab shows "Scan now" below the causes:
/// only when a scan can help. A feed that only its publisher can make newer
/// gets no button, because a scan would find the same feed.
func offersScanNow(_ causes: [DataCause]) -> Bool {
    causes.contains {
        switch $0 {
        case .feedNotPublished, .feedExpired: false
        case .notScannedSince, .partsNotUpdated, .feedNotRead: true
        }
    }
}

/// dataCauseWords gives the words of one cause. The date of the feed is a
/// date and not an age, so the person can compare it with the publisher's
/// own record; the time of the scan has the header's words.
func dataCauseWords(_ cause: DataCause, now: Date) -> String {
    switch cause {
    case .feedNotPublished(let published, let checked):
        let date = published.formatted(date: .long, time: .omitted)
        return "The feed of this data was published on \(date), and the last scan that finished, "
            + "\(checkedAgo(checked, now: now)), found no newer feed. The publisher of the feed has to publish "
            + "a new one; until then a scan finds the same feed."
    case .notScannedSince(let checked):
        // A scan that failed may have synced before it failed, and a scan
        // from the terminal or an agent may have updated the database, so
        // the words say only that no scan finished here.
        return "The last scan that finished was \(checkedAgo(checked, now: now)). No scan has finished since then, "
            + "so this data may be old. Press Scan now to scan again."
    case .partsNotUpdated:
        return "Flare could not update some of this data. The reasons are under \u{201C}Data not updated\u{201D}. "
            + "Press Scan now to try again."
    case .feedExpired(let expires, let published, let checked):
        // The words of the feed hosting design, section 5.3. Both dates are
        // signed by the publisher, so a host cannot make old data look new.
        let end = expires.formatted(date: .long, time: .omitted)
        let date = published.formatted(date: .long, time: .omitted)
        return "This data became outdated on \(end). The last scan, \(checkedAgo(checked, now: now)), read the feed and "
            + "found no newer one. The publisher of the feed has not published since \(date). Until it does, "
            + "Flare keeps using this data."
    case .feedNotRead(let since):
        // The quote of the feed hosting design, section 5.3, said that
        // Flare "could not read" the feed. But this cause also shows when
        // no scan ran, for example while the Mac was asleep, so the words
        // say only when the last read was, with the header's age words.
        return "Flare last read the feed \(checkedAgo(since, now: now)). Press Scan now to read it again."
    }
}

/// feedAge gives the age of the vulnerability data in words, and whether
/// it is old enough for the footer warning. Old data has the footer's words
/// (Presenter), so the person reads the same sentence in both places, and
/// the tab adds the causes of dataCauses below it.
func feedAge(_ feed: Date?, now: Date) -> (words: String, stale: Bool) {
    guard let feed else {
        return ("Flare does not know the age of the vulnerability data.", false)
    }
    let days = max(0, Int(now.timeIntervalSince(feed) / Presenter.secondsPerDay))
    let stale = now.timeIntervalSince(feed) > Double(Presenter.staleFeedDays) * Presenter.secondsPerDay
    switch days {
    case 0: return ("The vulnerability data is less than a day old.", stale)
    case 1: return ("The vulnerability data is 1 day old.", stale)
    default: return ("The vulnerability data is \(days) days old.", stale)
    }
}

/// Freshness is the light next to "Last scan" (ruling R309): how far the
/// person can trust that the shown findings know the recent flaws.
enum Freshness: Sendable, Equatable {
    /// The data is less than a day old, the last scan is in time, and it
    /// updated every shard.
    case fresh
    /// The data is not old yet, but something has started to slip: it is a
    /// day old or more, the last scan or the last read of the feed is
    /// overdue, a later scan gave no output, or a shard was not updated.
    case aging
    /// The data is old (dataIsOld): older than the footer limit (R263), or
    /// past the signed end of the feed (R318). The tab shows the warm age
    /// line and the causes of old data then.
    case stale
}

/// freshness gives the light of the "Last scan" title, or nil when Flare
/// cannot back a color: before an output, or when the engine did not know
/// the age of the data. It uses the limits that the tab already shows, so
/// the light never disagrees with the words below it: old data (dataIsOld,
/// the footer limit or an expired feed) for red, which wins over everything
/// else; the one-day line of the age words, the overdue rule of the header
/// for the last scan and the last read of the feed, `laterScanGaveNoOutput`
/// (as in dataCauses) and the stale shards of the output for yellow.
func freshness(page: HealthPage, laterScanGaveNoOutput: Bool, now: Date) -> Freshness? {
    guard let checked = page.lastScan, let published = page.feedGenerated else {
        return nil
    }
    if dataIsOld(page, now: now) {
        return .stale
    }
    // A day is where the age words change from "less than a day old" to
    // "1 day old", so yellow starts at the same words.
    let dayOld = now.timeIntervalSince(published) >= Presenter.secondsPerDay
    // A last read of the feed past the scan interval is overdue too, also
    // when a later scan without a sync saved the output, so the light
    // agrees with the feedNotRead cause of dataCauses.
    let readLate = page.feedChecked.map { now.timeIntervalSince($0) > Screen.overdueAfter } ?? false
    let overdue = now.timeIntervalSince(checked) > Screen.overdueAfter || readLate
    if dayOld || overdue || laterScanGaveNoOutput || !page.stale.isEmpty {
        return .aging
    }
    return .fresh
}
