import AppKit
import CryptoKit
import Foundation
import Synchronization
import Testing

@testable import FlareKit

// Helpers that the runner and the scheduler tests share: the fake engine,
// a test clock, and a scan runner whose results the test chooses.

/// fakeEngine gives the path of Fixtures/fake-engine.sh, ready to run. The
/// runner starts it as the engine binary, so it must be executable; a
/// resource copy may drop the bit, so the test sets it again.
func fakeEngine() throws -> URL {
    let url = try #require(
        Bundle.module.url(forResource: "fake-engine", withExtension: "sh", subdirectory: "Fixtures"))
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
    return url
}

/// engineOutputFixture gives the path of the output of a real engine scan.
func engineOutputFixture() throws -> URL {
    try #require(
        Bundle.module.url(forResource: "output", withExtension: "json", subdirectory: "Fixtures"))
}

/// agentSetupFixture decodes Fixtures/agent-setup.json, the JSON of `flare-engine
/// agent setup --format json` for an engine in /Applications. The Go test
/// TestAgentSetupGivesEachAgentApartAsJSON compares the engine's output with
/// the same file, so the two programs agree on its shape.
func agentSetupFixture() throws -> AgentSetup {
    let url = try #require(
        Bundle.module.url(forResource: "agent-setup", withExtension: "json", subdirectory: "Fixtures"))
    return try JSONDecoder().decode(AgentSetup.self, from: Data(contentsOf: url))
}

/// exampleAgentSetup is a setup for the fakes that need no file: the four
/// texts of the engine in /Applications, as the fixture holds them.
let exampleAgentSetup = AgentSetup(
    claudeCode: "claude mcp add --scope user flare -- /Applications/Flare.app/Contents/MacOS/flare-engine mcp",
    cursor: "{\n  \"mcpServers\": {\n    \"flare\": {\n      \"command\": \"/Applications/Flare.app/Contents/MacOS/flare-engine\",\n      \"args\": [\"mcp\"]\n    }\n  }\n}",
    codex: "[mcp_servers.flare]\ncommand = \"/Applications/Flare.app/Contents/MacOS/flare-engine\"\nargs = [\"mcp\"]",
    grokBuild: "grok mcp add flare -- /Applications/Flare.app/Contents/MacOS/flare-engine mcp")

/// scratchFolder makes an empty folder for the files of one test, so tests
/// that run in parallel never share a file.
func scratchFolder() throws -> URL {
    let url = FileManager.default.temporaryDirectory
        .appending(path: "flare-app-tests-\(UUID().uuidString)", directoryHint: .isDirectory)
    try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}

