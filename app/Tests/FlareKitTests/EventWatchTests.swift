import Foundation
import Synchronization
import Testing

@testable import FlareKit

// The event watch turns file, Docker and feed events into scan requests
// (R595 to R598). Every part of the Mac is a fake here: the scheduler
// records the calls, the file sources and the Docker runs give what the
// test sends, and the feed check waits on a test clock, so no test sleeps,
// watches a real folder or talks to Docker.

private let thirtyMinutes = Duration.seconds(1800)
private let root = "/tmp/flare-event-watch"
private let home = "\(root)/home"
private let apps = "\(root)/Applications"

/// watchList is a list with the home folder chosen as a code folder, as the
/// engine gives it: the data folder and ~/Library inside it are excluded.
private func watchList(code: [String] = [home], appFolders: [String] = [apps]) -> WatchList {
    WatchList(
        appFolders: appFolders, codeFolders: code, exclude: ["\(home)/data", "\(home)/Library"],
        skipNames: ["node_modules", ".git"], codeNames: ["package-lock.json", "Dockerfile"],
        dataFolder: "\(home)/data")
}

@MainActor
private final class FakeScheduler: ScanRequesting {
    var isScanning = false
    var lastScanFailed = false
    private(set) var requests: [ScanReason] = []
    private(set) var events: [ScanReason] = []

    func request(_ reason: ScanReason) { requests.append(reason) }
    func event(_ reason: ScanReason) { events.append(reason) }
}

/// FakeSource records how it was started and keeps the last handler after a
/// stop, so a test can stand in for a batch that FSEvents began to hand on
/// before the stop.
private final class FakeSource: FileEventSource {
    struct Start: Equatable {
        let roots: [String]
        let exclusions: [String]
        let fileLevel: Bool
    }

    private struct State {
        var starts: [Start] = []
        var running = false
        var onEvents: (@Sendable ([FileEvent]) -> Void)?
    }

    private let state = Mutex(State())

    var starts: [Start] { state.withLock { $0.starts } }
    var isRunning: Bool { state.withLock { $0.running } }

    func start(
        roots: [String], exclusions: [String], fileLevel: Bool,
        onEvents: @escaping @Sendable ([FileEvent]) -> Void
    ) -> Bool {
        state.withLock { s in
            s.starts.append(Start(roots: roots, exclusions: exclusions, fileLevel: fileLevel))
            s.running = true
            s.onEvents = onEvents
        }
        return true
    }

    func stop() {
        state.withLock { $0.running = false }
    }

    /// emit hands a batch on, as the stream's queue would.
    func emit(_ events: [FileEvent]) {
        let onEvents = state.withLock { $0.onEvents }
        onEvents?(events)
    }
}

/// Sources makes the fake sources and finds a source by a folder it watches.
private final class Sources: Sendable {
    private let made = Mutex<[FakeSource]>([])

    func make() -> any FileEventSource {
        let source = FakeSource()
        made.withLock { $0.append(source) }
        return source
    }

    /// The source whose last start watched `folder`.
    func watching(_ folder: String) -> FakeSource? {
        made.withLock { $0.first { $0.starts.last?.roots.contains(folder) == true } }
    }

    var all: [FakeSource] { made.withLock { $0 } }
}

/// FakeLists gives the list that the test set. With `holdNext`, the next
/// read takes the list of its start and waits for the gate before it
/// returns it, as a slow engine would.
private final class FakeLists: WatchListReading {
    private let state: Mutex<(list: WatchList, reads: Int, hold: Gate?)>

    init(_ list: WatchList) {
        state = Mutex((list, 0, nil))
    }

    var reads: Int { state.withLock { $0.reads } }

    func set(_ list: WatchList) {
        state.withLock { $0.list = list }
    }

    func holdNext(_ gate: Gate) {
        state.withLock { $0.hold = gate }
    }

    func watchList() async -> Result<WatchList, CommandError> {
        let (list, hold) = state.withLock { s in
            s.reads += 1
            defer { s.hold = nil }
            return (s.list, s.hold)
        }
        if let hold { await hold.wait() }
        return .success(list)
    }
}

