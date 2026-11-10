import Foundation

/// NextUpStepper is which thing the card of one tab shows, among the things
/// of that tab (the most urgent first; ruling R543). It is view state only. The
/// presenter makes a new one for each scan result and gives it the thing
/// that the card showed, but only when the person stepped away from the
/// first thing: then a new list that still holds it keeps it, and one that
/// does not shows the first thing. Not stepped, a new result shows its first
/// thing, so a new more urgent thing is never hidden behind a position that
/// the person did not choose (owner, 2026-11-10). The popover opening
/// changes nothing.
struct NextUpStepper: Equatable {
    enum Direction { case previous, next }

    let ids: [Thing.ID]
    private(set) var index: Int

    init(ids: [Thing.ID], keeping previous: Thing.ID? = nil) {
        self.ids = ids
        index = previous.flatMap { ids.firstIndex(of: $0) } ?? 0
    }

    /// The thing for a new list to keep: the shown one, only when the person
    /// stepped away from the first.
    var keptThing: Thing.ID? {
        index == 0 ? nil : current
    }

    var current: Thing.ID? {
        ids.isEmpty ? nil : ids[index]
    }

    /// The buttons show only when there is something to step to.
    var showsButtons: Bool { ids.count >= 2 }

    // The steps stop at the ends and do not wrap around: "Previous" at the
    // first thing would jump to the least urgent one, which is not what the
    // card is for. The owner's request left this open (ruling R533).
    var canGoPrevious: Bool { index > 0 }
    var canGoNext: Bool { index + 1 < ids.count }

    var position: String { "\(index + 1) of \(ids.count)" }

    /// select moves the card to `id`, a thing that the person clicked in
    /// "Then" or in the whole list (ruling R543). It counts as a step, so
    /// a new result keeps the thing by the rule of R533 (2a). A thing that
    /// the list does not hold changes nothing.
    mutating func select(_ id: Thing.ID) {
        if let found = ids.firstIndex(of: id) {
            index = found
        }
    }

    /// rebased gives the stepper for the same result with other things
    /// hidden or shown again by a pending ignore or its Undo (ruling R547).
    /// A stepped card keeps its thing while the list holds it, as for a new
    /// result. When the person ignored the thing that a stepped card shows,
    /// the card stays at its place and shows the thing after it (or the new
    /// last one), because the person chose that place and the ignored thing
    /// is no news. An unstepped card shows the first thing, as always.
    func rebased(on ids: [Thing.ID]) -> NextUpStepper {
        var next = NextUpStepper(ids: ids, keeping: keptThing)
        if let kept = keptThing, !ids.contains(kept), !ids.isEmpty {
            next.index = min(index, ids.count - 1)
        }
        return next
    }

    mutating func step(_ direction: Direction) {
        switch direction {
        case .previous where canGoPrevious: index -= 1
        case .next where canGoNext: index += 1
        default: break
        }
    }
}