/// smallOutput is a valid scan output with no things, for tests where only
/// the kind of the result counts.
func smallOutput() throws -> ScanOutput {
    try decodeScanOutput(Data(#"{"schema": 4, "generated": "2026-11-04T12:00:00Z", "things": []}"#.utf8))
}

// ScanResult has no Equatable, because ScanOutput has none; these give the
// tests one value to compare.
extension ScanResult {
    var output: ScanOutput? {
        if case .output(let output) = self { output } else { nil }
    }
    var isLocked: Bool {
        if case .locked = self { true } else { false }
    }
    var needsUpdateSchema: Int? {
        if case .needsUpdate(let schema) = self { schema } else { nil }
    }
    var failure: String? {
        if case .failed(let message) = self { message } else { nil }
    }
}

// LastResult has no Equatable for the same reason.
extension LastResult {
    var output: ScanOutput? {
        if case .output(let output) = self { output } else { nil }
    }
    var isNoSavedScan: Bool {
        if case .noSavedScan = self { true } else { false }
    }
    var isFailed: Bool {
        if case .failed = self { true } else { false }
    }
}

// SummaryResult has no Equatable, because SummaryOutput has none.
extension SummaryResult {
    var summary: SummaryOutput? {
        if case .summary(let summary) = self { summary } else { nil }
    }
    var isLocked: Bool {
        if case .locked = self { true } else { false }
    }
    var failure: String? {
        if case .failed(let message) = self { message } else { nil }
    }
}

/// eventually waits until `condition` is true by giving the other tasks
/// turns, never by sleeping (unit-tests-do-not-sleep). It records an issue
/// after a bound, so a broken scheduler fails the test and does not hang it.
@MainActor
func eventually(_ what: String, _ condition: () -> Bool) async {
    for _ in 0..<100_000 {
        if condition() { return }
        await Task.yield()
    }
    Issue.record("timed out waiting for: \(what)")
}

/// settle gives the other tasks many turns. A test calls it before it checks
/// that something did not happen, such as a scan that must be ignored.
@MainActor
func settle() async {
    for _ in 0..<1_000 { await Task.yield() }
}

/// TestClock is a clock that moves only when the test calls advance, so a
/// test of the daily safety scan or the quiet time runs at once.
final class TestClock: Clock, Sendable {
    struct Instant: InstantProtocol {
        var offset: Duration
        func advanced(by duration: Duration) -> Instant { Instant(offset: offset + duration) }
        func duration(to other: Instant) -> Duration { other.offset - offset }
        static func < (a: Instant, b: Instant) -> Bool { a.offset < b.offset }
    }

    private struct Sleeper {
        let id: Int
        let deadline: Instant
        let continuation: CheckedContinuation<Void, any Error>
    }

    private struct State {
        var now = Instant(offset: .zero)
        var sleepers: [Sleeper] = []
        var nextID = 0
    }

    private let state = Mutex(State())

    var now: Instant { state.withLock { $0.now } }
    var minimumResolution: Duration { .zero }

    /// The number of sleeps that wait for the clock to move.
    var sleeperCount: Int { state.withLock { $0.sleepers.count } }

    /// sleep ends at `deadline`, or throws CancellationError when its task
    /// is cancelled first, as the sleep of a real clock does; the summary
    /// loop cancels its sleep when the person changes the summary time.
    func sleep(until deadline: Instant, tolerance: Duration?) async throws {
        let id = state.withLock { s in
            defer { s.nextID += 1 }
            return s.nextID
        }
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { continuation in
                // The check of the cancel flag sits under the lock, so a
                // cancel that comes before the sleeper is added still ends
                // the sleep: the flag is set before the handler runs.
                let outcome: Result<Void, any Error>? = state.withLock { s in
                    if Task.isCancelled { return .failure(CancellationError()) }
                    if deadline <= s.now { return .success(()) }
                    s.sleepers.append(Sleeper(id: id, deadline: deadline, continuation: continuation))
                    return nil
                }
                if let outcome { continuation.resume(with: outcome) }
            }
        } onCancel: {
            let sleeper = state.withLock { s in
                s.sleepers.firstIndex { $0.id == id }.map { s.sleepers.remove(at: $0) }
            }
            sleeper?.continuation.resume(throwing: CancellationError())
        }
    }

    /// advance moves the clock and wakes every sleep whose deadline has come.
    func advance(by duration: Duration) {
        let due = state.withLock { s in
            s.now = s.now.advanced(by: duration)
            let now = s.now
            let due = s.sleepers.filter { $0.deadline <= now }
            s.sleepers.removeAll { $0.deadline <= now }
            return due
        }
        for sleeper in due { sleeper.continuation.resume() }
    }

    /// waitForSleepers waits until `count` sleeps wait for the clock, so a
    /// later advance wakes them and does not run before they start.
    @MainActor
    func waitForSleepers(_ count: Int) async {
        await eventually("\(count) sleepers") { sleeperCount >= count }
    }
}

/// Gate holds every caller of wait until the test opens it.
final class Gate: Sendable {
    private let state = Mutex<(open: Bool, waiters: [CheckedContinuation<Void, Never>])>((false, []))

    func open() {
        let waiters = state.withLock { s in
            s.open = true
            defer { s.waiters = [] }
            return s.waiters
        }
        for waiter in waiters { waiter.resume() }
    }

    func wait() async {
        await withCheckedContinuation { continuation in
            let isOpen = state.withLock { s in
                if s.open { return true }
                s.waiters.append(continuation)
                return false
            }
            if isOpen { continuation.resume() }
        }
    }
}

/// ScriptedRunner gives the results that the test lists, one per scan, and
/// then `fallback`. With a gate, each scan waits until the gate opens, so a
/// test can act while a scan runs. It keeps the `record` flag and the area of
/// each scan.
final class ScriptedRunner: ScanRunning {
    private let state: Mutex<(results: [ScanResult], records: [Bool], areas: [ScanArea?])>
    private let fallback: ScanResult
    private let gate: Gate?

    init(_ results: [ScanResult], fallback: ScanResult, gate: Gate? = nil) {
        state = Mutex((results, [], []))
        self.fallback = fallback
        self.gate = gate
    }

    /// The number of scans that started.
    var calls: Int { state.withLock { $0.records.count } }

    /// The `record` flag of each scan that started, in order.
    var records: [Bool] { state.withLock { $0.records } }

    /// The area of each scan that started, in order: nil for a full scan.
    var areas: [ScanArea?] { state.withLock { $0.areas } }

    func scan(record: Bool, area: ScanArea?) async -> ScanResult {
        let result = state.withLock { s in
            s.records.append(record)
            s.areas.append(area)
            return s.results.isEmpty ? fallback : s.results.removeFirst()
        }
        if let gate { await gate.wait() }
        return result
    }
}

/// FakeMac stands in for the Mac in the editor list tests and the renders:
/// the apps it lists for every folder, the apps it lists for plain text, the
/// last used dates by app path, and the names and bundle IDs of the apps.
struct FakeMac: EditorEnvironment {
    var apps: [URL] = []
    var textApps: [URL] = []
    var used: [String: Date] = [:]
    var names: [String: String] = [:]
    var ids: [String: String] = [:]

    func appsThatOpen(_ url: URL) -> [URL] { apps }
    func appsThatOpenPlainText() -> [URL] { textApps }
    func lastUsed(_ app: URL) -> Date? { used[app.path] }
    func displayName(of app: URL) -> String { names[app.path] ?? app.deletingPathExtension().lastPathComponent }
    func bundleID(of app: URL) -> String? { ids[app.path] }
}

/// FakeAgentEnvironment stands in for the Mac in agent chooser tests and
/// renders: the installed desktop agent apps and their Spotlight last-used
/// dates, reading nothing of this Mac.
struct FakeAgentEnvironment: AgentEnvironment {
    var installed: [AgentApp] = []
    var used: [String: Date] = [:]

    func installedAgents() -> [AgentApp] { installed }
    func lastUsed(_ app: URL) -> Date? { used[app.path] }
}

/// testAgentChooser builds an AgentChooser that returns `agents` in the given
/// order (using decreasing last-used dates so tests control the leading agent
/// without reading this Mac).
func testAgentChooser(_ agents: [AgentApp], store: ChoiceStore = DictStore()) -> AgentChooser {
    var used: [String: Date] = [:]
    let base = Date(timeIntervalSince1970: 1_793_000_000)
    for (index, agent) in agents.enumerated() {
        used[agent.url.path] = base.addingTimeInterval(Double(-index * 60))
    }
    return AgentChooser(environment: FakeAgentEnvironment(installed: agents, used: used), store: store)
}

/// DictStore stands in for UserDefaults, so no test writes the choices of
/// the person to this Mac.
final class DictStore: ChoiceStore, @unchecked Sendable {
    private var values: [String: String] = [:]
    func string(forKey key: String) -> String? { values[key] }
    func set(_ value: String?, forKey key: String) { values[key] = value }
}

/// FakeNotifier stands in for SystemNotifier, because the real notification
/// center stops a test process (it has no app bundle). The test sets the
/// permission that macOS would give, and the answer of a request for it,
/// makes a post throw, and reads what was posted.
@MainActor
final class FakeNotifier: Notifying {
    /// What permission() gives.
    var current: NotifyPermission
    /// What style() gives.
    var currentStyle: NotifyStyle = .unknown
    /// What the person answers when askPermission() asks; it becomes the
    /// current permission.
    var answer: NotifyPermission
    /// When true, post throws as macOS does when it refuses a notification.
    var failPosts = false
    /// When set, permission() waits for this gate, so a test can stand in
    /// for a notification center that does not answer.
    var permissionGate: Gate?
    /// When set, the next post waits for this gate, so a test can stand in
    /// for a post that macOS takes a while to take. Only one post waits.
    var postGate: Gate?
    /// The notifications that were posted, in order.
    private(set) var posted: [NotificationContent] = []
    /// The IDs of the notifications that were removed, in order.
    private(set) var removed: [String] = []
    /// The number of times the app asked the person.
    private(set) var asked = 0
    var onOpen: (NotificationTarget) -> Void = { _ in }

    struct PostFailed: Error {}

    init(_ current: NotifyPermission, answer: NotifyPermission = .allowed) {
        self.current = current
        self.answer = answer
    }

    func permission() async -> NotifyPermission {
        if let permissionGate { await permissionGate.wait() }
        return current
    }

    func style() async -> NotifyStyle { currentStyle }

    func askPermission() async -> NotifyPermission {
        asked += 1
        if current == .notAsked { current = answer }
        return current
    }

    func post(_ content: NotificationContent) async throws {
        if let gate = postGate {
            postGate = nil
            await gate.wait()
        }
        if failPosts { throw PostFailed() }
        posted.append(content)
    }

    func remove(id: String) {
        removed.append(id)
    }
}

/// dockerFixtureOutput is the app's Docker fixture. With `dockerOff` it is
/// the same scan with Docker not running (no FROM line that Flare cannot
/// check), and with `ignored` it also lists an ignored entry.
func dockerFixtureOutput(
    dockerOff: Bool = false, ignored: Bool = false, uncheckedContainers: Bool = false
) throws -> ScanOutput {
    let url = try #require(
        Bundle.module.url(forResource: "docker-output", withExtension: "json", subdirectory: "Fixtures"))
    var json = try #require(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    var things = try #require(json["things"] as? [[String: Any]])
    var docker = try #require(things[0]["docker"] as? [String: Any])
    if dockerOff {
        docker["docker_off"] = true
        docker["not_checked"] = []
    }
    // The engine keeps the container entries of a Docker that it no longer
    // finds, each with the reason why the scan did not check it.
    if uncheckedContainers {
        let containers = try #require(docker["containers"] as? [[String: Any]])
        docker["containers"] = containers.map { entry in entry.merging(["not_checked": "scan_incomplete"]) { $1 } }
    }
    things[0]["docker"] = docker
    json["things"] = things
    if ignored {
        json["ignored"] = [
            ["id": "docker|containers|cache:7", "place": "mac", "kind": "docker_entry", "name": "cache:7",
             "location": "", "when": "this_week", "ignored_at": "2026-11-10T09:00:00Z", "by_agent": false]
        ]
    }
    return try decodeScanOutput(JSONSerialization.data(withJSONObject: json))
}

