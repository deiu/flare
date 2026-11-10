import Foundation
import Testing

@testable import FlareKit

/// The output of a real engine scan, made by scripts/app-fixture.sh, so the
/// decode is checked against what the engine writes.
private func engineFixture() throws -> Data {
    let url = try #require(
        Bundle.module.url(forResource: "output", withExtension: "json", subdirectory: "Fixtures"))
    return try Data(contentsOf: url)
}

/// A thing as the engine writes it, with the fields that every thing has.
/// The tests change one field at a time, so each test shows what it is about.
private func thingJSON(kind: String = "app", extra: String = "") -> String {
    """
    {
      "id": "app|/Applications/Example.app", "place": "mac", "kind": "\(kind)",
      "name": "Example", "location": "/Applications/Example.app", "when": "today",
      "reason": {"code": "critical", "label": "Critical flaw"}, "not_sure": false,
      "effort": {"code": "update", "label": "Update, a few min"},
      "action": {"type": "update_app", "title": "Update Example", "command": "", "steps": null},
      "actions": null, "flaws": 1, "critical": 1\(extra)
    }
    """
}

/// An output of schema 3 that has none of the fields that later engines
/// added, as an older engine build writes it.
private func outputJSON(things: String) -> Data {
    Data(
        """
        {"schema": 3, "generated": "2026-11-04T12:00:00Z", "things": [\(things)],
         "not_checked": [{"kind": "app", "name": "com.example.mystery", "version": "2.0",
                          "location": "/Applications/Mystery.app", "reason": "not_in_mapping"}],
         "errors": null}
        """.utf8)
}

@Test func decodesTheEngineFixture() throws {
    let output = try decodeScanOutput(engineFixture())
    #expect(output.schema == 3)
    #expect(!output.things.isEmpty)
    for thing in output.things {
        #expect(!thing.id.isEmpty)
        #expect(["today", "this_week", "later"].contains(thing.when))
        #expect(!thing.reason.label.isEmpty)
        // The app shows the sentence of the reason and never the code
        // (things design, section 3.4), so each reason code needs its text.
        #expect(output.texts[thing.reason.code] != nil, "\(thing.reason.code)")
        // The engine gives each repo its fix plan (repo fix plan design,
        // section 3); an empty plan here means the app reads a JSON name
        // that the engine does not write.
        if thing.kind == "repo" {
            #expect(thing.plan.first?.steps.first?.packages.isEmpty == false, "\(thing.name)")
        }
    }
    // The engine writes "generated" with fractional seconds and the test
    // feed time without them, so both date forms are read here.
    #expect(output.feedGenerated != nil)
    // The fixture reads the feed from a folder, and the frozen test feed
    // has no expiry (feed hosting design, section 5.3), so the engine
    // leaves feed_expires out.
    #expect(output.feedChecked != nil)
    #expect(output.feedSource == "folder")
    #expect(output.feedExpires == nil)
}

@Test func refusesAnUnknownSchema() {
    // Only the schema field: a newer engine may change every other field,
    // and the app must still say "Flare needs an update", not "unreadable".
    #expect(throws: OutputError.unknownSchema(4)) {
        try decodeScanOutput(Data(#"{"schema": 4}"#.utf8))
    }
}

@Test(arguments: [
    ("not JSON", Data("flare-engine: no such folder".utf8)),
    ("a thing without an id", outputJSON(things: thingJSON().replacingOccurrences(of: #""id": "app|/Applications/Example.app","#, with: ""))),
])
func callsBrokenOutputUnreadable(name: String, data: Data) {
    #expect(throws: OutputError.unreadable, "\(name)") {
        try decodeScanOutput(data)
    }
}

@Test func decodesAnOutputWithoutTheNewFields() throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON()))
    #expect(output.feedGenerated == nil)
    #expect(output.feedExpires == nil)
    #expect(output.feedChecked == nil)
    #expect(output.feedSource == nil)
    #expect(output.failedAreas.isEmpty)
    #expect(output.texts.isEmpty)
    #expect(output.errors.isEmpty)
    #expect(output.notChecked.map(\.reason) == ["not_in_mapping"])
    #expect(output.banner == nil)
    #expect(output.notifications.isEmpty)
    let thing = try #require(output.things.first)
    #expect(thing.detail == nil)
    #expect(thing.findingKeys.isEmpty)
    #expect(thing.tomorrowUntil == nil)
    #expect(thing.notChecked == nil)
    #expect(thing.actions.isEmpty)
    #expect(thing.action.steps.isEmpty)
    #expect(thing.counts == nil)
    #expect(thing.flawList.isEmpty)
    #expect(thing.note == nil)
}

// A thing that the engine stored before the flaw list has `flaw_list: null`
// (Go writes a nil list as null), and the note is omitempty; both read as
// none.
@Test func readsANullFlawListAsNone() throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON(extra: #", "flaw_list": null, "note": """#)))
    let thing = try #require(output.things.first)
    #expect(thing.flawList.isEmpty)
    #expect(thing.note == nil)
}

