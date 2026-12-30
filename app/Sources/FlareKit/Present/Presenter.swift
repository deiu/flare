import Combine
import FlareNetwork
import Foundation

// The presenter turns scan results into what the panel shows (app stages
// design, section 4, stage 1). It holds no view code and never reads the
// clock: the caller gives `now`, so a test can set any time.

/// Screen is everything that the panel and the menu bar icon need.
public struct Screen: Sendable, Equatable {
    public enum State: Sendable, Equatable {
        /// No scan has given a result yet.
        case firstScan
        /// The engine output has a schema that this app does not know.
        case needsUpdate
        /// A scan ran and no thing needs the person.
        case allClear
        case things
    }

    public var state: State
    /// The things that each tab shows, in the engine order, which is the
    /// order of urgency (spec 3.2, ruling R542). A thing put aside until
    /// tomorrow and a thing that a pending ignore hides are in no tab. Every
    /// tab has a key, also an empty one.
    public var tabs: [UrgencyTab: [Thing.ID]]
    /// The things that the person or their agent ignored, from the output,
    /// without those that a pending Show again or Undo names: the person
    /// asked for them back, and the next scan shows them (spec 4.3).
    public var ignored: [IgnoredThing]
    public var lastScan: Date?
    public var footerWarning: String?
    /// The part of the status view that `footerWarning` is about, which
    /// "Learn more" opens at (R676); nil with no warning.
    public var footerWarningPart: HealthPart?
    public var footerError: String?
    /// The raw text of a failed scan, which the status view shows; nil for
    /// every other footer error. The bottom line of the old popover had room
    /// for one short sentence, so a failed scan says only that it failed
    /// (`Presenter.scanFailedLine`), and "Learn more" opens the status view,
    /// which has this text (R693). It travels with `footerError`: each step
    /// that keeps the error keeps it, and each that sets another clears it.
    public var footerErrorDetail: String?
    /// True when the last scan failed. Only `Presenter.apply(.failed)` sets
    /// `footerErrorDetail`, so a locked scan and a notification line are
    /// not a failed scan; Health reads this so its verdict agrees with the
    /// bottom line's "The last scan failed." (controller ruling of
    /// 2026-11-16 on R701).
    public var scanFailed: Bool { footerErrorDetail != nil }
    /// The reasons of the inputs that the last output did not check, from
    /// its `not_checked` list, the list that the status view reads.
    /// `bottomMessage` decides which of them gives a message (Docker off, and
    /// the Chrome note of R712); the screen only carries them.
    public var notCheckedReasons: Set<String>
    public var icon: IconState
    /// True from the start of a scan until its result, of any kind: the
    /// "Scan now" button of the header shows a ring (R713), and "Scan Now"
    /// of the status view says "Scanning…". The icon does not change (app stages
    /// design, section 4).
    public var scanning: Bool
    /// True when `flare-engine last` said that no scan has finished on this
    /// Mac. Only then is the first scan of the app really the first, and
    /// the panel may say "for the first time"; while `last` has not
    /// answered, or after it failed, Flare does not know (ruling R170).
    public var noSavedScan: Bool
    /// True when a scan after the shown output gave no output: it failed or
    /// met the lock. The status view then does not blame the feed's
    /// publisher for old data, because the sync may be what failed (ruling
    /// R297). An output clears it.
    public var laterScanGaveNoOutput: Bool

    static let initial = Screen(
        state: .firstScan, tabs: emptyTabs, ignored: [],
        lastScan: nil, footerWarning: nil, footerWarningPart: nil, footerError: nil, footerErrorDetail: nil,
        notCheckedReasons: [], icon: .noResult,
        scanning: false, noSavedScan: false, laterScanGaveNoOutput: false)

    // Every tab has a key, so a view and the tab rule read an empty tab as
    // an empty list and never as a missing one.
    static let emptyTabs = Dictionary(uniqueKeysWithValues: UrgencyTab.allCases.map { ($0, [Thing.ID]()) })

