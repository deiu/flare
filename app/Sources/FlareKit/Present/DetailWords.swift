import AppKit
import Foundation

// The small decisions of the detail view and its flaw list (stage 1 polish
// plan, Task 3): which open button a thing gets, the words of its counts
// line, how a fixed version reads and which links may open. They are plain
// functions, so a table test checks each branch and the views only call
// them. The engine has made every rule that decides urgency; these only
// choose words and buttons.

/// OpenTarget is what the open button of the detail view and of the card
/// (R736) opens. Opening an app or System Settings is not a fix command, so
/// the app may do it (owner, stage 1 polish, point 3).
enum OpenTarget: Equatable {
    /// The app bundle at `url`, with the words of its button.
    case app(label: String, url: URL)
    /// The Software Update pane of System Settings, for macOS and Safari.
    case softwareUpdate

    var label: String {
        switch self {
        case .app(let label, _): label
        case .softwareUpdate: "Open Software Update"
        }
    }

    /// open opens the target. For a running app, openApplication brings the
    /// running copy forward and starts no second one.
    @MainActor
    func open() {
        switch self {
        case .app(_, let url):
            NSWorkspace.shared.openApplication(at: url, configuration: NSWorkspace.OpenConfiguration())
        case .softwareUpdate:
            NSWorkspace.shared.open(softwareUpdateURL)
        }
    }
}

/// softwareUpdateURL opens System Settings at Software Update.
private let softwareUpdateURL = URL(string: "x-apple.systempreferences:com.apple.Software-Update-Settings.extension")!

/// openTarget gives the open button of a thing, or nil when it has none. An
/// app gets one only when its bundle is still at `location`, because a
/// button that opens nothing would look broken; `exists` is the file check,
/// so a test never reads the disk. An app whose effort is relaunch is
/// running with the update waiting, so its button says "Switch to": the
/// same call brings the running copy forward, where the app's own relaunch
/// button is, and "Open" would promise more than it does. Other kinds get no
/// button in this round (ruling of the stage 1 polish plan).
func openTarget(for thing: Thing, exists: (String) -> Bool) -> OpenTarget? {
    switch thing.kind {
    case "macos", "safari":
        return .softwareUpdate
    case "app":
        guard thing.location.hasPrefix("/"), thing.location.hasSuffix(".app"), exists(thing.location) else {
            return nil
        }
        let verb = waitsForRelaunch(thing) ? "Switch to" : "Open"
        return .app(label: "\(verb) \(thing.name)", url: URL(fileURLWithPath: thing.location, isDirectory: true))
    default:
        return nil
    }
}

/// waitsForRelaunch says whether an app runs with its update waiting for a
/// relaunch. The open button of the detail view and the one of the card
/// (R736) both ask it, so their verbs never disagree.
func waitsForRelaunch(_ thing: Thing) -> Bool {
    thing.effort.code == "relaunch"
}

/// releaseNotesLink gives the release notes link of an app, or nil. Only an
/// app has one; the engine writes it for apps only (R515).
func releaseNotesLink(for thing: Thing) -> URL? {
    thing.kind == "app" ? thing.releaseNotesURL : nil
}

/// CountsPart is one part of the counts line. Only the part of the flaws
/// used in real attacks is urgent, and so warm red (README, "The urgent
/// color").
struct CountsPart: Equatable {
    let words: String
    let urgent: Bool
}

/// countsLine gives the counts line of the detail view: the number of flaws,
/// then each count that is not zero, the most urgent first. A thing from an
/// older engine has no counts; it still has the number of critical flaws,
/// so the line says that much and nothing it does not know. Flaws with no
/// level are named too, so the parts of the levels add up to the total.
func countsLine(_ thing: Thing) -> (total: String, parts: [CountsPart]) {
    // A thing kept from before the counts existed decodes with every count
    // at zero (the engine writes the counts with no omitempty), so all-zero
    // counts on flaws that exist mean "no counts", not "no flaws".
    let fallback = FlawCounts(critical: thing.critical)
    let c = thing.counts.flatMap { $0.isEmpty && thing.flaws > 0 ? nil : $0 } ?? fallback
    let total = thing.flaws == 1 ? "1 flaw" : "\(thing.flaws) flaws"
    let parts: [(Int, String, Bool)] = [
        (c.exploited, "used in real attacks", true),
        (c.likely, "likely to be used soon", false),
        (c.critical, "critical", false),
        (c.high, "high", false),
        (c.medium, "medium", false),
        (c.low, "low", false),
        (c.unknown, "not rated", false),
    ]
    return (total, parts.filter { $0.0 > 0 }.map { CountsPart(words: "\($0.0) \($0.1)", urgent: $0.2) })
}

/// fixedWords gives the words of the fixed version of a flaw. The version
/// of an engine flaw of a host browser is a Chrome or Firefox version, which
/// the person never sees on the app, so the engine's `fixed_in` names the
/// browser; any other version is the thing's own. A malicious package has
/// no fixed version and the fix is to remove it, so "No fix yet" would
/// contradict the action of the thing.
func fixedWords(_ fixed: String, fixedIn: String, malicious: Bool = false) -> String {
    if malicious {
        return "Remove this package"
    }
    if fixed.isEmpty {
        return "No fix yet"
    }
    if !fixedIn.isEmpty {
        return "Fixed in \(fixedIn) \(fixed)"
    }
    return "Fixed in \(fixed)"
}

/// planVersionWords says where the version of a package of the fix plan
/// goes: "4.17.20 → 4.17.21". A package with no fix gets no arrow, because an
/// arrow to nothing reads as a broken row. A malicious package shows only its
/// version, because its tag already says to remove it.
func planVersionWords(from: String, to: String, malicious: Bool) -> String {
    if malicious {
        return from
    }
    if to.isEmpty {
        return "\(from), no fix yet"
    }
    return "\(from) \u{2192} \(to)"
}

/// manifestWords names the manifest of a direct package of the fix plan,
/// with its line when the engine found it: "package.json, line 9". A line of
/// 0 means that the engine did not find the package in the file, so no line
/// shows (repo fix plan design, section 4.0). An indirect package has no
/// manifest and gets nil.
func manifestWords(_ manifest: String, line: Int) -> String? {
    guard !manifest.isEmpty else {
        return nil
    }
    let name = (manifest as NSString).lastPathComponent
    return line > 0 ? "\(name), line \(line)" : name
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
