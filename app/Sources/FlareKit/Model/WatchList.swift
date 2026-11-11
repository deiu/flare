import Foundation

// The lists that the app watches for events (event scans design, section 3,
// R586). The engine decides them, because the engine's walker decides what a
// scan reads; the app keeps no copy and gets them at run time.

/// WatchList is what `flare-engine watchlist --format json` prints: the
/// folders to watch for a changed app or repo, the paths and names that never
/// count, and the engine's own data folder.
public struct WatchList: Codable, Sendable, Equatable {
    /// The folders of the Mac apps and of Homebrew; an event under one is
    /// "an app changed".
    public let appFolders: [String]
    /// The chosen code folders, resolved; an event under one is "a repo
    /// changed" when it passes the rules of R588.
    public let codeFolders: [String]
    /// Paths inside a code folder that never count: the data folder,
    /// `~/Library`, `~/.Trash` and the cloud folders, in that order.
    public let exclude: [String]
    /// Folder names that the walker skips, such as `node_modules`.
    public let skipNames: [String]
    /// Globs of the file names that a scan reads or lists.
    public let codeNames: [String]
    /// The engine's data folder, which is never watched.
    public let dataFolder: String

    public init(
        appFolders: [String], codeFolders: [String], exclude: [String], skipNames: [String],
        codeNames: [String], dataFolder: String
    ) {
        self.appFolders = appFolders
        self.codeFolders = codeFolders
        self.exclude = exclude
        self.skipNames = skipNames
        self.codeNames = codeNames
        self.dataFolder = dataFolder
    }

    private enum CodingKeys: String, CodingKey {
        case appFolders = "app_folders"
        case codeFolders = "code_folders"
        case exclude
        case skipNames = "skip_names"
        case codeNames = "code_names"
        case dataFolder = "data_folder"
    }
}

/// DockerEventLine is one line of `flare-engine docker-events`: the first is
/// `{"type":"ready"}`, and each event after it has a type and an action. No
/// line holds a name, a tag or an ID (R589).
public struct DockerEventLine: Codable, Sendable, Equatable {
    public let type: String
    public let action: String?

    public init(type: String, action: String? = nil) {
        self.type = type
        self.action = action
    }
}

/// FeedCheckResult is how `flare-engine feed-check` ended (R584).
public enum FeedCheckResult: Sendable, Equatable {
    /// Exit 0: the feed host serves a higher signed seq, or no scan has run.
    case newer
    /// Exit 8: nothing new.
    case notNewer
    /// Any other end, with the last line of standard error or the runner's
    /// message.
    case failed(String)
}

/// FeedChecking runs the manifest check. The event watch takes this protocol
/// and not the runner, so its tests run no child process.
public protocol FeedChecking: Sendable {
    func feedCheck() async -> FeedCheckResult
}

/// WatchListReading reads the watch list from the engine.
public protocol WatchListReading: Sendable {
    func watchList() async -> Result<WatchList, CommandError>
}

/// DockerEventStreaming runs the long-lived `flare-engine docker-events`.
public protocol DockerEventStreaming: Sendable {
    /// dockerEvents runs the engine until it ends or the task is cancelled
    /// and gives each decoded line to `onLine` as it comes. It returns the
    /// exit code, or nil when the engine did not start. An end by a signal
    /// gives 128 plus the signal number (137 for a kill), never a bare
    /// signal number, so it cannot read as exit 9.
    func dockerEvents(_ onLine: @escaping @Sendable (DockerEventLine) -> Void) async -> Int32?
}
