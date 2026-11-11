import Darwin
import Foundation

// Which file event starts a scan, and for what reason (event scans design,
// section 3; R587, R588). The rules read the lists of the engine
// (`WatchList`), so that a file that the walker skips never starts a scan,
// and the engine's own data folder never does (spec 2, anti-goals: a scan's
// writes must not start the next scan). They are pure, so they run on the
// stream's queue with a copy of the list (R596).

/// nameCounts says whether a file name is one that a scan reads or lists:
/// a lock file, a manifest next to one, a Dockerfile or a Compose file. The
/// globs use only `*` and literal characters, so Darwin's `fnmatch` with no
/// flags gives the answer of Go's `path.Match` in the engine (R587).
func nameCounts(_ name: String, in list: WatchList) -> Bool {
    list.codeNames.contains { fnmatch($0, name, 0) == 0 }
}

/// classify gives the reason of a scan that the event asks for, or nil when
/// it must not start one (R588).
func classify(_ event: FileEvent, in list: WatchList) -> ScanReason? {
    let path = withoutDataVolume(event.path)
    let change = event.flags.subtracting(.isDir)
    // macOS writes extended attributes on an app bundle when it is used, so
    // an event that says only that metadata changed is no change of an app
    // or a repo. An event that also has another flag still counts.
    if change == .metadata { return nil }
    // The data folder is checked before any folder and whatever the
    // exclusions hold, because the engine writes there on every scan (the go
    // child of the Go call check, the database), and the list excludes it
    // only when it lies inside a code folder.
    if !list.dataFolder.isEmpty && isInside(path, list.dataFolder) { return nil }

    // The deepest watched folder that holds the path decides, as the walker
    // reads each chosen folder as a root: a project in iCloud Drive that the
    // person chose is read although ~/Library is skipped under a chosen
    // home, and ~/Applications under a chosen home is an app folder. On a
    // tie the app folder wins, because `max` keeps the first of equal
    // elements and the app folders come first.
    let watched =
        list.appFolders.map { (folder: $0, isApp: true) } + list.codeFolders.map { (folder: $0, isApp: false) }
    let holding = watched.filter { isInside(path, $0.folder) }
    guard let (folder, isApp) = holding.max(by: { $0.folder.count < $1.folder.count }) else {
        return lostAbove(path, flags: event.flags, in: list)
    }
    if isApp { return .apps }
    return classifyCode(path, below: folder, flags: event.flags, in: list) ? .code : nil
}

/// classifyCode applies the code rules of R588 to a path inside the code
/// folder `folder`, reading only the parts below that folder, so that a
/// chosen folder such as `~/work/build/app` is read as the walker reads it.
private func classifyCode(_ path: String, below folder: String, flags: FileEventFlags, in list: WatchList) -> Bool {
    let parts = partsBelow(path, folder)
    if let last = parts.last {
        let skip = Set(list.skipNames)
        // A new clone shows as a `.git` folder (or the file of a linked
        // worktree) at <code>/repo/.git or <code>/group/repo/.git; deeper
        // ones are not the projects that the person put in the folder.
        if last == ".git" && (parts.count == 2 || parts.count == 3)
            && !parts.dropLast().contains(where: skip.contains)
            && !flags.isDisjoint(with: [.created, .renamed])
            && !isExcluded(path, below: folder, in: list)
        {
            return true
        }
        // Anything in or of a folder that the walker skips never counts:
        // the files inside `.git`, a `node_modules` that an install makes,
        // a `dist` or `build` that a clean removes.
        if parts.contains(where: skip.contains) { return false }
    }
    if isExcluded(path, below: folder, in: list) { return false }
    // Lost or merged events, and a chosen folder that moved: Flare cannot
    // know what changed below, so a scan looks. They come after the skip and
    // exclusion rules, so a burst inside ~/Library or node_modules that
    // FSEvents merges into one event starts no scan.
    if !flags.isDisjoint(with: [.mustRescan, .rootChanged]) { return true }
    guard let last = parts.last else { return false }
    if nameCounts(last, in: list) { return true }
    // A project that moved: a folder at depth 1 or 2 that is renamed (moved
    // or put in the Trash) gives one event for the folder alone. A removed
    // folder does not count by itself: depth 2 is also a folder inside a
    // project, such as the `coverage`, `.nyc_output` or `.nuxt` that a test
    // or build run removes, and a removed project still counts through its
    // lock files, which file events report by name (R588 as narrowed by the
    // final review). A new folder needs no scan until a lock file or a
    // `.git` shows up in it.
    return flags.contains(.isDir) && parts.count <= 2 && flags.contains(.renamed)
}

/// isExcluded says whether the path lies under an exclusion that is inside
/// the code folder that holds it. An exclusion at or above that folder does
/// not apply, because the person chose the folder on purpose and the walker
/// reads it as a root.
private func isExcluded(_ path: String, below folder: String, in list: WatchList) -> Bool {
    list.exclude.contains { $0 != folder && isInside($0, folder) && isInside(path, $0) }
}

/// lostAbove handles an event outside every watched folder. Only lost or
/// merged events count there: FSEvents can merge the events of two folders
/// into one event on a folder above both (the example of FSEvents.h is two
/// folders of a home merged into the home), so a path that holds a watched
/// folder asks for a scan. It gives `code` when it holds a code folder, else
/// `apps`. Ruling: the path that FSEvents gives for dropped events is not
/// documented, so this rule takes any folder above a watched one; the cost
/// is one scan more, with the words "a repo changed" also for a merge from
/// the app stream that happens to hold a code folder.
private func lostAbove(_ path: String, flags: FileEventFlags, in list: WatchList) -> ScanReason? {
    if flags.isDisjoint(with: [.mustRescan, .rootChanged]) { return nil }
    if list.codeFolders.contains(where: { isInside($0, path) }) { return .code }
    if list.appFolders.contains(where: { isInside($0, path) }) { return .apps }
    return nil
}

/// dataVolume is the prefix of the firmlinked form of a path on the data
/// volume. FSEvents can give a path in that form, and the list holds the
/// short form, so the rules read the path without it (R588).
private let dataVolume = "/System/Volumes/Data"

private func withoutDataVolume(_ path: String) -> String {
    path.hasPrefix(dataVolume + "/") ? String(path.dropFirst(dataVolume.count)) : path
}

/// isInside says whether `path` is `folder` or lies below it. It compares by
/// whole parts, so `/a/home2` is not inside `/a/home`.
func isInside(_ path: String, _ folder: String) -> Bool {
    if folder == "/" { return path.hasPrefix("/") }
    let folder = folder.hasSuffix("/") ? String(folder.dropLast()) : folder
    return path == folder || path.hasPrefix(folder + "/")
}

/// partsBelow gives the names of the path below `folder`, which holds it:
/// none for the folder itself.
private func partsBelow(_ path: String, _ folder: String) -> [String] {
    let folder = folder.hasSuffix("/") ? String(folder.dropLast()) : folder
    return path.dropFirst(folder.count).split(separator: "/").map(String.init)
}
