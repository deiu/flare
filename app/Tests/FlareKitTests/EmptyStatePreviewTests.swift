import Foundation
import Testing

@testable import FlareKit

// The empty state preview of a local build hides things from what the app
// shows and keeps every other field of the output, so the "Checked" lines,
// the warnings and the banner stay those of the real scan.

private let now = Date(timeIntervalSince1970: 1_793_000_000)

/// previewOutput is the fixture output.json (things of every tab) with the
/// Docker group of docker-output.json, one ignored thing and a value in each
/// field that the preview must keep. `dockerWhen` replaces the time word of
/// each entry of the group, so the group can sit in another tab.
private func previewOutput(dockerWhen: String? = nil) throws -> ScanOutput {
    func json(_ name: String) throws -> [String: Any] {
        let url = try #require(Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"))
        return try #require(try JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }
    func retimed(_ value: Any, _ when: String) -> Any {
        if var object = value as? [String: Any] {
            for (key, inner) in object { object[key] = key == "when" ? when : retimed(inner, when) }
            return object
        }
        if let list = value as? [Any] { return list.map { retimed($0, when) } }
        return value
    }
    var base = try json("output")
    var docker = try #require((try json("docker-output")["things"] as? [[String: Any]])?.first)
    // Only the entries change: the group's own time word stays "today", so
    // a row passes only when the tab comes from the entries, as in the
    // presenter (ruling R571).
    if let dockerWhen { docker["docker"] = retimed(docker["docker"] as Any, dockerWhen) }
    let things = try #require(base["things"] as? [Any])
    base["things"] = things + [docker]
    base["ignored"] = [
        [
            "id": "ignored-1", "place": "mac", "kind": "app", "name": "Old App", "location": "/Applications",
            "when": "today", "ignored_at": "2026-12-01T10:00:00Z", "by_agent": false,
        ]
    ]
    base["advisories"] = [
        [
            "key": "adv-1", "thing_id": "repo|/Users/example/dev/web", "area": "code",
            "name": "path-router", "version": "2.8.1", "location": "package-lock.json",
            "context": "web",
            "flaws": [
                ["flaw": ["id": "CVE-2026-1001", "title": "Path traversal", "level": "high", "url": "https://example.com/1"],
                 "reason": "No fixed version is listed yet."],
            ],
        ]
    ]
    base["area_scans"] = ["mac": "2026-12-06T10:00:00Z", "code": "2026-12-06T11:00:00Z"]
    base["failed_areas"] = ["docker"]
    base["errors"] = ["one scanner failed"]
    base["not_checked"] = [["kind": "app", "name": "X", "location": "/Applications/X.app", "reason": "no_version"]]
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: base))
}

/// screen gives what the panel shows for `output`: the presenter's own tabs
/// and state, so the test does not copy the rule of which tab a thing is in.
@MainActor
private func screen(of output: ScanOutput) -> Screen {
    let presenter = Presenter()
    presenter.apply(.output(output), now: now)
    return presenter.screen
}

/// filled gives the tabs of `screen` that list a thing.
private func filled(_ screen: Screen) -> Set<UrgencyTab> {
    Set(screen.tabs.filter { !$0.value.isEmpty }.keys)
}

struct PreviewRow: Sendable, CustomTestStringConvertible {
    let name: String
    let preview: EmptyStatePreview
    let dockerWhen: String?
    let wantTabs: Set<UrgencyTab>
    let wantDocker: Bool
    let keepsIgnored: Bool
    var testDescription: String { name }
}

@Test(arguments: [
    PreviewRow(
        name: "all clear hides every thing and the ignored list", preview: .allClear, dockerWhen: nil,
        wantTabs: [], wantDocker: false, keepsIgnored: false),
    PreviewRow(
        name: "all clear with ignored hides every thing and keeps the ignored list", preview: .allClearIgnored,
        dockerWhen: nil, wantTabs: [], wantDocker: false, keepsIgnored: true),
    PreviewRow(
        name: "an empty tab hides the Urgent things and the Docker group with an Urgent entry",
        preview: .emptyTab, dockerWhen: nil, wantTabs: [.high, .low], wantDocker: false, keepsIgnored: true),
    PreviewRow(
        name: "an empty tab keeps the Docker group whose entries are all in High", preview: .emptyTab,
        dockerWhen: "this_week", wantTabs: [.high, .low], wantDocker: true, keepsIgnored: true),
])
@MainActor
func thePreviewHidesOnlyItsThings(row: PreviewRow) throws {
    let output = try previewOutput(dockerWhen: row.dockerWhen)
    let real = screen(of: output)
    // The row means something only when the output has things of every tab.
    #expect(filled(real) == [.urgent, .high, .low])
    #expect(!output.ignored.isEmpty)

    let shown = previewed(output, as: row.preview, now: now)
    let panel = screen(of: shown)

    // The panel shows the empty state of the preview, and the tabs that stay
    // list the same updates as the real scan.
    #expect(filled(panel) == row.wantTabs)
    #expect((panel.state == .allClear) == row.wantTabs.isEmpty)
    for tab in row.wantTabs {
        #expect(panel.tabs[tab] == real.tabs[tab], "\(tab)")
    }
    #expect(shown.things.contains { $0.kind == dockerGroupKind } == row.wantDocker)
    // A thing of High or Low stays whole: the same IDs in the same order.
    let shownIDs = Set(shown.things.map(\.id))
    #expect(shown.things.map(\.id) == output.things.map(\.id).filter(shownIDs.contains))
    #expect(shown.ignored.map(\.id) == (row.keepsIgnored ? output.ignored.map(\.id) : []))
    #expect(shown.advisories.map(\.key) == (row.preview == .allClear ? [] : output.advisories.map(\.key)))
    // Every other field is the real scan's.
    #expect(shown.generated == output.generated)
    #expect(shown.areaScans == output.areaScans)
    #expect(shown.failedAreas == output.failedAreas)
    #expect(shown.errors == output.errors)
    #expect(shown.notChecked.map(\.name) == output.notChecked.map(\.name))
    #expect(!output.notChecked.isEmpty)
    #expect(shown.done == output.done)
    #expect(shown.feedSeq == output.feedSeq)
    #expect(shown.feedGenerated == output.feedGenerated)
    #expect(shown.progress == output.progress)
}