/// flareTestStart turns off font smoothing for the whole test process, as
/// the app does at its start, so every render shows the weight of text that
/// the person sees. The constructor of the C target `FlareTestStart` calls it
/// when the test bundle loads, before the first test can make a font, because
/// macOS reads the value only once. The C name is the one way a C file can
/// call a Swift function.
@_cdecl("flare_test_start")
func flareTestStart() {
    drawTextWithoutSmoothing()
}

/// renderFolder gives the folder for the PNG files of the render tests:
/// one for each checkout of the package, named by a hash of the package
/// folder's path, so that parallel worktrees never overwrite each other's
/// pictures. `packageFile` is the path of a file of `Tests/FlareKitTests`.
func renderFolder(packageFile: String = #filePath) -> URL {
    let package = URL(fileURLWithPath: packageFile)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
    let digest = SHA256.hash(data: Data(package.path.utf8))
    let name = "flare-app-renders-" + digest.prefix(4).map { String(format: "%02x", $0) }.joined()
    let url = FileManager.default.temporaryDirectory.appending(path: name, directoryHint: .isDirectory)
    try? FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
    return url
}

/// meanLightness gives the mean lightness of a picture from 0 (black) to 1
/// (white), from every 4th pixel of every 4th row, so an appearance test can
/// tell a light picture from a dark one without comparing pixels.
func meanLightness(_ image: CGImage) -> Double {
    let rep = NSBitmapImageRep(cgImage: image)
    var sum = 0.0
    var count = 0
    for y in stride(from: 0, to: rep.pixelsHigh, by: 4) {
        for x in stride(from: 0, to: rep.pixelsWide, by: 4) {
            guard let color = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { continue }
            sum += 0.2126 * color.redComponent + 0.7152 * color.greenComponent + 0.0722 * color.blueComponent
            count += 1
        }
    }
    return count == 0 ? 0 : sum / Double(count)
}

