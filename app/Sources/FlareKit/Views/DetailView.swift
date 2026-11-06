import SwiftUI

// The detail view of one thing (app stages design, section 4, stage 1; board
// D, "Detail: Chrome"). It shows only what the engine gives: the counts, the
// reason with its plain sentence, the effort, the action with its steps and
// command, and for a repo the commands of its other actions. It never shows a
// vulnerability ID. Stage 1 has no "Copy" and no "Not relevant…" button; the
// command text can be selected and copied by hand.

/// DetailView shows one thing. It takes the sentences as a function and not
/// the presenter, so a test can draw it from a small output alone.
public struct DetailView: View {
    let thing: Thing
    let sentence: (String) -> String?
    let back: () -> Void

    /// Makes the detail view of `thing`. `sentence` gives the plain sentence
    /// of a reason or not checked code (the `texts` of the output); `back`
    /// returns to the list that opened it.
    public init(thing: Thing, sentence: @escaping (String) -> String?, back: @escaping () -> Void) {
        self.thing = thing
        self.sentence = sentence
        self.back = back
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            Rule()
            why
            Rule()
            howToFix
            if thing.kind == "repo", !otherActions.isEmpty {
                otherFixes
            }
            // The line closes the view, below every command that it is
            // about (board D puts it under the command block).
            Text("Flare never runs a command.")
                .font(Theme.font(11))
                .foregroundStyle(Theme.quiet)
                .padding(.horizontal, 16)
                .padding(.bottom, 14)
        }
        .background(Theme.surface)
    }

    private var header: some View {
        HStack(spacing: 4) {
            BackButton(action: back)
            ThingTile(thing: thing, size: 36)
                .padding(.trailing, 6)
            VStack(alignment: .leading, spacing: 2) {
                RowTitleText(thing: thing, size: 15, weight: .semibold, lighter: .medium)
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                Text(thing.location.isEmpty ? thing.name : "\(thing.name) · \(thing.location)")
                    .font(Theme.font(11))
                    .foregroundStyle(Theme.muted)
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 0)
        }
        .padding(.leading, 4)
        .padding(.trailing, 12)
        .padding(.top, 8)
        .padding(.bottom, 10)
    }

    /// The counts, the reason and the effort: why this thing is on the list.
    /// Flaw counts live here and never in the main view (board D).
    private var why: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 16) {
                Text("Fixes")
                    .font(Theme.font(12))
                    .foregroundStyle(Theme.quiet)
                    .frame(width: 36, alignment: .leading)
                Count(number: thing.flaws, word: thing.flaws == 1 ? "security flaw" : "security flaws", color: Theme.text)
                if thing.critical > 0 {
                    Rectangle().fill(Theme.border).frame(width: 1, height: 28)
                    Count(number: thing.critical, word: "critical", color: Theme.urgent)
                }
            }
            reasonLine
            if let code = thing.notChecked {
                notCheckedLine(code)
            }
            IconLine(symbol: "clock", color: Theme.quiet) {
                Text(thing.effort.label)
                    .font(Theme.font(12))
                    .foregroundStyle(Theme.muted)
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
    }

    /// The reason line: the label, then the detail when the engine gives
    /// one (why a reachable thing is reachable), then the plain sentence of
    /// the reason code (plan task 6).
    private var reasonLine: some View {
        let color = thing.notSure ? Theme.notSure : ReasonPill.color(of: thing.reason.code)
        return IconLine(symbol: Self.reasonSymbol(thing.reason.code), color: color) {
            VStack(alignment: .leading, spacing: 3) {
                if let detail = thing.detail, !detail.isEmpty {
                    Text("\(Text("\(thing.reason.label):").font(Theme.font(12, .medium)).foregroundStyle(color)) \(Text(detail).foregroundStyle(Theme.soft))")
                        .font(Theme.font(12))
                } else {
                    Text(thing.reason.label)
                        .font(Theme.font(12, .medium))
                        .foregroundStyle(color)
                }
                if let text = sentence(thing.reason.code) {
                    Text(text)
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.muted)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    /// A thing whose place Flare did not check in this scan says so with the
    /// sentence of its code, because its list may be missing items.
    private func notCheckedLine(_ code: String) -> some View {
        IconLine(symbol: "eye.slash", color: Theme.notSure) {
            VStack(alignment: .leading, spacing: 3) {
                Text("Not checked in the last scan")
                    .font(Theme.font(12, .medium))
                    .foregroundStyle(Theme.notSure)
                if let text = sentence(code) {
                    Text(text)
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.muted)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
        }
    }

    private var howToFix: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("How to fix")
                .font(Theme.font(12, .medium))
                .foregroundStyle(Theme.quiet)
            ActionBlock(action: thing.action)
        }
        .padding(.horizontal, 16)
        .padding(.top, 10)
        .padding(.bottom, 12)
    }

    /// A repo lists the commands of its other actions (app stages design,
    /// stage 1), for example one command per dependency next to "Update the
    /// dependencies of web".
    private var otherFixes: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Other fixes")
                .font(Theme.font(12, .medium))
                .foregroundStyle(Theme.quiet)
            ForEach(Array(otherActions.enumerated()), id: \.offset) { _, action in
                ActionBlock(action: action)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 12)
    }

    /// The actions of the thing other than its main one. The engine lists
    /// the main action in `actions` too.
    private var otherActions: [Action] {
        thing.actions.filter {
            !($0.type == thing.action.type && $0.title == thing.action.title && $0.command == thing.action.command)
        }
    }

    /// reasonSymbol gives the small glyph in front of the reason line. An
    /// unknown code gets the plain info glyph.
    static func reasonSymbol(_ code: String) -> String {
        switch code {
        case "exploited": "bolt"
        case "malicious": "xmark.octagon"
        case "reachable": "globe"
        case "critical": "exclamationmark.triangle"
        case "may_be_behind": "questionmark.circle"
        case "out_of_support": "calendar"
        default: "info.circle"
        }
    }
}

