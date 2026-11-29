import Foundation

// The status zone at the bottom of the list column of the two-part panel
// (plan of the two-part panel, Task 7; M17, B8, B18, R801). It takes the
// place of the one line at the bottom of the popover and of the time of the
// last scan in its header (O4). The order of `bottomMessage` stays: the first
// message that is not the note of an Ignore shows in a box that grows with
// the sentence, with its button under it; the note itself shows above the
// action bar (O6). With no message the zone is one line: the scan words while
// a scan runs, else a lamp with the verdict of the Health tab and the time of
// the last scan. The rules hold no view code, so a table test reads them.

/// StatusLine is what the status zone shows.
enum StatusLine: Equatable {
    /// A message of `bottomMessage`, in the box that grows.
    case message(BottomMessage)
    /// A scan runs and no message shows: today's scan words.
    case scanning
    /// The lamp and its words: the verdict, and the time of the last scan
    /// when there is one.
    case lamp(tone: StatusTone, words: String)
}

/// StatusTone is the color of the lamp of the status line: the light of
/// the Health tab (R309), so the lamp never says more than the tab.
enum StatusTone: Equatable {
    /// Green: the light of the tab is green.
    case working
    /// Warm: the light of the tab is yellow, or the last scan is late
    /// (`Screen.scanIsOverdue`) when the tab draws no light.
    case aging
    /// Red: Flare needs attention, or the light of the tab is red.
    case attention
    /// No color: the Health tab draws no light, because Flare cannot back
    /// one (no age of the data).
    case quiet
}

/// The words of the status line while a scan runs: the words of the old
/// "Scan now" button while it scanned (`ScanNowIconButton`).
let statusScanningWords = "Scanning…"