    // The app scans at least once a day: the safety scan comes a day after
    // the start of the last scan (R593). The 30 minutes more cover a scan
    // that runs up to the runner's 10 minute timeout, so a schedule that
    // runs as planned never turns the header time warm; only a missed scan
    // does (R594). The status view (dataCauses) reads it too: a scan in time
    // read the feed, so its feed time is the publisher's newest.
    nonisolated static let overdueAfter = TimeInterval(Scheduler.safetyInterval.components.seconds) + 30 * 60

    /// scanIsOverdue tells whether the last result is more than 24 hours 30
    /// minutes older than `now`, which means that a safety scan was missed
    /// (the header time then turns warm). Before the first result it is
    /// false, because the header shows no time then.
    public func scanIsOverdue(now: Date) -> Bool {
        guard let lastScan else { return false }
        return now.timeIntervalSince(lastScan) > Self.overdueAfter
    }
}

/// IconState is the menu bar icon: dim while there is no scan result to
/// show, quiet when the Urgent tab shows no thing, or marked when it shows
/// some. The count is of the Urgent things shown, after the Tomorrow and
/// pending filters (ruling R551). It is not drawn; VoiceOver reads it
/// (ruling R423).
public enum IconState: Sendable, Equatable {
    /// No scan result to show: the screen is `.firstScan` or `.needsUpdate`
    /// (ruling R424).
    case noResult
    case idle
    case attention(count: Int)
}

/// Presenter keeps the last good scan output and the screen made from it.
@MainActor public final class Presenter: ObservableObject {
    @Published public private(set) var screen = Screen.initial
    @Published public private(set) var output: ScanOutput?
    /// The tab that the panel shows: the person's choice while it holds
    /// (ruling R542), else the most urgent tab with things. It is decided at
    /// each scan result and at each choice, and never by a pending ignore,
    /// so an Ignore or an Undo does not move the person to another tab: a
    /// tab whose last thing the person ignored shows its empty block.
    @Published public private(set) var shownTab: UrgencyTab = .urgent
    /// The tab that the person chose, or nil when they chose none or a
    /// result cleared the choice (ruling R542). A choice made before the
    /// first result holds over that result, and an unreadable output
    /// (`.needsUpdate`) clears it.
    private var chosenTab: UrgencyTab?
    /// The items that an output dropped, as the output before showed them,
    /// so the gone result of the pane can name the item, say whether a
    /// later scan fixed it and check it again (R734). Each new output keeps
    /// this up to date, so it changes only with `output`, which is published.
    private var departed: [Thing.ID: ShownThing] = [:]
    /// The ignores, Undos and Show agains that no scan has applied yet
    /// (ruling R547). The screen hides or shows things by them.
    private var pending: [PendingIgnore] = []
    /// The time of the result that made the screen. setPending makes the
    /// screen again with it, because the presenter never reads the clock:
    /// a thing put aside until tomorrow shows again at the next result, as
    /// before the tabs.
    private var resultTime: Date?
    /// The calendar of the local day that the progress line counts ignores
    /// in (ruling R548).
    private let calendar: Calendar
    /// Network items ignored locally by the person, keyed by ID + exposure
    /// fingerprint so a new sensitive mount or changed script resurfaces.
    private var networkIgnores: [IgnoredNetworkItem] = []
    /// The provider outlives individual scans and panel views. Its inbox must
    /// remain available while there is no usable engine output.
    let protection = NetworkProtection()
    @Published var protectionState: ProtectionState = .unavailable
    @Published private(set) var inbox: ConnectionInbox
    private var connectionChanges: AnyCancellable?

    // The feed is old after 3 days: the pipeline publishes daily, so a feed
    // this old means that the sync is stuck or that the publisher has not
    // published, and the findings may be out of date. The status view says
    // which (dataCauses, ruling R297).
    // The Health page (feedAge) uses the same limit, and both places also
    // count an expired feed as old (dataIsOld), so the two never differ.
    nonisolated static let staleFeedDays = 3
    nonisolated static let secondsPerDay: TimeInterval = 86_400

