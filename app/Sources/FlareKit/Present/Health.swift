import Foundation

// The Health page (app stages 3 and 4 plan, Task 18; ruling R196): what the
// last scan output says about the scan itself. The status zone of the panel
// shows one warning at most, and error lines alone give none, because the
// owner's Mac always has one (R73); this page shows all of it. The status
// view of the panel draws the page (plan of the two-part panel, Tasks 11
// and 12, O3; it was the Health tab of Settings before): a verdict, then
// the facts, then one row per kind of problem and per reason of not checked
// inputs, each opening to its raw lines (R701). It holds no view code and
// never reads the clock, so a test can check it from an output alone.

/// HealthPage is what the status view of the panel shows.
public struct HealthPage: Sendable, Equatable {
    /// Group is the inputs that Flare did not check for one reason.
    public struct Group: Sendable, Equatable {
        /// The reason code that the engine gave, as it gave it.
        public let reason: String
        /// The plain sentence of the code from the engine's `texts`, or
        /// `HealthPage.generalSentence` when the engine gave none.
        public let sentence: String
        /// True when the sentence is the engine's own. The row of a group
        /// with no sentence of its own says "Other reasons", and its code is
        /// only in the technical details, so no code shows as text (R701).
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
    /// read, as the panel says them.
    static let updateWords = "Flare needs an update. This app cannot read the results of its engine."
    /// The feed line for a feed in a folder on this Mac (ruling R317). The
    /// engine gives the word "folder" and never the path.
    static let folderFeedWords = "Feed: a folder on this Mac"
    /// The age line of a feed that has expired before it is old by age
    /// (ruling R318). The words say "outdated", not "expired", by the
    /// owner's choice (R358). The status zone of the panel says the same
    /// without the period.
    static let expiredWords = "The vulnerability data is outdated."
}

/// dataAgeWords gives the age line of the page. A feed that expired before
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

/// dataAgeValue gives the age of the data as the value of the row
/// "Vulnerability data" (R701): the words of dataAgeWords without "The
/// vulnerability data is", because the label says what the value is about
/// (builder words after mockup 6.4).
func dataAgeValue(_ page: HealthPage, now: Date) -> String {
    guard let feed = page.feedGenerated else {
        return "Age not known"
    }
    // An expired feed that is not old by age says so, as dataAgeWords does
    // (R318), because "less than a day old" next to a red light warns about
    // nothing.
    if !feedAge(feed, now: now).stale, feedHasExpired(page.feedExpires, now: now) {
        return "Outdated"
    }
    let days = max(0, Int(now.timeIntervalSince(feed) / Presenter.secondsPerDay))
    switch days {
    case 0: return "Less than a day old"
    case 1: return "1 day old"
    default: return "\(days) days old"
    }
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

/// HealthPart is a part of the status view that it can open at (R676):
/// the top, which holds the verdict and the facts, the
/// group "Problems" (R701; the case keeps the name of the part that it held
/// first), or the row of one reason of the inputs that Flare did not check.
public enum HealthPart: Hashable, Sendable {
    case top
    case failedAreas
    case notChecked(reason: String)
}

/// footerPart is the part of the status view that the message of the
/// status zone is about, where its "Learn more" opens the view (R676). The
/// name says "footer", the line of the old popover. A footer error shows
/// first in the zone; its row is in "Problems", right under the verdict that
/// counts it and the facts, so the view opens at the top, where the verdict
/// says that something is wrong. Else the warning names its part. With
/// neither, the view opens at the top.
func footerPart(_ screen: Screen) -> HealthPart {
    if screen.footerError != nil {
        return .top
    }
    return screen.footerWarningPart ?? .top
}

/// shownPart is `part` when the status view shows it on `page`, else the
/// top (R676): a scan after the footer line can remove the part, and the
/// view then opens at its top, not where the scroll happened to be.
func shownPart(_ part: HealthPart, on page: HealthPage) -> HealthPart {
    switch part {
    case .top:
        return .top
    case .failedAreas:
        return page.failedAreas.isEmpty ? .top : part
    case .notChecked(let reason):
        return page.notChecked.contains { $0.reason == reason } ? part : .top
    }
}

/// showsClearLine tells whether the status view may say "Flare checked
/// everything that it can check." It needs a clean page, and also no news
/// that the page does not know: a later scan that failed, or a notification
/// that Flare could not show (the footer error in the status zone of the
/// panel, which "Learn more" sits next to), and old data (dataIsOld). A
/// clean scan on old data could miss what the new data knows.
func showsClearLine(page: HealthPage, footerError: String?, now: Date) -> Bool {
    page.isClear && footerError == nil && !dataIsOld(page, now: now)
}

/// dataIsOld tells whether the page treats the data as old: older than the
/// footer limit (feedAge, ruling R263), or past the signed end that its
/// publisher gave it (feed hosting design, section 5.3; ruling R318). The
/// age line, the light and the causes all ask this one question, and so
/// does the status zone of the panel (Presenter), so the two places agree on
/// when the data is old, as R263 requires.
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
/// panel's firstScanMessage does (ruling R170): the notice of a bundle with
/// no engine (`notice`, the only text that names why no scan can run, so it
/// wins, as it wins in the pane), the engine writes a schema that this app
/// cannot read, the engine said that no scan has finished on this Mac, or
/// Flare does not know yet.
func noOutputWords(_ screen: Screen, notice: String?) -> String {
    if let notice {
        return notice
    }
    if screen.state == .needsUpdate {
        return HealthPage.updateWords
    }
    return screen.noSavedScan ? HealthPage.noScanWords : HealthPage.noResultWords
}

/// areaName gives the name of a scan area in the words of the panel. An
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
    /// The last scan could not update some feed shards; the row of this
    /// cause opens to each shard with its reason.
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
/// data is not old or its age is not known, so the page explains exactly the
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
        // scan that "Scan Now" starts tells them again.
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
            + "so this data may be old. Press Scan Now to scan again."
    case .partsNotUpdated:
        return "Flare could not update some of this data. Press Scan Now to try again."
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
        return "Flare last read the feed \(checkedAgo(since, now: now)). Press Scan Now to read it again."
    }
}

