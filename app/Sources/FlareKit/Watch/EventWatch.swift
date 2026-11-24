import Foundation
import Synchronization

// The event watch (event scans design, sections 2 and 3): it turns file
// events, Docker events and a newer feed into scan requests. It decides
// only what asks for a scan; the scheduler decides when the scan runs, so a
// burst gives one scan and a scan never starts while one runs (spec 2,
// anti-goals). It runs no scan and keeps no copy of the watch rules: the
// engine gives the lists (R586) and `classify` reads them (R588).

/// EventWatch runs the two file event streams (the app and Homebrew
/// folders, and the chosen code folders), the Docker event stream and the
/// feed check every 30 minutes, while the switch "Scan when something
/// changes" is on (R595 to R598).
@MainActor
public final class EventWatch {
    /// feedInterval is the time between two feed checks (spec 2).
    nonisolated public static let feedInterval: Duration = .seconds(1800)

    private let scheduler: any ScanRequesting
    private let lists: any WatchListReading
    private let feed: any FeedChecking
    private let docker: any DockerEventStreaming
    private let makeSource: () -> any FileEventSource
    private let sleep: @Sendable (Duration) async throws -> Void

    private var enabled: Bool
    private var started = false
    /// Changes each time the switch turns on or off, so that a list read, a
    /// feed check or a Docker run that began before the change does nothing
    /// when it returns after it.
    private var era = 0
    /// The number of the last list read that began; an older read that
    /// returns after a newer one is dropped, so a slow read after a scan
    /// cannot bring back the folders of before a folder change.
    private var lastRead = 0

    /// The list that both streams classify with. The streams read it on
    /// their own queues, so it sits under a lock, and each batch takes a
    /// copy of it (R596).
    private let current = SharedList()

    private var appStream: (any FileEventSource)?
    private var codeStream: (any FileEventSource)?
    /// The part of the list that each stream runs with: nil when it does not
    /// run. Only a change of this part restarts the stream (R597); the
    /// other fields reach `classify` through `current` with no restart.
    private var appPart: [String]?
    private var codePart: CodePart?

    private var feedTask: Task<Void, Never>?

    /// The Docker run that runs, nil when none does.
    private var dockerTask: Task<Void, Never>?
    /// The number of the last Docker run that began.
    private var dockerRun = 0
    /// True when a Docker run of this app session has ended, with any code:
    /// the `ready` of the next run then counts as a Docker event (R597).
    private var dockerEndedBefore = false
    /// True when the last Docker run ended with exit 9 before it printed
    /// `ready`: Docker was off. Only then does a scan result start the
    /// stream again (R597).
    private var dockerWasOff = false

    /// True while a Docker run runs. Only the tests read it: it shows that
    /// the end of a run has been taken in.
    var dockerRunning: Bool { dockerTask != nil }

    /// CodePart is what the code stream runs with: its roots and the
    /// exclusions that FSEvents gets.
    private struct CodePart: Equatable {
        let roots: [String]
        let exclusions: [String]
    }

    /// Makes a watch that asks `scheduler` for scans. `lists` reads the
    /// watch list, `feed` checks the feed, `docker` runs the Docker stream,
    /// `makeSource` makes each file event stream (`FSEventsSource.init` in
    /// the app) and `sleep` is the wait of the feed check, so a test moves
    /// a test clock. `enabled` is the switch at launch. Nothing runs before
    /// `start`.
    public init(
        scheduler: any ScanRequesting, lists: any WatchListReading, feed: any FeedChecking,
        docker: any DockerEventStreaming, makeSource: @escaping () -> any FileEventSource, enabled: Bool,
        sleep: @escaping @Sendable (Duration) async throws -> Void
    ) {
        self.scheduler = scheduler
        self.lists = lists
        self.feed = feed
        self.docker = docker
        self.makeSource = makeSource
        self.enabled = enabled
        self.sleep = sleep
    }

    /// start reads the watch list, starts the streams and the Docker stream,
    /// and starts the feed check, when the switch is on. The app calls it
    /// after the launch scan has started, which covers what changed while
    /// the app did not run, so the first check of the feed comes 30 minutes
    /// later. A second call does nothing.
    public func start() {
        guard !started else { return }
        started = true
        if enabled { turnOn() }
    }

    /// setEnabled follows the switch "Scan when something changes". Off
    /// stops both streams, the Docker stream and the feed check at once; a
    /// quiet time that already runs in the scheduler still ends in its scan
    /// (R598). On starts them as `start` does.
    public func setEnabled(_ on: Bool) {
        guard on != enabled else { return }
        enabled = on
        guard started else { return }
        if on { turnOn() } else { turnOff() }
    }

    /// reload reads the watch list again after a change of the code
    /// folders, and returns when the streams follow it (R597).
    public func reload() async {
        guard started, enabled else { return }
        await readList()
    }

