import AppKit
import CoreServices
import Foundation

// The small decisions of the pane and its flaw list (stage 1 polish
// plan, Task 3; redesign, R696 and R698): which open button a thing gets,
// the count chips, how a fixed version reads, the words of a package of the
// fix plan and which links may open. They are plain
// functions, so a table test checks each branch and the views only call
// them. The engine has made every rule that decides urgency; these only
// choose words and buttons. The file name keeps the old detail view, which
// made these decisions first.

/// OpenTarget is what the open button of the action bar (R736) opens. Opening an app, the App Store or System Settings is not a
/// fix command, so the app may do it (owner, stage 1 polish, point 3).
enum OpenTarget: Equatable {
    /// The app bundle at `url`, with the words of its button.
    case app(label: String, url: URL)
    /// The App Store, for an app that came from it (R737): its update is
    /// done there, not in the app. `path` is the app bundle, whose store ID
    /// the press reads (open).
    case appStore(label: String, path: String)
    /// The Software Update pane of System Settings, for macOS and Safari.
    case softwareUpdate

    var label: String {
        switch self {
        case .app(let label, _): label
        case .appStore(let label, _): label
        case .softwareUpdate: "Open Software Update"
        }
    }

    /// open opens the target. For a running app, openApplication brings the
    /// running copy forward and starts no second one. Some apps have no
    /// window in the running copy that openApplication brings forward (a
    /// running Docker.app is only its backend), so for those the press
    /// opens the app's own fixed link instead (appOpenLink, R752). A link
    /// that macOS cannot open (no app registers its scheme any more) falls
    /// back to openApplication, so the press still does what it did before
    /// R752, as Opener.perform falls back for its links. The
    /// bundle ID and whether the app runs are read at the press, because
    /// the app can start or quit after the scan; both reads stay on the
    /// Mac. For the App Store the store ID is read at the press and not at
    /// the scan, because the engine does not give it and Spotlight can
    /// learn it after the scan.
    @MainActor
    func open() {
        switch self {
        case .app(_, let url):
            let bundleID = Bundle(url: url)?.bundleIdentifier
            let running = bundleID.map { !NSRunningApplication.runningApplications(withBundleIdentifier: $0).isEmpty } ?? false
            if let link = appOpenLink(bundleID: bundleID, running: running), NSWorkspace.shared.open(link) {
                return
            }
            NSWorkspace.shared.openApplication(at: url, configuration: NSWorkspace.OpenConfiguration())
        case .appStore(_, let path):
            NSWorkspace.shared.open(appStoreURL(adamID: appStoreID(atPath: path)))
        case .softwareUpdate:
            NSWorkspace.shared.open(softwareUpdateURL)
        }
    }
}

/// appOpenLinks holds the fixed link that opens the window of a running app
/// whose running copy has no window, by bundle ID (R752). A running
/// Docker.app (`com.docker.docker`) is a backend with no window: its window
/// belongs to the nested Docker Desktop app, which alone registers the
/// scheme `docker-desktop`, so openApplication and a Finder open of the
/// bundle show nothing, while this link shows the Docker Desktop window.
/// The links are fixed text in the code and never come from the feed or
/// from `mapping/apps.yaml`, because data never becomes something that the
/// Mac runs or opens.
private let appOpenLinks: [String: URL] = [
    "com.docker.docker": URL(string: "docker-desktop://dashboard/open")!
]

/// appOpenLink gives the link that the open button of an app opens in place
/// of openApplication, or nil (R752). It gives one only for an app of the
/// table that runs: an app that does not run must start through
/// openApplication, because for Docker the link would start only the
/// nested window app and not the backend, and Docker would not work. A
/// bundle with no ID, or another app, keeps openApplication.
func appOpenLink(bundleID: String?, running: Bool) -> URL? {
    guard running, let bundleID else {
        return nil
    }
    return appOpenLinks[bundleID]
}

/// softwareUpdateURL opens System Settings at Software Update.
private let softwareUpdateURL = URL(string: "x-apple.systempreferences:com.apple.Software-Update-Settings.extension")!

/// appStoreUpdatesURL opens the Updates page of the App Store. It is the
/// fallback of appStoreURL: the page lists every update that waits, so the
/// app's own is there too.
private let appStoreUpdatesURL = URL(string: "macappstore://showUpdatesPage")!

/// appStoreID reads the App Store ID of the app bundle at `path` from
/// Spotlight, or nil. The key is written as text, because the SDK headers
/// do not declare it; Spotlight gives it as a number for an App Store app.
/// The read stays on the Mac: it asks the local Spotlight index only.
private func appStoreID(atPath path: String) -> Any? {
    guard let item = MDItemCreate(kCFAllocatorDefault, path as CFString) else {
        return nil
    }
    return MDItemCopyAttribute(item, "kMDItemAppStoreAdamID" as CFString)
}