/// feedAge gives the age of the vulnerability data in words, and whether
/// it is old enough for the footer warning. Old data has the footer's words
/// (Presenter), so the person reads the same sentence in both places, and
/// the page adds the causes of dataCauses below it.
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
    /// past the signed end of the feed (R318). The page shows the warm age
    /// line and the causes of old data then.
    case stale
}

/// freshness gives the light of the "Last scan" title, or nil when Flare
/// cannot back a color: before an output, or when the engine did not know
/// the age of the data. It uses the limits that the page already shows, so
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

/// HealthVerdict is the head of the status view (R701): the light of
/// R309 and one sentence that follows it, so a person reads first whether
/// Flare works, and then why not.
struct HealthVerdict: Equatable {
    /// The light of R309, or nil when Flare cannot back a color.
    let light: Freshness?
    /// "Flare is working" or "Flare needs attention", or, while the first
    /// scan runs, the title of the first-scan pane (`healthReading`).
    let words: String
    /// The count of the problem rows: "<N> problems. Flare can miss a
    /// recent flaw." under "Flare needs attention", "<N> notes below." under
    /// "Flare is working", or nil with no row.
    let line: String?

    /// heading names the group of rows under the facts: "Notes" under
    /// "Flare is working", so it agrees with "N notes below.", and
    /// "Problems" under "Flare needs attention" (controller ruling of the
    /// Task 9 review).
    var heading: String {
        words == Self.working ? "Notes" : "Problems"
    }

    static let working = "Flare is working"
    static let attention = "Flare needs attention"
}