    /// Makes a presenter. `calendar` sets the local day of the progress
    /// line; a test gives a fixed one.
    public init(calendar: Calendar = .autoupdatingCurrent, networkStore: (any ChoiceStore)? = nil) {
        self.calendar = calendar
        inbox = ConnectionInbox(store: networkStore)
    }

    /// Restore an already approved filter at launch without waiting for the
    /// first scan. Constructing a presenter for a test never contacts macOS.
    public func startNetworkProtection() {
        guard connectionChanges == nil else { return }
        protection.$state.assign(to: &$protectionState)
        connectionChanges = protection.$events.sink { [weak self] in self?.receiveConnections($0) }
        protection.start()
    }

    func receiveConnections(_ events: [LiveNetworkEvent]) {
        inbox.receive(events)
    }

    func reviewConnections(_ item: NetworkItem) {
        inbox.review(item)
    }

    func undoNetworkReview() {
        inbox.undo()
    }

    /// chooseTab shows `tab` because the person chose it. The choice holds
    /// until a result brings a new thing to a more urgent tab (ruling R542).
    func chooseTab(_ tab: UrgencyTab) {
        chosenTab = tab
        shownTab = tab
    }

    /// progress gives the progress line of the Urgent tab, or nil when it
    /// has nothing to count (ruling R548).
    var progress: UrgentProgress? {
        guard let output, let resultTime, screen.state != .needsUpdate else { return nil }
        // The Docker group counts its Urgent entries that show in place of
        // its one row, because N, the engine's done count, counts entries
        // (ruling R571, which changes R548: "M is the Urgent things shown
        // plus N"). The icon and the tab still count the row once.
        let shown = (screen.tabs[.urgent] ?? []).reduce(0) { count, id in
            guard let group = dockerGroup(id) else { return count + 1 }
            return count + group.entries.filter { UrgencyTab.of(when: $0.when) == .urgent }.count
        }
        return urgentProgress(output: output, shownUrgent: shown, pending: pending, now: resultTime, calendar: calendar)
    }

    /// ignoredCount is the N of "Ignored · N ›" (ruling R549): every
    /// ignored thing of every tab once, those of the output's list and those
    /// that a pending Ignore hides. `screen.ignored` has already left out the
    /// things that the person asked back. The pending list is private, so
    /// the count is made here and not in a view.
    var ignoredCount: Int {
        let pendingIDs = pending.filter(\.state.hidesThing).map(\.thingID)
        return Set(screen.ignored.map(\.id)).union(pendingIDs).count
    }

    /// advisories are the advisories of the last accepted output, or empty
    /// when the engine needs an update or no output has arrived yet.
    var advisories: [Advisory] {
        guard screen.state != .needsUpdate else { return [] }
        return output?.advisories ?? []
    }

    /// advisoryCount is the number of advisory items in the last output,
    /// matching the rows shown in the Advisories list.
    var advisoryCount: Int { advisories.count }

    /// advisoryKeys are the advisory keys in the grouped order that the
    /// Advisories list draws, used to settle the advisory selection on refresh.
    var advisoryKeys: [Advisory.ID] {
        advisoryGroups(advisories).flatMap { $0.advisories.map(\.key) }
    }

    /// Scan ignores never change the live inbox or authorize a connection.
    var networkItems: [NetworkItem] {
        guard screen.state != .needsUpdate else { return inbox.items }
        let all = output?.networkItems ?? []
        if networkIgnores.isEmpty { return inbox.items + all }
        let byID = Dictionary(networkIgnores.map { ($0.id, $0.fingerprint) }, uniquingKeysWith: { first, _ in first })
        return inbox.items + all.filter { item in
            guard let ignoredFP = byID[item.id] else { return true }
            return networkIgnoreFingerprint(for: item) != ignoredFP
        }
    }

