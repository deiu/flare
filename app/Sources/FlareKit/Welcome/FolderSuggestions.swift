import Foundation

/// FolderSuggestion is one folder of the home folder that may hold code.
/// `repoCount` stops at `FolderSuggestions.countLimit`.
public struct FolderSuggestion: Equatable, Sendable {
    public let path: String
    public let repoCount: Int
}

/// FolderSuggestions finds the code folders of the home folder by name for the
/// welcome's "Your code" page (spec 6.2). It reads folder names and the
/// presence of `.git` only, never a file.
public enum FolderSuggestions {
    public static let names: Set<String> = [
        "Developer", "dev", "Dev", "code", "Code", "src", "projects", "Projects",
        "repos", "git", "GitHub", "workspace",
    ]
    public static let countLimit = 99
    public static let entryLimit = 500

    /// The three folders where a read makes macOS show its privacy dialog.
    private static let protectedNames = ["Documents", "Desktop", "Downloads"]

    /// find lists the home folder once. A name is kept as the file system
    /// lists it, so a case-insensitive volume gives one row for `Dev`, where a
    /// `fileExists` check of each name would give two.
    public static func find(home: URL) -> [FolderSuggestion] {
        var found: [FolderSuggestion] = []
        for entry in realFolders(in: home) where names.contains(entry.lastPathComponent) {
            // The path is built from `home` and the listed name, because the
            // listing may spell the folder with its resolved prefix (`/private/var`).
            let folder = home.appending(path: entry.lastPathComponent)
            found.append(FolderSuggestion(path: folder.path, repoCount: countRepos(in: folder)))
        }
        return found.sorted {
            if $0.repoCount != $1.repoCount { return $0.repoCount > $1.repoCount }
            return $0.path < $1.path
        }
    }

    /// isProtected is true for Documents, Desktop and Downloads of the home
    /// folder and for every path below them.
    public static func isProtected(_ path: String, home: URL) -> Bool {
        protectedNames.contains { name in
            let root = home.appending(path: name).path
            return path == root || path.hasPrefix(root + "/")
        }
    }

    /// realFolders lists the visible subfolders of a folder, leaving out links,
    /// so a link cannot lead the count out of the folder.
    private static func realFolders(in folder: URL) -> [URL] {
        let keys: [URLResourceKey] = [.isDirectoryKey, .isSymbolicLinkKey]
        guard
            let entries = try? FileManager.default.contentsOfDirectory(
                at: folder, includingPropertiesForKeys: keys, options: [.skipsHiddenFiles])
        else { return [] }
        return entries.filter { url in
            guard let values = try? url.resourceValues(forKeys: Set(keys)) else { return false }
            return values.isDirectory == true && values.isSymbolicLink != true
        }
    }

    private static func hasGit(_ folder: URL) -> Bool {
        FileManager.default.fileExists(atPath: folder.appending(path: ".git").path)
    }

    /// countRepos counts the repos at depth 1 and 2. It does not go into a
    /// repo, and it stops at the limits so that a huge folder cannot hold the
    /// page back.
    private static func countRepos(in folder: URL) -> Int {
        var listed = 0
        var repos = 0
        for first in realFolders(in: folder) {
            listed += 1
            if listed > entryLimit { return repos }
            if hasGit(first) {
                repos += 1
                if repos >= countLimit { return countLimit }
                continue
            }
            for second in realFolders(in: first) {
                listed += 1
                if listed > entryLimit { return repos }
                if hasGit(second) {
                    repos += 1
                    if repos >= countLimit { return countLimit }
                }
            }
        }
        return repos
    }
}