private final class FakeFeed: FeedChecking {
    private let state: Mutex<(answer: FeedCheckResult, calls: Int)>

    init(_ answer: FeedCheckResult) {
        state = Mutex((answer, 0))
    }

    var calls: Int { state.withLock { $0.calls } }

    func feedCheck() async -> FeedCheckResult {
        state.withLock { s in
            s.calls += 1
            return s.answer
        }
    }
}

/// FakeDocker stands in for `flare-engine docker-events`: each run gives the
/// lines that the test sends and ends with the code that the test gives. A
/// cancelled run ends with 0, as the engine does at the end of its input.
private final class FakeDocker: DockerEventStreaming {
    private enum Step {
        case line(DockerEventLine)
        case end(Int32)
    }

    private struct Run {
        let steps: AsyncStream<Step>.Continuation
        var cancelled = false
    }

    private let runs = Mutex<[Run]>([])

    var runCount: Int { runs.withLock { $0.count } }

    func cancelled(_ run: Int) -> Bool { runs.withLock { $0[run].cancelled } }

    func send(_ run: Int, _ line: DockerEventLine) {
        _ = runs.withLock { $0[run].steps.yield(.line(line)) }
    }

    func end(_ run: Int, code: Int32) {
        _ = runs.withLock { $0[run].steps.yield(.end(code)) }
    }

    func dockerEvents(_ onLine: @escaping @Sendable (DockerEventLine) -> Void) async -> Int32? {
        let (steps, continuation) = AsyncStream<Step>.makeStream()
        let index = runs.withLock { r in
            r.append(Run(steps: continuation))
            return r.count - 1
        }
        return await withTaskCancellationHandler {
            for await step in steps {
                switch step {
                case .line(let line): onLine(line)
                case .end(let code): return code
                }
            }
            return 0
        } onCancel: {
            runs.withLock { $0[index].cancelled = true }
            continuation.finish()
        }
    }
}

private let ready = DockerEventLine(type: "ready")
private let pull = DockerEventLine(type: "image", action: "pull")

/// Rig is one event watch with its fakes.
@MainActor
private final class Rig {
    let clock = TestClock()
    let scheduler = FakeScheduler()
    let lists: FakeLists
    let feed: FakeFeed
    let docker = FakeDocker()
    let sources = Sources()
    let watch: EventWatch

    init(feed answer: FeedCheckResult = .notNewer, enabled: Bool = true) {
        lists = FakeLists(watchList())
        feed = FakeFeed(answer)
        let clock = clock
        let sources = sources
        watch = EventWatch(
            scheduler: scheduler, lists: lists, feed: feed, docker: docker, makeSource: { sources.make() },
            enabled: enabled, sleep: { try await clock.sleep(for: $0) })
    }

    /// startWatching starts the watch and waits until both streams and the
    /// first Docker run run.
    func startWatching() async {
        watch.start()
        await eventually("both streams") {
            sources.watching(home)?.isRunning == true && sources.watching(apps)?.isRunning == true
        }
        await eventually("the first Docker run") { docker.runCount == 1 }
    }

    var codeStream: FakeSource? { sources.watching(home) }
    var appStream: FakeSource? { sources.watching(apps) }
}

@MainActor
@Test func fileEventsReachTheSchedulerAsReasons() async throws {
    let rig = Rig()
    await rig.startWatching()
    let code = try #require(rig.codeStream)
    let app = try #require(rig.appStream)

    code.emit([FileEvent(path: "\(home)/proj/package-lock.json", flags: [.modified])])
    await eventually("the code event") { rig.scheduler.events == [.code] }
    app.emit([FileEvent(path: "\(apps)/Tool.app", flags: [.created, .isDir])])
    await eventually("the app event") { rig.scheduler.events == [.code, .apps] }

    // A file that no scan reads, and a write of the engine in its own data
    // folder, start nothing (spec 2, anti-goals).
    code.emit([
        FileEvent(path: "\(home)/proj/README.md", flags: [.modified]),
        FileEvent(path: "\(home)/data/gocall1/package-lock.json", flags: [.created]),
    ])
    await settle()
    #expect(rig.scheduler.events == [.code, .apps])
    #expect(rig.scheduler.requests.isEmpty)
}

