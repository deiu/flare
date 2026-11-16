import SwiftUI

// The views of "Check again" (check again design, sections 3 and 4; rulings
// R674, R666, R695 and R704): the "Check again" button (an icon on the card
// at rest, words after a copy and in the detail view), and the result lines
// that sit on the card and in the detail view. The words are `CheckWords`,
// so one test can name them. No view here runs anything: a press only asks
// the controller for a check.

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

/// CheckAgainWordsLook is how the "Check again" button with words shows
/// (R695): at rest the arrow and "Check again"; while a check runs a spinner
/// and "Checking…" in the same place, so the result has one home, the box
/// under the button. A spinner turns, so with Reduce motion on the button
/// shows the words only.
struct CheckAgainWordsLook: Equatable {
    enum Mark { case arrow, spinner, none }

    let mark: Mark
    let words: String

    static let idleWords = "Check again"
    static let checkingWords = "Checking…"

    static func of(checking: Bool, reduceMotion: Bool) -> CheckAgainWordsLook {
        guard checking else { return CheckAgainWordsLook(mark: .arrow, words: idleWords) }
        return CheckAgainWordsLook(mark: reduceMotion ? .none : .spinner, words: checkingWords)
    }
}

/// CheckAgainButton is "Check again": it takes no press while its check runs
/// (spec 4, result 1). The card has the icon at rest, and the words after a
/// copy and while its check runs (CardRowLook, R704); the repo row and the
/// Docker rows have the icon, which turns (R674); the detail view has room
/// for the words (`words`, R695). With words the button says "Checking…"
/// in place while the check runs.
struct CheckAgainButton: View {
    var words = false
    let checking: Bool
    /// The size of the icon form; `.inRow` inside a row of the Docker group.
    var size: FlareButtonStyle.Size = .regular
    let action: () -> Void

    var body: some View {
        if words {
            CheckAgainWordsButton(checking: checking, action: action)
        } else {
            IconButton(
                symbol: "arrow.clockwise", help: "Check again", spinning: checking, enabled: !checking, size: size,
                action: action)
        }
    }
}

/// CheckAgainWordsButton is the neutral "Check again" of the detail view and
/// of the card after a copy.
/// Both labels are laid out and one shows, so the button keeps the width of
/// the wider one and does not jump when a check starts or ends.
private struct CheckAgainWordsButton: View {
    let checking: Bool
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var systemReduceMotion
    @Environment(\.forcedReduceMotion) private var forcedReduceMotion

    private var reduceMotion: Bool { forcedReduceMotion ?? systemReduceMotion }

    var body: some View {
        let look = CheckAgainWordsLook.of(checking: checking, reduceMotion: reduceMotion)
        Button(action: action) {
            ZStack {
                label(CheckAgainWordsLook.of(checking: false, reduceMotion: reduceMotion))
                    .opacity(checking ? 0 : 1)
                // The hidden form has no spinner, so nothing turns unseen;
                // "Check again" with its arrow is the wider label anyway.
                label(CheckAgainWordsLook.of(checking: true, reduceMotion: reduceMotion || !checking))
                    .opacity(checking ? 1 : 0)
            }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(look.words)
        }
        // Disabled while it shows progress, but at full opacity, as "Scan
        // now" is while it scans, so the progress stays readable.
        .buttonStyle(FlareButtonStyle(.neutral, dimsWhenDisabled: !checking))
        .disabled(checking)
    }

    private func label(_ look: CheckAgainWordsLook) -> some View {
        HStack(spacing: 6) {
            switch look.mark {
            case .arrow:
                Image(systemName: "arrow.clockwise").font(.system(size: 11, weight: .medium))
            case .spinner:
                ProgressView().controlSize(.mini)
            case .none:
                EmptyView()
            }
            Text(look.words).lineLimit(1)
        }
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
    }
}

/// FixedLine is the green line of a fixed thing, with "Next" when the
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

/// CheckPlace is where a check result shows: on the card, or in the detail
/// view, which has the button with words and the link to the flaw page.
enum CheckPlace: Sendable {
    case card, detail
}

/// StillThereBox is the red box of a result that is not fixed or only partly
/// fixed: the headline, and the most urgent flaws that remain, then the
/// count of the rest (R674, R695). Red is the urgent color, as the rest of
/// the popover uses it for what needs action.
struct StillThereBox: View {
    let headline: String
    let flaws: [Flaw]
    /// How many flaws remain in all, which may be more than `flaws` holds.
    let remaining: Int
    var place: CheckPlace = .card
    /// Opens the flaw page; the detail view's "and N more" is its link.
    var showFlaws: () -> Void = {}

    /// The most flaws that the card's box lists; the rest are in Details
    /// (R695, which changes the 5 of R674 for the card).
    nonisolated static let cardShown = 3
    /// The most flaws that the detail view's box lists. The box sits in the
    /// pinned top (R532), so a box of all of them could push the top past
    /// the popover; the link opens the page that lists them all (R695).
    nonisolated static let detailShown = 5

    /// listing gives the flaws that the box lists and the words of the rest,
    /// or nil when it lists them all. A box with no flaw list counts
    /// nothing, because "and 5 more" after no row would read as broken.
    nonisolated static func listing(
        _ flaws: [Flaw], remaining: Int, place: CheckPlace
    ) -> (shown: [Flaw], more: String?) {
        let shown = Array(flaws.prefix(place == .card ? cardShown : detailShown))
        guard remaining > shown.count, !shown.isEmpty else { return (shown, nil) }
        let rest = remaining - shown.count
        return (shown, place == .card ? CheckWords.moreInDetails(rest) : CheckWords.more(rest))
    }

    var body: some View {
        let listing = Self.listing(flaws, remaining: remaining, place: place)
        let listed = listing.shown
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
            if let more = listing.more {
                if place == .detail {
                    // A link that moves the person, so lavender (R690).
                    Button(action: showFlaws) {
                        Text(more)
                            .font(Theme.text(.captionSemibold))
                            .foregroundStyle(Theme.accent)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                } else {
                    Text(more)
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.muted)
                }
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.urgent.opacity(0.10)))
        .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.urgent.opacity(0.35)))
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
/// detail view). In the detail view (`place`), the button says "Checking…"
/// in place, so the result has no line of its own while the check runs, and
/// the box links its rest to the flaw page (`showFlaws`, R695).
struct CheckResultView: View {
    let state: CheckState
    let thing: Thing
    var nextThing: (() -> Void)?
    var place: CheckPlace = .card
    var showFlaws: () -> Void = {}

    var body: some View {
        switch state {
        case .checking(let name):
            if place == .card {
                CheckingLine(name: name)
            }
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
                    flaws: left.flaws, remaining: left.remaining, place: place, showFlaws: showFlaws)
            case .notFixed(let count):
                let left = flawsStillThere(outcome, thing: thing)
                StillThereBox(
                    headline: CheckWords.notFixed(count: count), flaws: left.flaws, remaining: left.remaining,
                    place: place, showFlaws: showFlaws)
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
