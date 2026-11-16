import SwiftUI

// The views of "Check again" (check again design, sections 3 and 4; rulings
// R674 and R666): the two icon buttons of the card row, and the result lines
// that sit on the card and in the detail view. The words are `CheckWords`, so
// one test can name them. No view here runs anything: a press only asks the
// controller for a check.

/// CheckAgainLook is how the "Check again" arrow shows while a check runs.
/// Nothing turns with Reduce motion on, so then the arrow stands still and
/// the button says "Checking…" in words (R674).
struct CheckAgainLook: Equatable {
    let turns: Bool
    let words: String?

    static func of(checking: Bool, reduceMotion: Bool) -> CheckAgainLook {
        guard checking else { return CheckAgainLook(turns: false, words: nil) }
        return reduceMotion
            ? CheckAgainLook(turns: false, words: "Checking…") : CheckAgainLook(turns: true, words: nil)
    }
}

/// CardIconButton is a quiet icon button with the size and the soft fill that
/// the "Ignore" button of the card had when it was a word (builder). Its
/// tooltip is also its VoiceOver label, because an icon has no words.
struct CardIconButton: View {
    let symbol: String
    let help: String
    var spinning = false
    var enabled = true
    let action: () -> Void

    /// The turn of the glyph while `spinning`. It is state of the view and
    /// not of the check, so a check that ends stops it at once.
    @State private var angle = 0.0
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var look: CheckAgainLook { .of(checking: spinning, reduceMotion: reduceMotion) }

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: symbol)
                    .font(.system(size: 12, weight: .medium))
                    .rotationEffect(.degrees(angle))
                if let words = look.words {
                    Text(words).font(Theme.text(.smallMedium))
                }
            }
                .foregroundStyle(Theme.soft)
                .padding(.horizontal, look.words == nil ? 0 : 10)
                .frame(minWidth: 32, minHeight: 28)
                .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .help(help)
        .accessibilityLabel(help)
        .onChange(of: look.turns, initial: true) { _, on in
            if on {
                withAnimation(.linear(duration: 1).repeatForever(autoreverses: false)) { angle = 360 }
            } else {
                // A new animation of the same value ends the endless one.
                withAnimation(.linear(duration: 0)) { angle = 0 }
            }
        }
    }
}

/// CheckAgainButton is the "Check again" icon: it turns and takes no press
/// while its check runs (spec 4, result 1).
struct CheckAgainButton: View {
    let checking: Bool
    let action: () -> Void

    var body: some View {
        CardIconButton(symbol: "arrow.clockwise", help: "Check again", spinning: checking, enabled: !checking, action: action)
    }
}

/// CheckingLine is "Checking <name>…" while the check runs.
struct CheckingLine: View {
    let name: String

    var body: some View {
        Text(CheckWords.checking(name))
            .font(Theme.text(.smallMedium))
            .foregroundStyle(Theme.muted)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// NextThingButton is the soft button under a result that ends the card's
/// work: it takes the person to the next card.
struct NextThingButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(CheckWords.nextThing)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.soft)
                .padding(.horizontal, 12)
                .frame(minHeight: 28)
                .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// FixedLine is the green line of a fixed thing, with "Next thing" when the
/// card can go on, and under it the count of Docker entries that still need
/// action (spec 4, the group card).
struct FixedLine: View {
    let name: String
    let imagesLeft: Int?
    let nextThing: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "checkmark.circle.fill")
                    .font(.system(size: 12))
                    .foregroundStyle(Theme.fresh)
                    .accessibilityHidden(true)
                Text(CheckWords.fixed(name))
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(Theme.fresh)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let nextThing {
                NextThingButton(action: nextThing)
            }
            ImagesLeftLine(count: imagesLeft)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// ImagesLeftLine says how many entries of the Docker group still need
/// action; it shows nothing for a count of 0 or none.
struct ImagesLeftLine: View {
    let count: Int?

    var body: some View {
        if let count, let words = CheckWords.imagesLeft(count) {
            Text(words)
                .font(Theme.text(.small))
                .foregroundStyle(Theme.muted)
        }
    }
}

/// StillThereBox is the red box of a result that is not fixed or only partly
/// fixed: the headline, and the flaws that remain, at most `StillThereBox.shown`
/// of them and then "and N more" (R674). Red is the urgent color, as the rest
/// of the popover uses it for what needs action.
struct StillThereBox: View {
    let headline: String
    let flaws: [Flaw]
    /// How many flaws remain in all, which may be more than `flaws` holds.
    let remaining: Int

    /// The most flaws that the box lists (builder).
    static let shown = 5