    /// ignoredNetworkItems are the Network items the person chose to ignore so
    /// the Network list can offer "Show again" even when all active items are clear.
    var ignoredNetworkItems: [IgnoredNetworkItem] { networkIgnores }

    /// networkCount is the number of active rows shown in the Network view.
    var networkCount: Int { networkItems.count }

    /// A local block by itself is not evidence of an attack.
    var networkHasAlert: Bool { FlareKit.networkHasAlert(networkItems) }

    /// networkKeys are the Network IDs in the section order that NetworkList draws.
    var networkKeys: [NetworkItem.ID] { FlareKit.networkKeys(networkItems) }

    /// setNetworkIgnores updates the ignored Network entries and refreshes the view.
    public func setNetworkIgnores(_ entries: [IgnoredNetworkItem]) {
        guard entries != networkIgnores else { return }
        objectWillChange.send()
        networkIgnores = entries
    }

    /// pendingIgnores gives the pending entries to the lists of ignored
    /// things, which draw the ones that no scan has applied yet (R552).
    var pendingIgnores: [PendingIgnore] { pending }

    /// setPending gives the presenter the pending ignores of the app and
    /// makes the screen again from the last output (ruling R547). It is not
    /// a new result: the tab choice stays (ruling R542), and the scan state
    /// and the footer stay as they are. Before any output it only keeps the
    /// entries, so the first result already hides their things.
    public func setPending(_ entries: [PendingIgnore]) {
        pending = entries
        guard let output, let resultTime, screen.state != .needsUpdate else { return }
        var next = Self.screen(for: output, pending: entries, now: resultTime)
        next.scanning = screen.scanning
        next.footerError = screen.footerError
        next.footerErrorDetail = screen.footerErrorDetail
        next.noSavedScan = screen.noSavedScan
        next.laterScanGaveNoOutput = screen.laterScanGaveNoOutput
        screen = next
    }

    /// showResult puts the screen of a new result in place: the tab choice
    /// holds or clears by the rule of R542, against the tabs of the screen
    /// before.
    /// `first` is true when the presenter had no output before this result.
    /// Its tabs before were empty, so every thing would count as new and
    /// clear a choice; the only choice then is the tab that a click on a
    /// notification asked for, which can come before `last` answers when the
    /// click starts Flare (R788), so the choice holds.
    private func showResult(_ next: Screen, first: Bool) {
        let old = screen.tabs
        screen = next
        if !first {
            chosenTab = tabAfterResult(chosen: chosenTab, old: old, new: next.tabs)
        }
        shownTab = chosenTab ?? UrgencyTab.allCases.first { next.tabs[$0]?.isEmpty == false } ?? .urgent
    }

    /// scanStarted shows that a scan runs. It keeps the last answer on
    /// screen, because the scan may fail and the last good answer must stay.
    public func scanStarted() {
        screen.scanning = true
    }