    /// scanEnded is called after each scan result. It reads the watch list
    /// again, so a new `~/Applications` or Homebrew folder is watched after
    /// the next scan, and starts the Docker stream again only when Docker
    /// was off: a stream that printed `ready` and then ended would else
    /// start a Docker scan after each scan (R597).
    public func scanEnded() {
        guard started, enabled else { return }
        if dockerWasOff { startDocker() }
        Task { await readList() }
    }

    /// woke is called when the Mac wakes. The streams and the Docker child
    /// live through the sleep (R598); the Docker stream starts if it does
    /// not run, and the feed is checked after the quiet time, when the
    /// network is up, and then every 30 minutes again (R595).
    public func woke() {
        guard started, enabled else { return }
        startDocker()
        runFeedChecks(firstWait: Scheduler.quietTime)
    }

    /// dockerStarted is called by `DockerLaunch` when the Docker that the
    /// person launched answers (R763). The launch then asks for a check of
    /// the Docker area, and a check does not call `scanEnded`, so with no
    /// call here the stream would stay off until the next feed tick, and the
    /// `ready` of that run would count as an event and give one more full
    /// scan. So, when the switch is on and no run runs, a run starts here
    /// whose `ready` does not count: the check covers it. `dockerWasOff`
    /// is left as it is: while the run runs no scan result can start
    /// another, and `dockerEnded` sets it again when the run ends.
    public func dockerStarted() {
        guard started, enabled, dockerTask == nil else { return }
        startDocker(readyCounts: false)
    }

    // MARK: The switch

    private func turnOn() {
        era += 1
        Task { await readList() }
        startDocker()
        runFeedChecks(firstWait: Self.feedInterval)
    }

    private func turnOff() {
        era += 1
        appStream?.stop()
        codeStream?.stop()
        appPart = nil
        codePart = nil
        feedTask?.cancel()
        feedTask = nil
        if let task = dockerTask {
            task.cancel()
            dockerTask = nil
            // The run that the switch stops has ended too, as R597 reads
            // it: when the switch turns on again, the `ready` of the next
            // run counts, so a Docker change made while the switch was off
            // gives one scan. That run printed `ready` or still waited for
            // Docker; either way Docker is not known to be off.
            dockerEndedBefore = true
            dockerWasOff = false
        }
    }

    // MARK: The file streams

    /// readList reads the watch list and makes the streams follow it. A
    /// read that fails keeps the streams as they are; the next scan result
    /// reads again.
    private func readList() async {
        lastRead += 1
        let read = lastRead
        let era = era
        let result = await lists.watchList()
        guard enabled, era == self.era, read == lastRead, case .success(let list) = result else { return }
        apply(list)
    }

    /// apply restarts each stream whose part of the list changed (R597).
    private func apply(_ list: WatchList) {
        current.set(list)

        // The app stream gets no exclusions: nothing inside an app or
        // Homebrew folder is the engine's own write.
        if list.appFolders != appPart {
            appPart = follow(&appStream, roots: list.appFolders, exclusions: []) ? list.appFolders : nil
        }
        // The code stream gets the exclusions as the engine gives them: the
        // source drops one that holds a chosen folder and keeps the first
        // eight, the data folder and ~/Library among them (R586, R596).
        let code = CodePart(roots: list.codeFolders, exclusions: list.exclude)
        if code != codePart {
            codePart = follow(&codeStream, roots: code.roots, exclusions: code.exclusions) ? code : nil
        }
    }

    /// follow starts `stream` on `roots`, or stops it when there is no
    /// folder to watch. It gives false when the stream did not start, so
    /// the part is not kept and the next list read tries again.
    private func follow(_ stream: inout (any FileEventSource)?, roots: [String], exclusions: [String]) -> Bool {
        guard !roots.isEmpty else {
            stream?.stop()
            return false
        }
        let source = stream ?? makeSource()
        stream = source
        let current = current
        // One event per file, so that an event with only metadata flags can
        // be told apart (R588, R596).
        return source.start(roots: roots, exclusions: exclusions, fileLevel: true) { [weak self] events in
            // The rules run here, on the stream's queue, with a copy of the
            // list; only the reasons go to the main actor (R596).
            guard let list = current.get() else { return }
            let reasons = Set(events.compactMap { classify($0, in: list) })
            guard !reasons.isEmpty else { return }
            Task { @MainActor [weak self] in self?.fileChanged(reasons) }
        }
    }

    /// fileChanged hands the reasons of a batch to the scheduler. A batch
    /// that the source began to hand on before the switch went off can come
    /// after it; it is dropped here.
    private func fileChanged(_ reasons: Set<ScanReason>) {
        guard enabled else { return }
        for reason in ScanReason.allCases where reasons.contains(reason) {
            scheduler.event(reason)
        }
    }