/// healthVerdict gives the verdict of the page (R701, with the controller's
/// ruling of the Task 9 review). It keeps the three lights of R309, as the
/// proposal's author decided its open question 2. "Flare needs attention"
/// when the light is red, when an area failed (a part of the Mac was not
/// checked), when no output exists, or when the last scan failed
/// (`scanFailed`, `Screen.scanFailed`), so the page agrees with the bottom
/// line's "The last scan failed." (controller ruling of 2026-11-16). A
/// locked scan and a notification that Flare could not show are not a
/// failed scan: the next scan runs, and neither says anything about the
/// results. Else "Flare is working", also with error lines, because the
/// owner's Mac has an error line on every scan (R73), and with a yellow
/// light, which is data that starts to age.
///
/// Under "Flare is working" the rows are notes, so the count line never
/// says that Flare can miss a flaw. Under "Flare needs attention" it does,
/// except when every row is about a notification that Flare could not show,
/// which says nothing about a flaw.
func healthVerdict(
    page: HealthPage, problems: [HealthProblem], laterScanGaveNoOutput: Bool, scanFailed: Bool, now: Date
) -> HealthVerdict {
    let light = freshness(page: page, laterScanGaveNoOutput: laterScanGaveNoOutput, now: now)
    let failedArea = problems.contains {
        if case .partFailed = $0.kind { true } else { false }
    }
    let attention = light == .stale || failedArea || page.lastScan == nil || scanFailed
    let count = problems.count
    guard count > 0 else {
        return HealthVerdict(light: light, words: attention ? HealthVerdict.attention : HealthVerdict.working, line: nil)
    }
    guard attention else {
        return HealthVerdict(
            light: light, words: HealthVerdict.working, line: "\(count) \(count == 1 ? "note" : "notes") below.")
    }
    let counted = "\(count) \(count == 1 ? "problem" : "problems")."
    let line = problems.allSatisfy(isNotificationOnly) ? counted : counted + " Flare can miss a recent flaw."
    return HealthVerdict(light: light, words: HealthVerdict.attention, line: line)
}

/// HealthProblemKind is the kind of one row of the group "Problems" (R701).
/// Each kind is one row: the data causes are one row each, because each
/// says a different thing about what can help.
enum HealthProblemKind: Equatable {
    /// One cause of old or not updated data.
    case data(DataCause)
    /// One or more areas whose scanner failed as a whole: `area` is the
    /// names of the areas, joined, so two failed areas are one row.
    case partFailed(area: String)
    /// The error lines of the last scan.
    case errors(count: Int)
    /// The error of a later scan that the status zone of the panel shows: a
    /// scan that failed, met the lock, or could not show a notification.
    case lastScanFailed
}

/// HealthProblem is one row of the group "Problems": the plain words that
/// the row shows, and the raw lines that it opens to (R701). The raw lines
/// are those that the Health tab showed before the redesign (R701), so
/// nothing is lost:
/// the words of a data cause, the stale shards, the failed areas, the error
/// lines and the raw text of a failed scan.
struct HealthProblem: Equatable {
    let kind: HealthProblemKind
    let words: String
    let detail: [String]
}

/// healthProblems gives the rows of "Problems", one per kind, in the order
/// data, failed parts, errors, last scan.
///
/// The data rows are the causes of dataCauses, and a row for the stale
/// shards whenever the output has any, also on data that is not old yet:
/// the Health tab showed "Data not updated" for every stale shard before the
/// redesign, and a part of the data that Flare could not update can miss a
/// flaw (doubt-means-not-sure). A footer error is a row also without a raw
/// text, such as a locked scan, because "Learn more" next to it opens the
/// status view.
func healthProblems(page: HealthPage, screen: Screen, now: Date) -> [HealthProblem] {
    var causes = dataCauses(page: page, laterScanGaveNoOutput: screen.laterScanGaveNoOutput, now: now)
    if !page.stale.isEmpty, !causes.contains(.partsNotUpdated) {
        causes.append(.partsNotUpdated)
    }
    var rows = causes.map { cause in
        HealthProblem(
            kind: .data(cause), words: dataCauseTitle(cause, page: page, now: now),
            detail: cause == .partsNotUpdated
                ? page.stale.map { "\($0.name): \($0.reason)" } : [dataCauseWords(cause, now: now)])
    }
    let areas = page.failedAreas
    if let first = areas.first {
        rows.append(
            HealthProblem(
                kind: .partFailed(area: areas.formatted(.list(type: .and))),
                words: areas.count == 1
                    ? "The \(first) scan did not finish" : "\(areas.count) parts of the scan did not finish",
                detail: areas.map { "The \($0) scan did not finish." }))
    }
    let errors = page.errors
    if !errors.isEmpty {
        rows.append(
            HealthProblem(
                kind: .errors(count: errors.count),
                words: errors.count == 1 ? "1 error in the last scan" : "\(errors.count) errors in the last scan",
                detail: errors))
    }
    if let error = screen.footerError {
        rows.append(
            HealthProblem(kind: .lastScanFailed, words: error, detail: screen.footerErrorDetail.map { [$0] } ?? []))
    }
    return rows
}

