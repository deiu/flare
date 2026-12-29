import Foundation

// The words of the scan in the panel: the age of the last scan, the
// first-scan block, the all clear block and the quiet row while Flare
// checks no code. They are plain functions, so a table test checks them
// without drawing anything.

/// checkedAgo gives the age of the last scan in words for the status line
/// (O4). The words are written here and not by RelativeDateTimeFormatter,
/// because that formatter's words change with the language of the Mac, and
/// the render tests must give the same picture on every Mac. A time in the future (a
/// clock that moved back) reads as "just now".
func checkedAgo(_ date: Date, now: Date) -> String {
    let seconds = now.timeIntervalSince(date)
    let minutes = Int(seconds / 60)
    let hours = minutes / 60
    let days = hours / 24
    switch true {
    case minutes < 1: return "just now"
    case hours < 1: return "\(minutes) min ago"
    case hours == 1: return "1 hour ago"
    case days < 1: return "\(hours) hours ago"
    case days == 1: return "yesterday"
    default: return "\(days) days ago"
    }
}

/// firstScanMessage gives the main text before the first result: the title
/// and an optional second line. It says "first" only when the engine said
/// that no scan has finished on this Mac (`screen.noSavedScan`, ruling
/// R170); otherwise Flare does not know, and the text leaves the word out.
/// After a scan that failed or met the lock, "checking" is no longer true,
/// so the text says that the scan could not finish (ruling R135). It names
/// no retry time, because a failed scan and a locked scan retry at
/// different times; the status zone holds the error, and the status view
/// its exact text. The line names the arrow and not "Scan now", because the
/// header of the list has "Scan now" as an arrow with no words (R713).
func firstScanMessage(_ screen: Screen) -> (title: String, line: String?) {
    if screen.footerError != nil {
        let title = screen.noSavedScan ? "Flare could not finish its first scan." : "Flare could not finish its scan."
        return (title, "Click the arrow at the top, or Flare tries again later.")
    }
    return (screen.noSavedScan ? "Flare is checking your Mac for the first time." : "Flare is checking your Mac.", nil)
}

/// firstScanTileTurns says whether the ring of the first-scan block turns:
/// only while a scan runs and has not failed, because after a failed scan the
/// block says that Flare could not finish and no work runs (`footerError` is
/// also set while a retry runs, so the tile stays still then). With Reduce
/// motion the tile keeps the still magnifying glass (R784).
func firstScanTileTurns(_ screen: Screen, reduceMotion: Bool) -> Bool {
    screen.scanning && screen.footerError == nil && !reduceMotion
}

/// firstScanRuns says whether the first scan runs and has not failed: the
/// screen has no result yet, and the first-scan block turns its ring
/// (`firstScanTileTurns` with no Reduce motion). The dim rows of the list
/// (`panelList`) and the quiet verdict of the status view (`healthReading`)
/// both ask it, so the two never disagree about whether Flare is at work.
func firstScanRuns(_ screen: Screen) -> Bool {
    screen.state == .firstScan && firstScanTileTurns(screen, reduceMotion: false)
}

/// allClearWords gives the title and the line of the all clear block. Board
/// D's words ("Nothing urgent today. Done, or moved to tomorrow.") are for a
/// day whose This week and Later lists still have things; here every list is
/// empty, so the words say that (plan task 6). When advisories remain, Flare
/// does not claim the Mac is up to date: it says "Nothing to fix right now"
/// with the advisory count so the person can view them. When the person
/// ignored things, Flare also does not say "up to date": the title is
/// "Nothing to fix", with no second line, and the link to the ignored things,
/// so "Show again" can always be reached (spec 3.2, ruling R549). With no
/// code folder, Flare checks no code, so the words speak of the Mac only;
/// the quiet row "Flare checks no code yet." says that Flare checks no code,
/// so the block does not say it too (welcome design, section 8, R746).
func allClearWords(ignoredCount: Int, advisoryCount: Int = 0, noCodeFolders: Bool) -> (title: String, line: String?) {
    if advisoryCount > 0 {
        return ("Nothing to fix right now", AdvisoryCopy.allClearLine(count: advisoryCount))
    }
    if ignoredCount > 0 { return ("Nothing to fix", nil) }
    if noCodeFolders { return ("Nothing to do on your Mac", "Your Mac is up to date as far as Flare can see.") }
    return ("Nothing to do", "Your Mac and code are up to date as far as Flare can see.")
}

/// allClearShowsArt says whether the all clear block shows the illustration
/// (a shield with a check mark over a laptop) in place of the flare.
/// It shows only when the person ignores nothing and no advisories remain:
/// with ignored updates or unverified advisories, a check mark on a shield
/// would claim more than Flare knows (DESIGN principle 3).
func allClearShowsArt(ignoredCount: Int, advisoryCount: Int = 0) -> Bool {
    ignoredCount == 0 && advisoryCount == 0
}

/// showsNoCodeRow says whether the list column ends with the quiet row (B12).
/// It shows only in the states that list results (all clear and the tabs),
/// and only after a read of the settings that worked found no
/// folder: before a read, and after a failed one, the list is unknown, so
/// the row must not say that Flare checks no code.
public func showsNoCodeRow(state: Screen.State, hasRead: Bool, folders: [String]) -> Bool {
    switch state {
    case .allClear, .things: hasRead && folders.isEmpty
    case .firstScan, .needsUpdate: false
    }
}

/// NeedsUpdateWords are the words of the block of an engine that needs an
/// update (Part B row 2), the words of the old popover.
enum NeedsUpdateWords {
    static let title = "Flare needs an update"
    static let line = "This app cannot read the results of its engine."
}

