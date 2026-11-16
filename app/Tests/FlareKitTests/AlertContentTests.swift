import Foundation
import Testing
import UserNotifications

@testable import FlareKit

// What each notification holds and where its click goes (app stages 3 and 4
// plan, Task 4; rulings R181 and R182). The ID decides which notification
// replaces which in Notification Center, and the thing ID decides what a
// click opens, so a wrong branch here shows the person the wrong thing.

/// thingJSON is one thing of a scan output with the given ID and finding
/// keys; the other fields only have to decode.
private func thingJSON(_ id: String, keys: [String]) -> String {
    let list = keys.map { "\"\($0)\"" }.joined(separator: ", ")
    return """
        {"id": "\(id)", "place": "code", "kind": "repo", "name": "\(id)",
         "location": "/Users/me/code/\(id)", "when": "today",
         "reason": {"code": "exploited", "label": "Used in attacks"}, "not_sure": false,
         "effort": {"code": "update", "label": "Update, a few min"},
         "action": {"type": "open_repo", "title": "Open \(id)", "command": "", "steps": null},
         "actions": null, "flaws": 1, "critical": 1, "finding_keys": [\(list)]}
        """
}

/// alertJSON is one engine notification with the given VulnID and keys.
private func alertJSON(_ vulnID: String, keys: [String]) -> String {
    let list = keys.map { "\"\($0)\"" }.joined(separator: ", ")
    return """
        {"vuln_id": "\(vulnID)", "title": "A flaw used in attacks", "severity": "critical",
         "kev": true, "action": "Update the package", "exploited": true, "finding_keys": [\(list)]}
        """
}

/// The things of every test, in engine order: two repos that share the key
/// "shared", so a match must take the first one.
private let things = [
    thingJSON("repo|/Users/me/code/api", keys: ["vuln|lodash|4.17.20|CVE-2026-0001", "shared"]),
    thingJSON("repo|/Users/me/code/web", keys: ["vuln|axios|1.6.0|CVE-2026-0002", "shared"]),
]