    var body: some View {
        let listed = Array(flaws.prefix(Self.shown))
        VStack(alignment: .leading, spacing: 8) {
            Text(headline)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.urgent)
                .fixedSize(horizontal: false, vertical: true)
            ForEach(listed) { flaw in
                HStack(spacing: 5) {
                    LevelSquare(level: flaw.level)
                    Text(flaw.id)
                        .font(Theme.text(.code))
                        .foregroundStyle(Theme.soft)
                        .lineLimit(1)
                        .truncationMode(.middle)
                    Text(LevelSquare.word(flaw.level))
                        .font(Theme.text(.captionSemibold))
                        .foregroundStyle(LevelSquare.textColor(flaw.level))
                    if flaw.exploited {
                        Text("Exploited")
                            .font(Theme.text(.captionSemibold))
                            .foregroundStyle(Theme.urgent)
                    }
                }
            }
            if remaining > listed.count, !listed.isEmpty {
                Text(CheckWords.more(remaining - listed.count))
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.urgent.opacity(0.10)))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.urgent.opacity(0.35)))
    }
}

/// CheckNoteLine is a grey line: the check could not run, or the thing is no
/// longer on the list. A thing that left the list can go on with "Next thing".
struct CheckNoteLine: View {
    let words: String
    var imagesLeft: Int?
    var nextThing: (() -> Void)?

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(words)
                .font(Theme.text(.body))
                .foregroundStyle(Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            if let nextThing {
                NextThingButton(action: nextThing)
            }
            ImagesLeftLine(count: imagesLeft)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// CheckResultView draws the state of one check. `thing` is the thing as the
/// view shows it: for a result that is not fixed it holds the flaws that
/// remain. `nextThing` is nil where there is no next card to go to (the
/// detail view).
struct CheckResultView: View {
    let state: CheckState
    let thing: Thing
    var nextThing: (() -> Void)?

    var body: some View {
        switch state {
        case .checking(let name):
            CheckingLine(name: name)
        case .done(let outcome, let name, let imagesLeft):
            switch outcome {
            case .fixed:
                FixedLine(name: name, imagesLeft: imagesLeft, nextThing: nextThing)
            case .leftList:
                CheckNoteLine(words: CheckWords.leftList(name), imagesLeft: imagesLeft, nextThing: nextThing)
            case .couldNotCheck(let why):
                CheckNoteLine(words: CheckWords.couldNotCheck(why), imagesLeft: imagesLeft)
            case .partly(let fixed, let of, let still):
                let left = flawsStillThere(outcome, thing: thing)
                StillThereBox(
                    headline: CheckWords.partly(fixed: fixed, of: of, still: still.count),
                    flaws: left.flaws, remaining: left.remaining)
            case .notFixed(let count):
                let left = flawsStillThere(outcome, thing: thing)
                StillThereBox(headline: CheckWords.notFixed(count: count), flaws: left.flaws, remaining: left.remaining)
            }
        }
    }
}

/// flawsStillThere gives the flaws that the red box of a result lists, in
/// the order of the thing's flaw list, and how many remain in all. `thing` is
/// the thing as the output after the check has it, so a new flaw that the
/// check found is in its list (R674).
func flawsStillThere(_ outcome: CheckOutcome, thing: Thing) -> (flaws: [Flaw], remaining: Int) {
    switch outcome {
    case .partly(_, _, let still):
        let byID = Dictionary(thing.flawList.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return (still.compactMap { byID[$0] }, still.count)
    case .notFixed(let count):
        // With no flaw list the count comes from `flaws`, and the box shows
        // its headline only.
        return (thing.flawList, count)
    default:
        return ([], 0)
    }
}

extension CheckState {
    /// True while the check runs.
    var isChecking: Bool {
        if case .checking = self { true } else { false }
    }

    /// True for a result whose card has nothing left to fix, so the card
    /// shows no fix steps under it.
    var endsTheCard: Bool {
        switch self {
        case .done(.fixed, _, _), .done(.leftList, _, _): true
        default: false
        }
    }
}

/// shownCheck gives the result that a card shows: the state of the card that
/// is held, or of a check that runs. A finished result of a card that is not
/// held shows nothing, so after "Next thing" the entry that the group card
/// shows next never wears the result of the entry that was checked (R674).
func shownCheck(_ state: CheckState?, held: Bool) -> CheckState? {
    guard let state else { return nil }
    return held || state.isChecking ? state : nil
}

/// offersCardActions says whether a card shows "Ignore" and "Check again".
/// A fixed card and one that left the list are only snapshots, and no saved
/// thing backs an Ignore or a check of them (R538).
func offersCardActions(_ state: CheckState?) -> Bool {
    state?.endsTheCard != true
}
