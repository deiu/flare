import AppKit
import CoreServices
import Foundation

// The reads that the guess of a place makes on the Mac: the installed and
// running apps, the last used date of an app, and small files. They sit
// behind a protocol, so the guess is plain logic and its tests give a fake
// Mac instead of reading this one.

/// PlaceEnvironment is what PlaceChooser reads of the Mac.
public protocol PlaceEnvironment: Sendable {
    /// installedApp gives the URL of the app with this bundle ID, or nil
    /// when the Mac does not have it.
    func installedApp(bundleID: String) -> URL?
    /// isRunning says whether the app with this bundle ID runs now.
    func isRunning(bundleID: String) -> Bool
    /// lastUsed gives the date when the person last opened the app, or nil
    /// when the Mac keeps none.
    func lastUsed(_ app: URL) -> Date?
    /// fileExists says whether a file or folder is at `path`.
    func fileExists(_ path: String) -> Bool
    /// readSmallFile gives the bytes of a regular file of at most 1 MB, or
    /// nil for a bigger, missing or unreadable file.
    func readSmallFile(_ path: String) -> Data?
    /// home is the person's home folder, with no slash at the end.
    var home: String { get }
}

/// smallFileLimit is the most that readSmallFile reads. An MCP config is a
/// few KB; the limit keeps a strange file from filling the app's memory.
let smallFileLimit = 1 << 20

/// MacPlaceEnvironment reads the real Mac.
public struct MacPlaceEnvironment: PlaceEnvironment {
    public init() {}

    public var home: String {
        NSHomeDirectory()
    }

    public func installedApp(bundleID: String) -> URL? {
        NSWorkspace.shared.urlForApplication(withBundleIdentifier: bundleID)
    }

    public func isRunning(bundleID: String) -> Bool {
        !NSRunningApplication.runningApplications(withBundleIdentifier: bundleID).isEmpty
    }

    /// lastUsed reads the date that Spotlight keeps for each app
    /// (kMDItemLastUsedDate), the same one that Finder shows as "Last
    /// opened". It is a local metadata read; no program is run.
    public func lastUsed(_ app: URL) -> Date? {
        guard let item = MDItemCreateWithURL(nil, app as CFURL) else {
            return nil
        }
        return MDItemCopyAttribute(item, kMDItemLastUsedDate) as? Date
    }

    public func fileExists(_ path: String) -> Bool {
        FileManager.default.fileExists(atPath: path)
    }

    /// readSmallFile reads only a regular file, so a pipe or a device at a
    /// config path cannot block the app. It follows a link, because people
    /// often keep their dotfiles as links into a repo.
    public func readSmallFile(_ path: String) -> Data? {
        let url = URL(fileURLWithPath: path, isDirectory: false)
        guard let values = try? url.resourceValues(forKeys: [.isRegularFileKey, .fileSizeKey]),
            values.isRegularFile == true, let size = values.fileSize, size <= smallFileLimit,
            let handle = try? FileHandle(forReadingFrom: url)
        else {
            return nil
        }
        defer { try? handle.close() }
        // The file can grow between the size check and the read, so the
        // read has its own limit.
        guard let data = try? handle.read(upToCount: smallFileLimit + 1), data.count <= smallFileLimit else {
            return nil
        }
        return data
    }
}