    /// apply shows one scan result. A failure or a lock keeps the last
    /// screen and only sets the footer error, so a bad scan never hides the
    /// last good answer; an unknown schema drops it, because the app cannot
    /// read the engine any more.
    public func apply(_ result: ScanResult, now: Date) {
        // Every kind of result ends the scan, also a failure or a lock, or
        // "Scan now" would stay busy until the next scan. The cases
        // that make a new screen start from one that is not scanning.
        screen.scanning = false
        switch result {
        case .output(let new):
            let first = output == nil
            departed = departedThings(kept: departed, old: output, new: new)
            output = new
            resultTime = now
            var next = Self.screen(for: new, pending: pending, now: now)
            // A check is not the retry of a failed or locked full scan, and
            // that retry still waits, so the footer keeps its error until a
            // full scan gives an output.
            if new.check != nil {
                next.footerError = screen.footerError
                next.footerErrorDetail = screen.footerErrorDetail
                next.laterScanGaveNoOutput = screen.laterScanGaveNoOutput
            }
            showResult(next, first: first)
        case .locked:
            screen.footerError = "A scan is running elsewhere. Flare tries again in 5 minutes."
            screen.footerErrorDetail = nil
            screen.laterScanGaveNoOutput = true
        case .failed(let message):
            // The line says only that the scan failed; the engine's words
            // can be long and technical, and they go to the status view
            // (R693).
            screen.footerError = Self.scanFailedLine
            screen.footerErrorDetail = message
            screen.laterScanGaveNoOutput = true
        case .needsUpdate:
            output = nil
            resultTime = nil
            // The kept items stay: the panel keeps the selection of the
            // person through this result (`PanelModel`), and the next output
            // that the app can read decides its gone result as before (R734).
            screen = Screen.initial
            screen.state = .needsUpdate
            // The next output that the app can read is a first result again,
            // which keeps a choice; a choice of the screen that is gone must
            // not hold over it and hide a new Urgent thing (R542).
            chosenTab = nil
        }
    }

    /// applySaved shows what `flare-engine last` gave at launch: the output
    /// that the last scan saved, shown as a scan result is, so the person
    /// sees the last answer at once and not an empty "first time" view.
    ///
    /// A scan of this run is newer than anything the database held at
    /// launch, so once a scan gave an answer (an output, or an unknown
    /// schema) the saved result is ignored (ruling R171). A failure or a lock
    /// gives no answer, so the saved output still shows after one, and the
    /// footer keeps that scan's error. A scan that runs stays shown as running:
    /// the app starts its first scan at the same time as `last`, so that
    /// scan usually runs when the saved output comes.
    public func applySaved(_ result: LastResult, now: Date) {
        guard output == nil, screen.state != .needsUpdate else { return }
        switch result {
        case .output(let saved):
            output = saved
            resultTime = now
            var next = Self.screen(for: saved, pending: pending, now: now)
            next.scanning = screen.scanning
            next.footerError = screen.footerError
            next.footerErrorDetail = screen.footerErrorDetail
            next.laterScanGaveNoOutput = screen.laterScanGaveNoOutput
            showResult(next, first: true)
        case .noSavedScan:
            screen.noSavedScan = true
        case .failed:
            // The app knows nothing more than before; the scan that follows
            // gives the answer.
            break
        }
    }

    /// scanFailedLine is the footer error of a failed scan (redesign
    /// proposal 5.2, R693). The raw text of the failure is
    /// `Screen.footerErrorDetail`.
    public nonisolated static let scanFailedLine = "The last scan failed."

    /// mayHaveMissedLine ends the footer after a run that was asked to
    /// record and gave nothing that the app can read (rulings R209 and
    /// R213). The engine usually recorded nothing then, so the words say
    /// "may".
    public nonisolated static let mayHaveMissedLine = "Flare may have missed a notification."

    /// notShownLine is the footer after the engine recorded a notification
    /// that macOS did not show (ruling R187): the post failed, or the person
    /// turned notifications off while the run went on (ruling R212).
    public nonisolated static let notShownLine = "Flare could not show a notification. Open Flare to see what is new."

    /// notificationFailed says in the footer that the person may have missed
    /// a notification that the engine recorded as sent (rulings R187 and
    /// R209). The engine's record cannot be taken back, so the footer is the
    /// only word the person gets. It stays until the next result: the output
    /// of a full scan builds a new screen (the output of a check keeps the
    /// footer), and a failure or a lock writes its own error
    /// over it, because the footer shows one piece of news (R113). The
    /// caller calls it after `apply` of the same result, so a footer error is
    /// the cause of that scan.
    public func notificationFailed() {
        if let cause = screen.footerError {
            // A scan that recorded but gave no output: its cause stays in
            // front, because it says what to fix, and the panel cannot show
            // the new problem yet.
            screen.footerError = Self.withCause(cause, Self.mayHaveMissedLine)
        } else if screen.state == .needsUpdate {
            // The panel already says that Flare needs an update, and
            // until then Flare cannot show what is new.
            screen.footerError = Self.mayHaveMissedLine
        } else {
            // A post that failed after an output: the panel shows the
            // problem that the notification was about.
            screen.footerError = Self.notShownLine
        }
    }

