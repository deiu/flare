import CoreServices
import Foundation
import Testing

@testable import FlareKit

// The FSEvents source (R596). The flag map and the exclusion list are pure
// and run as tables; one test runs a real stream on a temporary folder,
// never on a folder of the person, and waits for its event with no sleep.

@Suite("FSEvents source")
struct FSEventsSourceTests {
    @Test func theStreamFlagsMapToTheEventFlags() {
        let rows: [(why: String, stream: Int, want: FileEventFlags)] = [
            ("a new file", kFSEventStreamEventFlagItemCreated | kFSEventStreamEventFlagItemIsFile, [.created]),
            ("a removed folder", kFSEventStreamEventFlagItemRemoved | kFSEventStreamEventFlagItemIsDir,
             [.removed, .isDir]),
            ("a rename", kFSEventStreamEventFlagItemRenamed, [.renamed]),
            ("a changed file", kFSEventStreamEventFlagItemModified, [.modified]),
            ("an xattr change", kFSEventStreamEventFlagItemXattrMod, [.metadata]),
            ("an inode change", kFSEventStreamEventFlagItemInodeMetaMod, [.metadata]),
            ("an owner change", kFSEventStreamEventFlagItemChangeOwner, [.metadata]),
            ("a Finder info change", kFSEventStreamEventFlagItemFinderInfoMod, [.metadata]),
            ("merged events", kFSEventStreamEventFlagMustScanSubDirs, [.mustRescan]),
            ("events dropped by the app", kFSEventStreamEventFlagUserDropped, [.mustRescan]),
            ("events dropped by the kernel", kFSEventStreamEventFlagKernelDropped, [.mustRescan]),
            ("the root moved", kFSEventStreamEventFlagRootChanged, [.rootChanged]),
            ("a change and an xattr together", kFSEventStreamEventFlagItemModified | kFSEventStreamEventFlagItemXattrMod,
             [.modified, .metadata]),
        ]
        for row in rows {
            #expect(FileEventFlags(streamFlags: FSEventStreamEventFlags(row.stream)) == row.want, "row: \(row.why)")
        }
    }

    @Test func theStreamDropsAnExclusionThatHoldsAWatchedFolderAndKeepsEight() {
        let home = "/Users/x"
        let rows: [(why: String, exclusions: [String], roots: [String], want: [String])] = [
            ("the list of a chosen home", [home + "/data", home + "/Library", home + "/.Trash"], [home],
             [home + "/data", home + "/Library", home + "/.Trash"]),
            ("an exclusion that holds a chosen folder inside ~/Library",
             [home + "/data", home + "/Library", home + "/.Trash"],
             [home, home + "/Library/Mobile Documents/proj"],
             [home + "/data", home + "/.Trash"]),
            ("an exclusion equal to a chosen folder", [home + "/Library", home + "/Library/CloudStorage/Box"],
             [home, home + "/Library/CloudStorage/Box"], []),
            ("an exclusion whose name starts like a chosen folder", [home + "/Library"],
             [home, home + "/Library2/proj"], [home + "/Library"]),
            ("more than eight", (1...10).map { home + "/e\($0)" }, [home], (1...8).map { home + "/e\($0)" }),
        ]
        for row in rows {
            #expect(streamExclusions(row.exclusions, roots: row.roots) == row.want, "row: \(row.why)")
        }
    }

    @Test func theSourceGivesFalseForNoFolders() {
        let source = FSEventsSource()
        #expect(source.start(roots: [], exclusions: [], fileLevel: true, onEvents: { _ in }) == false)
        source.stop()
    }

    @Test(.timeLimit(.minutes(1)))
    func theRealSourceSeesANewLockFile() async throws {
        let scratch = try scratchFolder()
        defer { try? FileManager.default.removeItem(at: scratch) }
        // FSEvents reports resolved paths (/private/var/...), so the root is
        // resolved first, as the engine resolves the watch list.
        let resolved = try #require(realpath(scratch.path, nil))
        let root = String(cString: resolved)
        free(resolved)

        let (events, continuation) = AsyncStream.makeStream(of: FileEvent.self)
        let source = FSEventsSource()
        defer {
            source.stop()
            // A second stop must be safe: the event watch stops a stream
            // when the switch goes off and again when the list changes.
            source.stop()
        }
        let started = source.start(roots: [root], exclusions: [], fileLevel: true) { batch in
            for event in batch { continuation.yield(event) }
        }
        try #require(started)

        let project = URL(filePath: root).appending(path: "proj", directoryHint: .isDirectory)
        try FileManager.default.createDirectory(at: project, withIntermediateDirectories: true)
        try Data("{}".utf8).write(to: project.appending(path: "package-lock.json"))

        let list = WatchList(
            appFolders: [], codeFolders: [root], exclude: [], skipNames: ["node_modules"],
            codeNames: ["package-lock.json"], dataFolder: "/nonexistent/flare-data")
        // macOS can emit a separate metadata-only event (flags 32) for the new
        // file alongside its create/modify event; EventWatch drops metadata
        // events through classify and acts on the change event, so the test
        // waits for an event that classifies as .code.
        var seen: FileEvent?
        for await event in events where event.path.hasSuffix("/proj/package-lock.json") {
            if classify(event, in: list) == .code {
                seen = event
                break
            }
        }
        #expect(seen != nil)
    }
}
