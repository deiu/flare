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
    /// `fileExists` check of each name would give two. It reads the disk, so
    /// the app calls it off the main thread.
    public static func find(home: URL) -> [FolderSuggestion] {
        var found: [FolderSuggestion] = []
        for entry in realFolders(in: home, budget: Budget(.max)) where names.contains(entry.lastPathComponent) {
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

    /// Budget is the number of entries that the listings of one count may
    /// still read. A class, so the listings of both depths take from one.
    private final class Budget {
        var left: Int
        init(_ left: Int) { self.left = left }
    }

    /// realFolders lists the visible subfolders of a folder, leaving out links,
    /// so a link cannot lead the count out of the folder. The listing is lazy
    /// and takes one entry of `budget` for each entry it reads, files too, so
    /// a folder of many files stops at the limit and is not read in full.
    private static func realFolders(in folder: URL, budget: Budget) -> [URL] {
        let keys: [URLResourceKey] = [.isDirectoryKey, .isSymbolicLinkKey]
        guard
            let entries = FileManager.default.enumerator(
                at: folder, includingPropertiesForKeys: keys,
                options: [.skipsHiddenFiles, .skipsSubdirectoryDescendants])
        else { return [] }
        var folders: [URL] = []
        while budget.left > 0, let entry = entries.nextObject() as? URL {
            budget.left -= 1
            guard let values = try? entry.resourceValues(forKeys: Set(keys)) else { continue }
            if values.isDirectory == true && values.isSymbolicLink != true {
                folders.append(entry)
            }
        }
        return folders
    }

    private static func hasGit(_ folder: URL) -> Bool {
        FileManager.default.fileExists(atPath: folder.appending(path: ".git").path)
    }

    /// countRepos counts the repos at depth 1 and 2. It does not go into a
    /// repo, and it stops at the limits so that a huge folder cannot hold the
    /// page back: `countLimit` repos, or `entryLimit` entries read at both
    /// depths together. A test passes a smaller `entryLimit`.
    static func countRepos(in folder: URL, entryLimit: Int = entryLimit) -> Int {
        let budget = Budget(entryLimit)
        var repos = 0
        for first in realFolders(in: folder, budget: budget) {
            if hasGit(first) {
                repos += 1
                if repos >= countLimit { return countLimit }
                continue
            }
            for second in realFolders(in: first, budget: budget) where hasGit(second) {
                repos += 1
                if repos >= countLimit { return countLimit }
            }
        }
        return repos
    }
}
