import Foundation

// The rules of the three tabs of the main view (popover redesign, spec 3.2
// to 3.5): which tab a thing goes to and which tab shows (ruling R542), the
// "Then" rows under the card (R543) and the progress line of the Urgent tab
// (R548). They hold no view code, and the presenter gives them the time and
// the calendar, so a test can set both.

/// UrgencyTab is one tab of the main view. Its order is the order of
/// urgency, most urgent first. The name is not `Tab`, which SwiftUI has.
public enum UrgencyTab: String, CaseIterable, Sendable {
    case urgent, high, low

    /// The word of the tab (spec 6).
    public var title: String {
        switch self {
        case .urgent: "Urgent"
        case .high: "High"
        case .low: "Low"
        }
    }

    /// of gives the tab of the engine's `when` (ruling R542). The tabs map
    /// one to one to the engine's time words, so the engine does not change.
    /// A word that this app does not know, from a newer engine, goes to Low,
    /// so the thing still shows and never gives a false all clear (ruling
    /// R131).
    public static func of(when: String) -> UrgencyTab {
        switch when {
        case "today": .urgent
        case "this_week": .high
        default: .low
        }
    }
}

/// tabAfterResult gives the person's tab choice that holds after a new scan
/// result, or nil when the result clears it and the main view shows the most
/// urgent tab with things (ruling R542). The choice clears only when a tab
/// more urgent than the chosen one has a thing ID that it did not have in
/// `old`, so a new more urgent thing is never hidden behind a tab that the
/// person chose before it came. Each tab is compared with its own old IDs: a
/// thing that moves up from a less urgent tab is new in its new tab. A chosen
/// tab that empties stays (Review Focus 4).
func tabAfterResult(
    chosen: UrgencyTab?, old: [UrgencyTab: [Thing.ID]], new: [UrgencyTab: [Thing.ID]]
) -> UrgencyTab? {
    guard let chosen else { return nil }
    for tab in UrgencyTab.allCases {
        if tab == chosen { break }
        let before = Set(old[tab] ?? [])
        if (new[tab] ?? []).contains(where: { !before.contains($0) }) {
            return nil
        }
    }
    return chosen
}

/// CardWindow is what shows under the card of a tab (spec 3.5, ruling R543):
/// the things of "Then", which are the 3 after the card, and the count of
/// the things after those rows, for "N more after these ›". At 0 the link
/// says "See the whole list ›", so the whole list stays in reach.
struct CardWindow: Equatable {
    let then: [Thing.ID]
    let moreAfter: Int

    /// The owner chose 3 rows under the card (spec 3.5).
    static let thenRows = 3

    /// of gives the window of the card at `index` of `ids`. An index that
    /// is not in the list (an empty tab) gives no rows.
    static func of(ids: [Thing.ID], index: Int) -> CardWindow {
        guard ids.indices.contains(index) else { return CardWindow(then: [], moreAfter: 0) }
        let after = ids[(index + 1)...]
        return CardWindow(then: Array(after.prefix(thenRows)), moreAfter: max(0, after.count - thenRows))
    }
}

/// UrgentProgress is the progress line of the Urgent tab: "N of M fixed",
/// with "· K ignored" when K is more than 0 (spec 3.3, ruling R548).
struct UrgentProgress: Equatable {
    let fixed, total, ignoredToday: Int
}

/// urgentProgress gives the progress line of the Urgent tab, or nil when M
/// is 0 (ruling R548). N is the `done` of every place of the engine's
/// `progress`, which counts only Today things. M is `shownUrgent` plus N:
/// the Urgent things shown, after the Tomorrow and pending filters, with the
/// Docker group counted by its Urgent entries that show (ruling R571, which
/// changes R548), because N counts entries; the ignored things are not part
/// of M (spec 3.3). K counts each Urgent thing once: those of the
/// output's `ignored` list with an `ignored_at` on the local day of `now`,
/// and those that a pending Ignore hides. A thing that a pending Show again
/// or Undo asks back is no longer ignored, as in `Screen.ignored`.
func urgentProgress(
    output: ScanOutput, shownUrgent: Int, pending: [PendingIgnore], now: Date, calendar: Calendar
) -> UrgentProgress? {
    let fixed = output.progress.values.reduce(0) { $0 + $1.done }
    let total = shownUrgent + fixed
    guard total > 0 else { return nil }
    let askedBack = Set(pending.filter(\.state.asksBack).map(\.thingID))
    var ignored = Set(
        output.ignored.filter {
            UrgencyTab.of(when: $0.when) == .urgent && calendar.isDate($0.ignoredAt, inSameDayAs: now)
                && !askedBack.contains($0.id)
        }.map(\.id))
    for entry in pending where entry.state.hidesThing && UrgencyTab.of(when: entry.when) == .urgent {
        ignored.insert(entry.thingID)
    }
    return UrgentProgress(fixed: fixed, total: total, ignoredToday: ignored.count)
}

/// showsProgress says whether the progress line of the Urgent tab shows: only
/// with news, a thing fixed or a thing ignored today (redesign proposal 5.2,
/// R694). "0 of 2 fixed" with nothing ignored says nothing that the tab and
/// its count do not say.
func showsProgress(_ p: UrgentProgress) -> Bool {
    p.fixed > 0 || p.ignoredToday > 0
}

extension PendingIgnore.State {
    /// hidesThing tells whether the entry hides its thing from the tabs, the
    /// count, the icon and M of the progress line: the person pressed Ignore
    /// and no scan has applied the marks yet.
    var hidesThing: Bool {
        switch self {
        case .toWrite, .written: true
        case .toRemove, .removed: false
        }
    }

    /// asksBack tells whether the person asked the thing back with Undo or
    /// Show again. Such an entry hides nothing; it takes the thing out of
    /// the ignored list until the next scan shows it.
    var asksBack: Bool { !hidesThing }
}

extension UrgencyTab {
    /// The title of the calm block of this tab when it has no thing (ruling
    /// R549). The line under it is the same for every tab.
    var emptyTitle: String {
        switch self {
        case .urgent: "Nothing urgent left."
        case .high: "Nothing left in High."
        case .low: "Nothing left in Low."
        }
    }
}

/// emptyTabLink gives the tab that the calm block of an empty tab links to
/// (ruling R549): the next less urgent tab with things, else the nearest
/// more urgent one with things, or nil when no tab has a thing. The more
/// urgent side takes the nearest tab too (the build's reading of R549, which
/// says only "the more urgent one"), so the link always goes one step at a
/// time.
func emptyTabLink(from shown: UrgencyTab, tabs: [UrgencyTab: [Thing.ID]]) -> UrgencyTab? {
    let all = UrgencyTab.allCases
    guard let at = all.firstIndex(of: shown) else { return nil }
    let hasThings = { (tab: UrgencyTab) in tabs[tab]?.isEmpty == false }
    return all[(at + 1)...].first(where: hasThings) ?? all[..<at].reversed().first(where: hasThings)
}
