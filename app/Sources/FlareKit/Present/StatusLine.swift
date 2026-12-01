import Foundation

// The status zone at the bottom of the list column of the two-part panel
// (plan of the two-part panel, Task 7; M17, B8, B18, R801). It takes the
// place of the one line at the bottom of the old popover and of the time of
// the last scan in its header (O4). The order of `bottomMessage` stays: the first
// message that is not the note of an Ignore shows in a box that grows with
// the sentence, with its button under it; the note itself shows above the
// action bar (O6). With no message the zone is one line: the scan words while
// the first scan runs or a scan runs with Reduce motion on, else a lamp with
// the verdict of the status view and the time of the last scan. While Flare
// works fine (the green lamp) the zone shows nothing at all, because a line
// that says so tells the person nothing to do (R833); the more
// menu of the header has "Flare status" for the way to the status view. The
// rules hold no view code, so a table test reads them.

/// StatusLine is what the status zone shows.
enum StatusLine: Equatable {
    /// A message of `bottomMessage`, in the box that grows.
    case message(BottomMessage)
    /// A scan runs that nothing else shows and no message shows: today's
    /// scan words.
    case scanning
    /// The lamp and its words: the verdict, and the time of the last scan
    /// when there is one.
    case lamp(tone: StatusTone, words: String)
}

/// StatusTone is the color of the lamp of the status line: the light of
/// the status view (R309), so the lamp never says more than the view.
enum StatusTone: Equatable {
    /// Green: the light of the view is green.
    case working
    /// Warm: the light of the view is yellow, or the last scan is late
    /// (`Screen.scanIsOverdue`) when the view draws no light.
    case aging
    /// Red: Flare needs attention, or the light of the view is red.
    case attention
    /// No color: the status view draws no light, because Flare cannot back
    /// one (no age of the data).
    case quiet
}

/// The words of the status line while a scan runs: the words of "Scan Now"
/// of the status view while it scans.
let statusScanningWords = "Scanning…"

/// statusLine gives what the status zone shows, or nil for no line, in
/// this order:
///
/// - `message`, the message of `bottomMessage` (R801).
/// - With a notice (the engine is missing) or an engine that needs an
///   update, the red lamp and "Flare needs attention" alone (B8): no scan
///   can help, and `bottomMessage` gives nil with a notice. These come before
///   a running scan, because a scan cannot change them, and the header ring
///   already shows the scan.
/// - A running scan gives the scan words (`statusScanningWords`) only while
///   the screen has no last scan (the first scan, whose verdict says nothing
///   yet) or while Reduce motion is on, because the ring of the header then
///   stands still (R784). Every other scan shows what the zone shows with no
///   scan, so a scan every few minutes makes no line come and go, and a warm
///   or red lamp stays while it runs.
/// - Else the lamp with the verdict words of the status view, then
///   ". Checked <checkedAgo>" when the screen has a last scan (B18), in the
///   tone of `statusTone`; nil for the green tone (`StatusTone.working`),
///   because the zone shows nothing while Flare works fine.
///
/// `verdict` is asked only when the lamp decides, because the verdict reads
/// every input of the output that Flare did not check, and a message, a
/// notice or the scan words do not need it.
func statusLine(
    message: BottomMessage?, screen: Screen, notice: Bool, reduceMotion: Bool, verdict: () -> HealthVerdict,
    now: Date
) -> StatusLine? {
    if let message { return .message(message) }
    if notice || screen.state == .needsUpdate {
        return .lamp(tone: .attention, words: HealthVerdict.attention)
    }
    if screen.scanning && (screen.lastScan == nil || reduceMotion) { return .scanning }
    let verdict = verdict()
    let tone = statusTone(verdict, late: screen.scanIsOverdue(now: now))
    if tone == .working { return nil }
    guard let last = screen.lastScan else { return .lamp(tone: tone, words: verdict.words) }
    return .lamp(tone: tone, words: "\(verdict.words). Checked \(checkedAgo(last, now: now))")
}

/// statusScanWordsAbove says whether the zone shows the line "Scanning…"
/// above the box of a message: only while a scan runs with Reduce motion on,
/// because the ring of the header then stands still and the message takes
/// the place of the scan words (R784). With motion the turning ring says it.
/// A lamp or the scan words line has no second line. The rule does not read
/// the state: while the engine needs an update, a message such as
/// "Notifications are off" can still show, and a scan under it gets its
/// words too.
func statusScanWordsAbove(line: StatusLine?, scanning: Bool, reduceMotion: Bool) -> Bool {
    guard case .message = line else { return false }
    return scanning && reduceMotion
}

/// The least height of the row "Flare checks no code yet." while a line or
/// a box of the status zone shows under it: the 40 points of a row of the
/// prototype's `.q-foot`.
let noCodeRowOwnHeight: CGFloat = 40