    /// summaryNotShown says in the footer that the person may not have seen
    /// the daily summary (ruling R213). With a cause, the recording summary
    /// gave nothing that the app can read, and the engine may have recorded
    /// it; without one, the engine recorded it and macOS did not show it
    /// (rulings R187 and R212). An error that the footer shows already (of
    /// a scan) stays in front, as in notificationFailed, because it says
    /// what to fix. The line is added once: a summary that fails at each
    /// check leaves the footer as it is. It stays until the next scan
    /// result, as the line of a scan does. The app also calls it with no
    /// cause for a held post of a scan banner or a summary that may be missed
    /// (R735), because the line is true for any notification that the engine
    /// recorded and it reads no older footer as its cause.
    public func summaryNotShown(cause: String?) {
        let line = cause.map { Self.withCause($0, Self.mayHaveMissedLine) } ?? Self.notShownLine
        guard let shown = screen.footerError else {
            screen.footerError = line
            return
        }
        if !shown.hasSuffix(line) {
            screen.footerError = Self.withCause(shown, line)
        }
    }

    /// withCause puts a cause in front of a line, as one sentence each.
    private static func withCause(_ cause: String, _ line: String) -> String {
        let trimmed = cause.hasSuffix(".") ? String(cause.dropLast()) : cause
        return "\(trimmed). \(line)"
    }

    /// thing gives the thing of the last output with this ID: a thing of
    /// the main list, or an entry of the Docker group, whose detail and
    /// Ignore work as for any thing (ruling R577).
    public func thing(_ id: Thing.ID) -> Thing? {
        output?.allThings.first { $0.id == id }
    }

    /// lastShown gives the item with this ID as the last output that listed
    /// it showed it, when a later output dropped it; nil for an item that is
    /// still listed or that this run of the app never saw (R734).
    public func lastShown(_ id: Thing.ID) -> ShownThing? {
        departed[id]
    }

    /// dockerGroup gives the Docker group of the last output as the main
    /// view shows it now: without the entries that a pending ignore hides,
    /// with the counts and the main entry of those that show (ruling R571).
    /// It is nil for an ID that is not the group, and when no entry shows.
    public func dockerGroup(_ id: Thing.ID) -> ShownDockerGroup? {
        guard let output, let resultTime, let group = output.things.first(where: { $0.id == id }) else { return nil }
        return Self.shownGroup(group, pending: pending, now: resultTime)
    }

    /// dockerGroups gives the shown group of each group thing among `things`,
    /// by ID, for the rows of the list, which take the words of the entries
    /// that show and not the engine's words for the whole group (R571).
    func dockerGroups(of things: [Thing]) -> [Thing.ID: ShownDockerGroup] {
        var groups: [Thing.ID: ShownDockerGroup] = [:]
        for thing in things {
            if let group = dockerGroup(thing.id) { groups[thing.id] = group }
        }
        return groups
    }

    /// shownGroup gives the shown group of a group thing, or nil for any
    /// other thing. The screen uses the same time as the tabs, the time of
    /// the result, so the Docker pane and its row agree.
    private static func shownGroup(_ thing: Thing, pending: [PendingIgnore], now: Date) -> ShownDockerGroup? {
        guard thing.kind == dockerGroupKind, let docker = thing.docker else { return nil }
        let hidden = Set(pending.filter(\.state.hidesThing).map(\.thingID))
        return shownDockerGroup(docker, hidden: hidden, now: now)
    }

