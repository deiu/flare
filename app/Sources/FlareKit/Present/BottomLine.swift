import Foundation

// The one message at the bottom of the panel (redesign proposal 5.2, R693),
// which the status zone shows (`statusLine`, StatusLine.swift). Before R693,
// up to three bars could stack at the bottom of the old popover: the note of
// an Ignore, the line "Notifications are off" and the footer. R693 gave the
// old popover one line with one message, the most serious one, and the order
// below decides it; the status zone keeps that order and passes no note,
// because the note of an Ignore shows above the action bar now (O6).
// "Docker was not running" is a message of its own near the end (controller
// ruling of 2026-11-16 on R693), and R712 adds one note after it: the Chrome
// folder that Flare cannot read. That note has "Open Settings" when the
// panel can open Full Disk Access (owner, 2026-11-24; R766). The names still
// say "bottom line", the line of the old popover.
// The rule holds no view code, so a test reads it without drawing.

/// BottomMessage is the one message of the status zone.
public enum BottomMessage: Equatable, Sendable {
    /// The note of an Ignore, with Undo, for its 5 seconds (R550).
    case ignored(IgnoreNote)
    /// An error of the last scan, or a notification that the person may
    /// have missed. `part` is where "Learn more" opens the Health tab.
    case error(words: String, part: HealthPart)
    /// A warning that changes the results: old or outdated data, or a part
    /// of the scan that failed.
    case data(words: String, part: HealthPart)
    /// Flare may not show its notifications, with the button that changes it
    /// (R198, R669).
    case notificationsOff(NotificationsOff)
    /// Docker did not run, so Flare did not check its images. It comes after
    /// "Notifications are off", because Docker can be off for
    /// weeks and the line would then never show a more serious message
    /// (controller ruling of 2026-11-16 on R693). Health and the Docker
    /// group still say it. `start` says what the line offers: "Launch
    /// Docker" when Docker.app is on this Mac, "Learn more" when it is not,
    /// and no button while Flare waits for the Docker that it opened (owner,
    /// 2026-11-24; R761).
    case dockerOff(DockerStart)
    /// An input that the scan did not check and that the person can fix
    /// outside Flare: the Chrome data folder that macOS keeps Flare out of
    /// (R709, R712). `part` is where "Learn more" opens the Health tab.
    /// `access` says what the line offers: "Open Settings", which opens Full
    /// Disk Access, when the panel can do that, no button while the check
    /// after the person's return runs, else "Learn more" (owner,
    /// 2026-11-24; R766).
    case notChecked(words: String, part: HealthPart, access: ChromeAccess)

    /// learnMorePart is where "Learn more" of the message opens the Health
    /// tab (R676): the part that an error, a warning or the Chrome note with
    /// no button names, and for Docker off with no Docker.app the group of
    /// the not checked list for Docker. A message with a button of its own
    /// ("Launch Docker" and "Open Settings" among them), a line that waits,
    /// or the note of an Ignore, has no link (R761, R766).
    var learnMorePart: HealthPart? {
        switch self {
        case .error(_, let part), .data(_, let part), .notChecked(_, let part, .learnMore): part
        case .dockerOff(.learnMore): .notChecked(reason: Presenter.dockerNotRunning)
        case .dockerOff(.launch), .dockerOff(.starting), .notChecked(_, _, .openSettings),
            .notChecked(_, _, .checking), .ignored, .notificationsOff:
            nil
        }
    }
}

/// DockerStart is what the line "Docker was not running" offers (owner,
/// 2026-11-24; R761).
public enum DockerStart: Equatable, Sendable {
    /// Docker.app is not on this Mac, or the panel has no way to start it:
    /// "Learn more" opens the Docker group of the Health tab, as before. A
    /// Mac with Colima or another Docker has no Docker.app, and Flare does
    /// not know how that Docker starts.
    case learnMore
    /// Docker.app is on this Mac: "Launch Docker" opens it, and Flare checks
    /// the images once Docker answers.
    case launch
    /// Flare opened Docker.app and waits for it to answer (`DockerLaunch`).
    /// The line says so and has no button, because a second press would do
    /// nothing (R761).
    case starting

    /// of gives the offer when Docker.app can be launched (`canLaunch`:
    /// the panel found Docker.app and has a launch controller) and when a
    /// launch waits for Docker (`starting`). A wait wins, so the line never
    /// shows a live button while Docker starts. A panel with no
    /// controller (a bundle with no engine, most tests) keeps "Learn more",
    /// so a button that could do nothing never shows.
    static func of(canLaunch: Bool, starting: Bool) -> DockerStart {
        if starting { return .starting }
        return canLaunch ? .launch : .learnMore
    }
}

/// ChromeAccess is what the Chrome note offers (owner, 2026-11-24; R766).
public enum ChromeAccess: Equatable, Sendable {
    /// The panel has no way to open System Settings and check again (no
    /// controller: a bundle with no engine, most tests): "Learn more" opens
    /// the Chrome group of the Health tab, as before.
    case learnMore
    /// "Open Settings" opens Full Disk Access in System Settings, and the
    /// next time the panel shows, Flare checks the Mac area once.
    case openSettings
    /// That check runs (`ChromeAccessCheck.checking`). The line says so and
    /// has no button, as the line of a Docker that starts (R761).
    case checking