/// noCodeRowHeight gives the least height of the row "Flare checks no
/// code yet." from what the status zone shows under it. With no line the
/// row is the last block of the list column, so it is as high as the action
/// bar of the pane (`ActionBar.height`), and its hairline and the hairline
/// of the bar are one line across the panel, as a zone of one line is
/// (R833). Under a line or a box the zone is the last block and holds that
/// line itself, so the row keeps its own height. It is a least height,
/// because the sentence of the row can take a second line.
func noCodeRowHeight(zone line: StatusLine?) -> CGFloat {
    line == nil ? ActionBar.height : noCodeRowOwnHeight
}

/// statusTone gives the color of the lamp from the verdict as the Health
/// tab draws it (doubt-means-not-sure): red for "Flare needs attention" or
/// a red light; warm for a yellow light; green for a green light; and no
/// color when the tab draws no light. A late scan is warm too, unless the
/// lamp is red already. With a light, the light already says it, because
/// `freshness` gives yellow past the same limit (`Screen.overdueAfter`);
/// with no light, the warm lamp agrees with the words "Checked yesterday".
/// A first scan that is not running has no output, so its verdict is
/// "Flare needs attention" and the lamp is red, never green. While the
/// first scan runs, the verdict has its quiet words and no light, so the
/// tone is quiet (the status line shows "Scanning…" then anyway). The green
/// tone is the one tone that the zone does not draw (`statusLine`).
func statusTone(_ verdict: HealthVerdict, late: Bool) -> StatusTone {
    if verdict.words == HealthVerdict.attention || verdict.light == .stale { return .attention }
    if verdict.light == .aging || late { return .aging }
    return verdict.light == .fresh ? .working : .quiet
}

/// statusVerdict gives the verdict of the status view for the status line:
/// the steps of `healthReading`, which the status view and
/// `technicalDetails` take too, so the words of the line are the words of
/// the view, and the lamp has the color of its light, except a late scan
/// with no light (`statusTone`).
func statusVerdict(output: ScanOutput?, screen: Screen, now: Date) -> HealthVerdict {
    healthReading(page: healthPage(output), screen: screen, now: now).verdict
}

/// StatusInputs is the state of the panel that decides the status zone,
/// apart from the three controllers that the slot observes.
struct StatusInputs {
    let screen: Screen
    /// The mode of the list column. Only the list of updates is the main
    /// view of `bottomMessage`, so the Ignored list shows no notifications
    /// message and no Chrome note (M17).
    let mode: PanelModel.Mode
    let notice: Bool
    /// The panel found Docker.app and can launch it (R761).
    let canLaunchDocker: Bool
    /// The panel can open Full Disk Access (R766).
    let canOpenChrome: Bool
    /// The shown output, for the verdict of the status view.
    let output: ScanOutput?
    let now: Date

    /// line gives the status line for the values that the slot read, or nil
    /// for no line: the message of `bottomMessage` (the note of an Ignore is
    /// not one: it shows above the action bar, O6), then `statusLine`, which
    /// asks for the verdict only when the lamp decides.
    func line(
        notifications: MacNotificationsLine?, dockerStarting: Bool, chromeChecking: Bool, reduceMotion: Bool
    ) -> StatusLine? {
        let message = bottomMessage(
            screen: screen, mainView: mode == .updates, notifications: notifications, notice: notice,
            docker: DockerStart.of(canLaunch: canLaunchDocker, starting: dockerStarting),
            chrome: ChromeAccess.of(canOpen: canOpenChrome, checking: chromeChecking))
        return statusLine(
            message: message, screen: screen, notice: notice, reduceMotion: reduceMotion,
            verdict: { statusVerdict(output: output, screen: screen, now: now) }, now: now)
    }

    /// learnMoreClosesView says whether "Learn more" of the message of
    /// `line` closes the status view (`status`) now, by `learnMoreCloses` on
    /// the page of the shown output; false for a line with no "Learn more".
    /// The tooltip of the button reads it.
    func learnMoreClosesView(_ line: StatusLine?, status: StatusViewState?) -> Bool {
        guard case .message(let message) = line, case .learnMore(let part)? = statusAction(message) else {
            return false
        }
        return learnMoreCloses(part, status: status, page: healthPage(output), scanFailed: screen.scanFailed)
    }
}

/// MessageTone is the tone of the glyph of a message.
enum MessageTone: Equatable {
    /// Red: an error of the last scan.
    case error
    /// Warm: a warning that changes the results, Docker off, or the Chrome
    /// note.
    case warning
    /// Quiet: notifications are off.
    case quiet
}

extension BottomMessage {
    /// words gives the sentence of the message.
    var words: String {
        switch self {
        case .error(let words, _), .data(let words, _), .notChecked(let words, _, _): words
        case .notificationsOff: NotificationsOff.sentence
        case .dockerOff(.starting): BottomLineWords.dockerStarting
        case .dockerOff: BottomLineWords.dockerOff
        }
    }