/// appStoreURL gives the App Store page of the app with the store ID
/// `adamID`, where its Update button is, or the Updates page when the ID is
/// not usable (R737). Spotlight may be off, may not have indexed the app
/// yet, or may give nothing, so the Updates page is the fallback that still
/// leads to the update. The ID goes into a URL, so it is used only as plain
/// ASCII digits, 1 to 20 of them with no leading zero (a positive whole
/// number); a number with a fraction or a sign, and text with any other
/// character, fall back. The check is on the text, so a long ID cannot
/// overflow an integer type.
func appStoreURL(adamID: Any?) -> URL {
    let text: String
    switch adamID {
    case let string as String: text = string
    case let number as NSNumber: text = number.stringValue
    default: return appStoreUpdatesURL
    }
    let digits = text.unicodeScalars
    guard (1...20).contains(digits.count), digits.first != "0",
        digits.allSatisfy({ ("0"..."9").contains($0) }),
        let url = URL(string: "macappstore://apps.apple.com/app/id\(text)")
    else {
        return appStoreUpdatesURL
    }
    return url
}

/// openTarget gives the open button of a thing, or nil when it has none. An
/// app gets one only when its bundle is still at `location`, because a
/// button that opens nothing would look broken; `exists` is the file check,
/// so a test never reads the disk. An app whose effort is relaunch is
/// running with the update waiting, so its button says "Switch to": the
/// same call brings the running copy forward, where the app's own relaunch
/// button is, and "Open" would promise more than it does. An app that came
/// from the Mac App Store (effort app_store, which the engine gives from the
/// app's store receipt) is updated in the App Store, so its button opens
/// the App Store there (R737). Other kinds get no button in this round
/// (ruling of the stage 1 polish plan).
func openTarget(for thing: Thing, exists: (String) -> Bool) -> OpenTarget? {
    switch thing.kind {
    case "macos", "safari":
        return .softwareUpdate
    case "app":
        guard thing.location.hasPrefix("/"), thing.location.hasSuffix(".app"), exists(thing.location) else {
            return nil
        }
        if thing.effort.code == "app_store" {
            return .appStore(label: "Open \(thing.name) in the App Store", path: thing.location)
        }
        let verb = waitsForRelaunch(thing) ? "Switch to" : "Open"
        return .app(label: "\(verb) \(thing.name)", url: URL(fileURLWithPath: thing.location, isDirectory: true))
    default:
        return nil
    }
}

/// waitsForRelaunch says whether an app runs with its update waiting for a
/// relaunch. The words of the open button of the action bar (cardEndButton)
/// and the label of its target (openTarget) both ask it, so they never
/// disagree (R736).
func waitsForRelaunch(_ thing: Thing) -> Bool {
    thing.effort.code == "relaunch"
}

/// releaseNotesLink gives the release notes link of an app, or nil. Only an
/// app has one; the engine writes it for apps only (R515).
func releaseNotesLink(for thing: Thing) -> URL? {
    thing.kind == "app" ? thing.releaseNotesURL : nil
}

/// CountChip is one chip of the counts of "What this fixes" (R696). Only
/// the chip of the flaws used in real attacks is urgent, and so warm red
/// (R690).
struct CountChip: Equatable {
    let words: String
    let urgent: Bool
}

/// countChips gives the chips of the counts: the number of flaws, then the
/// flaws used in real attacks, likely to be used soon, critical and high,
/// each only when it is above 0 (R696). The levels under high are not
/// urgent, so a list without `lower` leaves them to the flaw rows. The flaw
/// list of the pane asks for `lower`, as the old full flaw page did: its
/// heading already has the number of flaws, so its chips leave the total
/// out and add one chip for the medium, low and not rated flaws, so its
/// chips still account for every flaw (mockup 3.4).
/// A thing from an older engine has no counts; it still has the number of
/// critical flaws, so the chips say that much and nothing it does not know,
/// and no "lower" chip.
func countChips(_ thing: Thing, lower: Bool) -> [CountChip] {
    // A thing kept from before the counts existed decodes with every count
    // at zero (the engine writes the counts with no omitempty), so all-zero
    // counts on flaws that exist mean "no counts", not "no flaws".
    let known = thing.counts.flatMap { $0.isEmpty && thing.flaws > 0 ? nil : $0 }
    let c = known ?? FlawCounts(critical: thing.critical)
    var chips: [CountChip] = []
    if !lower {
        chips.append(CountChip(words: flawCountWords(thing.flaws), urgent: false))
    }
    let urgent: [(Int, String, Bool)] = [
        (c.exploited, "used in real attacks", true),
        (c.likely, "likely soon", false),
        (c.critical, "critical", false),
        (c.high, "high", false),
    ]
    chips += urgent.filter { $0.0 > 0 }.map { CountChip(words: "\($0.0) \($0.1)", urgent: $0.2) }
    let rest = c.medium + c.low + c.unknown
    if lower, known != nil, rest > 0 {
        chips.append(CountChip(words: "\(rest) lower", urgent: false))
    }
    return chips
}

/// flawCountWords gives a number of flaws in words: "1 flaw", "N flaws".
/// The chips and the heading of the flaws use it, so the plural is made once.
func flawCountWords(_ count: Int) -> String {
    count == 1 ? "1 flaw" : "\(count) flaws"
}