private func scanOutput(generated: String = "2026-11-06T09:00:00Z", alerts: [String], banner: String?) throws -> ScanOutput {
    let bannerField = banner.map { #", "banner": \#($0)"# } ?? ""
    return try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "\(generated)",
         "things": [\(things.joined(separator: ", "))],
         "notifications": [\(alerts.joined(separator: ", "))]\(bannerField)}
        """.utf8))
}

private func decodedThings() throws -> [Thing] {
    try scanOutput(alerts: [], banner: nil).things
}

@Test func aScanWithoutABannerGivesNoNotification() throws {
    // A dry scan, or a recording scan with no due alert, has no banner,
    // even when its output lists findings that match a thing.
    let output = try scanOutput(alerts: [alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"])], banner: nil)
    #expect(scanNotification(output) == nil)
}

@Test func oneAlertOpensItsThing() throws {
    // The alert's key meets only the second repo, so the click opens it and
    // not the first thing of the list.
    let output = try scanOutput(
        alerts: [alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"])],
        banner: #"{"title": "web has a flaw used in attacks", "body": "Update axios", "count": 1}"#)
    #expect(scanNotification(output) == NotificationContent(
        id: "alert.CVE-2026-0002", thread: "alerts",
        title: "web has a flaw used in attacks", body: "Update axios",
        thingID: "repo|/Users/me/code/web", kind: .alert))
}

@Test func aSharedKeyOpensTheFirstThingInEngineOrder() throws {
    // Ruling R182: an alert whose keys meet two things opens the first one.
    let output = try scanOutput(
        alerts: [alertJSON("CVE-2026-0003", keys: ["shared"])],
        banner: #"{"title": "A flaw used in attacks", "body": "Update the package", "count": 1}"#)
    #expect(scanNotification(output)?.thingID == "repo|/Users/me/code/api")
}

@Test func manyAlertsOpenTheMainView() throws {
    // Each alert meets a thing of its own, but the banner stands for both,
    // so no one thing is the place to go.
    let output = try scanOutput(
        alerts: [
            alertJSON("CVE-2026-0001", keys: ["vuln|lodash|4.17.20|CVE-2026-0001"]),
            alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"]),
        ],
        banner: #"{"title": "2 problems need action now", "body": "A flaw used in attacks, and 1 more.", "count": 2}"#)
    let content = try #require(scanNotification(output))
    #expect(content.id == "alerts.2026-11-06T09:00:00Z")
    #expect(content.thread == "alerts")
    #expect(content.title == "2 problems need action now")
    #expect(content.body == "A flaw used in attacks, and 1 more.")
    #expect(content.thingID == nil)
}

@Test func anAlertOfTheSameUpdateKeepsItsID() throws {
    // A later scan that alerts again about the same update (a reminder)
    // must replace the first notification in Notification Center, and a
    // scan with several alerts must not replace it.
    let banner = #"{"title": "web has a flaw used in attacks", "body": "Update axios", "count": 1}"#
    let alert = alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"])
    let first = try #require(scanNotification(scanOutput(generated: "2026-11-06T09:00:00Z", alerts: [alert], banner: banner)))
    let later = try #require(scanNotification(scanOutput(generated: "2026-11-09T09:00:00Z", alerts: [alert], banner: banner)))
    #expect(first.id == later.id)
    let many = try #require(scanNotification(scanOutput(
        generated: "2026-11-09T09:00:00Z",
        alerts: [alert, alertJSON("CVE-2026-0001", keys: ["vuln|lodash|4.17.20|CVE-2026-0001"])],
        banner: #"{"title": "2 problems need action now", "body": "x", "count": 2}"#)))
    #expect(many.id != first.id)
}

@Test func theEngineBlindAlertOpensTheMainView() throws {
    // The engine's "Flare cannot see" alert has no finding keys, so it never
    // meets a thing, although every thing has keys. It opens the Health page
    // (the owner's click, ruling R703); `aBlindAlertOpensHealth` checks that.
    let output = try scanOutput(
        alerts: [alertJSON("flare:blind", keys: [])],
        banner: #"{"title": "No scan has finished for 3 days", "body": "Flare can miss new problems. The Health page says why.", "count": 1}"#)
    let content = try #require(scanNotification(output))
    #expect(content.id == "alert.flare:blind")
    #expect(content.thingID == nil)
}

@Test func aSummaryThatIsNotDueGivesNoNotification() throws {
    let summary = try decodeSummary(Data(#"{"due": false, "weekly": false, "new": null, "open": 2}"#.utf8))
    #expect(summaryNotification(summary, things: try decodedThings()) == nil)
}

@Test func aSummaryWithOneNewItemOpensItsThing() throws {
    let summary = try decodeSummary(Data(
        """
        {"due": true, "weekly": false, "open": 3,
         "new": [\(alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"]))],
         "banner": {"title": "Daily summary: 1 new problem", "body": "A flaw used in attacks\\nUpdate the package", "count": 1}}
        """.utf8))
    #expect(summaryNotification(summary, things: try decodedThings()) == NotificationContent(
        id: "summary", thread: "summary",
        title: "Daily summary: 1 new problem", body: "A flaw used in attacks\nUpdate the package",
        thingID: "repo|/Users/me/code/web", kind: .summary))
}

@Test func aSummaryWithManyNewItemsOpensTheMainView() throws {
    let summary = try decodeSummary(Data(
        """
        {"due": true, "weekly": false, "open": 3,
         "new": [\(alertJSON("CVE-2026-0001", keys: ["vuln|lodash|4.17.20|CVE-2026-0001"])),
                 \(alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"]))],
         "banner": {"title": "Daily summary: 2 new problems", "body": "A flaw used in attacks, and 1 more.", "count": 2}}
        """.utf8))
    let content = try #require(summaryNotification(summary, things: try decodedThings()))
    #expect(content.id == "summary")
    #expect(content.thingID == nil)
}

@Test func aWeeklySummaryOpensTheMainView() throws {
    // A weekly summary with one open problem has a banner count of 1 but no
    // new item (internal/engine/summary.go), so the count alone must not
    // pick a thing.
    let summary = try decodeSummary(Data(
        """
        {"due": true, "weekly": true, "new": null, "open": 1,
         "banner": {"title": "Weekly reminder: 1 problem is still open", "body": "The most urgent: Update Foo to 2.0.", "count": 1}}
        """.utf8))
    let content = try #require(summaryNotification(summary, things: try decodedThings()))
    #expect(content.title == "Weekly reminder: 1 problem is still open")
    #expect(content.body == "The most urgent: Update Foo to 2.0.")
    #expect(content.kind == .summary)
    #expect(content.thingID == nil)
}

@Test(arguments: [
    (UNAuthorizationStatus.authorized, UNAlertStyle.banner, NotifyPermission.allowed),
    (.authorized, .alert, .allowed),
    // The person allowed Flare but chose no banners: the notification goes
    // only to Notification Center, so the person may not see it (R180).
    (.authorized, .none, .denied),
    (.notDetermined, .none, .notAsked),
    (.denied, .none, .denied),
    // A provisional notification goes to Notification Center without a
    // banner, for the same reason.
    (.provisional, .banner, .denied),
])
func onlyAnAuthorizedStatusWithBannersLetsAScanRecord(
    status: UNAuthorizationStatus, style: UNAlertStyle, want: NotifyPermission
) {
    #expect(SystemNotifier.permission(status: status, alertStyle: style) == want)
}

// The Docker group holds every finding key of its entries (ruling R568), and
// it is first in the main list, so a lookup that did not skip it would open
// the group for every Docker alert. A flaw in two images is in two entries,
// and the click opens the entry of the finding whose action the
// notification shows, which the engine names in `key` (the controller's
// ruling on Task 10). In the fixture that is web:1, the image of the exposed
// container, while the first entry in view order that shares a key is the
// FROM line of worker:1. Only with no key does the first in view order win.
@Test func aDockerAlertOpensItsEntry() throws {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    let output = try decodeScanOutput(Data(contentsOf: url))
    let alert = try #require(output.notifications.first)
    let entries = try #require(output.things.first { $0.kind == "docker" }?.docker?.entries)
    let first = try #require(entries.first { !Set($0.findingKeys).isDisjoint(with: alert.findingKeys) })
    #expect(first.id != "docker|containers|web:1")
    #expect(scanNotification(output)?.thingID == "docker|containers|web:1")
    #expect(thing(for: alert.findingKeys, key: "", in: output.allThings) == first.id)

    // The daily summary of the same alert opens the same entry.
    let item = try JSONEncoder().encode(["vuln_id": alert.vulnID, "title": alert.title, "action": alert.action, "key": alert.key])
    let keys = try JSONEncoder().encode(alert.findingKeys)
    let summary = try decodeSummary(Data(
        """
        {"due": true, "weekly": false, "open": 1, "banner": {"title": "t", "body": "b", "count": 1},
         "new": [\(String(decoding: item, as: UTF8.self).dropLast()), "finding_keys": \(String(decoding: keys, as: UTF8.self))}]}
        """.utf8))
    #expect(summaryNotification(summary, things: output.allThings)?.thingID == "docker|containers|web:1")
}

// Only a proven threat is worth a sound: the daily summary is news that the
// person asked for at a time of their own, and "Flare cannot see" is not an
// emergency. A summary also loses its banner while the popover is open,
// because the popover shows the result (ruling R703, proposal 5.9). Every
// kind keeps the default level "active", so none is hidden by a Focus that
// lets it through.
@Test(arguments: [
    (NotificationKind.alert, false, true, true),
    (.alert, true, true, true),
    (.summary, false, false, true),
    (.summary, true, false, false),
    (.health, false, false, true),
    (.health, true, false, true),
])
func onlyAnAlertHasASound(kind: NotificationKind, panelOpen: Bool, sound: Bool, banner: Bool) {
    #expect(NotificationLook.of(kind, panelOpen: panelOpen) == NotificationLook(sound: sound, banner: banner))
}

// "Flare cannot see" opens the Health page and not the main view, from the
// app's own alert (a scan that gave no output) and from the engine's alert
// (a scan that did) alike. A banner of several alerts that holds it names no
// one place, so it stays an alert that opens the main view.
@Test func aBlindAlertOpensHealth() throws {
    let app = blindNotification(days: 3)
    #expect(app.kind == .health)
    #expect(app.target == .health)
    #expect(app.title == "No scan has finished for 3 days")
    #expect(app.body == "Flare can miss new problems. The Health page says why.")

    let output = try scanOutput(
        alerts: [alertJSON("flare:blind", keys: [])],
        banner: #"{"title": "No new security data for 3 days", "body": "Flare can miss new problems. The Health page says why.", "count": 1}"#)
    let engine = try #require(scanNotification(output))
    #expect(engine.kind == .health)
    #expect(engine.target == .health)

    let both = try scanOutput(
        alerts: [alertJSON("flare:blind", keys: []), alertJSON("CVE-2026-0002", keys: ["vuln|axios|1.6.0|CVE-2026-0002"])],
        banner: #"{"title": "2 problems need action now", "body": "x", "count": 2}"#)
    let several = try #require(scanNotification(both))
    #expect(several.kind == .alert)
    #expect(several.target == .main)
}

@Test func theTargetOfANotificationFollowsItsThingAndKind() throws {
    func content(_ kind: NotificationKind, _ thing: Thing.ID?) -> NotificationContent {
        NotificationContent(id: "x", thread: "t", title: "t", body: "b", thingID: thing, kind: kind)
    }
    #expect(content(.alert, "repo|/a").target == .thing("repo|/a"))
    #expect(content(.summary, "repo|/a").target == .thing("repo|/a"))
    #expect(content(.summary, nil).target == .main)
    #expect(content(.health, nil).target == .health)
    // What macOS hands back after a click: the kind and the thing, read from
    // the userInfo that `post` wrote. A missing or unknown kind is the main
    // view, never a crash.
    #expect(NotificationTarget(userInfo: content(.health, nil).userInfo) == .health)
    #expect(NotificationTarget(userInfo: content(.alert, "repo|/a").userInfo) == .thing("repo|/a"))
    #expect(NotificationTarget(userInfo: content(.summary, nil).userInfo) == .main)
    #expect(NotificationTarget(userInfo: [:]) == .main)
    #expect(NotificationTarget(userInfo: ["kind": "other"]) == .main)
}