/// FakeDisplay stands in for the displays of the Mac (R735); the test puts
/// it to sleep and wakes it by hand.
@MainActor
final class FakeDisplay: DisplayState {
    var isAwake: Bool

    init(awake: Bool) {
        isAwake = awake
    }
}

/// bannerOutput is a scan output with one alert and its banner, or with no
/// banner, as the engine writes a scan with no due alert.
func bannerOutput(banner: Bool = true) throws -> ScanOutput {
    let bannerField = banner ? #", "banner": {"title": "Chrome has a flaw used in attacks", "body": "Update Chrome", "count": 1}"# : ""
    return try decodeScanOutput(Data(
        """
        {"schema": 4, "generated": "2026-11-06T09:00:00Z", "things": [],
         "notifications": [{"vuln_id": "CVE-2026-0001", "title": "A flaw used in attacks",
           "action": "Update Chrome", "finding_keys": ["vuln|chrome|1.0|CVE-2026-0001"]}]\(bannerField)}
        """.utf8))
}

/// heldContent is a notification with `id`, `title` and `kind`, for the
/// tests of the held posts.
func heldContent(_ id: String, _ title: String, kind: NotificationKind = .alert) -> NotificationContent {
    NotificationContent(id: id, thread: "alerts", title: title, body: "Update Chrome", thingID: nil, kind: kind)
}