/// flawsHeading gives the heading of the flaws of the pane of the two-part
/// panel, or nil when the thing has no flaw, so the section never says
/// "Fixes 0 flaws". Over the snapshot of a fixed result, the heading says
/// what the update did, "Fixed N flaws" (`fixed`; `paneParts` decides).
func flawsHeading(_ count: Int, fixed: Bool = false) -> String? {
    guard count > 0 else { return nil }
    return "\(fixed ? "Fixed" : "Fixes") \(flawCountWords(count))"
}

/// flawFixedWords gives the last words of the second line of a flaw row
/// (R696), or nil when they would say nothing new. A flaw fixed in the
/// version that the title of the thing names gives nil, because the header
/// already says it; the version must be a whole word of the title, so "2.0"
/// is not the version of "to 2.0.1". An engine flaw of a host browser gives
/// nil too: its fix is a Chrome or Firefox version, which the person never
/// sees on the app, the note above the rows names the newest one, and the
/// same long version on every row was noise (controller ruling on R696).
/// The tooltip of the row keeps it (flawFixWords). A flaw with no fix says so,
/// because the title names a fix of the other flaws.
func flawFixedWords(_ flaw: Flaw, thing: Thing) -> String? {
    if !flaw.fixedIn.isEmpty && !flaw.malicious {
        return nil
    }
    if !flaw.malicious, !flaw.fixed.isEmpty, titleVersions(thing.action.title).contains(flaw.fixed) {
        return nil
    }
    return flawFixWords(flaw)
}

/// flawFixWords gives the fix of a flaw in words, whatever the title says:
/// the tooltip of a row has them whole, also where the row leaves them out.
/// A malicious package has no fixed version and the fix is to remove it, so
/// "no fix yet" would contradict the action of the thing. An engine flaw of
/// a host browser names the browser whose version it is.
func flawFixWords(_ flaw: Flaw) -> String {
    if flaw.malicious {
        return "remove this package"
    }
    if flaw.fixed.isEmpty {
        return "no fix yet"
    }
    if !flaw.fixedIn.isEmpty {
        return "fixed in \(flaw.fixedIn) \(flaw.fixed)"
    }
    return "fixed in \(flaw.fixed)"
}

/// titleVersions gives the words of a title that can be a version, with
/// the punctuation around them and a leading "v" taken off, so that "to
/// v20.11.1." gives "20.11.1".
private func titleVersions(_ title: String) -> Set<String> {
    let edges = CharacterSet(charactersIn: ",;:()[]\"'").union(.whitespaces)
    return Set(
        title.split(whereSeparator: \.isWhitespace).map { word in
            var token = word.trimmingCharacters(in: edges)
            // A sentence can end on the version; a version never ends on a dot.
            while token.hasSuffix(".") { token.removeLast() }
            if token.hasPrefix("v"), token.dropFirst().first?.isNumber == true { token.removeFirst() }
            return token
        })
}

/// planVersionWords says where the version of a package of the fix plan
/// goes: "4.17.20 → 4.17.21". A package with no fix version gets no arrow,
/// because an arrow to nothing reads as a broken row. It shows only its
/// version and makes no claim about a fix, not the "no fix yet" of mockup
/// 4.1: the engine leaves `to` empty both when no fix exists and when the fix
/// is unknown (the Go version, an advisory to check, a last_affected bound),
/// so "no fix yet" could be false (R450). The step title says what to do. A
/// malicious package shows only its version, because its tag already says
/// to remove it.
func planVersionWords(from: String, to: String, malicious: Bool) -> String {
    if malicious || to.isEmpty {
        return from
    }
    return "\(from) \u{2192} \(to)"
}

/// manifestWords gives the words of the small link to the manifest of a
/// direct package of the fix plan (R698): "line 9" when the engine found the
/// line, as the package line already names the package. A line of 0 means
/// that the engine did not find the package in the file, so the link names
/// the file instead, which keeps the file one click away (repo fix plan
/// design, section 4.0). An indirect package has no manifest and gets nil.
func manifestWords(_ manifest: String, line: Int) -> String? {
    guard !manifest.isEmpty else {
        return nil
    }
    let name = (manifest as NSString).lastPathComponent
    return line > 0 ? "line \(line)" : name
}

/// webLink gives the URL of a link that the app may open, or nil. Only an
/// http or https link opens, in the default browser, because a link of
/// another scheme in a record could open a program on the Mac. The engine
/// already keeps only such links; the app checks again, because it is the
/// program that opens them.
func webLink(_ text: String) -> URL? {
    guard let url = URL(string: text), let scheme = url.scheme?.lowercased(),
        scheme == "http" || scheme == "https", let host = url.host(), !host.isEmpty
    else {
        return nil
    }
    return url
}

/// levelWords gives the level in words; a level that a later engine adds reads
/// as not rated, as the counts line calls the unknown level.
func levelWords(_ level: String) -> String {
    switch level {
    case "critical": "Critical"
    case "high": "High"
    case "medium": "Medium"
    case "low": "Low"
    default: "Not rated"
    }
}