/// dataCauseTitle gives the short words of a data cause, the row of
/// "Problems" (builder words after mockup 6.4). The full sentence of
/// dataCauseWords is the row's raw line, one click away.
func dataCauseTitle(_ cause: DataCause, page: HealthPage, now: Date) -> String {
    switch cause {
    case .feedNotPublished(let published, _):
        return "The feed has had no new data since \(published.formatted(.dateTime.day().month(.wide)))"
    case .feedExpired(let expires, _, _):
        return "The vulnerability data became outdated on \(expires.formatted(.dateTime.day().month(.wide)))"
    case .notScannedSince(let checked):
        // The time alone repeats the "Last scan" row above, so the words
        // say first why it is a problem.
        return "The data may be old: the last scan that finished was \(checkedAgo(checked, now: now))"
    case .partsNotUpdated:
        return "Flare could not update the \(page.stale.map(\.name).formatted(.list(type: .and))) data"
    case .feedNotRead(let since):
        return "Flare last read the feed \(checkedAgo(since, now: now))"
    }
}

/// problemNote gives the second line of a problem row, or nil: only a feed
/// that its publisher has to make newer has one, so the person knows at a
/// glance that a scan cannot help (mockup 6.4).
func problemNote(_ kind: HealthProblemKind) -> String? {
    switch kind {
    case .data(.feedNotPublished), .data(.feedExpired):
        "The publisher of the feed has to publish a new one. A scan cannot fix this."
    default:
        nil
    }
}

/// otherReasonsWords names a group of not checked inputs whose reason has
/// no sentence, from a newer engine (builder words, R701), so no reason
/// code shows as text.
let otherReasonsWords = "Other reasons"

/// otherReasonsNote gives the second line of an "Other reasons" row: its
/// count and its code, so two reasons with no sentence can be told apart
/// (controller ruling of the Task 9 review, which narrows "no code shows as
/// text" of R701 for these rows). A row with a sentence gets nil.
func otherReasonsNote(_ row: (reason: String, words: String, count: Int)) -> String? {
    guard row.words == otherReasonsWords else { return nil }
    return "\(row.count) \(row.count == 1 ? "input" : "inputs"), code \(row.reason)"
}

/// offersScanNow tells whether the verdict shows "Scan Now": only when a
/// scan can help (R297, kept by the controller's ruling of the Task 9
/// review). A scan can help with no output, a last scan past the scan
/// interval, an area that failed, a later scan that failed or met the lock,
/// and old or not updated data whose cause is a scan (notScannedSince,
/// feedNotRead, partsNotUpdated). It cannot help a feed that only its
/// publisher can make newer, error lines alone, or a notification that
/// Flare could not show, and a clean page needs no scan.
func offersScanNow(page: HealthPage, problems: [HealthProblem], now: Date) -> Bool {
    guard let lastScan = page.lastScan else {
        return true
    }
    if now.timeIntervalSince(lastScan) > Screen.overdueAfter {
        return true
    }
    return problems.contains { problem in
        switch problem.kind {
        case .data(.notScannedSince), .data(.feedNotRead), .data(.partsNotUpdated), .partFailed: true
        case .lastScanFailed: !isNotificationOnly(problem)
        case .data(.feedNotPublished), .data(.feedExpired), .errors: false
        }
    }
}

/// isNotificationOnly tells whether a problem row is only about a
/// notification that Flare could not show: the footer error of a run that
/// recorded a notification macOS did not show, with no scan error in front
/// of it. A scan cannot help it, and it says nothing about a missed flaw.
func isNotificationOnly(_ problem: HealthProblem) -> Bool {
    problem.kind == .lastScanFailed
        && [Presenter.notShownLine, Presenter.mayHaveMissedLine].contains(problem.words)
}

extension HealthPage {
    /// sentence gives the engine's sentence of `reason`, or nil when the
    /// engine gave none.
    func sentence(of reason: String) -> String? {
        notChecked.first { $0.reason == reason && $0.known }?.sentence
    }
}

