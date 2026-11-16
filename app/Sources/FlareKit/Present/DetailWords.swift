import AppKit
import Foundation

// The small decisions of the detail view and its flaw list (stage 1 polish
// plan, Task 3; redesign, R695 and R696): which open button a thing gets,
// where its path shows, the title of "How to fix", the count chips, how a
// fixed version reads and which links may open. They are plain
// functions, so a table test checks each branch and the views only call
// them. The engine has made every rule that decides urgency; these only
// choose words and buttons.

/// OpenTarget is what the open button of the detail view opens. Opening an
/// app or System Settings is not a fix command, so the app may do it (owner,
/// stage 1 polish, point 3).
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
        let verb = thing.effort.code == "relaunch" ? "Switch to" : "Open"
        return .app(label: "\(verb) \(thing.name)", url: URL(fileURLWithPath: thing.location, isDirectory: true))
    default:
        return nil
    }
}

/// releaseNotesLink gives the release notes link of an app, or nil. Only an
/// app has one; the engine writes it for apps only (R515).
func releaseNotesLink(for thing: Thing) -> URL? {
    thing.kind == "app" ? thing.releaseNotesURL : nil
}

/// detailShowsPath says whether the detail view shows the path of `thing`
/// under its title (R695). An app in the Applications folder of the Mac, or
/// of macOS itself, is the one copy that the person knows, so its path says
/// nothing new. Every other place tells copies apart: an app in another
/// folder, a runtime, a repo, an extension. The path is always in the
/// tooltip of the icon, so nothing is lost.
func detailShowsPath(_ thing: Thing) -> Bool {
    guard thing.kind == "app" else { return true }
    return !(thing.location.hasPrefix("/Applications/") || thing.location.hasPrefix("/System/Applications/"))
}

/// howToFixTitle gives the title that "How to fix" puts over the steps of
/// `action`, or nil when the header of the view already says it (R695), so
/// the view says each fact once. `headerTitle` is the title of the header
/// as rowTitle gives it. An action with no title gets none.
func howToFixTitle(_ action: Action, headerTitle: String) -> String? {
    action.title.isEmpty || action.title == headerTitle ? nil : action.title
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
/// urgent, so the detail view leaves them to the flaw rows. The full flaw
/// page asks for `lower`: its header already has the number of flaws, so
/// its chips leave the total out and add one chip for the medium, low and
/// not rated flaws, so its chips still account for every flaw (mockup 3.4).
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
        chips.append(CountChip(words: thing.flaws == 1 ? "1 flaw" : "\(thing.flaws) flaws", urgent: false))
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
/// goes: "4.17.20 → 4.17.21". A package with no fix gets no arrow, because an
/// arrow to nothing reads as a broken row, and says "no fix yet" after a dot
/// as mockup 4.1 does. A malicious package shows only its version, because
/// its tag already says to remove it.
func planVersionWords(from: String, to: String, malicious: Bool) -> String {
    if malicious {
        return from
    }
    if to.isEmpty {
        return "\(from) · no fix yet"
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