    /// glyph gives the SF Symbol of the message and its tone. Only an error
    /// is red; a warning, Docker off and the Chrome note are warm, because
    /// the results miss a part until the person acts (R712); the others are
    /// quiet, because they are no problem of the results.
    var glyph: (symbol: String, tone: MessageTone) {
        switch self {
        case .error: ("exclamationmark.circle", .error)
        case .data, .dockerOff, .notChecked: ("exclamationmark.triangle", .warning)
        case .notificationsOff: ("bell.slash", .quiet)
        }
    }
}

/// StatusAction is the button under the sentence of a message.
enum StatusAction: Equatable {
    /// "Learn more": opens the status view of the panel at the part (plan
    /// Task 11, O3), or closes it when that part shows already
    /// (`learnMoreCloses`), as the prototype's "Learn more" toggles the view.
    case learnMore(HealthPart)
    /// "Allow" or "Turn on" (`NotificationsOff.button`).
    case notifications(NotificationsOff)
    /// "Launch Docker" (R761).
    case launchDocker
    /// "Open Settings": opens Full Disk Access (R766).
    case openSettings

    /// The words of the button.
    var words: String {
        switch self {
        case .learnMore: "Learn more"
        case .notifications(let off): off.button
        case .launchDocker: BottomLineWords.launchDocker
        case .openSettings: BottomLineWords.openSettings
        }
    }

    /// The tooltip of the button, which says what a press does: the
    /// tooltips of the bottom line of the old popover, and for "Learn more"
    /// the tooltip of the status line (`StatusLineWords.help`), "Hide the
    /// details" when the press closes the view (`closes`, from
    /// `learnMoreCloses`, the rule that the press runs too) and "Show the
    /// details" when it opens it. The other buttons do not read `closes`.
    func help(closes: Bool) -> String {
        switch self {
        case .learnMore: StatusLineWords.help(statusShows: closes)
        case .notifications(let off): off.help
        case .launchDocker: "Open Docker, then check the Docker images when it runs"
        case .openSettings:
            "Open Full Disk Access in System Settings, then check the Chrome extensions when you come back"
        }
    }
}

/// statusAction gives the button of `message`, or nil for none: no button
/// while Docker starts or the Chrome check runs, because a press would ask
/// what the wait answers (R761, R766). "Learn more" shows for an error, old
/// data, and Docker off or the Chrome note with no button of their own
/// (`learnMorePart`); it acts in every state of the panel, because it opens
/// the status view of the panel, which needs no Settings window (plan Task
/// 11; this changes R812 point 11). A message with another button, or none,
/// still opens the view: its sentence is the toggle of the status line
/// (`StatusZone`).
func statusAction(_ message: BottomMessage) -> StatusAction? {
    switch message {
    case .notificationsOff(let off): return .notifications(off)
    case .dockerOff(.launch): return .launchDocker
    case .notChecked(_, _, .openSettings): return .openSettings
    case .dockerOff(.starting), .notChecked(_, _, .checking): return nil
    case .error, .data, .dockerOff(.learnMore), .notChecked(_, _, .learnMore):
        guard let part = message.learnMorePart else { return nil }
        return .learnMore(part)
    }
}

/// learnMoreCloses is the rule of "Learn more" of a message at `part` (the
/// prototype's "Learn more" is a toggle of the status view): it closes the
/// view when the view shows (`status`) and the part of the message already
/// shows there, and it opens the view at the part in every other case
/// (`PanelModel.openStatus`, which also brings the part into sight when the
/// view shows already). A part shows when its row is among the rows that
/// show open (`statusShownRows`); a part with no row to open (the top, or a
/// part that the page no longer has, `statusAsk`) shows only at the top of
/// the view: when an ask waits, the place that it asks for decides, and else
/// the place where the last ask put the view (`StatusViewState.place`). The
/// rule knows where an ask last put the view, not where the person scrolled
/// by hand: the pane does not report that scroll, and a press that misreads
/// it costs one more press. The press (`pressLearnMore`) and the tooltip of
/// the button (`StatusAction.help`) both read it, so the tooltip always says
/// what the press does.
func learnMoreCloses(_ part: HealthPart, status: StatusViewState?, page: HealthPage, scanFailed: Bool) -> Bool {
    guard let status else { return false }
    if let row = statusAsk(part, page: page, scanFailed: scanFailed).open {
        return statusShownRows(status, page: page, scanFailed: scanFailed).contains(row)
    }
    guard let asked = status.asked else { return status.place == nil }
    return statusAsk(asked, page: page, scanFailed: scanFailed).scroll == nil
}

/// StatusLineWords are the tooltips of the status line and of "Learn more":
/// the tooltips of a row of the status view that opens, because the line
/// opens and closes the status view as such a row opens and closes.
enum StatusLineWords {
    static let showDetails = "Show the details"
    static let hideDetails = "Hide the details"

    /// help gives the tooltip of the status line: what a click does now.
    static func help(statusShows: Bool) -> String {
        statusShows ? hideDetails : showDetails
    }
}
