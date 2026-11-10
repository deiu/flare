import Foundation

/// NextUpStepper is which thing the Next up card shows, among the things it
/// steps through (the most urgent first). It is view state only: the
/// presenter makes a new one for each scan result and each time the popover
/// opens, so the card starts at the first thing again.
struct NextUpStepper: Equatable {
    enum Direction { case previous, next }

    let ids: [Thing.ID]
    private var shown: Thing.ID?

    /// `shown` is only for a test: the presenter always starts at the first
    /// thing, and the fallback below is a guard for a shown thing that the
    /// list no longer holds.
    init(ids: [Thing.ID], shown: Thing.ID? = nil) {
        self.ids = ids
        self.shown = shown
    }

    /// The position of the shown thing. A thing that is not in the list (it
    /// left it) falls back to the first one.
    var index: Int {
        shown.flatMap { ids.firstIndex(of: $0) } ?? 0
    }

    var current: Thing.ID? {
        ids.isEmpty ? nil : ids[index]
    }

    /// The buttons show only when there is something to step to.
    var showsButtons: Bool { ids.count >= 2 }

    // The steps stop at the ends and do not wrap around: "Previous" at the
    // first thing would jump to the least urgent one, which is not what the
    // card is for (owner's request of 2026-11-10 left this open; my call).
    var canGoPrevious: Bool { index > 0 }
    var canGoNext: Bool { index + 1 < ids.count }

    var position: String { "\(index + 1) of \(ids.count)" }

    mutating func step(_ direction: Direction) {
        switch direction {
        case .previous where canGoPrevious: shown = ids[index - 1]
        case .next where canGoNext: shown = ids[index + 1]
        default: break
        }
    }
}
