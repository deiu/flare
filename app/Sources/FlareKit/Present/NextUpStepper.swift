import Foundation

/// NextUpStepper is which thing the Next up card shows, among the things it
/// steps through (the most urgent first). It is view state only. The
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

    mutating func step(_ direction: Direction) {
        switch direction {
        case .previous where canGoPrevious: index -= 1
        case .next where canGoNext: index += 1
        default: break
        }
    }
}
