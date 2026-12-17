import CoreServices
import Foundation
import Synchronization

// The FSEvents wrapper (R596). The app runs two streams, one on the app and
// Homebrew folders and one on the chosen code folders, and no folder is
// polled (spec 2, anti-goals). The event watch takes the protocol and not
// the class, so its tests drive a fake source and only one test runs a real
// stream, on a temporary folder.

/// FileEventSource gives the file events under a set of folders.
public protocol FileEventSource: AnyObject, Sendable {
    /// start watches `roots` and gives each batch of events to `onEvents`, on
    /// the source's own queue. Events under an exclusion may not come at
    /// all. `fileLevel` asks for one event per file, so that the metadata
    /// flags of R588 can be told apart. It gives false when the stream
    /// cannot be made. A source that runs already is stopped first.
    func start(
        roots: [String], exclusions: [String], fileLevel: Bool,
        onEvents: @escaping @Sendable ([FileEvent]) -> Void
    ) -> Bool
    /// stop ends the stream, and a second call does nothing. A batch that
    /// the source began to hand on before the call can still reach
    /// `onEvents` while it runs; none starts after it. A late batch gives at
    /// most one more scan (R598).
    func stop()
}

extension FileEventFlags {
    /// init(streamFlags:) keeps the FSEvents flags that the watch rules
    /// read and drops the rest (such as `ItemIsHardlink` or `OwnEvent`).
    init(streamFlags: FSEventStreamEventFlags) {
        func has(_ flag: Int) -> Bool { streamFlags & FSEventStreamEventFlags(flag) != 0 }
        var flags: FileEventFlags = []
        if has(kFSEventStreamEventFlagItemIsDir) { flags.insert(.isDir) }
        if has(kFSEventStreamEventFlagItemCreated) { flags.insert(.created) }
        if has(kFSEventStreamEventFlagItemRemoved) { flags.insert(.removed) }
        if has(kFSEventStreamEventFlagItemRenamed) { flags.insert(.renamed) }
        if has(kFSEventStreamEventFlagItemModified) { flags.insert(.modified) }
        if has(kFSEventStreamEventFlagItemXattrMod) || has(kFSEventStreamEventFlagItemInodeMetaMod)
            || has(kFSEventStreamEventFlagItemChangeOwner) || has(kFSEventStreamEventFlagItemFinderInfoMod)
        {
            flags.insert(.metadata)
        }
        if has(kFSEventStreamEventFlagMustScanSubDirs) || has(kFSEventStreamEventFlagUserDropped)
            || has(kFSEventStreamEventFlagKernelDropped)
        {
            flags.insert(.mustRescan)
        }
        if has(kFSEventStreamEventFlagRootChanged) { flags.insert(.rootChanged) }
        self = flags
    }
}

/// maxExclusions is the most paths that `FSEventStreamSetExclusionPaths`
/// takes.
let maxExclusions = 8

/// streamExclusions gives the exclusions that a stream on `roots` may set:
/// those that hold no root, the first eight in the order of the list (R586,
/// R596). An exclusion that holds a root would silence that chosen folder,
/// such as ~/Library over a chosen project in iCloud Drive, so it is
/// dropped; `classify` still applies every exclusion to the folders below
/// it.
func streamExclusions(_ exclusions: [String], roots: [String]) -> [String] {
    Array(exclusions.filter { exclusion in !roots.contains { isInside($0, exclusion) } }.prefix(maxExclusions))
}

/// FSEventsSource is the real source: one FSEvents stream on its own serial
/// queue.
public final class FSEventsSource: FileEventSource {
    /// Running is the stream that runs. FSEventStreamRef is a plain C
    /// pointer, so the struct says it is Sendable itself: it moves only
    /// under the lock, and the one `stop` that takes it out owns it.
    private struct Running: @unchecked Sendable {
        let stream: FSEventStreamRef
        let box: Unmanaged<StreamBox>
    }

    private let queue = DispatchQueue(label: "flare.fsevents")
    private let running = Mutex<Running?>(nil)

    public init() {}

    deinit {
        stop()
    }