// The streams follow the watch list that the engine gives, and a stream
// starts again only when its own part changed, so a scan result with the
// same list does not drop the events of a running burst (R597).
@MainActor
@Test func aWatchListChangeRestartsOnlyThatStream() async throws {
    let rig = Rig()
    await rig.startWatching()
    let code = try #require(rig.codeStream)
    let app = try #require(rig.appStream)
    // The code stream gets the exclusions as the engine gives them, the app
    // stream none, and both give one event per file (R596).
    #expect(code.starts == [.init(roots: [home], exclusions: watchList().exclude, fileLevel: true)])
    #expect(app.starts == [.init(roots: [apps], exclusions: [], fileLevel: true)])

    rig.watch.scanEnded()
    await eventually("the read after the scan") { rig.lists.reads == 2 }
    await settle()
    #expect(code.starts.count == 1)
    #expect(app.starts.count == 1)

    // A folder change adds a code folder: only the code stream starts again.
    let work = "\(root)/work"
    rig.lists.set(watchList(code: [home, work]))
    await rig.watch.reload()
    #expect(code.starts.count == 2)
    #expect(code.starts.last?.roots == [home, work])
    #expect(app.starts.count == 1)
    #expect(code.isRunning)

    // A new ~/Applications shows up after the next scan: only the app stream
    // starts again.
    rig.lists.set(watchList(code: [home, work], appFolders: [apps, "\(home)/Applications"]))
    rig.watch.scanEnded()
    await eventually("the app stream again") { app.starts.count == 2 }
    await settle()
    #expect(code.starts.count == 2)
}

// The read after a scan and the read after a folder change can overlap. A
// slow read that began first must not bring back the folders of before the
// change.
@MainActor
@Test func aSlowListReadDoesNotUndoANewerOne() async throws {
    let rig = Rig()
    await rig.startWatching()
    let code = try #require(rig.codeStream)

    let gate = Gate()
    rig.lists.holdNext(gate)
    rig.watch.scanEnded()
    await eventually("the slow read") { rig.lists.reads == 2 }
    let work = "\(root)/work"
    rig.lists.set(watchList(code: [home, work]))
    await rig.watch.reload()
    #expect(code.starts.last?.roots == [home, work])

    gate.open()
    await settle()
    #expect(code.starts.count == 2)
    #expect(code.starts.last?.roots == [home, work])
}

// The feed check comes every 30 minutes, and not while a scan runs, because
// the scan syncs the feed itself (R595).
@MainActor
@Test func theFeedTickAsksEveryThirtyMinutesAndSkipsWhileAScanRuns() async throws {
    let rig = Rig()
    await rig.startWatching()

    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes - .seconds(1))
    await settle()
    #expect(rig.feed.calls == 0)
    rig.clock.advance(by: .seconds(1))
    await eventually("the first check") { rig.feed.calls == 1 }

    rig.scheduler.isScanning = true
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await settle()
    #expect(rig.feed.calls == 1, "the feed was checked while a scan ran")

    rig.scheduler.isScanning = false
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the check after the scan") { rig.feed.calls == 2 }
}

// A newer feed has nothing to wait for, so it asks for a scan with no quiet
// time (R590, R595).
@MainActor
@Test func aNewerFeedRequestsAScanAtOnce() async throws {
    let rig = Rig(feed: .newer)
    await rig.startWatching()
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the feed request") { rig.scheduler.requests == [.feed] }
    #expect(rig.scheduler.events.isEmpty)
}

// Review Focus 3: a feed with nothing new and a feed that cannot be read
// start no scan; the next scan's sync shows the second (R595).
@MainActor
@Test(arguments: [FeedCheckResult.failed("no network"), .notNewer])
func aFailedFeedCheckStartsNoScan(answer: FeedCheckResult) async throws {
    let rig = Rig(feed: answer)
    await rig.startWatching()
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the check") { rig.feed.calls == 1 }
    await settle()
    #expect(rig.scheduler.requests.isEmpty)
    #expect(rig.scheduler.events.isEmpty)
}

