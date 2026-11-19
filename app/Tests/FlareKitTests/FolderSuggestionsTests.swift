import Foundation
import Testing

@testable import FlareKit

/// makeHome builds a temporary home folder from relative paths: a path that
/// ends in `/` is a folder, any other is a file. The caller removes it.
private func makeHome(_ paths: [String]) throws -> URL {
    let home = FileManager.default.temporaryDirectory
        .appending(path: "flare-suggest-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
    for path in paths {
        let url = home.appending(path: path)
        if path.hasSuffix("/") {
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: true)
        } else {
            try FileManager.default.createDirectory(
                at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try Data().write(to: url)
        }
    }
    return home
}

@Test func onlyTheKnownNamesAreSuggestedAndTheReposAreCountedAtDepthTwo() throws {
    let home = try makeHome([
        "dev/a/.git/", "dev/org/b/.git/", "dev/org/c/.git/", "Music/x/.git/", "notes.txt",
    ])
    defer { try? FileManager.default.removeItem(at: home) }
    let found = FolderSuggestions.find(home: home)
    #expect(found == [FolderSuggestion(path: home.appending(path: "dev").path, repoCount: 3)])
}

/// temporaryFolderIgnoresCase says whether the volume of the temporary
/// folder treats `Dev` and `dEV` as one name, as the default volume of a Mac
/// does. A probe folder tells, and is removed.
private func temporaryFolderIgnoresCase() -> Bool {
    guard let probe = try? makeHome(["Dev/"]) else { return false }
    defer { try? FileManager.default.removeItem(at: probe) }
    return FileManager.default.fileExists(atPath: probe.appending(path: "dEV").path)
}

// The test needs a case-insensitive volume. On a case-sensitive one it is
// skipped, not failed: the case it checks cannot happen there.
@Test(.enabled(if: temporaryFolderIgnoresCase(), "the temporary folder is on a case-sensitive volume"))
func aFolderOnACaseInsensitiveVolumeGivesOneRowWithItsRealName() throws {
    let home = try makeHome(["Dev/a/.git/"])
    defer { try? FileManager.default.removeItem(at: home) }
    let found = FolderSuggestions.find(home: home)
    #expect(found.map { URL(filePath: $0.path).lastPathComponent } == ["Dev"])
}

@Test func aLinkWithAKnownNameIsNotSuggested() throws {
    let home = try makeHome([])
    let other = try makeHome(["r/.git/"])
    defer {
        try? FileManager.default.removeItem(at: home)
        try? FileManager.default.removeItem(at: other)
    }
    try FileManager.default.createSymbolicLink(
        at: home.appending(path: "code"), withDestinationURL: other)
    #expect(FolderSuggestions.find(home: home).isEmpty)
}

@Test func aRepoIsNotEnteredAndHiddenFoldersAreSkipped() throws {
    let home = try makeHome(["src/a/.git/", "src/a/vendor/b/.git/", "src/.cache/c/.git/"])
    defer { try? FileManager.default.removeItem(at: home) }
    #expect(FolderSuggestions.find(home: home).first?.repoCount == 1)
}

@Test func aGitFileMakesAFolderARepoToo() throws {
    let home = try makeHome(["git/wt/.git"])
    defer { try? FileManager.default.removeItem(at: home) }
    #expect(FolderSuggestions.find(home: home).first?.repoCount == 1)
}

@Test func theCountStopsAtTheLimit() throws {
    let home = try makeHome((0..<150).map { "projects/r\($0)/.git/" })
    defer { try? FileManager.default.removeItem(at: home) }
    #expect(FolderSuggestions.find(home: home).first?.repoCount == FolderSuggestions.countLimit)
}

@Test func theFoldersAreSortedByRepoCountThenByName() throws {
    let home = try makeHome(["src/a/.git/", "code/a/.git/", "repos/a/.git/", "repos/b/.git/"])
    defer { try? FileManager.default.removeItem(at: home) }
    let names = FolderSuggestions.find(home: home).map { URL(filePath: $0.path).lastPathComponent }
    #expect(names == ["repos", "code", "src"])
}

@Test func theThreeProtectedFoldersAndTheirChildrenAreProtected() {
    let home = URL(filePath: "/Users/someone")
    #expect(FolderSuggestions.isProtected("/Users/someone/Documents/work", home: home))
    #expect(FolderSuggestions.isProtected("/Users/someone/Desktop", home: home))
    #expect(!FolderSuggestions.isProtected("/Users/someone/DocumentsOld", home: home))
    #expect(!FolderSuggestions.isProtected("/Users/someone/dev", home: home))
}

// A folder with more entries than the limit is not read in full: the count
// stops at the limit and the call returns. Every entry is a repo, so the
// count does not depend on the order of the listing.
@Test func theCountStopsAtTheEntryLimit() throws {
    let home = try makeHome((0..<60).map { "projects/r\($0)/.git/" })
    defer { try? FileManager.default.removeItem(at: home) }
    #expect(FolderSuggestions.countRepos(in: home.appending(path: "projects"), entryLimit: 25) == 25)
}
