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
}

/// healthPage makes the Health page of `output`, or the page before the
/// first output when it is nil.
public func healthPage(_ output: ScanOutput?) -> HealthPage {
    guard let output else {
        return HealthPage(
            lastScan: nil, feedGenerated: nil, failedAreas: [], stale: [], errors: [], notChecked: [])
    }
    // The groups follow the engine's order and not the order of a
    // dictionary, so the page shows the same order on every draw.
    var groups: [HealthPage.Group] = []
    var index: [String: Int] = [:]
    var items: [[NotCheckedEntry]] = []
    for entry in output.notChecked {
        if let at = index[entry.reason] {
            items[at].append(entry)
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
        lastScan: output.generated, feedGenerated: output.feedGenerated,
        failedAreas: output.failedAreas.map(areaName), stale: stale, errors: output.errors, notChecked: groups)
}

/// showsClearLine tells whether the Health tab may say "Flare checked
/// everything that it can check." It needs a clean page, and also no news
/// that the page does not know: a later scan that failed, or a notification
/// that Flare could not show (the popover's footer error, which "Details"
/// sits next to), and data old enough for the footer warning. A clean scan
/// on old data could miss what the new data knows.
func showsClearLine(page: HealthPage, footerError: String?, now: Date) -> Bool {
    page.isClear && footerError == nil && !feedAge(page.feedGenerated, now: now).stale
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

/// DataCause is one reason why the vulnerability data is old (ruling R297).
/// The output has no flag that says whether its scan synced, and a sync that
/// fails as a whole fails the scan and leaves no output, so a cause is told
/// from the times in the output, its stale shards and whether a later scan
/// gave no output.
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
}

/// dataCauses gives the causes of old data, or none when the data is not
/// old or its age is not known. Old means older than the footer limit
/// (feedAge), so the tab explains exactly the data that the footer warns
/// about. A scan that finished within the scan interval (Screen's overdue
/// rule) is taken as one that read the feed: the app never scans without a
/// sync. `laterScanGaveNoOutput` is Screen's flag: a later scan that failed
/// or met the lock may have failed in the sync, so Flare does not know then
/// that only the publisher can help, and "Scan now" may.
func dataCauses(page: HealthPage, laterScanGaveNoOutput: Bool, now: Date) -> [DataCause] {
    guard let checked = page.lastScan, let published = page.feedGenerated,
        feedAge(published, now: now).stale
    else {
        return []
    }
    if laterScanGaveNoOutput || now.timeIntervalSince(checked) > Screen.overdueAfter {
        // The stale shards of the shown output are old news then; the next
        // scan that "Scan now" starts tells them again.
        return [.notScannedSince(checked)]
    }
    var causes: [DataCause] = [.feedNotPublished(published: published, checked: checked)]
    if !page.stale.isEmpty {
        causes.append(.partsNotUpdated)
    }
    return causes
}

/// offersScanNow tells whether the tab shows "Scan now" below the causes:
/// only when a scan can help. A feed that only its publisher can make newer
/// gets no button, because a scan would find the same feed.
func offersScanNow(_ causes: [DataCause]) -> Bool {
    causes.contains { if case .feedNotPublished = $0 { false } else { true } }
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
    /// day old or more, the last scan is overdue or a later scan gave no
    /// output, or a shard was not updated.
    case aging
    /// The data is older than the footer limit (R263), so the tab shows the
    /// warm age line and the causes of R297.
    case stale
}

/// freshness gives the light of the "Last scan" title, or nil when Flare
/// cannot back a color: before an output, or when the engine did not know
/// the age of the data. It uses the limits that the tab already shows, so
/// the light never disagrees with the words below it: the footer limit of
/// feedAge for red, which wins over everything else; the one-day line of
/// the age words, the overdue rule of the header and `laterScanGaveNoOutput`
/// (as in dataCauses) and the stale shards of the output for yellow.
func freshness(page: HealthPage, laterScanGaveNoOutput: Bool, now: Date) -> Freshness? {
    guard let checked = page.lastScan, let published = page.feedGenerated else {
        return nil
    }
    if feedAge(published, now: now).stale {
        return .stale
    }
    // A day is where the age words change from "less than a day old" to
    // "1 day old", so yellow starts at the same words.
    let dayOld = now.timeIntervalSince(published) >= Presenter.secondsPerDay
    let overdue = now.timeIntervalSince(checked) > Screen.overdueAfter
    if dayOld || overdue || laterScanGaveNoOutput || !page.stale.isEmpty {
        return .aging
    }
    return .fresh
}