/// ActionBlock is one action: its title, its numbered steps and its command
/// in a mono block whose text can be selected, when the engine gives them.
struct ActionBlock: View {
    let action: Action

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(action.title)
                .font(Theme.font(13, .medium))
                .foregroundStyle(Theme.text)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(Array(action.steps.enumerated()), id: \.offset) { index, step in
                HStack(alignment: .firstTextBaseline, spacing: 10) {
                    Text("\(index + 1)")
                        .font(Theme.font(11, .medium))
                        .foregroundStyle(Theme.soft)
                        .frame(width: 20, height: 20)
                        .background(Circle().fill(Theme.softFill))
                        .alignmentGuide(.firstTextBaseline) { $0[VerticalAlignment.center] + 4 }
                    Text(step)
                        .font(Theme.font(13))
                        .foregroundStyle(Theme.text)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            if !action.command.isEmpty {
                Text(action.command)
                    .font(Theme.mono(12))
                    .foregroundStyle(Theme.text)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, minHeight: 20, alignment: .leading)
                    // The padding keeps a command that wraps off the border;
                    // with one line, the block is 44 points, as on board D.
                    .padding(.horizontal, 12)
                    .padding(.vertical, 12)
                    .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
                    .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
            }
        }
    }
}

/// Count is one big number with its word under it (board D, "583 security
/// flaws").
struct Count: View {
    let number: Int
    let word: String
    let color: Color

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            Text("\(number)")
                .font(Theme.font(18, .semibold))
                .foregroundStyle(color)
            Text(word)
                .font(Theme.font(11))
                .foregroundStyle(Theme.quiet)
        }
    }
}

/// IconLine is a line of the detail view with a small glyph in a 36 point
/// column, so the text lines up under the "Fixes" counts (board D).
struct IconLine<Content: View>: View {
    let symbol: String
    let color: Color
    @ViewBuilder let content: () -> Content

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Image(systemName: symbol)
                .font(.system(size: 12))
                .foregroundStyle(color)
                .frame(width: 36)
            content()
            Spacer(minLength: 0)
        }
    }
}

/// BackButton returns to the view before; a 44 point target, as on board D.
struct BackButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "chevron.left")
                .font(.system(size: 14, weight: .semibold))
                .foregroundStyle(Theme.muted)
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Back")
    }
}