/// notCheckedRows gives the rows of "Not checked", one per reason in the
/// engine's order: the sentence that `sentence` gives for the reason, else
/// "Other reasons", and the count of its inputs. A row never shows the code
/// itself (R701); every input still shows when its row opens.
func notCheckedRows(
    page: HealthPage, sentence: (String) -> String?
) -> [(reason: String, words: String, count: Int)] {
    page.notChecked.map { group in
        let words = sentence(group.reason) ?? ""
        return (group.reason, words.isEmpty ? otherReasonsWords : words, group.items.count)
    }
}

/// technicalDetails gives one text with every raw line of the page, for
/// "Copy the technical details": a person can paste it into a report. It
/// holds the times as ISO dates, the feed source, each problem with its raw
/// lines, and each not checked input with its reason code, kind and place.
/// The text goes only to the clipboard of this Mac, by the person's click.
/// With a notice (the engine is missing, `notice`), the line of the last
/// scan names it, as the status view does.
func technicalDetails(page: HealthPage, screen: Screen, now: Date, notice: String? = nil) -> String {
    let iso = ISO8601DateFormatter()
    let reading = healthReading(page: page, screen: screen, now: now, notice: notice)
    let problems = reading.problems
    let verdict = reading.verdict
    var lines = ["Flare health, \(iso.string(from: now))", "Verdict: \(verdict.words)"]
    if let light = verdict.light {
        lines.append("Light: \(light)")
    }
    if let lastScan = page.lastScan {
        lines.append("Last scan: \(iso.string(from: lastScan))")
        lines.append("Vulnerability data: \(dataAgeWords(page, now: now))")
    } else {
        lines.append("Last scan: \(noOutputWords(screen, notice: notice))")
    }
    let times: [(String, Date?)] = [
        ("Feed published", page.feedGenerated), ("Feed expires", page.feedExpires),
        ("Feed last read", page.feedChecked),
    ]
    for (label, time) in times {
        if let time {
            lines.append("\(label): \(iso.string(from: time))")
        }
    }
    if let source = page.feedSource, !source.isEmpty {
        lines.append("Feed source: \(source)")
    }
    if !problems.isEmpty {
        lines.append("")
        lines.append("Problems:")
        for problem in problems {
            lines.append("- \(problem.words)")
            lines += problem.detail.map { "    \($0)" }
        }
    }
    if !page.notChecked.isEmpty {
        lines.append("")
        lines.append("Not checked:")
        for group in page.notChecked {
            lines.append("- \(group.reason) (\(group.items.count)): \(group.sentence)")
            lines += group.items.map { "    \($0.kind) \($0.name) \($0.location)" }
        }
    }
    return lines.joined(separator: "\n")
}

// MARK: The keys of the rows that open

/// HealthRow names a row of the status view that opens, so the panel can
/// keep which rows are open (`StatusViewState`), and a test can draw one
/// open.
enum HealthRow: Hashable {
    /// A row of "Problems", by its kind (HealthProblemKind.rowKey).
    case problem(String)
    /// A row of "Not checked", by its reason code.
    case notChecked(String)
}

extension HealthProblemKind {
    /// rowKey names the row of a kind. Each data cause and each other kind
    /// is at most one row, so the key is unique in the group.
    var rowKey: String {
        switch self {
        case .data(.feedNotPublished): "feedNotPublished"
        case .data(.notScannedSince): "notScannedSince"
        case .data(.partsNotUpdated): "partsNotUpdated"
        case .data(.feedExpired): "feedExpired"
        case .data(.feedNotRead): "feedNotRead"
        case .partFailed: "partFailed"
        case .errors: "errors"
        case .lastScanFailed: "lastScanFailed"
        }
    }
}

// MARK: The reading of the page

/// HealthReading is what the three steps of the Health page give: the page
/// of the output, its problem rows and the verdict that counts them.
struct HealthReading: Equatable {
    let page: HealthPage
    let problems: [HealthProblem]
    let verdict: HealthVerdict
    /// The first scan runs, so the verdict is the quiet words of the first
    /// scan, and the view adds no words with no output under them.
    let firstScanRuns: Bool
}