    public func sentence(for code: String) -> String? {
        output?.texts[code]
    }

    private static func screen(for output: ScanOutput, pending: [PendingIgnore], now: Date) -> Screen {
        // A thing put aside until tomorrow stays out of every tab until its
        // time has come (things design, section 5; rulings R110 and R136).
        // The engine keeps its `when`, so the app must check the time itself.
        // A pending ignore hides its thing at once, before a scan applies the
        // marks (ruling R547).
        let hidden = Set(pending.filter(\.state.hidesThing).map(\.thingID))
        let askedBack = Set(pending.filter(\.state.asksBack).map(\.thingID))
        let visible = output.things.filter {
            ($0.tomorrowUntil ?? .distantPast) <= now && !hidden.contains($0.id)
        }
        // The engine order is the order of urgency, and each tab keeps it. A
        // time word that this app does not know (from a newer engine) goes
        // to Low, so the thing still shows and never gives a false all clear
        // (ruling R131).
        var tabs = Screen.emptyTabs
        for thing in visible {
            // The Docker group goes to the tab of its most urgent entry that
            // shows, and hides when none does (ruling R571), so an Ignore of
            // its one Urgent entry moves the row at once. A group with no
            // entry to read, which the engine never writes, keeps its own
            // time word, so that it never drops out without a word.
            if thing.kind == dockerGroupKind, thing.docker?.entries.isEmpty == false {
                if let group = shownGroup(thing, pending: pending, now: now) {
                    tabs[group.tab, default: []].append(thing.id)
                }
                continue
            }
            tabs[UrgencyTab.of(when: thing.when), default: []].append(thing.id)
        }

        var screen = Screen.initial
        screen.state = tabs.values.allSatisfy(\.isEmpty) ? .allClear : .things
        screen.tabs = tabs
        screen.ignored = output.ignored.filter { !askedBack.contains($0.id) }
        screen.lastScan = output.generated
        let warning = warning(for: output, now: now)
        screen.footerWarning = warning?.words
        screen.footerWarningPart = warning?.part
        screen.notCheckedReasons = Set(output.notChecked.map(\.reason))
        let urgent = tabs[.urgent]?.count ?? 0
        screen.icon = urgent == 0 ? .idle : .attention(count: urgent)
        return screen
    }

    // Only the first warning shows: old data, then a part of the scan that
    // failed. Error lines alone give no warning: the engine reports errors
    // on every normal scan of the owner's Mac (R73, Review Focus 1). Docker
    // off is no warning here: Docker can be off for weeks, and it would hide
    // the warnings below it and every message that the bottom line ranks
    // after them, so the bottom line reads it from `notCheckedReasons`
    // (controller ruling of 2026-11-16 on R693). Each warning names the part
    // of the status view that says more, so the footer link opens there
    // (R676); the words and the part come from one decision, so they cannot
    // disagree.
    private static func warning(for output: ScanOutput, now: Date) -> (words: String, part: HealthPart)? {
        // Old data is the rule of the Health page (dataIsOld): older than 3
        // days, or past the signed end of the feed (R318), so the footer and
        // the status view agree (R263). The words are the page's age line
        // (dataAgeWords), which says that the data is outdated when the feed
        // has expired before it is 3 days old, without the period that the
        // footer lines do not have.
        if let feed = output.feedGenerated,
            dataIsOld(feedGenerated: feed, feedExpires: output.feedExpires, now: now)
        {
            let words = dataAgeWords(feedGenerated: feed, feedExpires: output.feedExpires, now: now)
            // The Last scan section has the age line and the causes.
            return (words.hasSuffix(".") ? String(words.dropLast()) : words, .top)
        }
        if !output.failedAreas.isEmpty {
            return ("Part of the scan failed", .failedAreas)
        }
        return nil
    }

    /// The reason code of the inputs that Flare did not check because Docker
    /// did not run.
    nonisolated static let dockerNotRunning = "docker_not_running"
}
