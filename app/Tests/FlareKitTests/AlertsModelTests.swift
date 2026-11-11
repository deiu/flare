import Foundation
import Testing

@testable import FlareKit

// The decode of the alerts of a scan, of the daily summary and of the
// finding keys of a thing (app stages 3 and 4 plan, Task 2). The app posts
// the banner and finds the thing of a notification by its keys, so a field
// that the app reads under the wrong JSON name would lose an alert.

@Test func decodesTheBannerAndTheAlertsOfARecordingScan() throws {
    // The second notification has only the fields that every notification
    // has: the engine leaves the flags out when they are false (omitempty),
    // and Go writes a nil key list as null.
    let data = Data(
        """
        {"schema": 4, "generated": "2026-11-06T09:00:00Z",
         "things": [{
           "id": "app|/Applications/Example.app", "place": "mac", "kind": "app",
           "name": "Example", "location": "/Applications/Example.app", "when": "today",
           "reason": {"code": "exploited", "label": "Used in attacks"}, "not_sure": false,
           "effort": {"code": "update", "label": "Update, a few min"},
           "action": {"type": "update_app", "title": "Update Example", "command": "", "steps": null},
           "actions": null, "flaws": 1, "critical": 1,
           "finding_keys": ["vuln|Example|1.0|CVE-2026-0001"]}],
         "notifications": [
           {"vuln_id": "CVE-2026-0001", "title": "Example has a flaw used in attacks",
            "severity": "critical", "kev": true, "action": "Update Example",
            "finding_keys": ["vuln|Example|1.0|CVE-2026-0001"],
            "not_sure": true, "reminder": true, "malicious": true, "exploited": true},
           {"vuln_id": "MAL-2026-0002", "title": "left-pad is malicious",
            "severity": "critical", "kev": false, "action": "Remove left-pad",
            "finding_keys": null}],
         "banner": {"title": "2 urgent problems", "body": "Example has a flaw used in attacks, and 1 more.", "count": 2}}
        """.utf8)
    let output = try decodeScanOutput(data)
    #expect(output.banner == Banner(title: "2 urgent problems", body: "Example has a flaw used in attacks, and 1 more.", count: 2))
    #expect(output.notifications == [
        EngineNotification(
            vulnID: "CVE-2026-0001", title: "Example has a flaw used in attacks", action: "Update Example",
            findingKeys: ["vuln|Example|1.0|CVE-2026-0001"], notSure: true, reminder: true,
            malicious: true, exploited: true),
        EngineNotification(
            vulnID: "MAL-2026-0002", title: "left-pad is malicious", action: "Remove left-pad",
            findingKeys: [], notSure: false, reminder: false, malicious: false, exploited: false),
    ])
    #expect(output.things.first?.findingKeys == ["vuln|Example|1.0|CVE-2026-0001"])
}

@Test func decodesAnOutputWithoutAlerts() throws {
    // The fixture is a dry scan: it has no banner field and an empty
    // notification list, as every scan without --notify.
    let output = try decodeScanOutput(Data(contentsOf: engineOutputFixture()))
    #expect(output.banner == nil)
    #expect(output.notifications.isEmpty)
    // The engine gives every thing the keys of its findings; an empty list
    // here means that the app reads a JSON name that the engine does not
    // write, and no notification would find its thing (ruling R182).
    #expect(!output.things.isEmpty)
    for thing in output.things {
        #expect(!thing.findingKeys.isEmpty, "\(thing.id)")
    }
}

@Test func decodesASummaryWithItsBanner() throws {
    // The form of `flare-engine summary --format json` (cmd/flare-engine/summary.go).
    let summary = try decodeSummary(Data(
        """
        {"due": true, "weekly": false,
         "new": [{"vuln_id": "CVE-2026-0003", "title": "Example has a critical flaw",
                  "severity": "critical", "kev": false, "action": "Update Example",
                  "finding_keys": ["vuln|Example|1.0|CVE-2026-0003"]}],
         "open": 4,
         "banner": {"title": "Daily summary: 1 new problem", "body": "Example has a critical flaw\\nUpdate Example", "count": 1}}
        """.utf8))
    #expect(summary.due)
    #expect(!summary.weekly)
    #expect(summary.open == 4)
    #expect(summary.new == [
        EngineNotification(
            vulnID: "CVE-2026-0003", title: "Example has a critical flaw", action: "Update Example",
            findingKeys: ["vuln|Example|1.0|CVE-2026-0003"], notSure: false, reminder: false,
            malicious: false, exploited: false)
    ])
    #expect(summary.banner == Banner(title: "Daily summary: 1 new problem", body: "Example has a critical flaw\nUpdate Example", count: 1))
}

@Test func decodesASummaryThatIsNotDue() throws {
    // A summary that is not due has no banner field, and Go writes its
    // empty new list as null.
    let summary = try decodeSummary(Data(#"{"due": false, "weekly": false, "new": null, "open": 2}"#.utf8))
    #expect(!summary.due)
    #expect(summary.new.isEmpty)
    #expect(summary.open == 2)
    #expect(summary.banner == nil)
}

@Test func callsABrokenSummaryUnreadable() {
    #expect(throws: OutputError.unreadable) {
        try decodeSummary(Data("flare-engine summary: locked".utf8))
    }
}

// The settings of `flare-engine settings` (Task 12, ruling R192), as the Go
// encoder writes them. The time of agent access is a time.Now() of Go, so it
// has nanoseconds; null when access is off. A folder name may hold a comma.
@Test(arguments: [
    ("access on", #"""
    {
      "agent_access": true,
      "agent_access_since": "2026-11-06T09:30:15.123456789Z",
      "folders": [
        "/Users/me/dev",
        "/Users/me/Documents/a,b"
      ],
      "scan_worktrees": true
    }
    """#, true, Date?.some(Date(timeIntervalSince1970: 1_793_957_415.123)), ["/Users/me/dev", "/Users/me/Documents/a,b"],
     true),
    ("access off",
     #"{"agent_access": false, "agent_access_since": null, "folders": [], "scan_worktrees": false}"#, false, nil, [],
     false),
    // An engine of a build before R660 writes no scan_worktrees; the
    // switch then shows the default of the setting, off.
    ("an older engine", #"{"agent_access": false, "agent_access_since": null, "folders": []}"#, false, nil, [], false),
] as [(String, String, Bool, Date?, [String], Bool)])
func decodesTheSettings(name: String, json: String, access: Bool, since: Date?, folders: [String], worktrees: Bool)
    throws
{
    let settings = try decodeSettings(Data(json.utf8))
    #expect(settings.agentAccess == access, "\(name)")
    #expect(settings.folders == folders, "\(name)")
    #expect(settings.scanWorktrees == worktrees, "\(name)")
    switch (settings.agentAccessSince, since) {
    case (nil, nil): break
    case (let got?, let want?):
        // The fraction is read to the millisecond at least.
        #expect(abs(got.timeIntervalSince(want)) < 0.001, "\(name)")
    default:
        Issue.record("\(name): since is \(String(describing: settings.agentAccessSince))")
    }
}

// A settings output without its folder list must never read as "no
// folders": the app adds a chosen folder to the list that it read, so an
// empty list in its place would remove every stored folder at the next add.
@Test func settingsWithoutTheFolderListAreUnreadable() {
    #expect(throws: OutputError.unreadable) {
        try decodeSettings(Data(#"{"agent_access": true}"#.utf8))
    }
}
