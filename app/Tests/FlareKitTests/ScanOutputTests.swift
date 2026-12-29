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

/// An output of the known schema that has none of the optional fields, as
/// an engine build that leaves them out writes it.
private func outputJSON(things: String) -> Data {
    Data(
        """
        {"schema": 4, "generated": "2026-11-04T12:00:00Z", "things": [\(things)],
         "not_checked": [{"kind": "app", "name": "com.example.mystery", "version": "2.0",
                          "location": "/Applications/Mystery.app", "reason": "not_in_mapping"}],
         "errors": null}
        """.utf8)
}

@Test func decodesTheEngineFixture() throws {
    let output = try decodeScanOutput(engineFixture())
    #expect(output.schema == 4)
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
    #expect(throws: OutputError.unknownSchema(5)) {
        try decodeScanOutput(Data(#"{"schema": 5}"#.utf8))
    }
}

// Schema 4 moved the Docker things into one group (ruling R568), so an output
// of schema 3, such as the one that `flare-engine last` prints after the app
// update and before the first scan, is not read as a list without Docker.
@Test func anOlderSchemaIsUnknown() {
    #expect(throws: OutputError.unknownSchema(3)) {
        try decodeScanOutput(Data(#"{"schema": 3, "generated": "2026-11-04T12:00:00Z", "things": []}"#.utf8))
    }
}

/// The output of a scan with a fake Docker, written by
/// TestWriteTheAppDockerFixture in internal/engine (ruling R572).
private func dockerFixture() throws -> ScanOutput {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    return try decodeScanOutput(Data(contentsOf: url))
}

// The group is the one place where the engine nests things, so a JSON name
// that the app reads wrong shows as an empty section or an entry with no
// command, not as an error.
@Test func theDockerFixtureDecodesTheGroup() throws {
    let output = try dockerFixture()
    let group = try #require(output.things.first { $0.kind == "docker" })
    let docker = try #require(group.docker)
    #expect(group.dockerEntry == nil)
    #expect(docker.summary == DockerSummary(dockerfiles: 1, repos: 1, running: 1, stopped: 1, unusedImages: 2))
    #expect(!docker.dockerOff)

    let repo = try #require(docker.repos.first)
    #expect(repo.name == "app")
    let dockerfile = repo.location + "/Dockerfile"
    #expect(repo.lines.map { [$0.dockerfile, $0.stageID, $0.ref, $0.stage] } == [
        [dockerfile, "1", "worker:1", "shipped"], [dockerfile, "build", "node:16-alpine", "build"],
    ])
    #expect(docker.notChecked.map(\.command) == ["docker pull 'node:16-alpine'"])

    // The entries in the order of the group view (ruling R569), which is
    // also the order after the main list in allThings.
    let ids = [
        "docker|from|\(dockerfile)|1|worker|pull", "docker|from|\(dockerfile)|build|node|tag",
        "docker|containers|web:1", "docker|compose|db:1", "docker|no_fix|Debian|glibc", "docker|unused",
    ]
    #expect(docker.entries.map(\.id) == ids)
    #expect(output.allThings.map(\.id) == output.things.map(\.id) + ids)

    let containers = try #require(docker.containers.first?.dockerEntry)
    #expect(containers.entry == "containers")
    #expect(containers.containers.map { [$0.name, $0.state] } == [["api", "running"], ["api-old", "exited"]])
    #expect(containers.containers.map(\.folder) == [repo.location, ""])
    #expect(containers.containers.map(\.exposed) == [true, false])
    #expect(containers.commands.map { [$0.folder, $0.command] } == [
        ["", "docker pull 'web:1'"], [repo.location, "docker compose -p 'app' -f 'compose.yaml' up -d"],
    ])
    #expect(docker.entries.contains { $0.dockerEntry?.alsoUsedBy.isEmpty == false })
    let compose = try #require(docker.containers.last?.dockerEntry)
    #expect(compose.commands.contains { !$0.folder.isEmpty })
    #expect(docker.noFix.first?.dockerEntry?.package == "glibc")
    #expect(docker.unused.first?.dockerEntry?.images.count == 2)
    for entry in docker.entries {
        #expect(entry.kind == "docker_entry")
        #expect(entry.dockerEntry != nil, "\(entry.id)")
        // The app shows the sentence of each reason; the new Docker
        // reasons need theirs too.
        #expect(output.texts[entry.reason.code] != nil, "\(entry.reason.code)")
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
        {"schema": 4, "generated": "2026-11-04T12:00:00Z",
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
                             "cooldown_commands": ["npm update 'ws' --before=2026-11-03"], "cooldown_days": 14,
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
    #expect(step.cooldownCommands == ["npm update 'ws' --before=2026-11-03"])
    #expect(step.cooldownDays == 14)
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
// writes them (internal/things/ignored.go and progress.go; R540 and R548).
@Test func anOutputWithIgnoredThingsDecodes() throws {
    let data = Data(
        """
        {"schema": 4, "generated": "2026-11-10T12:00:00Z", "things": [],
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

@Test func aCheckOutputGivesItsAreaAndTheDoneThings() throws {
    let with = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [], "feed_seq": 12,
         "area_scans": {"docker": "2026-11-16T09:30:00Z"},
         "done": [{"id": "app|Arc", "name": "Arc", "place": "mac", "kind": "app", "when": "today",
                   "done_at": "2026-11-16T09:30:00Z"}],
         "check": {"area": "docker", "generated": "2026-11-16T09:30:00Z", "errors": [],
                   "not_checked": {"docker|web": "docker_not_running"}, "feed_seq": 13}}
        """.utf8))
    #expect(with.done.map(\.id) == ["app|Arc"])
    #expect(with.feedSeq == 12)
    #expect(with.check?.area == .docker)
    #expect(with.check?.notChecked == ["docker|web": "docker_not_running"])
    #expect(with.check?.feedSeq == 13)
    // The Docker part is newer than `generated`; the others are as old as it.
    #expect(with.partTime(of: "docker_entry") > with.partTime(of: "app"))
    #expect(with.partTime(of: "app") == with.generated)

    let without = try decodeScanOutput(Data(
        #"{"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": []}"#.utf8))
    #expect(without.done.isEmpty)
    #expect(without.areaScans.isEmpty)
    #expect(without.check == nil)

    // An area that a later engine adds reads as none, and the block stays.
    let unknown = try decodeScanOutput(Data(
        #"{"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [], "check": {"area": "cloud"}}"#.utf8))
    #expect(unknown.check != nil)
    #expect(unknown.check?.area == nil)
}

// The gone view counts what a fix removed and leaves out the time of a dry
// scan (R723, R734), so both done keys must read, and an output of an older
// engine, which has neither, must still read.
@Test func aDoneThingGivesItsFindingCountAndWhetherItIsRecorded() throws {
    let output = try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [], "done": [
          {"id": "a", "name": "A", "place": "mac", "kind": "app", "when": "today",
           "done_at": "2026-11-16T09:30:00Z", "finding_count": 4, "not_recorded": true},
          {"id": "b", "name": "B", "place": "mac", "kind": "app", "when": "today",
           "done_at": "2026-11-16T09:30:00Z", "finding_count": 2},
          {"id": "c", "name": "C", "place": "mac", "kind": "app", "when": "today",
           "done_at": "2026-11-16T09:30:00Z"}]}
        """.utf8))
    #expect(output.done.map(\.findingCount) == [4, 2, nil])
    #expect(output.done.map(\.notRecorded) == [true, false, false])
}

// Schema 4 outputs can include an optional `advisories` array; absent or null
// decodes as empty, and present entries decode all fields including `flaw`.
@Test func anOutputWithAdvisoriesDecodesAllFields() throws {
    let data = Data(
        """
        {"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [],
         "advisories": [
           {"key": "adv|path-router|CVE-2026-1111",
            "thing_id": "repo|/Users/example/dev/atlas-web",
            "area": "code",
            "name": "path-router",
            "version": "2.8.1",
            "location": "package-lock.json",
            "context": "atlas-web",
            "flaws": [
              {"flaw": {"id": "CVE-2026-1111", "title": "Path traversal in path-router",
                        "level": "high", "url": "https://example.com/advisory/1111"},
               "reason": "The advisory does not list a fixed version yet."}
            ]}
         ]}
        """.utf8)
    let output = try decodeScanOutput(data)
    #expect(output.advisories.count == 1)
    let advisory = try #require(output.advisories.first)
    #expect(advisory.key == "adv|path-router|CVE-2026-1111")
    #expect(advisory.thingID == "repo|/Users/example/dev/atlas-web")
    #expect(advisory.area == "code")
    #expect(advisory.name == "path-router")
    #expect(advisory.version == "2.8.1")
    #expect(advisory.location == "package-lock.json")
    #expect(advisory.context == "atlas-web")
    let item = try #require(advisory.flaws.first)
    #expect(item.reason == "The advisory does not list a fixed version yet.")
    #expect(item.confirmed == false)
    #expect(item.flaw.id == "CVE-2026-1111")
    #expect(item.flaw.title == "Path traversal in path-router")
    #expect(item.flaw.url == "https://example.com/advisory/1111")

    let absent = try decodeScanOutput(Data(
        #"{"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": []}"#.utf8))
    #expect(absent.advisories.isEmpty)

    let nullList = try decodeScanOutput(Data(
        #"{"schema": 4, "generated": "2026-11-16T09:00:00Z", "things": [], "advisories": null}"#.utf8))
    #expect(nullList.advisories.isEmpty)
}
