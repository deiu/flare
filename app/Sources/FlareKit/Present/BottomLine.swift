import Foundation

// The one line at the bottom of the popover (redesign proposal 5.2, R693).
// Before it, up to three bars could stack there: the note of an Ignore, the
// line "Notifications are off" and the footer. Now the popover has one line
// with one message, the most serious one, and the order below decides it.
// "Docker was not running" is a message of its own near the end (controller
// ruling of 2026-11-16 on R693), and R712 adds one note after it: the Chrome
// folder that Flare cannot read.
// The rule holds no view code, so a test reads it without drawing.

/// BottomMessage is the one message of the bottom line.
public enum BottomMessage: Equatable, Sendable {
    /// The note of an Ignore, with Undo, for its 5 seconds (R550).
    case ignored(IgnoreNote)
    /// An error of the last scan, or a notification that the person may
    /// have missed. `part` is where "Learn more" opens the Health tab.
    case error(words: String, part: HealthPart)
    /// A warning that changes the results: old or outdated data, or a part
    /// of the scan that failed.
    case data(words: String, part: HealthPart)
    /// A ready update of Flare (`UpdateModel.ready`).
    case update(version: String)
    /// Flare may not show its notifications, with the button that changes it
    /// (R198, R669).
    case notificationsOff(NotificationsOff)
    /// Docker did not run, so Flare did not check its images. It comes after
    /// the update and "Notifications are off", because Docker can be off for
    /// weeks and the line would then never show a more serious message
    /// (controller ruling of 2026-11-16 on R693). Health and the Docker
    /// group still say it.
    case dockerOff
    /// An input that the scan did not check and that the person can fix
    /// outside Flare: the Chrome data folder that macOS keeps Flare out of
    /// (R709, R712). `part` is where "Learn more" opens the Health tab.
    case notChecked(words: String, part: HealthPart)

    /// learnMorePart is where "Learn more" of the message opens the Health
    /// tab (R676): the part that an error, a warning or the Chrome note
    /// names, and for Docker off the group of the not checked list for
    /// Docker. A message with a button of its own, or the note of an Ignore,
    /// has no link.
    var learnMorePart: HealthPart? {
        switch self {
        case .error(_, let part), .data(_, let part), .notChecked(_, let part): part
        case .dockerOff: .notChecked(reason: Presenter.dockerNotRunning)
        case .ignored, .update, .notificationsOff: nil
        }
    }
}

/// bottomMessage gives the message of the bottom line, or nil when there is
/// nothing to say, in the order of R693: the Ignore note, an error, old data
/// or a failed part, a ready update, "Notifications are off", then "Docker
/// was not running", and last the note of the Chrome folder that Flare
/// cannot read (R712). A message that can last for months (an update,
/// notifications off, Docker off, the Chrome note) comes late, so it never
/// takes the line from a scan error or old data. The update, "Notifications
/// are off" and the Chrome note come only in the main view (`mainView`),
/// because a list or a detail view is about one part of the results. The
/// update comes before notifications off, because the line is the only sign
/// of an update that waits, and macOS can deny notifications for months
/// (builder).
///
/// Docker off shows in every view, as it did when it was a warning. It comes
/// after the update and "Notifications are off", because Docker is off on
/// many Macs for weeks and a person must still see that notifications are
/// off (controller ruling of 2026-11-16, which changes the owner-approved
/// order of R693). It comes before the Chrome note, because the images are
/// a whole area of the scan and the Chrome extensions are a few inputs.
///
/// The Chrome note is the lowest of all, because the person can keep Full
/// Disk Access off for good, and a note that held the line for that long
/// would hide the update and "Notifications are off" (R709). It is not a
/// warning of old data: the scan is complete, and only the Chrome
/// extensions are not checked.
///
/// With a `notice` no scan can run, so nothing but the note shows: the
/// notice is the one thing to say, and an Undo must stay in reach.
func bottomMessage(
    note: IgnoreNote?, screen: Screen, mainView: Bool, update: String?, notifications: MacNotificationsLine?,
    notice: Bool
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
    if mainView {
        if let update {
            return .update(version: update)
        }
        if case .needed(let off)? = notifications {
            return .notificationsOff(off)
        }
    }
    if screen.notCheckedReasons.contains(Presenter.dockerNotRunning) {
        return .dockerOff
    }
    guard mainView else { return nil }
    if screen.notCheckedReasons.contains(browserDataNotReadable) {
        return .notChecked(
            words: BottomLineWords.chromeNotChecked, part: .notChecked(reason: browserDataNotReadable))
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
/// note (R712); the update words are `UpdateWords`.
enum BottomLineWords {
    static let dockerOff = "Docker was not running: images not checked"
    /// The Chrome note says what Flare did not check and why. What the
    /// person can do (Full Disk Access) is in the Health tab, which "Learn
    /// more" opens, because the line has room for one short sentence.
    static let chromeNotChecked = "Flare cannot read Chrome's data, so it did not check the Chrome extensions."
}
