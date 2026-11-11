import Foundation
import Testing

@testable import FlareKit

// The watch rules decide which file event starts a scan (R587, R588). The
// cases of the engine fixtures run here against the same lists that the Go
// tests check against the engine, so the two programs agree on every name
// and path; the cases that the fixture list cannot hold (the home folder
// with ~/Applications, a chosen folder inside ~/Library) run on lists that
// the tests build.

/// WatchCases is `Fixtures/watch-cases.json`: the names and paths whose
/// answer the engine and the app share. The token format of `paths[].path`
/// is the one of the Task 2 report: an absolute path, or `<token>:<rest>`
/// with `app0`, `app1`, `code0` or `code1`, the index of a folder of
/// `watchlist.json`.
private struct WatchCases: Decodable {
    struct NameCase: Decodable {
        let name: String
        let counts: Bool
    }
    struct PathCase: Decodable {
        let why: String
        let path: String
        let flags: [String]
        let want: String
    }
    let names: [NameCase]
    let paths: [PathCase]
}

private func fixture(_ name: String) throws -> Data {
    let url = try #require(
        Bundle.module.url(forResource: name, withExtension: "json", subdirectory: "Fixtures"))
    return try Data(contentsOf: url)
}

private func fixtureList() throws -> WatchList {
    try JSONDecoder().decode(WatchList.self, from: fixture("watchlist"))
}

private func fixtureCases() throws -> WatchCases {
    try JSONDecoder().decode(WatchCases.self, from: fixture("watch-cases"))
}

/// resolvePath turns a fixture path into an absolute path. An unknown token
/// fails the test, so that a typo in the fixture is never a row that checks
/// nothing.
private func resolvePath(_ path: String, in list: WatchList) throws -> String {
    if path.hasPrefix("/") { return path }
    let parts = path.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false)
    try #require(parts.count == 2, "a fixture path with no token: \(path)")
    let token = String(parts[0])
    let rest = String(parts[1])
    let folder: String
    switch token {
    case "app0", "app1":
        let index = token == "app0" ? 0 : 1
        try #require(index < list.appFolders.count, "no app folder for \(token)")
        folder = list.appFolders[index]
    case "code0", "code1":
        let index = token == "code0" ? 0 : 1
        try #require(index < list.codeFolders.count, "no code folder for \(token)")
        folder = list.codeFolders[index]
    default:
        Issue.record("an unknown token in a fixture path: \(token)")
        throw CancellationError()
    }
    return rest.isEmpty ? folder : folder + "/" + rest
}

/// flagsOf turns the flag words of a fixture row into flags. `file` says
/// that the item is a file, which no flag holds; `xattr` is a metadata-only
/// change. An unknown word fails the test.
private func flagsOf(_ words: [String]) throws -> FileEventFlags {
    var flags: FileEventFlags = []
    for word in words {
        switch word {
        case "created": flags.insert(.created)
        case "removed": flags.insert(.removed)
        case "renamed": flags.insert(.renamed)
        case "modified": flags.insert(.modified)
        case "file": break
        case "dir": flags.insert(.isDir)
        case "xattr": flags.insert(.metadata)
        case "mustScanSubDirs": flags.insert(.mustRescan)
        case "rootChanged": flags.insert(.rootChanged)
        default:
            Issue.record("an unknown flag word in a fixture row: \(word)")
            throw CancellationError()
        }
    }
    return flags
}

private func reasonOf(_ want: String) throws -> ScanReason? {
    switch want {
    case "code": return .code
    case "apps": return .apps
    case "none": return nil
    default:
        Issue.record("an unknown answer in a fixture row: \(want)")
        throw CancellationError()
    }
}

@Suite("Watch rules")
struct WatchRulesTests {
    @Test func everyNameCaseOfTheEngineCountsTheSame() throws {
        let list = try fixtureList()
        let cases = try fixtureCases()
        try #require(!cases.names.isEmpty)
        for row in cases.names {
            #expect(nameCounts(row.name, in: list) == row.counts, "name: \(row.name)")
        }
    }

    @Test func classifyFollowsTheWatchRules() throws {
        let list = try fixtureList()
        let cases = try fixtureCases()
        try #require(!cases.paths.isEmpty)
        for row in cases.paths {
            let event = FileEvent(path: try resolvePath(row.path, in: list), flags: try flagsOf(row.flags))
            #expect(classify(event, in: list) == (try reasonOf(row.want)), "row: \(row.why)")
        }
    }

