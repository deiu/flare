import Foundation

// What each notification holds and where its click goes (rulings R181 and
// R182). These are pure functions of the engine output, so the tests can pin
// every branch without a notification center. The words are the engine's
// banner (app stages design, section 2); the app adds only the fixed words
// of its own blind alert.

/// scanNotification is the one notification of a scan that recorded: the
/// banner of its output, or nil when the output has none. The engine already
/// gives one item per app update (ruling R59) and one banner per scan
/// (ruling R69), so the app adds no grouping of its own.
public func scanNotification(_ output: ScanOutput) -> NotificationContent? {
    guard let banner = output.banner else { return nil }
    // A banner of one alert takes the alert's VulnID as its ID, so a later
    // alert or reminder about the same update replaces it in Notification
    // Center. The count alone is not enough: without the alert itself
    // there is no VulnID to name and no keys to find a thing by.
    if banner.count == 1, output.notifications.count == 1, let alert = output.notifications.first {
        // The engine's "Flare cannot see" alert is a health notice: no sound,
        // and its click opens the Health page (ruling R703).
        return NotificationContent(
            id: "alert." + alert.vulnID, thread: "alerts",
            title: banner.title, body: banner.body,
            thingID: thing(for: alert.findingKeys, key: alert.key, in: output.allThings),
            kind: alert.vulnID == blindVulnID ? .health : .alert)
    }
    // A banner of several alerts is new news each time; the scan time keeps
    // it from replacing an earlier one that the person has not read.
    return NotificationContent(
        id: "alerts." + output.generated.ISO8601Format(), thread: "alerts",
        title: banner.title, body: banner.body, thingID: nil, kind: .alert)
}

/// The VulnID of the engine's "Flare cannot see" alert (finding.BlindVulnID).
private let blindVulnID = "flare:blind"

/// summaryNotification is the notification of a daily summary, or nil when
/// the summary is not due or has no banner. `things` are the things of the
/// scan that the person sees now (`allThings`, with the entries of the
/// Docker group), because the summary output has none.
public func summaryNotification(_ summary: SummaryOutput, things: [Thing]) -> NotificationContent? {
    guard summary.due, let banner = summary.banner else { return nil }
    // The thing comes from the new items and never from the banner count:
    // a weekly summary with one open problem has a count of 1 and no new
    // item (internal/engine/summary.go).
    var thingID: Thing.ID?
    if summary.new.count == 1, let item = summary.new.first {
        thingID = thing(for: item.findingKeys, key: item.key, in: things)
    }
    // One ID for every summary, so a new summary replaces the old one.
    return NotificationContent(
        id: "summary", thread: "summary", title: banner.title, body: banner.body, thingID: thingID,
        kind: .summary)
}

/// blindNotification is the app's own "Flare cannot see" alert (ruling
/// R186), for scans that fail as a whole, which the engine cannot see. The
/// words are those of the engine's blind alert (internal/finding/blind.go),
/// so the person reads one sentence for one problem. As in the engine's
/// alert, the words give only the whole days since the last scan that
/// finished, which the caller counts. It is a health notice, and its click
/// opens the Health page (ruling R703).
public func blindNotification(days: Int) -> NotificationContent {
    NotificationContent(
        id: "blind", thread: "health",
        title: "No scan has finished for \(days) days",
        body: "Flare can miss new problems. The Health page says why.",
        thingID: nil, kind: .health)
}

/// thing gives the first thing, in engine order, that shares a finding key
/// with an alert (ruling R182). The engine output has no thing ID on a
/// notification. An alert with no keys has no thing, and its click opens
/// the main view; the engine's blind alert is a health notice, and its
/// click opens the Health page (ruling R703).
///
/// `things` is `allThings` of the output. The Docker group holds every key
/// of its entries and sits before them, so it is skipped here, and a Docker
/// alert opens the entry that holds its flaw (ruling R571). The skip is in
/// this one place, so no caller can forget it.
///
/// `key` is the key of the finding whose action the alert shows. A thing
/// that holds it goes first, because one Docker flaw can be in two entries
/// and the action names one of them (the controller's ruling on Task 10).
/// With no key, or no thing that holds it, the first thing that shares any
/// key is the match, as before.
public func thing(for findingKeys: [String], key: String, in things: [Thing]) -> Thing.ID? {
    let keys = Set(findingKeys)
    guard !keys.isEmpty else { return nil }
    let candidates = things.filter { $0.kind != dockerGroupKind }
    if !key.isEmpty, let named = candidates.first(where: { $0.findingKeys.contains(key) }) {
        return named.id
    }
    return candidates.first { !keys.isDisjoint(with: $0.findingKeys) }?.id
}