    public func start(
        roots: [String], exclusions: [String], fileLevel: Bool,
        onEvents: @escaping @Sendable ([FileEvent]) -> Void
    ) -> Bool {
        stop()
        // A stream with no path watches nothing; the event watch starts a
        // stream only for a list with folders, so this is a stream that
        // cannot be made.
        if roots.isEmpty { return false }

        let box = Unmanaged.passRetained(StreamBox(onEvents: onEvents))
        var context = FSEventStreamContext(
            version: 0, info: box.toOpaque(), retain: nil, release: nil, copyDescription: nil)
        // UseCFTypes gives the paths as a CFArray of CFString, WatchRoot
        // reports a move of a chosen folder (RootChanged), NoDefer gives the
        // first event of a quiet time at once (the scheduler waits its own
        // 60 seconds), and FileEvents gives one event per file (R596).
        var flags = kFSEventStreamCreateFlagUseCFTypes | kFSEventStreamCreateFlagWatchRoot
            | kFSEventStreamCreateFlagNoDefer
        if fileLevel { flags |= kFSEventStreamCreateFlagFileEvents }
        // Capture the current event ID before the stream starts, instead of
        // using kFSEventStreamEventIdSinceNow. fseventsd resolves SinceNow
        // asynchronously, so a file written right after start returns can land
        // before it and drop its create/modify event, leaving only a later
        // metadata event.
        let sinceWhen = FSEventsGetCurrentEventId()
        guard
            let stream = FSEventStreamCreate(
                kCFAllocatorDefault, fsEventsCallback, &context, roots as CFArray,
                sinceWhen, 1.0, FSEventStreamCreateFlags(flags))
        else {
            box.release()
            return false
        }
        let excluded = streamExclusions(exclusions, roots: roots)
        let excludedOK = excluded.isEmpty || FSEventStreamSetExclusionPaths(stream, excluded as CFArray)
        FSEventStreamSetDispatchQueue(stream, queue)
        guard excludedOK, FSEventStreamStart(stream) else {
            // A stream that never started has nothing on the queue, so its
            // box can go at once.
            FSEventStreamInvalidate(stream)
            FSEventStreamRelease(stream)
            box.release()
            return false
        }
        running.withLock { $0 = Running(stream: stream, box: box) }
        return true
    }

    public func stop() {
        guard let run = running.withLock({ state -> Running? in
            defer { state = nil }
            return state
        }) else { return }
        run.box.takeUnretainedValue().stopped.store(true, ordering: .sequentiallyConsistent)
        FSEventStreamStop(run.stream)
        FSEventStreamInvalidate(run.stream)
        FSEventStreamRelease(run.stream)
        // A batch can sit on the queue still. The queue is serial, so a
        // block put on it now runs after that batch, and the box lives until
        // then. This never waits on the queue, so a stop from inside
        // `onEvents` does not deadlock.
        let box = run.box
        queue.async { box.release() }
    }
}

/// StreamBox is what the C callback gets as its `info` pointer. The stream
/// holds one retain of it, which `stop` gives back only after the queue has
/// run every batch that FSEvents put on it.
private final class StreamBox: Sendable {
    let onEvents: @Sendable ([FileEvent]) -> Void
    /// stopped keeps a batch that was already on the queue from reaching
    /// `onEvents` after `stop`.
    let stopped = Atomic(false)

    init(onEvents: @escaping @Sendable ([FileEvent]) -> Void) {
        self.onEvents = onEvents
    }
}

/// fsEventsCallback is the C callback of every stream. It turns a batch into
/// file events and hands it on, unless the stream was stopped.
private let fsEventsCallback: FSEventStreamCallback = { _, info, count, paths, flags, _ in
    guard let info else { return }
    let box = Unmanaged<StreamBox>.fromOpaque(info).takeUnretainedValue()
    if box.stopped.load(ordering: .sequentiallyConsistent) { return }
    let names = Unmanaged<CFArray>.fromOpaque(paths).takeUnretainedValue() as NSArray
    var events: [FileEvent] = []
    events.reserveCapacity(count)
    for index in 0..<min(count, names.count) {
        // A stream that starts from a concrete event ID delivers a HistoryDone
        // marker with an empty path when replay catches up; it is not a file
        // change.
        if flags[index] & FSEventStreamEventFlags(kFSEventStreamEventFlagHistoryDone) != 0 { continue }
        guard let path = names[index] as? String else { continue }
        events.append(FileEvent(path: path, flags: FileEventFlags(streamFlags: flags[index])))
    }
    if !events.isEmpty { box.onEvents(events) }
}