/// statusLine gives what the status zone shows, in this order:
///
/// - `message`, the message of `bottomMessage(note: nil, ...)` (R801).
/// - With a notice (the engine is missing) or an engine that needs an
///   update, the red lamp and "Flare needs attention" alone (B8): no scan
///   can help, and `bottomMessage` gives nil with a notice. These come before
///   a running scan, because a scan cannot change them, and the header ring
///   already shows the scan.
/// - A running scan gives the scan words (`statusScanningWords`).
/// - Else the lamp with the verdict words of the Health tab, then
///   ". Checked <checkedAgo>" when the screen has a last scan (B18), in the
///   tone of `statusTone`.
///
/// `verdict` is asked only for the lamp, because the verdict reads every
/// input of the output that Flare did not check, and a message or a
/// running scan does not need it.
func statusLine(
    message: BottomMessage?, screen: Screen, notice: Bool, verdict: () -> HealthVerdict, now: Date
) -> StatusLine {
    if let message { return .message(message) }
    if notice || screen.state == .needsUpdate {
        return .lamp(tone: .attention, words: HealthVerdict.attention)
    }
    if screen.scanning { return .scanning }
    let verdict = verdict()
    let tone = statusTone(verdict, late: screen.scanIsOverdue(now: now))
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
func statusScanWordsAbove(line: StatusLine, scanning: Bool, reduceMotion: Bool) -> Bool {
    guard case .message = line else { return false }
    return scanning && reduceMotion
}

/// statusTone gives the color of the lamp from the verdict as the Health
/// tab draws it (doubt-means-not-sure): red for "Flare needs attention" or
/// a red light; warm for a yellow light; green for a green light; and no
/// color when the tab draws no light. A late scan is warm too, unless the
/// lamp is red already. With a light, the light already says it, because
/// `freshness` gives yellow past the same limit (`Screen.overdueAfter`);
/// with no light, the warm lamp agrees with the words "Checked yesterday".
/// A first scan that is not running has no output, so its verdict is
/// "Flare needs attention" and the lamp is red, never green.
func statusTone(_ verdict: HealthVerdict, late: Bool) -> StatusTone {
    if verdict.words == HealthVerdict.attention || verdict.light == .stale { return .attention }
    if verdict.light == .aging || late { return .aging }
    return verdict.light == .fresh ? .working : .quiet
}

/// statusVerdict gives the verdict of the Health tab for the status line:
/// the same three steps as the tab itself (`healthPage`, `healthProblems`,
/// `healthVerdict`), so the words of the line are the words of the tab, and
/// the lamp has the color of the tab's light, except a late scan with no
/// light (`statusTone`). `Present/Health.swift` has no function that gives
/// the verdict from the output, the screen and the time: the tab and
/// `technicalDetails` each make the three steps themselves.
func statusVerdict(output: ScanOutput?, screen: Screen, now: Date) -> HealthVerdict {
    let page = healthPage(output)
    let problems = healthProblems(page: page, screen: screen, now: now)
    return healthVerdict(
        page: page, problems: problems, laterScanGaveNoOutput: screen.laterScanGaveNoOutput,
        scanFailed: screen.scanFailed, now: now)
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
    /// The shown output, for the verdict of the Health tab.
    let output: ScanOutput?
    let now: Date

    /// line gives the status line for the values that the slot read: the
    /// message of `bottomMessage` with no note (the note shows above the
    /// action bar, O6), then `statusLine`, which asks for the verdict only
    /// for the lamp.
    func line(notifications: MacNotificationsLine?, dockerStarting: Bool, chromeChecking: Bool) -> StatusLine {
        let message = bottomMessage(
            note: nil, screen: screen, mainView: mode == .updates, notifications: notifications, notice: notice,
            docker: DockerStart.of(canLaunch: canLaunchDocker, starting: dockerStarting),
            chrome: ChromeAccess.of(canOpen: canOpenChrome, checking: chromeChecking))
        return statusLine(
            message: message, screen: screen, notice: notice,
            verdict: { statusVerdict(output: output, screen: screen, now: now) }, now: now)
    }
}

/// MessageTone is the tone of the glyph of a message.
enum MessageTone: Equatable {
    /// Red: an error of the last scan, or an Ignore that failed.
    case error
    /// Warm: a warning that changes the results, Docker off, or the Chrome
    /// note.
    case warning
    /// Quiet: notifications are off, or the note of an Ignore.
    case quiet
}

extension BottomMessage {
    /// words gives the sentence of the message. The old `BottomLineView`
    /// keeps its own copy of these words until the delete task of the plan.
    var words: String {
        switch self {
        case .ignored(let note): note.text
        case .error(let words, _), .data(let words, _), .notChecked(let words, _, _): words
        case .notificationsOff: NotificationsOff.sentence
        case .dockerOff(.starting): BottomLineWords.dockerStarting
        case .dockerOff: BottomLineWords.dockerOff
        }
    }

    /// glyph gives the SF Symbol of the message and its tone. Only an error
    /// is red; a warning, Docker off and the Chrome note are warm, because
    /// the results miss a part until the person acts (R712); the others are
    /// quiet, because they are no problem of the results. The old
    /// `BottomLineView` keeps its own copy until the delete task.
    var glyph: (symbol: String, tone: MessageTone) {
        switch self {
        case .ignored(let note):
            note.undo == nil ? ("exclamationmark.circle", .error) : ("eye.slash", .quiet)
        case .error: ("exclamationmark.circle", .error)
        case .data, .dockerOff, .notChecked: ("exclamationmark.triangle", .warning)
        case .notificationsOff: ("bell.slash", .quiet)
        }
    }
}

/// StatusAction is the button under the sentence of a message.
enum StatusAction: Equatable {
    /// "Learn more": opens the Health tab of Settings at the part (stage 1,
    /// M17).
    case learnMore(HealthPart)
    /// "Allow" or "Turn on" (`NotificationsOff.button`).
    case notifications(NotificationsOff)
    /// "Launch Docker" (R761).
    case launchDocker
    /// "Open Settings": opens Full Disk Access (R766).
    case openSettings
    /// "Undo" of the note of an Ignore. The status zone never gets the note,
    /// which shows above the action bar (O6); the case keeps the rule whole.
    case undo(Thing.ID)

    /// The words of the button.
    var words: String {
        switch self {
        case .learnMore: "Learn more"
        case .notifications(let off): off.button
        case .launchDocker: BottomLineWords.launchDocker
        case .openSettings: BottomLineWords.openSettings
        case .undo: "Undo"
        }
    }

    /// The tooltip of the button, which says where it goes: today's
    /// tooltips of the bottom line.
    var help: String {
        switch self {
        case .learnMore: "Open the Health page in Settings"
        case .notifications(let off): off.help
        case .launchDocker: "Open Docker, then check the Docker images when it runs"
        case .openSettings:
            "Open Full Disk Access in System Settings, then check the Chrome extensions when you come back"
        case .undo: "Show it again in its tab"
        }
    }
}

/// statusAction gives the button of `message`, or nil for none: no button
/// while Docker starts or the Chrome check runs, because a press would ask
/// what the wait answers (R761, R766), and "Learn more" only when the panel
/// can open Settings (`canLearnMore`), as the old bottom line had no link
/// with no Settings window. The old `BottomLineView` decides the same in its
/// own copy until the delete task.
func statusAction(_ message: BottomMessage, canLearnMore: Bool) -> StatusAction? {
    switch message {
    case .ignored(let note): return note.undo.map { .undo($0) }
    case .notificationsOff(let off): return .notifications(off)
    case .dockerOff(.launch): return .launchDocker
    case .notChecked(_, _, .openSettings): return .openSettings
    case .dockerOff(.starting), .notChecked(_, _, .checking): return nil
    case .error, .data, .dockerOff(.learnMore), .notChecked(_, _, .learnMore):
        guard canLearnMore, let part = message.learnMorePart else { return nil }
        return .learnMore(part)
    }
}