    /// of gives the offer when the panel can open the settings
    /// (`canOpen`: it has a controller) and when the check runs
    /// (`checking`). A check wins, so the line never shows a live button
    /// while it runs.
    static func of(canOpen: Bool, checking: Bool) -> ChromeAccess {
        if checking { return .checking }
        return canOpen ? .openSettings : .learnMore
    }
}

/// bottomMessage gives the message of the status zone, or nil when there is
/// nothing to say, in the order of R693: the Ignore note, an error, old data
/// or a failed part, "Notifications are off", then "Docker was not
/// running", and last the note of the Chrome folder that Flare cannot read
/// (R712). A message that can last for months (notifications off, Docker
/// off, the Chrome note) comes late, so it never takes the line from a scan
/// error or old data. "Notifications are off" and the Chrome note come only
/// while the list column shows the updates (`mainView`, named after the old
/// main view; not the Ignored list, M17), because the Ignored list is about one part of the
/// results. A ready update is not here: it has its own "Update" pill in the
/// header of the list (O5, R791), so no message of this order can hide it.
///
/// Docker off shows in every view, as it did when it was a warning. It comes
/// after "Notifications are off", because Docker is off on
/// many Macs for weeks and a person must still see that notifications are
/// off (controller ruling of 2026-11-16, which changes the owner-approved
/// order of R693). It comes before the Chrome note, because the images are
/// a whole area of the scan and the Chrome extensions are a few inputs.
///
/// The Chrome note is the lowest of all, because the person can keep Full
/// Disk Access off for good, and a note that held the line for that long
/// would hide "Notifications are off" (R709). It is not a
/// warning of old data: the scan is complete, and only the Chrome
/// extensions are not checked.
///
/// `docker` is what the Docker line offers (R761), and `chrome` what the
/// Chrome note offers (R766): each changes the button of its line, and the
/// Chrome offer its words while the check runs, never the place of the line
/// in the order.
///
/// With a `notice` no scan can run, so nothing but the note shows: the
/// notice is the one thing to say, and an Undo must stay in reach.
func bottomMessage(
    note: IgnoreNote?, screen: Screen, mainView: Bool, notifications: MacNotificationsLine?,
    notice: Bool, docker: DockerStart = .learnMore, chrome: ChromeAccess = .learnMore
) -> BottomMessage? {
    if let note {
        return .ignored(note)
    }
    if notice {
        return nil
    }
    if let error = screen.footerError {
        return .error(words: error, part: footerPart(screen))
    }
    if let warning = screen.footerWarning {
        return .data(words: warning, part: footerPart(screen))
    }
    if mainView, case .needed(let off)? = notifications {
        return .notificationsOff(off)
    }
    if screen.notCheckedReasons.contains(Presenter.dockerNotRunning) {
        return .dockerOff(docker)
    }
    guard mainView else { return nil }
    if screen.notCheckedReasons.contains(browserDataNotReadable) {
        // The offer applies to this reason only: it is the one reason whose
        // fix is a fixed place in System Settings (R766).
        return .notChecked(
            words: chrome == .checking ? BottomLineWords.chromeChecking : BottomLineWords.chromeNotChecked,
            part: .notChecked(reason: browserDataNotReadable), access: chrome)
    }
    return nil
}

/// The reason code of the Chrome data folder that Flare has no permission
/// to read (R709). It is the only not checked reason that gives a note,
/// because the owner asked for this reason only (R712). The other reasons,
/// also a chosen code folder that Flare cannot read, show only in the
/// Health tab.
let browserDataNotReadable = "browser_data_not_readable"

/// BottomLineWords holds the words of the Docker message and of the Chrome
/// note (R712).
enum BottomLineWords {
    static let dockerOff = "Docker was not running: images not checked"
    /// The line while Flare waits for the Docker that it opened (R761). It
    /// names no time, because Docker can take a few seconds or two minutes.
    static let dockerStarting = "Starting Docker…"
    /// The button that opens Docker.app (owner, 2026-11-24).
    static let launchDocker = "Launch Docker"
    /// The Chrome note says what Flare did not check and why. What the
    /// person can do is give Flare Full Disk Access: "Open Settings" opens
    /// that place of System Settings (R766), and with no controller "Learn
    /// more" opens the Health tab, which says it, because the line has room
    /// for one short sentence. The words have the form of the Docker line,
    /// because the sentence of R712 did not fit in two rows beside the
    /// button (R766).
    static let chromeNotChecked = "Flare cannot read Chrome's data: extensions not checked"
    /// The line while the check after "Open Settings" runs (R766). It names
    /// what Flare does, not whether the access works, because the check
    /// tells that.
    static let chromeChecking = "Checking the Chrome extensions…"
    /// The button that opens Full Disk Access (owner, 2026-11-24).
    static let openSettings = "Open Settings"
}

/// messageLineLimit gives the most lines that the words of `message` take: two,
/// except a failed Ignore, whose note gives the engine's reason in full
/// (R550; ruling of the Task 3 review).
func messageLineLimit(_ message: BottomMessage) -> Int? {
    if case .ignored(let note) = message, note.undo == nil { return nil }
    return 2
}