enum DockerAtLaunch: String, CaseIterable, Sendable {
    case onAtLaunch, offAtLaunch
}

// Review Focus 4: Docker that comes back gives one scan, and the `ready` of
// the first run gives none, because the launch scan covers it (R597).
@MainActor
@Test(arguments: DockerAtLaunch.allCases)
func dockerReadyAfterADownCountsOnceButNotAtLaunch(start: DockerAtLaunch) async throws {
    let rig = Rig()
    await rig.startWatching()
    switch start {
    case .onAtLaunch:
        rig.docker.send(0, ready)
        await settle()
        #expect(rig.scheduler.events.isEmpty, "the ready of the first run counted")
        rig.docker.send(0, pull)
        await eventually("the pull") { rig.scheduler.events == [.docker] }
        // Docker quits: the stream ends with 0, and the next feed tick
        // starts it again.
        rig.docker.end(0, code: 0)
        await eventually("the end of the run") { !rig.watch.dockerRunning }
        await rig.clock.waitForSleepers(1)
        rig.clock.advance(by: thirtyMinutes)
        await eventually("the run after the tick") { rig.docker.runCount == 2 }
        rig.docker.send(1, ready)
        await eventually("the ready of Docker back") { rig.scheduler.events == [.docker, .docker] }
    case .offAtLaunch:
        rig.docker.end(0, code: 9)
        await eventually("the end of the run") { !rig.watch.dockerRunning }
        rig.watch.scanEnded()
        await eventually("the run after the scan") { rig.docker.runCount == 2 }
        rig.docker.send(1, ready)
        await eventually("the ready of Docker on") { rig.scheduler.events == [.docker] }
    }
    await settle()
    #expect(rig.scheduler.events.count == (start == .onAtLaunch ? 2 : 1))
    #expect(rig.scheduler.requests.isEmpty)
}

// A run that printed `ready` saw Docker on, whatever its code: only exit 9
// before `ready` says that Docker was off. A scan result does not start
// such a stream again, else a stream that ends at once would give a Docker
// scan after each scan; the next feed tick does (R597).
@MainActor
@Test(arguments: [Int32(0), 9, 137])
func aStreamThatEndsIsNotRestartedByAScanResult(code: Int32) async throws {
    let rig = Rig()
    await rig.startWatching()
    rig.docker.send(0, ready)
    rig.docker.end(0, code: code)
    await eventually("the end of the run") { !rig.watch.dockerRunning }

    rig.watch.scanEnded()
    await eventually("the read after the scan") { rig.lists.reads == 2 }
    await settle()
    #expect(rig.docker.runCount == 1, "a scan result started the stream again")

    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the run after the tick") { rig.docker.runCount == 2 }
}

// "Launch Docker" checks the images when Docker answers, and a check does
// not call scanEnded. dockerStarted starts the stream at once with its
// `ready` not counted, because the check covers it; the next event counts.
// With no such call, the stream would wait for the feed tick, and its
// `ready` would give one more full scan (R763). Before the watch starts,
// with the switch off, or with a run that runs, it starts nothing.
enum DockerStartedCase: String, CaseIterable, Sendable {
    case dockerWasOff, notStarted, switchOff, runRuns
}

@MainActor
@Test(arguments: DockerStartedCase.allCases)
func dockerStartedStartsTheStreamWithItsReadyCovered(start: DockerStartedCase) async throws {
    let rig = Rig()
    if start == .notStarted {
        rig.watch.dockerStarted()
        await settle()
        #expect(rig.docker.runCount == 0, "dockerStarted ran Docker before the watch started")
        return
    }
    await rig.startWatching()
    if start != .runRuns {
        rig.docker.end(0, code: 9)
        await eventually("the end of the run") { !rig.watch.dockerRunning }
    }
    if start == .switchOff {
        rig.watch.setEnabled(false)
    }

    rig.watch.dockerStarted()
    await settle()
    guard start == .dockerWasOff else {
        #expect(rig.docker.runCount == 1, "dockerStarted started a second run")
        return
    }
    #expect(rig.docker.runCount == 2)
    rig.docker.send(1, ready)
    await settle()
    #expect(rig.scheduler.events.isEmpty, "the ready that the check covers counted")
    rig.docker.send(1, pull)
    await eventually("the pull") { rig.scheduler.events == [.docker] }
}