@Test func keepsAThingOfAnUnknownKind() throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON(kind: "teapot")))
    #expect(output.things.map(\.kind) == ["teapot"])
}

@Test(arguments: [
    ("empty means checked", #", "not_checked": """#, nil as String?),
    ("a code means not checked", #", "not_checked": "scan_incomplete""#, "scan_incomplete"),
])
func readsTheNotCheckedCodeOfAThing(name: String, extra: String, want: String?) throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON(extra: extra)))
    #expect(output.things.first?.notChecked == want, "\(name)")
}

@Test func readsEveryFieldThatHasAValue() throws {
    // Each of these fields has a JSON name of its own; a typo in one would
    // read as "none" and pass every other test.
    let data = Data(
        """
        {"schema": 3, "generated": "2026-11-04T12:00:00Z",
         "feed_generated": "2026-11-04T14:00:00+02:00",
         "failed_areas": ["docker"], "errors": ["code: a lock file cannot be read"],
         "texts": {"reachable": "Anyone on the internet can reach it."},
         "things": [\(thingJSON(extra: #", "detail": "Example opens web pages.", "tomorrow_until": "2026-11-05T09:30:00.5+02:00""# + flawFields))]}
        """.utf8)
    let output = try decodeScanOutput(data)
    #expect(output.feedGenerated == Date(timeIntervalSince1970: 1_793_793_600))
    #expect(output.failedAreas == ["docker"])
    #expect(output.errors == ["code: a lock file cannot be read"])
    #expect(output.texts["reachable"] != nil)
    let thing = try #require(output.things.first)
    #expect(thing.detail != nil)
    // 09:30:00.5 at +02:00 is 07:30:00.5 UTC: the offset and the fraction
    // both count.
    #expect(thing.tomorrowUntil == Date(timeIntervalSince1970: 1_793_863_800.5))
    #expect(thing.counts == FlawCounts(exploited: 1, likely: 2, critical: 3, high: 4, medium: 5, low: 6, unknown: 7))
    #expect(thing.note != nil)
    let flaw = try #require(thing.flawList.first)
    #expect(flaw.id == "CVE-2026-0001")
    #expect(flaw.title == "Heap overflow in the image decoder")
    #expect(flaw.level == "high")
    #expect(flaw.exploited)
    #expect(flaw.likely)
    #expect(flaw.fixed == "3.0.0")
    #expect(flaw.url == "https://example.com/advisory")
    #expect(flaw.attackURL == "https://example.com/attack")
    #expect(flaw.fixedIn == "Chrome")
    #expect(flaw.malicious)
}

/// The flaw fields of a thing, each with a value that no default gives.
private let flawFields = #"""
    , "note": "Example uses Chromium 155.",
    "counts": {"exploited": 1, "likely": 2, "critical": 3, "high": 4, "medium": 5, "low": 6, "unknown": 7},
    "flaw_list": [{"id": "CVE-2026-0001", "title": "Heap overflow in the image decoder", "level": "high",
                   "exploited": true, "likely": true, "fixed": "3.0.0", "url": "https://example.com/advisory",
                   "attack_url": "https://example.com/attack", "fixed_in": "Chrome", "malicious": true}]
    """#

// Each plan field has a JSON name of its own; a typo in one would read as
// "none" and pass every other test, so every field here has a value that no
// default gives.
@Test func readsThePlanOfARepo() throws {
    let plan = #"""
        , "dependabot_url": "https://github.com/example/web/security/dependabot",
        "plan": [{"folder": "/Users/me/dev/web/apps/site", "relative": "apps/site", "tool": "pnpm",
                  "lock_file": "pnpm-lock.yaml", "closing": "Then run your tests.",
                  "steps": [{"kind": "refresh", "title": "Refresh the indirect packages",
                             "commands": ["pnpm update -r 'ws'"], "notes": ["If ws stays old, update the parent."],
                             "checks": ["pip install -r 'requirements.txt'"],
                             "override": "overrides:\n  \"ws\": \"8.17.1\"",
                             "packages": [{"name": "ws", "from": "8.11.0", "to": "8.17.1", "via": "socket.io",
                                           "dev": true, "malicious": true, "manifest": "/Users/me/dev/web/package.json",
                                           "line": 12, "release_url": "https://www.npmjs.com/package/ws?activeTab=versions"}]}]}]
        """#
    let output = try decodeScanOutput(outputJSON(things: thingJSON(kind: "repo", extra: plan)))
    let thing = try #require(output.things.first)
    #expect(thing.dependabotURL == URL(string: "https://github.com/example/web/security/dependabot"))
    let folder = try #require(thing.plan.first)
    #expect(folder.folder == "/Users/me/dev/web/apps/site")
    #expect(folder.relative == "apps/site")
    #expect(folder.tool == "pnpm")
    #expect(folder.lockFile == "pnpm-lock.yaml")
    #expect(folder.closing == "Then run your tests.")
    let step = try #require(folder.steps.first)
    #expect(step.kind == "refresh")
    #expect(step.title == "Refresh the indirect packages")
    #expect(step.commands == ["pnpm update -r 'ws'"])
    #expect(step.notes == ["If ws stays old, update the parent."])
    #expect(step.checks == ["pip install -r 'requirements.txt'"])
    #expect(step.override == "overrides:\n  \"ws\": \"8.17.1\"")
    let package = try #require(step.packages.first)
    #expect(package.name == "ws")
    #expect(package.from == "8.11.0")
    #expect(package.to == "8.17.1")
    #expect(package.via == "socket.io")
    #expect(package.dev)
    #expect(package.malicious)
    #expect(package.manifest == "/Users/me/dev/web/package.json")
    #expect(package.line == 12)
    #expect(package.releaseURL == "https://www.npmjs.com/package/ws?activeTab=versions")
}

// A thing from an engine older than the plan, a thing that is not a repo,
// and a plan whose lists Go wrote as null all still show: the app falls back
// to the action of the thing. A step from an engine older than the checks
// has no "checks" field and reads as a step with none. A Dependabot link
// that is not a web link is dropped, because the app is the program that
// opens it.
@Test(arguments: [
    ("no plan field", "", 0),
    ("a null plan", #", "plan": null, "dependabot_url": """#, 0),
    ("a link of another scheme", #", "dependabot_url": "file:///etc/passwd""#, 0),
    ("null lists in a folder", #", "plan": [{"folder": "/x", "steps": [{"kind": "update", "commands": null, "notes": null, "packages": null}]}]"#, 1),
])
func readsAThingWithNoPlan(name: String, extra: String, folders: Int) throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON(extra: extra)))
    let thing = try #require(output.things.first, "\(name)")
    #expect(thing.plan.count == folders, "\(name)")
    #expect(thing.dependabotURL == nil, "\(name)")
    let step = thing.plan.first?.steps.first
    #expect(step?.commands.isEmpty ?? true, "\(name)")
    #expect(step?.notes.isEmpty ?? true, "\(name)")
    #expect(step?.checks.isEmpty ?? true, "\(name)")
    #expect(step?.packages.isEmpty ?? true, "\(name)")
}