/// healthReading makes the problem rows and the verdict of `page` on
/// `screen` at `now`: the one place of the steps that the status line
/// (`statusVerdict`), the technical details and the status view of the
/// panel (`statusViewRows`) share, so the three never say different things.
/// The page is the first step (`healthPage`); a caller with an output makes
/// it first.
///
/// While there is no output and the first scan runs and has not failed
/// (`firstScanRuns`, the rule of the dim rows of the list), the verdict is
/// quiet: the words of the first-scan pane (`firstScanMessage`), no light
/// and no count, because Flare is at work and nothing is wrong yet. Red is
/// only for the moment before that scan starts, and after it failed (R812,
/// point 13). A notice (the engine is missing) keeps "Flare needs
/// attention": no scan can run then.
func healthReading(page: HealthPage, screen: Screen, now: Date, notice: String? = nil) -> HealthReading {
    let problems = healthProblems(page: page, screen: screen, now: now)
    if notice == nil, page.lastScan == nil, firstScanRuns(screen) {
        let message = firstScanMessage(screen)
        let verdict = HealthVerdict(light: nil, words: message.title, line: message.line)
        return HealthReading(page: page, problems: problems, verdict: verdict, firstScanRuns: true)
    }
    let verdict = healthVerdict(
        page: page, problems: problems, laterScanGaveNoOutput: screen.laterScanGaveNoOutput,
        scanFailed: screen.scanFailed, now: now)
    return HealthReading(page: page, problems: problems, verdict: verdict, firstScanRuns: false)
}

// MARK: The status view of the panel

// The status view of the two-part panel (plan of the two-part panel, Tasks
// 11 and 12; O3, M11): the Health page in the pane, in place of the Health
// tab of Settings. The rules below give all that the view draws, so the
// view decides nothing. The words are those that the Health tab had, except
// the heading "What Flare did not check", which the plan names.

/// StatusFact is one fact of the status view, as a label and a value, in
/// the order that the Health tab had.
struct StatusFact: Equatable {
    let label: String
    let value: String
    /// The small line under the label: where the data comes from
    /// (`feedLine`), or nil.
    var note: String? = nil
    /// The tone of the value, or nil for plain words: the value of
    /// "Vulnerability data" takes the tone of the light of the data
    /// (`statusDataTone`), so the fact and the light never differ.
    var tone: StatusTone? = nil
}

/// statusDataTone gives the tone of the value of "Vulnerability data": the
/// tone of the light of the data under the verdict (`light`), red with a red
/// light and warm with a yellow one, and plain with a green light, so the
/// fact never says the age in another tone than the light above it. With no
/// light, the value is warm only for old data (`old`, `dataIsOld`): an
/// engine that gave no feed date can still give a signed end that has
/// passed, and old data is never plain (R263, R318).
func statusDataTone(light: StatusLight?, old: Bool) -> StatusTone? {
    guard let light else { return old ? .aging : nil }
    return light.tone == .working ? nil : light.tone
}

/// StatusItem is one input that Flare did not check, as an open row of
/// "What Flare did not check" shows it: its name, and where it is, with the
/// home folder as ~, or nil when the place says nothing more than the name.
/// `help` is the full place, the tooltip.
struct StatusItem: Equatable {
    let name: String
    let place: String?
    let help: String?
}

/// statusItem gives the line of one input, as the Health tab drew it.
func statusItem(_ entry: NotCheckedEntry) -> StatusItem {
    guard !entry.location.isEmpty, entry.location != entry.name else {
        return StatusItem(name: entry.name, place: nil, help: nil)
    }
    return StatusItem(
        name: entry.name, place: (entry.location as NSString).abbreviatingWithTildeInPath, help: entry.location)
}

/// StatusFold is one row of the status view that can open in place: a row
/// of "Problems" (or "Notes") with its raw lines, or a row of "What Flare
/// did not check" with its inputs.
struct StatusFold: Equatable {
    /// The key of the row, also the key of the scroll to it.
    let row: HealthRow
    let words: String
    /// The second line: `problemNote`, or `otherReasonsNote`.
    let note: String?
    /// The count of the inputs of a not checked row; nil for a problem.
    let count: Int?
    /// The raw lines of a problem, never reworded (R196).
    let lines: [String]
    /// The inputs of a not checked row.
    let items: [StatusItem]

    /// The row opens only when it has something to show: a footer error
    /// with no raw text is plain words.
    var opens: Bool { !lines.isEmpty || !items.isEmpty }
}