@MainActor
@Test func scanEndedStartsNothingWhileTheSwitchIsOff() async throws {
    let rig = Rig()
    await rig.startWatching()
    // Docker was off, so a scan result would start its stream again.
    rig.docker.end(0, code: 9)
    await eventually("the end of the run") { !rig.watch.dockerRunning }
    let starts = rig.sources.all.map(\.starts.count)

    rig.watch.setEnabled(false)
    rig.watch.scanEnded()
    await settle()
    #expect(rig.docker.runCount == 1)
    #expect(rig.lists.reads == 1)
    #expect(rig.sources.all.map(\.starts.count) == starts)
    #expect(rig.sources.all.allSatisfy { !$0.isRunning })
}

// With the switch off at launch, nothing of the watch runs: no stream, no
// Docker run, no list read and no feed check, whatever the app calls; the
// switch on starts them (R598).
@MainActor
@Test func theSwitchOffAtLaunchStartsNothing() async throws {
    let rig = Rig(enabled: false)
    rig.watch.start()
    rig.watch.scanEnded()
    rig.watch.woke()
    await rig.watch.reload()
    await settle()
    // A feed loop started by mistake would wait on the clock now, before
    // the advance below could skip it.
    #expect(rig.clock.sleeperCount == 0)
    rig.clock.advance(by: thirtyMinutes * 2)
    await settle()
    #expect(rig.sources.all.isEmpty)
    #expect(rig.docker.runCount == 0)
    #expect(rig.lists.reads == 0)
    #expect(rig.feed.calls == 0)

    rig.watch.setEnabled(true)
    await eventually("both streams") { rig.codeStream?.isRunning == true && rig.appStream?.isRunning == true }
    await eventually("the first Docker run") { rig.docker.runCount == 1 }
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the feed check") { rig.feed.calls == 1 }
}

// The switch off stops every source of events at once; the scans of the
// scheduler stay (R598).
@MainActor
@Test func switchingOffStopsEveryStreamAndTheFeedTick() async throws {
    let rig = Rig(feed: .newer)
    await rig.startWatching()
    let code = try #require(rig.codeStream)
    let app = try #require(rig.appStream)
    await rig.clock.waitForSleepers(1)

    rig.watch.setEnabled(false)
    #expect(!code.isRunning)
    #expect(!app.isRunning)
    await eventually("the Docker run cancelled") { rig.docker.cancelled(0) }
    rig.clock.advance(by: thirtyMinutes)
    await settle()
    #expect(rig.feed.calls == 0)
    // A batch that FSEvents began to hand on before the stop gives no scan.
    code.emit([FileEvent(path: "\(home)/proj/package-lock.json", flags: [.modified])])
    await settle()
    #expect(rig.scheduler.events.isEmpty)
    #expect(rig.scheduler.requests.isEmpty)

    rig.watch.setEnabled(true)
    await eventually("both streams again") { code.isRunning && app.isRunning }
    await eventually("a new Docker run") { rig.docker.runCount == 2 }
    #expect(rig.lists.reads == 2)
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: thirtyMinutes)
    await eventually("the feed check again") { rig.feed.calls == 1 }
    await eventually("the feed request") { rig.scheduler.requests == [.feed] }
    // The run that the switch stopped has ended, so the `ready` of the run
    // after it counts: a Docker change made while the switch was off gives
    // one scan.
    rig.docker.send(1, ready)
    await eventually("the ready after the switch") { rig.scheduler.events == [.docker] }
}

