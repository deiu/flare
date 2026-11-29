import Foundation

// The controller of "Check again" (check again design, sections 4 and 5;
// ruling R674). It runs the check through the scheduler, keeps what the pane
// says while the check runs and after it, and holds the result that stays in
// the pane when the update leaves the list. The names still say "card",
// because the pane took the held card of the old main view over whole. It
// decides nothing about "fixed": that is `checkOutcome`, from a done row of
// the check.

/// CheckState is what the pane of one update says about its check.
public enum CheckState: Equatable, Sendable {
    /// The check runs; `name` is the name of the thing that it checks. The
    /// old card said it in "Checking <name>…"; no view reads it now.
    case checking(name: String)
    /// `imagesLeft` is the count of Docker entries that still need action,
    /// for a check of the Docker group; nil for any other.
    case done(CheckOutcome, name: String, imagesLeft: Int?)
}

/// HeldCard is the result that a check keeps in the pane, whatever tab, all
/// clear or selection the new output gives, until the person presses
/// "Next", selects another row, changes the tab or the panel leaves (R674).
public struct HeldCard {
    /// The thing's ID after the check when it is still listed, else the ID
    /// at the press.
    public let id: Thing.ID
    /// The thing as the person saw it at the press.
    public let snapshot: Thing
    /// What the check said, which the pane shows and which decides whether
    /// `mainCard` gives the snapshot or the thing after the check.
    public let outcome: CheckOutcome
    /// The tab of the press. The result can move the shown tab or empty the
    /// list, and the panel keeps the tab where the person pressed, with its
    /// progress line, while the result is held (`panelTab`, R674).
    public let tab: UrgencyTab

    /// Makes the held result of one check.
    public init(id: Thing.ID, snapshot: Thing, outcome: CheckOutcome, tab: UrgencyTab) {
        self.id = id
        self.snapshot = snapshot
        self.outcome = outcome
        self.tab = tab
    }
}

/// cardTab gives the tab of the press while a check holds a result, else the
/// tab that the presenter shows (R674). It is the held part of `panelTab`,
/// which also keeps the tab of a check that still runs.
func cardTab(held: HeldCard?, shown: UrgencyTab) -> UrgencyTab {
    held?.tab ?? shown
}

/// drawsHeldCard says whether the panel in `state` draws the result that a
/// check holds. A fix can empty every tab, and the pane must still say
/// "Fixed" with "Next" in place of all clear (R674).
func drawsHeldCard(state: Screen.State, held: HeldCard?) -> Bool {
    guard held != nil else { return false }
    return state == .things || state == .allClear
}

/// mainCard gives the update that the pane shows now and its check result:
/// the held result first, else the thing of `stepperCurrent`, which is the
/// selected row of the pane (the name is that of the old stepper), with no
/// result (R674).
/// A fixed thing and one that left the list show as they were at the press,
/// because the new output no longer has them; any other result shows the
/// thing as the output after the check has it.
public func mainCard(
    held: HeldCard?, stepperCurrent: Thing.ID?, thing: (Thing.ID) -> Thing?
) -> (thing: Thing, outcome: CheckOutcome?)? {
    if let held {
        switch held.outcome {
        case .fixed, .leftList:
            return (held.snapshot, held.outcome)
        case .partly, .notFixed, .couldNotCheck:
            return (thing(held.id) ?? held.snapshot, held.outcome)
        }
    }
    if let id = stepperCurrent, let current = thing(id) {
        return (current, nil)
    }
    return nil
}

/// CheckController runs the checks of the panel and keeps what the pane says
/// about them. It is the one owner of that state, so the pane of an update,
/// its gone result and the entries of the Docker pane read the same result,
/// and the leave of the panel clears it in one place (R674).
@MainActor
public final class CheckController: ObservableObject {
    /// The result that the check keeps; nil when none.
    @Published public private(set) var held: HeldCard?
    @Published private var states: [Thing.ID: CheckState] = [:]
    /// The part time of the output that each ended check decided from, by
    /// the ID of its state. The gone result drops a result that an output
    /// listing the thing again made old (R734).
    private var decided: [Thing.ID: Date] = [:]

    private let checker: any CheckRequesting
    /// Counts the leaves of the panel (`clear`). A check that began before
    /// a leave and ends after it must not hold its result: the person left
    /// the panel, and the held result would show on their next open.
    private var closes = 0
    /// Counts the changes of `held`: each release (`dismissHeld`) and each
    /// hold. A check holds its result only when no change came while it
    /// ran: the person selected another row, changed the tab or ignored the
    /// update, or another check took the hold, and the result must not pull
    /// the pane back. Its state is still recorded, so the pane shows it when
    /// the update is selected (`panelShownCheck`).
    private var heldChanges = 0

    public init(checker: any CheckRequesting) {
        self.checker = checker
    }

    /// state gives the state of the check of the thing with this ID. A check
    /// of the Docker group is keyed by the ID of the entry that it checks
    /// (the group's main entry), as the held result is.
    public func state(for id: Thing.ID) -> CheckState? {
        states[id]
    }

    /// decidedAt gives `partTime(of:)` of the output that the ended check of
    /// this ID decided from, the time to compare with the last output that
    /// listed the thing (R734); nil while it runs and for a result with no
    /// output.
    public func decidedAt(for id: Thing.ID) -> Date? {
        decided[id]
    }

    /// check runs one check and keeps its result. `shownAt` is the time of the
    /// part of the output that showed the thing. With a `tab` the check comes
    /// from the action bar of the pane, so its result is held. With a `group`
    /// it follows `group.main`, and its state and held result are those of
    /// that entry;
    /// `after` gives the group as it shows once the result is applied, for
    /// the count of entries left.
    public func check(
        _ thing: Thing, shownAt: Date, tab: UrgencyTab?, group: ShownDockerGroup?,
        after: @escaping () -> ShownDockerGroup?
    ) async {
        let target = group?.main ?? thing
        let key = target.id
        // The scheduler would queue a second run for a second press, so the
        // controller refuses it, whatever the button does.
        if case .checking = states[key] { return }
        states[key] = .checking(name: target.name)
        decided[key] = nil
        let closesAtPress = closes
        let heldChangesAtPress = heldChanges
        let result = await checker.check(ScanArea.of(kind: target.kind))
        let (outcome, shownID) = checkOutcome(before: target, shownAt: shownAt, result: result)
        if case .output(let output) = result { decided[key] = output.partTime(of: target.kind) }
        let left = after()
        states[key] = .done(outcome, name: target.name, imagesLeft: group == nil ? nil : (left?.entries.count ?? 0))
        // A group check is held like any other check of the bar: the pane
        // keeps the entry that was checked (spec 4, R674).
        if let tab, closes == closesAtPress, heldChanges == heldChangesAtPress {
            held = HeldCard(id: shownID ?? target.id, snapshot: target, outcome: outcome, tab: tab)
            heldChanges += 1
        }
    }

    /// dismissHeld lets the pane show the selected row again ("Next", a row
    /// change, a tab change).
    public func dismissHeld() {
        held = nil
        heldChanges += 1
    }

    /// clear forgets every finished result and the held result, when the
    /// panel leaves. A check that still runs keeps its state.
    public func clear() {
        closes += 1
        held = nil
        states = states.filter { if case .checking = $0.value { true } else { false } }
        decided = decided.filter { states[$0.key] != nil }
    }
}
