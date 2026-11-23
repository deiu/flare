import SwiftUI

// The views of "Check again" (check again design, sections 3 and 4; rulings
// R674 and R666): the two icon buttons of the card row, and the result lines
// that sit on the card and in the detail view. The words are `CheckWords`, so
// one test can name them. No view here runs anything: a press only asks the
// controller for a check.

/// CheckAgainLook is how an arrow button shows while its work runs: the
/// arrow of "Check again", and since R713 the arrow of "Scan now" in the
/// header. `turns` puts a spinner in place of the arrow. Nothing turns with
/// Reduce motion on, so then the arrow stands still and the button says `words` ("Checking…" for a check, "Scanning…"
/// for a scan) (R674).
struct CheckAgainLook: Equatable {
    let turns: Bool
    let words: String?

    static func of(checking: Bool, reduceMotion: Bool, words: String = "Checking…") -> CheckAgainLook {
        guard checking else { return CheckAgainLook(turns: false, words: nil) }
        return reduceMotion
            ? CheckAgainLook(turns: false, words: words) : CheckAgainLook(turns: true, words: nil)
    }
}

/// CheckAgainButton is the "Check again" icon: it shows a spinner and takes no press
/// while its check runs (spec 4, result 1).
struct CheckAgainButton: View {
    let checking: Bool
    /// `.inRow` inside an open entry of the Docker group view (R697).
    var size: FlareButtonStyle.Size = .regular
    let action: () -> Void

    var body: some View {
        IconButton(
            symbol: "arrow.clockwise", help: "Check again", spinning: checking, enabled: !checking, size: size,
            action: action)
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

/// NextThingButton is the main button under a result that ends the card's
/// work: it takes the person to the next card (R691).
struct NextThingButton: View {
    let action: () -> Void

    var body: some View {
        Button(CheckWords.next, action: action)
            .buttonStyle(FlareButtonStyle(.main))
            .help("Show the next item")
    }
}

/// FixedLine is the green line of a fixed thing, with "Next" when the
/// card can go on, and under it the count of Docker entries that still need
/// action (spec 4, the group card).
struct FixedLine: View {
    let name: String
    /// A grey line under the green one: what the fix removed and when, in
    /// the gone view (R734); nil for none.
    var line: String?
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
            if let line {
                Text(line)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.muted)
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
        VStack(alignment: .leading, spacing: 8) {
            Text(headline)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.urgent)
                .fixedSize(horizontal: false, vertical: true)
            BoxFlawRows(flaws: flaws, remaining: remaining)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.urgent.opacity(0.10)))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.urgent.opacity(0.35)))
    }
}

/// BoxFlawRows lists the flaws of a box, at most `StillThereBox.shown` of them,
/// and then "and N more". The red box and the update box share it.
struct BoxFlawRows: View {
    let flaws: [Flaw]
    let remaining: Int

    var body: some View {
        let listed = Array(flaws.prefix(StillThereBox.shown))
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
}

/// UpdatedBox is the box of a thing that was updated, or whose check left
/// flaws in doubt: a check mark and "Updated to <version> <time>" (no title
/// line for a thing with no update), then what stays open and the flaws. It
/// is red only when every flaw is sure; with a flaw in doubt it has a muted
/// fill, because Flare does not know that the flaws apply.
struct UpdatedBox: View {
    let note: UpdateNote
    let flaws: [Flaw]
    let remaining: Int

    var body: some View {
        let tint = note.sure ? Theme.urgent : Theme.muted
        VStack(alignment: .leading, spacing: 8) {
            if let title = note.title {
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 12))
                        .foregroundStyle(Theme.fresh)
                        .accessibilityHidden(true)
                    Text(title)
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.fresh)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Text(note.headline)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(tint)
                .fixedSize(horizontal: false, vertical: true)
            BoxFlawRows(flaws: flaws, remaining: remaining)
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(tint.opacity(note.sure ? 0.10 : 0.08)))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(tint.opacity(0.35)))
    }
}

/// CheckNoteLine is a grey line: the check could not run, or the thing is no
/// longer on the list. A thing that left the list can go on with "Next".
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
    /// The time of the "Updated" note; a render test fixes it.
    var now: Date = Date()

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
                if let note = updateNote(thing, outcome: outcome, now: now) {
                    UpdatedBox(note: note, flaws: left.flaws, remaining: left.remaining)
                } else {
                    StillThereBox(
                        headline: CheckWords.partly(fixed: fixed, of: of, still: still.count),
                        flaws: left.flaws, remaining: left.remaining)
                }
            case .notFixed(let count):
                let left = flawsStillThere(outcome, thing: thing)
                if let note = updateNote(thing, outcome: outcome, now: now) {
                    UpdatedBox(note: note, flaws: left.flaws, remaining: left.remaining)
                } else {
                    StillThereBox(
                        headline: CheckWords.notFixed(count: count), flaws: left.flaws, remaining: left.remaining)
                }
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
/// held shows nothing, so after "Next" the entry that the group card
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
