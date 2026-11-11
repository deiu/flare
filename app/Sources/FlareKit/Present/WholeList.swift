import Foundation

// The rules of the whole list of a tab and of the list of ignored things
// (popover redesign, spec 3.6 and 4.1; rulings R549 and R552). They hold no
// view code.

/// ReasonGroup is one group of the whole list: the things of a tab that
/// share one sign (R552).
struct ReasonGroup: Equatable {
    let sign: ReasonSign
    /// The engine's reason label of the first thing of the group, or "Not
    /// sure" for the group of things in doubt: that group mixes reason codes,
    /// so no one engine label fits it.
    let title: String
    let ids: [Thing.ID]
}

/// wholeListGroups groups the things of a tab by the code of their sign, in
/// the order in which each group first appears in the tab, so the list keeps
/// the engine's order of urgency (R552). The sign decides, not the reason
/// code, so a thing in doubt is in the "Not sure" group; a code that this app
/// does not know is a group of its own, titled with the engine's words.
func wholeListGroups(_ things: [Thing], docker: [Thing.ID: ShownDockerGroup] = [:]) -> [ReasonGroup] {
    var groups: [ReasonGroup] = []
    for thing in things {
        // The Docker group is signed by its main entry (ruling R571).
        let words = docker[thing.id]?.main ?? thing
        let sign = ReasonSign.of(words)
        if let at = groups.firstIndex(where: { $0.sign.code == sign.code }) {
            groups[at] = ReasonGroup(sign: groups[at].sign, title: groups[at].title, ids: groups[at].ids + [thing.id])
        } else {
            let title = sign.code == "not_sure" ? (sign.words ?? words.reason.label) : words.reason.label
            groups.append(ReasonGroup(sign: sign, title: title, ids: [thing.id]))
        }
    }
    return groups
}

/// IgnoredRow is one ignored thing of the list. A pending row is one that no
/// scan has applied yet: the person pressed Ignore and the app holds it.
struct IgnoredRow: Equatable, Identifiable {
    let id: Thing.ID
    let name, kind, location, when: String
    let byAgent: Bool
    let pending: Bool
}

/// ignoredRows gives the ignored things of one tab, or of every tab with a
/// nil `tab`, most urgent tab first (R549). The rows are those of the output
/// and the pending entries that hide their thing, the output first within a
/// tab. An entry that asks its thing back (Show again or Undo, not applied
/// yet) takes it out, also when the output still lists it, and a thing that
/// both name shows once, as the output has it.
func ignoredRows(output: [IgnoredThing], pending: [PendingIgnore], tab: UrgencyTab?) -> [IgnoredRow] {
    let askedBack = Set(pending.filter(\.state.asksBack).map(\.thingID))
    let fromOutput = output.filter { !askedBack.contains($0.id) }
    let listed = Set(fromOutput.map(\.id))
    var rows = fromOutput.map {
        IgnoredRow(
            id: $0.id, name: $0.name, kind: $0.kind, location: $0.location, when: $0.when, byAgent: $0.byAgent,
            pending: false)
    }
    var seen = listed
    for entry in pending where entry.state.hidesThing && seen.insert(entry.thingID).inserted {
        rows.append(
            IgnoredRow(
                id: entry.thingID, name: entry.name, kind: entry.kind, location: entry.location, when: entry.when,
                byAgent: false, pending: true))
    }
    if let tab {
        return rows.filter { UrgencyTab.of(when: $0.when) == tab }
    }
    // Filtering once per tab, in tab order, keeps the order inside a tab.
    return UrgencyTab.allCases.flatMap { tab in rows.filter { UrgencyTab.of(when: $0.when) == tab } }
}