/// FixedLatelyRow is one row of "Fixed lately" in the all clear list: the
/// name and the kind of a thing that a scan found done, and its second line,
/// or nil for none.
struct FixedLatelyRow: Equatable, Identifiable {
    let id: String
    let name: String
    let kind: String
    let words: String?
}

/// The heading of the rows of `fixedLately`, the prototype's words (M11).
let fixedLatelyTitle = "Fixed lately"

/// fixedLately gives the rows of "Fixed lately" (M11): the things of
/// `ScanOutput.done`, newest first, one row for each thing (its newest done
/// row, as `goneResult` takes it), with only the data that exists. The
/// second line is "Fixed <checkedAgo>" of the time the scan found it done,
/// and none for a row that no scan recorded (`notRecorded`, a dry scan of an
/// agent): its time moves with each such scan and is not the time of the fix
/// (R723), as the gone result leaves out its time.
func fixedLately(_ done: [DoneThing], now: Date) -> [FixedLatelyRow] {
    var newest: [String: DoneThing] = [:]
    for row in done where row.doneAt > newest[row.id]?.doneAt ?? .distantPast {
        newest[row.id] = row
    }
    // The ID breaks a tie of two times, so the order never depends on the
    // order of the dictionary.
    let rows = newest.values.sorted { ($0.doneAt, $0.id) > ($1.doneAt, $1.id) }
    return rows.map { row in
        FixedLatelyRow(
            id: row.id, name: row.name, kind: row.kind,
            words: row.notRecorded ? nil : "Fixed \(checkedAgo(row.doneAt, now: now))")
    }
}

/// CheckedAreaRow is one line of "Checked" in the all clear list: an area
/// that the last scan checked, its name, and the words under the name.
struct CheckedAreaRow: Equatable, Identifiable {
    let area: ScanArea
    let name: String
    let words: String
    var id: ScanArea { area }
}

/// The heading of the rows of `checkedAreas`.
let checkedAreasTitle = "Checked"

/// checkedAreas gives the lines of "Checked" in the all clear list, so that
/// a list with no fixed thing and no ignored thing still says what Flare
/// looked at. A line shows only for an area that Flare is sure it checked
/// (DESIGN principle 3), in the order Mac, code, Docker. Every whole-Mac
/// scan writes a time for each area in `area_scans`, also for an area that
/// failed or read nothing, so the time alone is no proof of a check:
///
/// - "Your Mac", unless the mac area failed, or one of its scanners failed
///   as a whole (an error line "mac: apps: " and the like; a line about one
///   input does not hide it).
/// - "Code", only when the settings now hold at least one folder
///   (`codeFolders`, nil before a read that worked), the code area did not
///   fail, and the scan read code: an entry with the reason
///   `no_code_folders` says that the last scan had no folder, also while the
///   scan of a folder that the person just added still runs. The line gives
///   no folder count, because the output does not say how many folders the
///   scan read.
/// - "Docker", only when Docker answered: the area did not fail, no entry
///   says that Docker did not run, the engine did not find Docker missing
///   (`dockerNotInstalled`, which comes with no entry), and no error line
///   of the area exists.
///   Docker gives a plain error line, and no failed area, when it cannot be
///   reached for another reason (`scanDocker` in the engine), so an error
///   line of the area is the only sign of that case. A line of one bad
///   image or Dockerfile also hides the row: the list then says less, and
///   never claims more than the scan did.
///
/// A "Check again" of one area moves the time of that area, but the merged
/// output keeps the error lines of the last whole scan; the errors of the
/// check are in `check.errors`, so they count for the area of the check.
/// The age of each line is the time of its own area (R671). The heading
/// says "Checked", so a line gives only the age.
func checkedAreas(_ output: ScanOutput, codeFolders: Int?, now: Date) -> [CheckedAreaRow] {
    let failed = Set(output.failedAreas)
    func errors(_ area: ScanArea) -> [String] {
        let check = output.check?.area == area ? output.check?.errors ?? [] : []
        let prefix = area.rawValue + ": "
        return (output.errors + check).filter { $0.hasPrefix(prefix) }.map { String($0.dropFirst(prefix.count)) }
    }
    func row(_ area: ScanArea, _ name: String) -> CheckedAreaRow {
        CheckedAreaRow(area: area, name: name, words: checkedAgo(output.areaScans[area.rawValue] ?? output.generated, now: now))
    }
    let reasons = Set(output.notChecked.map(\.reason))
    var rows: [CheckedAreaRow] = []
    let macScanners = ["apps: ", "homebrew: ", "runtimes: ", "extensions: ", "macOS and Safari: "]
    let macScannerFailed = errors(.mac).contains { line in macScanners.contains { line.hasPrefix($0) } }
    if !failed.contains(ScanArea.mac.rawValue), !macScannerFailed {
        rows.append(row(.mac, "Your Mac"))
    }
    if let codeFolders, codeFolders > 0, !failed.contains(ScanArea.code.rawValue),
        !reasons.contains(noCodeFoldersReason)
    {
        rows.append(row(.code, "Code"))
    }
    if !failed.contains(ScanArea.docker.rawValue), !reasons.contains(Presenter.dockerNotRunning),
        !output.dockerNotInstalled, errors(.docker).isEmpty
    {
        rows.append(row(.docker, "Docker"))
    }
    return rows
}

/// The reason of the engine's entry for a scan with no code folder
/// (`inventory.ReasonNoCodeFolders`).
let noCodeFoldersReason = "no_code_folders"
