import Foundation

// The one line at the bottom of the popover (redesign proposal 5.2, R693).
// Before it, up to three bars could stack there: the note of an Ignore, the
// line "Notifications are off" and the footer. Now the popover has one line
// with one message, the most serious one, and the order below decides it.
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
    /// A ready update of Flare (release Task 2 wires it; nil until then).
    case update(version: String)
    /// Flare may not show its notifications, with the button that changes it
    /// (R198, R669).
    case notificationsOff(NotificationsOff)
    /// Docker did not run, so Flare did not check its images. It comes last,
    /// below the update and "Notifications are off", because Docker can be
    /// off for weeks and the line would then never show a more serious
    /// message (controller ruling of 2026-11-16 on R693). Health and the
    /// Docker group still say it.
    case dockerOff

    /// learnMorePart is where "Learn more" of the message opens the Health
    /// tab (R676): the part that an error or a warning names, and for
    /// Docker off the group of the not checked list for Docker. A message
    /// with a button of its own, or the note, has no link.
    var learnMorePart: HealthPart? {
        switch self {
        case .error(_, let part), .data(_, let part): part
        case .dockerOff: .notChecked(reason: Presenter.dockerNotRunning)
        case .ignored, .update, .notificationsOff: nil
        }
    }
}

/// bottomMessage gives the message of the bottom line, or nil when there is
/// nothing to say, in the order of R693: the Ignore note, an error, old data
/// or a failed part, a ready update, "Notifications are off", then "Docker
/// was not running". A message that can last for months (an update,
/// notifications off, Docker off) comes late, so it never takes the line
/// from a scan error or old data. The update and "Notifications are off"
/// come only in the main view (`mainView`), because a list or a detail view
/// is about one part of the results. The update comes before notifications
/// off, because the line is the only sign of an update that waits, and macOS
/// can deny notifications for months (builder). Docker off comes last, in
/// every view as before, because Docker is off on many Macs for weeks and
/// a person must still see that notifications are off (controller ruling of
/// 2026-11-16, which changes the owner-approved order of R693).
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
    return screen.dockerOff ? .dockerOff : nil
}

/// BottomLineWords holds the words of the update message until release Task
/// 2 gives `UpdateWords`, which then replaces them (builder words).
enum BottomLineWords {
    static func updateReady(_ version: String) -> String { "Flare \(version) is ready to install." }
    static let update = "Update"
    static let dockerOff = "Docker was not running: images not checked"
}
