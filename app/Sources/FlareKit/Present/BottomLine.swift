import Foundation

// The one line at the bottom of the popover (redesign proposal 5.2, R693).
// Before it, up to three bars could stack there: the note of an Ignore, the
// line "Notifications are off" and the footer. Now the popover has one line
// with one message, the most serious one, and the order below decides it.
// R712 adds one note after the others: the Chrome folder that Flare cannot
// read.
// The rule holds no view code, so a test reads it without drawing.

/// BottomMessage is the one message of the bottom line.
public enum BottomMessage: Equatable, Sendable {
    /// The note of an Ignore, with Undo, for its 5 seconds (R550).
    case ignored(IgnoreNote)
    /// An error of the last scan, or a notification that the person may
    /// have missed. `part` is where "Learn more" opens the Health tab.
    case error(words: String, part: HealthPart)
    /// A warning that changes the results: old or outdated data, Docker not
    /// running, or a part of the scan that failed.
    case data(words: String, part: HealthPart)
    /// A ready update of Flare (release Task 2 wires it; nil until then).
    case update(version: String)
    /// Flare may not show its notifications, with the button that changes it
    /// (R198, R669).
    case notificationsOff(NotificationsOff)
    /// An input that the scan did not check and that the person can fix
    /// outside Flare: the Chrome data folder that macOS keeps Flare out of
    /// (R709, R712). `part` is where "Learn more" opens the Health tab.
    case notChecked(words: String, part: HealthPart)
}

/// bottomMessage gives the message of the bottom line, or nil when there is
/// nothing to say, in the order of R693: the Ignore note, an error, old data,
/// a ready update, then "Notifications are off", and last the note of the
/// Chrome folder that Flare cannot read (R712). A message that can last
/// for months (an update, notifications off, the Chrome note) comes last, so
/// it never takes the line from a scan error or old data. The update,
/// "Notifications are off" and the Chrome note come only in the main view
/// (`mainView`), because a list or a detail view is about one part of the
/// results. The update comes before notifications off, because the line
/// is the only sign of an update that waits, and macOS can deny
/// notifications for months (builder).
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
    guard mainView else { return nil }
    if let update {
        return .update(version: update)
    }
    if case .needed(let off)? = notifications {
        return .notificationsOff(off)
    }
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

/// BottomLineWords holds the words of the update message until release Task
/// 2 gives `UpdateWords`, which then replaces them (builder words), and the
/// words of the Chrome note (R712).
enum BottomLineWords {
    static func updateReady(_ version: String) -> String { "Flare \(version) is ready to install." }
    static let update = "Update"
    /// The Chrome note says what Flare did not check and why. What the
    /// person can do (Full Disk Access) is in the Health tab, which "Learn
    /// more" opens, because the line has room for one short sentence.
    static let chromeNotChecked = "Flare cannot read Chrome's data, so it did not check the Chrome extensions."
}
