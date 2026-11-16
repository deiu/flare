import Foundation

// The fixes that the person began from the popover (ruling R704). A copy of
// the card's command, or the open button of the detail view, says that the
// person went to fix the thing, so the next step on the card is to check
// it: the card then offers "Check again" in words and folds "Copy prompt"
// to its icon. The look lasts until a check of the thing ends or the thing
// leaves the output. Nothing here is saved: a relaunch shows the owner's
// row again.

/// FixStarts holds the things whose fix the person began. One instance lives
/// for the life of the app (AppModel), so the look survives the popover
/// closing while the person runs the command in a terminal.
@MainActor
public final class FixStarts: ObservableObject {
    @Published private var ids: Set<Thing.ID> = []

    public init() {}

    /// started records that the person began the fix of the thing: a copy
    /// on its card, or the open button of its detail view.
    public func started(_ id: Thing.ID) {
        ids.insert(id)
    }

    /// hasStarted says whether the card of the thing offers "Check again" in
    /// words.
    public func hasStarted(_ id: Thing.ID) -> Bool {
        ids.contains(id)
    }

    /// checkEnded forgets the start once a check of the thing has ended: the
    /// card shows the result, and the person has done the next step.
    public func checkEnded(_ id: Thing.ID) {
        ids.remove(id)
    }

    /// keep forgets the starts of the things that a new output no longer
    /// has, so a thing that comes back later starts at rest.
    public func keep(only listed: Set<Thing.ID>) {
        // Assign only on a change, so an output that changes nothing here
        // does not draw the popover again.
        let kept = ids.intersection(listed)
        if kept != ids { ids = kept }
    }
}

/// CardRowLook is how the button row of the card shows (R704): at rest the
/// owner's row ("Check again" as an icon, "Copy prompt" in words); after a
/// start, and while a check runs, "Check again" in words and "Copy prompt"
/// as its icon.
struct CardRowLook: Equatable {
    let checkAgainWords: Bool
    let promptAsIcon: Bool

    /// of gives the look of the row. A check that runs shows its words too,
    /// also after a press of the icon: the button then says "Checking…" in
    /// the form that keeps its width (CheckAgainWordsButton), and "Copy
    /// prompt" makes room for it, so the row never grows past the card, with
    /// Reduce motion on too, where the icon would else grow to its words.
    static func of(started: Bool, checking: Bool) -> CardRowLook {
        let words = started || checking
        return CardRowLook(checkAgainWords: words, promptAsIcon: words)
    }
}