/// StatusViewRows is everything that the status view draws.
struct StatusViewRows: Equatable {
    /// The verdict: its words are the title, its light the light of R309.
    let verdict: HealthVerdict
    /// The small lines under the title: the count of the problems, then
    /// the words with no output or the clear line.
    let lines: [String]
    /// The tone of the tile: the tone of the lamp of the status line
    /// (`statusTone`), so the tile and the lamp never differ.
    let tone: StatusTone
    /// The light of the data under the lines (`statusLight`), or nil when
    /// the verdict has no light: Flare cannot back a color then.
    let light: StatusLight?
    let facts: [StatusFact]
    /// "Problems", or "Notes" under "Flare is working" (`heading`).
    let problemsHeading: String
    let problems: [StatusFold]
    let notChecked: [StatusFold]

    /// spokenHead is what VoiceOver reads for the head of the view, as one
    /// heading: the verdict, the words of the light, then the lines under
    /// the title. The light shows as words and not only as a color (R818,
    /// point 5), and it is read with the verdict, so the level is never read
    /// apart from what it is about.
    var spokenHead: String {
        ([verdict.words] + (light.map { [$0.words] } ?? []) + lines).joined(separator: ". ")
    }
}

/// StatusLight is the light of the data (R309) as the head of the status
/// view draws it: the glyph of its level, the color of that level as a tone
/// of the lamp, and its words.
struct StatusLight: Equatable {
    let symbol: String
    let words: String
    let tone: StatusTone
}

/// StatusViewWords are the words of the status view that no other rule of
/// the page gives.
enum StatusViewWords {
    /// The heading of the not checked rows (the plan, Task 11; the Health
    /// tab said "Not checked").
    static let notChecked = "What Flare did not check"
    /// The tooltip of a row that opens, closed and open: the words that the
    /// rows of the Health tab had. The status line has its own words
    /// (`StatusLineWords`), so a change of one does not change the other.
    static let showDetails = "Show the details"
    static let hideDetails = "Hide the details"

    /// rowHelp gives the tooltip of a row that opens: what a click does now.
    static func rowHelp(isOpen: Bool) -> String {
        isOpen ? hideDetails : showDetails
    }
}

/// statusLight gives the light of each level (R309): its glyph (filled, and
/// a triangle for yellow, so the three levels differ in shape) and its
/// words, the glyphs and words that the Health tab had, so a person who
/// cannot tell the colors apart, or who uses VoiceOver, still reads the
/// level. Its color is green, yellow or red, the tones of the lamp. It is
/// the one place of the light's glyphs and words.
func statusLight(_ light: Freshness) -> StatusLight {
    switch light {
    case .fresh: StatusLight(symbol: "checkmark.circle.fill", words: "Data is up to date", tone: .working)
    case .aging: StatusLight(symbol: "exclamationmark.triangle.fill", words: "Data is getting old", tone: .aging)
    case .stale: StatusLight(symbol: "xmark.circle.fill", words: "Data is old", tone: .attention)
    }
}

/// statusTileSymbol gives the glyph of the tile of the status view for its
/// tone. Each tone has its own shape, so the tile does not speak by color
/// alone: a shield with a check for green, a clock for warm, a triangle for
/// red (the prototype's glyph of "Flare needs attention"), and a plain
/// shield with no color.
func statusTileSymbol(_ tone: StatusTone) -> String {
    switch tone {
    case .working: "checkmark.shield"
    case .aging: "clock"
    case .attention: "exclamationmark.triangle"
    case .quiet: "shield"
    }
}