    // MARK: The feed check

    /// runFeedChecks checks the feed after `firstWait` and then every 30
    /// minutes, in place of any earlier loop.
    private func runFeedChecks(firstWait: Duration) {
        feedTask?.cancel()
        feedTask = Task { [weak self, sleep] in
            var wait = firstWait
            while true {
                do { try await sleep(wait) } catch { return }
                // A cancel that comes after the clock ended the sleep throws
                // nothing; the loop that replaced this one checks.
                guard !Task.isCancelled, let self else { return }
                await feedTick()
                wait = Self.feedInterval
            }
        }
    }

    /// feedTick starts the Docker stream when it does not run, and checks
    /// the feed, unless a scan runs: the scan syncs the feed itself (R595).
    private func feedTick() async {
        startDocker()
        guard !scheduler.isScanning else { return }
        let era = era
        let result = await feed.feedCheck()
        guard !Task.isCancelled, enabled, era == self.era else { return }
        // Only a newer signed seq asks for a scan. A feed that cannot be
        // read shows in the next scan's sync, so a failed check shows
        // nothing (R595). A scan that started during the check gets one
        // more scan after it: it may have synced before the new seq.
        // While the last scan failed, a newer feed asks for no scan: a scan
        // that fails before its sync records no seq, so the feed would stay
        // newer and start a failed scan at every tick. The owed retry of
        // R593 brings the next scan, and after a failed retry the daily
        // wait does (R595 as narrowed by the final review).
        guard result == .newer, !scheduler.lastScanFailed else { return }
        scheduler.request(.feed)
    }

    // MARK: The Docker stream

    /// startDocker starts a Docker run when none runs (R597). `readyCounts`
    /// false keeps the `ready` of the run from counting as an event, for a
    /// run that a check already covers (`dockerStarted`, R763); nil leaves
    /// it to R597.
    private func startDocker(readyCounts given: Bool? = nil) {
        guard enabled, dockerTask == nil else { return }
        dockerRun += 1
        let run = dockerRun
        // Whether this run's `ready` counts is fixed now: the `ready` of the
        // first run of the session (or after the launch of the watch) is
        // covered by the launch scan.
        let readyCounts = given ?? dockerEndedBefore
        let printedReady = ReadyFlag()
        let onLine: @Sendable (DockerEventLine) -> Void = { [weak self] line in
            // The flag is set here, before the run returns, because the hop
            // to the main actor below can come after the end.
            if line.type == "ready" { printedReady.set() }
            Task { @MainActor in self?.dockerLine(line, run: run, readyCounts: readyCounts) }
        }
        let docker = docker
        dockerTask = Task { [weak self] in
            let code = await docker.dockerEvents(onLine)
            self?.dockerEnded(run: run, code: code, printedReady: printedReady.isSet)
        }
    }

    /// dockerLine gives one Docker event to the scheduler. A `ready` is an
    /// event only when an earlier run had ended: Docker came back.
    private func dockerLine(_ line: DockerEventLine, run: Int, readyCounts: Bool) {
        guard enabled, run == dockerRun else { return }
        if line.type == "ready" && !readyCounts { return }
        scheduler.event(.docker)
    }

    /// dockerEnded keeps how the run ended. A run that printed `ready` saw
    /// Docker on, whatever its code; only exit 9 before `ready` says that
    /// Docker was off. A run that did not start (nil) ended otherwise, so
    /// only a feed tick or a wake starts the next one.
    private func dockerEnded(run: Int, code: Int32?, printedReady: Bool) {
        // A run that the switch stopped was handled by turnOff, and a newer
        // run may run now.
        guard run == dockerRun, dockerTask != nil else { return }
        dockerTask = nil
        dockerEndedBefore = true
        dockerWasOff = code == Self.dockerOffExitCode && !printedReady
    }

    /// The exit code of `flare-engine docker-events` when Docker does not
    /// answer before `ready` (exitDockerOff in cmd/flare-engine/main.go).
    nonisolated static let dockerOffExitCode: Int32 = 9
}

/// SharedList holds the watch list that the streams read on their queues.
private final class SharedList: Sendable {
    private let list = Mutex<WatchList?>(nil)

    func get() -> WatchList? { list.withLock { $0 } }
    func set(_ value: WatchList) { list.withLock { $0 = value } }
}

/// ReadyFlag says whether a Docker run printed `ready`. The runner calls
/// `onLine` off the main actor, and reads of the flag come after the run
/// returns, so an atomic is enough.
private final class ReadyFlag: Sendable {
    private let value = Atomic(false)

    func set() { value.store(true, ordering: .sequentiallyConsistent) }
    var isSet: Bool { value.load(ordering: .sequentiallyConsistent) }
}