// After a wake the network needs a moment, so the feed check waits the
// quiet time, and then goes on every 30 minutes from that check (R595).
// The wake also starts a Docker stream that ended (R597).
@MainActor
@Test func wakeChecksTheFeedAfterTheQuietTime() async throws {
    let rig = Rig()
    await rig.startWatching()
    rig.docker.end(0, code: 0)
    await eventually("the end of the run") { !rig.watch.dockerRunning }
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: .seconds(600))
    await settle()

    rig.watch.woke()
    await eventually("the run after the wake") { rig.docker.runCount == 2 }
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: .seconds(59))
    await settle()
    #expect(rig.feed.calls == 0)
    rig.clock.advance(by: .seconds(1))
    await eventually("the check after the wake") { rig.feed.calls == 1 }

    // The tick of before the wake, at 30 minutes, does not come; the next
    // check is 30 minutes after the one at the wake.
    await rig.clock.waitForSleepers(1)
    rig.clock.advance(by: .seconds(1800 - 660))
    await settle()
    #expect(rig.feed.calls == 1)
    rig.clock.advance(by: .seconds(660))
    await eventually("the check 30 minutes after the wake") { rig.feed.calls == 2 }
}

// Final review, Important 2: a scan that fails before its sync records no
// seq, so the host's feed stays newer and each feed tick would start one
// more failed scan. While the last scan failed, a newer feed asks for no
// scan: the owed retry of R593 brings the next one, and after the retry
// fails too, the daily wait does. A scan with no failure lets the feed ask
// again (R595, narrowed by the final review).
@MainActor
@Test func aNewerFeedStartsNoScanWhileScansFail() async throws {
    let clock = TestClock()
    let runner = ScriptedRunner(
        [.failed("broken before the sync"), .failed("still broken")], fallback: .output(try smallOutput()))
    let scheduler = Scheduler(runner: runner, clock: clock)
    var scans: [Set<ScanReason>] = []
    scheduler.onResult = { _, _, reasons in scans.append(reasons) }
    let feed = FakeFeed(.newer)
    let sources = Sources()
    let watch = EventWatch(
        scheduler: scheduler, lists: FakeLists(watchList()), feed: feed, docker: FakeDocker(),
        makeSource: { sources.make() }, enabled: true, sleep: { try await clock.sleep(for: $0) })

    // The feed ticks at 30, 60, 90 and 120 minutes; the launch scan at 10
    // minutes fails, so its retry comes at 40.
    watch.start()
    await clock.waitForSleepers(1)
    clock.advance(by: .seconds(600))
    scheduler.start()
    await eventually("the failed launch scan") { scans.count == 1 }

    await clock.waitForSleepers(2)
    clock.advance(by: .seconds(1200))
    await eventually("the check while the retry is owed") { feed.calls == 1 }
    await settle()
    #expect(runner.calls == 1, "a newer feed started a scan while the retry was owed")

    clock.advance(by: .seconds(600))
    await eventually("the retry, which fails too") { scans.count == 2 }

    for check in 2...3 {
        await clock.waitForSleepers(2)
        clock.advance(by: check == 2 ? .seconds(1200) : thirtyMinutes)
        await eventually("check \(check)") { feed.calls == check }
        await settle()
        #expect(runner.calls == 2, "a newer feed started a scan after the retry failed (check \(check))")
    }

    // A scan with no failure ends the row, and the next newer feed asks.
    scheduler.scanNow()
    await eventually("the scan that works") { scans.count == 3 }
    await clock.waitForSleepers(2)
    clock.advance(by: thirtyMinutes)
    await eventually("the feed scan") { scans.count == 4 }
    #expect(scans == [[.launch], [.daily], [.scanNow], [.feed]])
}

// Final review, Minor 4: the switch goes off and on with no await between
// them, so the run that the switch stopped ends after the new run started.
// Its end must not clear the handle of the new run: a run with no handle is
// a `docker-events` child that the switch can no longer stop (R598).
@MainActor
@Test func theEndOfAStoppedDockerRunKeepsTheHandleOfTheNewRun() async throws {
    let rig = Rig()
    await rig.startWatching()

    rig.watch.setEnabled(false)
    rig.watch.setEnabled(true)
    await eventually("the new run") { rig.docker.runCount == 2 }
    await eventually("the old run cancelled") { rig.docker.cancelled(0) }
    await settle()
    #expect(rig.watch.dockerRunning, "the end of the old run cleared the handle of the new one")

    rig.watch.setEnabled(false)
    await eventually("the new run stopped by the switch") { rig.docker.cancelled(1) }
}