/// statusViewRows gives what the status view shows, from the rules of the
/// Health page (M11): the verdict (`healthReading`) with the lines under it,
/// the tone of the lamp, the facts in the order of the page ("Last scan",
/// "Vulnerability data" with where the data comes from, and "Why the last
/// scan ran" only when the app knows it for the scan shown, `reasonWords`),
/// the light of the data, the problem rows with their notes and raw lines,
/// and the not checked rows with their counts and inputs. Whether "Scan
/// Now" shows is the bar's (`Presenter.paneBar`, `statusBar`). With no
/// output there are no facts, and the line under the verdict says why
/// (`noOutputWords`): with a notice its own words, because the head is the
/// only place of the view that can name the missing engine; while the first
/// scan runs no line, because its quiet verdict says it. The value of
/// "Vulnerability data" has the tone of the light (`statusDataTone`). There
/// is no "Next scan" row: no data gives a next scan time (M11).
func statusViewRows(
    page: HealthPage, screen: Screen, reason: ScanReasonRecord?, now: Date, notice: String? = nil
) -> StatusViewRows {
    let reading = healthReading(page: page, screen: screen, now: now, notice: notice)
    let verdict = reading.verdict
    let light = verdict.light.map(statusLight)
    var lines = verdict.line.map { [$0] } ?? []
    if page.lastScan == nil {
        if !reading.firstScanRuns {
            lines.append(noOutputWords(screen, notice: notice))
        }
    } else if showsClearLine(page: page, footerError: screen.footerError, now: now) {
        lines.append(HealthPage.clearWords)
    }
    var facts: [StatusFact] = []
    if let lastScan = page.lastScan {
        facts.append(StatusFact(label: "Last scan", value: checkedAgo(lastScan, now: now)))
        facts.append(
            StatusFact(
                label: "Vulnerability data", value: dataAgeValue(page, now: now), note: feedLine(page),
                tone: statusDataTone(light: light, old: dataIsOld(page, now: now))))
        if let words = reasonWords(reason, lastScan: lastScan) {
            facts.append(StatusFact(label: "Why the last scan ran", value: words))
        }
    }
    let problems = reading.problems.map { problem in
        StatusFold(
            row: .problem(problem.kind.rowKey), words: problem.words, note: problemNote(problem.kind), count: nil,
            lines: problem.detail, items: [])
    }
    let notChecked = notCheckedRows(page: page, sentence: page.sentence(of:)).map { row in
        StatusFold(
            row: .notChecked(row.reason), words: row.words, note: otherReasonsNote(row), count: row.count, lines: [],
            items: (page.notChecked.first { $0.reason == row.reason }?.items ?? []).map(statusItem))
    }
    return StatusViewRows(
        verdict: verdict, lines: lines, tone: statusTone(verdict, late: screen.scanIsOverdue(now: now)),
        light: light, facts: facts, problemsHeading: verdict.heading, problems: problems,
        notChecked: notChecked)
}

/// StatusAsk is what a part of the status view that the person asked for
/// gives: the row that opens, and the row that the view scrolls to (nil:
/// the top, the verdict).
struct StatusAsk: Equatable {
    let open: HealthRow?
    let scroll: HealthRow?
}

/// statusAsk gives the row of `part` on `page` that opens, and where the
/// view scrolls for "Learn more" (R676), as the Health tab did: a part that
/// the page no longer shows gives the top (`shownPart`); the row of a not
/// checked reason or of the failed parts opens and comes into sight; at the
/// top the row of a failed scan opens, because "Learn more" of "The last
/// scan failed." asks for the top, where the row sits right under the
/// verdict (review of R742).
func statusAsk(_ part: HealthPart, page: HealthPage, scanFailed: Bool) -> StatusAsk {
    switch shownPart(part, on: page) {
    case .notChecked(let reason):
        let row = HealthRow.notChecked(reason)
        return StatusAsk(open: row, scroll: row)
    case .failedAreas:
        let row = HealthRow.problem(HealthProblemKind.partFailed(area: "").rowKey)
        return StatusAsk(open: row, scroll: row)
    case .top:
        return StatusAsk(open: scanFailed ? .problem(HealthProblemKind.lastScanFailed.rowKey) : nil, scroll: nil)
    }
}

/// statusShownRows gives the rows of the status view that show open: the
/// rows that the person opened, and the row of the part that was asked for
/// and not yet taken in (`StatusViewState.asked`), resolved on the page of
/// the moment. The ask is taken in when the pane has brought the part into
/// sight (`statusRevealed`): the rows that show open then stay open, and a
/// part whose row the page does not have at that moment opens nothing, also
/// when a later output has the row.
func statusShownRows(_ state: StatusViewState, page: HealthPage, scanFailed: Bool) -> Set<HealthRow> {
    guard let asked = state.asked, let row = statusAsk(asked, page: page, scanFailed: scanFailed).open else {
        return state.open
    }
    return state.open.union([row])
}
