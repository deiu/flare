import Foundation

// The short words and the signs of the list of the panel (popover redesign,
// sections 5 and 6): the short effort of a row and the reason sign of a
// group. The pane keeps the engine's full words.

/// shortEffort gives the short word of an effort for a row. A code that this
/// app does not know shows the engine's words, so a newer engine still reads.
func shortEffort(_ effort: CodedLabel) -> String {
    switch effort.code {
    case "relaunch": "1 min"
    case "update": "A few min"
    case "restart": "20 min"
    case "one_command": "1 command"
    case "code_change": "Code change"
    case "rebuild": "Rebuild"
    case "no_fix": "No fix yet"
    case "app_store": "App Store"
    case "download": "Download"
    case "check_update": "Check"
    // An affected version can still need review when there is no upgrade
    // target. Reserve “Advisories” for the separate list of unverified matches.
    case "check_advisory": "Review"
    // The efforts of the Docker entries (ruling R563).
    case "pull": "Pull"
    case "remove": "Remove"
    // The efforts of the Docker pull advice (ruling R689).
    case "move_tag": "Move tag"
    case "wait_rebuild": "Wait"
    default: effort.label
    }
}

/// ReasonSign is the sign of the reason of a row: its short words, which the
/// views draw in the reason color (R545; with no glyph since the owner's
/// "keep only the text", 2026-11-12). `code` is the reason code, or
/// `not_sure`, for the color and for the grouping.
struct ReasonSign: Equatable {
    let words: String
    let code: String

    static func of(_ thing: Thing) -> ReasonSign {
        // may_be_behind always comes with not_sure, but the code decides too,
        // so a thing in doubt never shows a certain sign.
        if thing.notSure || thing.reason.code == "may_be_behind" {
            return ReasonSign(words: "Not sure", code: "not_sure")
        }
        let code = thing.reason.code
        switch code {
        // A row shows only the words of its sign (owner, 2026-11-12), so
        // the common case needs words too; before, its bolt stood alone.
        case "exploited": return ReasonSign(words: "Exploited", code: code)
        case "malicious": return ReasonSign(words: "Malicious", code: code)
        case "reachable": return ReasonSign(words: "Internet", code: code)
        case "critical": return ReasonSign(words: "Critical", code: code)
        // A critical flaw only in dev dependencies (ruling R668): the
        // owner's words. It keeps the critical sign, and its own code puts
        // it in its own group of the list.
        case "critical_dev": return ReasonSign(words: "Critical (deps)", code: code)
        case "out_of_support": return ReasonSign(words: "No support", code: code)
        case "security_fix": return ReasonSign(words: "Fix", code: code)
        // The reasons of a Docker image that nothing uses, or that only a
        // build stage uses (ruling R563, and the controller ruling on Task
        // 7). Both are never urgent, so they keep the calm default color.
        case "unused": return ReasonSign(words: "Unused", code: code)
        case "build_only": return ReasonSign(words: "Build only", code: code)
        default: return ReasonSign(words: thing.reason.label, code: code)
        }
    }
}

/// rowTitle gives the words of a row: the action title, with the name of the
/// thing in front only when the title does not already hold it. An engine
/// title such as "Update the Command Line Tools" would not say which
/// runtime it is about without the name, and "Update Chrome to …" already
/// says it. The name must be a whole word of the title: a thing "web" with
/// the title "Update website" still needs its name. A repo with a name is
/// the exception: its title is the name alone, because the owner wants the
/// lists to name the repos, and the action words ("Update the dependencies
/// of web") said the same for every repo (ruling R172). The engine keeps
/// those words for the agent and the notifications. The title of the pane
/// has its own rule (`paneTitle`), because its subtitle names the thing.
func rowTitle(_ thing: Thing) -> (lead: String?, title: String) {
    if thing.kind == "repo" && !thing.name.isEmpty {
        return (nil, thing.name)
    }
    let title = thing.action.title
    if thing.name.isEmpty || containsWord(title, thing.name) {
        return (nil, title)
    }
    return (thing.name, title)
}

/// containsWord reports whether `word` is in `text`, ignoring case, with no
/// letter or digit right before or after it.
private func containsWord(_ text: String, _ word: String) -> Bool {
    var searchRange = text.startIndex..<text.endIndex
    while let found = text.range(of: word, options: .caseInsensitive, range: searchRange) {
        let before = found.lowerBound == text.startIndex ? nil : text[text.index(before: found.lowerBound)]
        let after = found.upperBound == text.endIndex ? nil : text[found.upperBound]
        let isWordChar: (Character?) -> Bool = { $0.map { $0.isLetter || $0.isNumber } ?? false }
        if !isWordChar(before) && !isWordChar(after) {
            return true
        }
        searchRange = text.index(after: found.lowerBound)..<text.endIndex
    }
    return false
}

/// detailSubtitle gives the line under the title of the pane when that title
/// is the title of the action (`paneTitle`; the name is that of the old
/// detail view), or nil for none: the name and the place of the thing, so
/// the header names the thing that the action is about. A repo gives its
/// path only: its title is already its name (rowTitle), and the view must
/// not say the name twice (ruling R172). A repo with no path gives nil,
/// because an empty line would only add height. A thing with no name gives
/// its place alone, or nil, so the line never starts with the separator and
/// is never empty.
func detailSubtitle(_ thing: Thing) -> String? {
    if thing.kind == "repo" || thing.name.isEmpty {
        return thing.location.isEmpty ? nil : thing.location
    }
    return thing.location.isEmpty ? thing.name : "\(thing.name) · \(thing.location)"
}