// The guidance of an app update comes from the feed through the engine. An
// empty description reads as none, so an empty line never shows, and a
// release notes link that is not a web link is dropped (R515).
@Test(arguments: [
    ("both present", #", "description": "A text editor.", "release_notes_url": "https://example.com/notes""#,
     "A text editor." as String?, URL(string: "https://example.com/notes")),
    ("an empty description", #", "description": "", "release_notes_url": "https://example.com/notes""#,
     nil, URL(string: "https://example.com/notes")),
    ("a link of another scheme", #", "description": "A text editor.", "release_notes_url": "file:///etc/passwd""#,
     "A text editor.", nil),
    ("both absent", "", nil, nil),
] as [(String, String, String?, URL?)])
func anAppThingDecodesItsDescriptionAndReleaseNotes(name: String, extra: String, about: String?, notes: URL?) throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON(extra: extra)))
    let thing = try #require(output.things.first, "\(name)")
    #expect(thing.about == about, "\(name)")
    #expect(thing.releaseNotesURL == notes, "\(name)")
}

// The things that the person ignored, and the progress counts, as the engine
// writes them (internal/things/ignored.go and progress.go). Task 6 of the
// popover redesign.
@Test func anOutputWithIgnoredThingsDecodes() throws {
    let data = Data(
        """
        {"schema": 3, "generated": "2026-11-10T12:00:00Z", "things": [],
         "progress": {"mac": {"done": 2, "left": 3}, "code": {"done": 0, "left": 1}},
         "ignored": [
           {"id": "app|/Applications/Old.app", "place": "mac", "kind": "app", "name": "Old",
            "location": "/Applications/Old.app", "when": "today",
            "ignored_at": "2026-11-09T08:30:00Z", "by_agent": false},
           {"id": "repo|/Users/me/dev/x", "place": "code", "kind": "repo", "name": "x",
            "location": "/Users/me/dev/x", "when": "soon",
            "ignored_at": "2026-11-08T08:30:00.5Z", "by_agent": true}
         ]}
        """.utf8)
    let output = try decodeScanOutput(data)
    #expect(output.ignored.map(\.id) == ["app|/Applications/Old.app", "repo|/Users/me/dev/x"])
    let first = try #require(output.ignored.first)
    #expect(first.place == "mac" && first.kind == "app" && first.name == "Old")
    #expect(first.location == "/Applications/Old.app" && first.when == "today")
    #expect(first.ignoredAt == Date(timeIntervalSince1970: 1_794_213_000))
    #expect(!first.byAgent)
    #expect(output.ignored.last?.byAgent == true)
    #expect(output.progress["mac"] == PlaceProgress(done: 2, left: 3))
    #expect(output.progress["code"] == PlaceProgress(done: 0, left: 1))
}

// `flare-engine last` prints the output saved before this build, which has
// neither key, so both read as none.
@Test func anOlderOutputHasNoIgnoredThingsAndNoProgress() throws {
    let output = try decodeScanOutput(outputJSON(things: thingJSON()))
    #expect(output.ignored.isEmpty)
    #expect(output.progress.isEmpty)
}
