import Foundation

// The short words and the signs of a popover row (popover redesign, sections
// 5 and 6). The card and the detail view keep the engine's full words.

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
    case "check_advisory": "Advisory"
    // The efforts of the Docker entries (ruling R563).
    case "pull": "Pull"
    case "remove": "Remove"
    default: effort.label
    }
}

/// ReasonSign is the sign of the reason of a row: an SF Symbol and, for most
/// reasons, a word (R545). `code` is the reason code, or `not_sure`, for the
/// color and for the grouping.
struct ReasonSign: Equatable {
    let symbol: String
    let words: String?
    let code: String

    static func of(_ thing: Thing) -> ReasonSign {
        // may_be_behind always comes with not_sure, but the code decides too,
        // so a thing in doubt never shows a certain sign.
        if thing.notSure || thing.reason.code == "may_be_behind" {
            return ReasonSign(symbol: "questionmark", words: "Not sure", code: "not_sure")
        }
        let code = thing.reason.code
        switch code {
        // A row shows only the words of its sign (owner, 2026-11-12), so
        // the common case needs words too; before, its bolt stood alone.
        case "exploited": return ReasonSign(symbol: "bolt.fill", words: "Exploited", code: code)
        case "malicious": return ReasonSign(symbol: "bolt.fill", words: "Malicious", code: code)
        case "reachable": return ReasonSign(symbol: "globe", words: "Internet", code: code)
        case "critical": return ReasonSign(symbol: "exclamationmark", words: "Critical", code: code)
        // A critical flaw only in dev dependencies (ruling R668): the
        // owner's words. It keeps the critical sign, and its own code puts
        // it in its own group of the whole list.
        case "critical_dev": return ReasonSign(symbol: "exclamationmark", words: "Critical (deps)", code: code)
        case "out_of_support": return ReasonSign(symbol: "clock", words: "No support", code: code)
        case "security_fix": return ReasonSign(symbol: "checkmark.shield", words: "Fix", code: code)
        // The reasons of a Docker image that nothing uses, or that only a
        // build stage uses (ruling R563, and the controller ruling on Task
        // 7). Both are never urgent, so they keep the calm default color.
        case "unused": return ReasonSign(symbol: "archivebox", words: "Unused", code: code)
        case "build_only": return ReasonSign(symbol: "hammer", words: "Build only", code: code)
        default: return ReasonSign(symbol: "info.circle", words: thing.reason.label, code: code)
        }
    }
}