    /// The home folder is chosen, with ~/Applications as an app folder, a
    /// project in iCloud Drive and a Dropbox folder as more chosen folders,
    /// and one folder that is in both lists: the rows that the fixture list
    /// cannot hold.
    @Test func classifyFollowsTheWatchRulesUnderAChosenHome() throws {
        let home = "/tmp/flare-rules/home"
        let iCloud = home + "/Library/Mobile Documents/com~apple~CloudDocs/proj"
        let dropbox = home + "/Library/CloudStorage/Dropbox"
        let fixtureNames = try fixtureList()
        let list = WatchList(
            appFolders: [home + "/Applications", "/tmp/flare-apps/Applications", "/tmp/flare-tie"],
            codeFolders: [home, iCloud, dropbox, "/tmp/flare-tie"],
            exclude: [home + "/.flare-engine", home + "/Library", home + "/.Trash", dropbox],
            skipNames: fixtureNames.skipNames,
            codeNames: fixtureNames.codeNames,
            dataFolder: home + "/.flare-engine")
        try #require(!list.codeNames.isEmpty && !list.skipNames.isEmpty)
        let rows: [(why: String, path: String, flags: FileEventFlags, want: ScanReason?)] = [
            ("a new bundle in ~/Applications under a chosen home", home + "/Applications/Foo.app",
             [.created, .isDir], .apps),
            ("a manifest inside a bundle in ~/Applications", home + "/Applications/Foo.app/Contents/package.json",
             [.modified], .apps),
            ("only an xattr change of a bundle folder", "/tmp/flare-apps/Applications/Foo.app",
             [.metadata, .isDir], nil),
            ("a lock file whose change also touched its metadata", home + "/repo/package-lock.json",
             [.modified, .metadata], .code),
            ("a lock file in a chosen folder inside ~/Library", iCloud + "/package-lock.json",
             [.modified], .code),
            ("a project renamed in a chosen folder inside ~/Library", iCloud + "/app",
             [.renamed, .isDir], .code),
            ("a lock file elsewhere in ~/Library", home + "/Library/Caches/tool/package-lock.json",
             [.modified], nil),
            ("a lock file in a chosen cloud folder that the home folder's list excludes", dropbox + "/repo/go.mod",
             [.modified], .code),
            ("a lock file in ~/.Trash", home + "/.Trash/repo/package-lock.json", [.created], nil),
            ("dropped events in ~/Library", home + "/Library", [.mustRescan, .isDir], nil),
            ("dropped events in node_modules", home + "/repo/node_modules", [.mustRescan, .isDir], nil),
            ("dropped events merged above the chosen home", "/tmp/flare-rules", [.mustRescan, .isDir], .code),
            ("dropped events merged above an app folder only", "/tmp/flare-apps", [.mustRescan, .isDir], .apps),
            ("a folder whose name starts like the home folder", "/tmp/flare-rules/home2/package-lock.json",
             [.modified], nil),
            ("a project folder created at depth 1", home + "/newproj", [.created, .isDir], nil),
            ("a file removed at depth 1", home + "/notes.txt", [.removed], nil),
            ("a .git worktree file renamed into place", home + "/group/repo/.git", [.renamed], .code),
            ("a .git that is only changed", home + "/repo/.git", [.modified, .isDir], nil),
            ("a .git inside vendor at depth 2", home + "/repo/vendor/.git", [.created, .isDir], nil),
            ("a new .git in ~/Library", home + "/Library/Foo/.git", [.created, .isDir], nil),
            ("a project folder renamed at depth 3", home + "/a/b/c", [.renamed, .isDir], nil),
            ("a folder that is both an app folder and a code folder", "/tmp/flare-tie/x/package.json",
             [.modified], .apps),
            ("a lock file event with no change flag", home + "/repo/yarn.lock", [], .code),
        ]
        for row in rows {
            #expect(classify(FileEvent(path: row.path, flags: row.flags), in: list) == row.want, "row: \(row.why)")
        }
    }

    /// The engine data folder never counts, also when the list does not
    /// exclude it (anti-goal: a scan's own writes never start a scan).
    @Test func theEngineDataFolderNeverCountsEvenWithNoExclusion() {
        let list = WatchList(
            appFolders: [], codeFolders: ["/tmp/flare-rules/home"], exclude: [], skipNames: [],
            codeNames: ["go.mod"], dataFolder: "/tmp/flare-rules/home/data")
        #expect(classify(FileEvent(path: "/tmp/flare-rules/home/data/gocall1/go.mod", flags: [.created]), in: list) == nil)
        #expect(classify(FileEvent(path: "/tmp/flare-rules/home/data", flags: [.mustRescan, .isDir]), in: list) == nil)
        #expect(classify(FileEvent(path: "/tmp/flare-rules/home/repo/go.mod", flags: [.created]), in: list) == .code)
    }
}
