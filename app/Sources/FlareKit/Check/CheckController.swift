import Foundation

// The controller of "Check again" (check again design, sections 4 and 5;
// ruling R674). It runs the check through the scheduler, keeps what the card
// says while the check runs and after it, and holds the card that stays in
// the main view when the thing leaves the list. It decides nothing about
// "fixed": that is `checkOutcome`, from a done row of the check.

/// CheckState is what the card of one thing says about its check.
public enum CheckState: Equatable, Sendable {
    /// The check runs; `name` is the name that the "Checking <name>…" line says.
    case checking(name: String)
    /// `imagesLeft` is the count of Docker entries that still need action,
    /// for a check from the group card; nil for any other.
    case done(CheckOutcome, name: String, imagesLeft: Int?)
}

/// HeldCard is the card that a check keeps in the main view, whatever tab,
/// all clear view or step the new output gives, until the person presses
/// "Next", steps, changes the tab or closes the popover (R674).
public struct HeldCard {
    /// The thing's ID after the check when it is still listed, else the ID
    /// at the press.
    public let id: Thing.ID
    /// The thing as the person saw it at the press.
    public let snapshot: Thing
    /// What the check said, which the card shows and which decides whether
    /// `mainCard` gives the snapshot or the thing after the check.
    public let outcome: CheckOutcome
    /// The tab of the press. The result can move the shown tab or empty the
    /// list, and the held card keeps the label and the progress line of the
    /// tab where the person pressed (R674).
    public let tab: UrgencyTab

    /// Makes the held card of one check result.
    public init(id: Thing.ID, snapshot: Thing, outcome: CheckOutcome, tab: UrgencyTab) {
        self.id = id
        self.snapshot = snapshot
        self.outcome = outcome
        self.tab = tab
    }
}

/// cardTab gives the tab whose name the tab bar, the card label and the
/// progress line of the main view use: the tab of the press while a check
/// holds a card, else the tab that the presenter shows (R674).
func cardTab(held: HeldCard?, shown: UrgencyTab) -> UrgencyTab {
    held?.tab ?? shown
}

/// drawsHeldCard says whether the main view in `state` draws the card that a
/// check holds. A fix can empty the whole list, and the card must still say
/// "Fixed" with "Next" above the all clear view (R674).
func drawsHeldCard(state: Screen.State, held: HeldCard?) -> Bool {
    guard held != nil else { return false }
    return state == .things || state == .allClear
}

/// stepHeldCard says what a step of the card does while a check may hold it
/// (R674, R704): the arrows on the top line and the arrow keys. Every step
/// lets the held card go (`dismiss`), also with no card held, because a
/// release counts as a change of the held card, and a check that still runs
/// must not pull its card back after the person moved on. The stepper moves
/// (`step`) only when no card is held or the held card is the stepper's
/// card, that is a result that keeps its thing in the list. A fixed card and
/// one that left the list are not: the stepper already shows the next thing,
/// so the step only lets go.
func stepHeldCard(held: HeldCard?, stepperCurrent: Thing.ID?) -> (dismiss: Bool, step: Bool) {
    (dismiss: true, step: held == nil || held?.id == stepperCurrent)
}

/// mainCard gives the card that the main view shows now and its check result:
/// the held card first, else the stepper's thing with no result (R674).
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

/// CheckController runs the checks of the popover and keeps what the cards
/// say about them. It is the one owner of that state, so the card, the detail
/// view and the `gone` view of one thing read the same result, and the
/// popover closing clears it in one place (R674).
@MainActor
public final class CheckController: ObservableObject {
    /// The card that the check keeps; nil when none.
    @Published public private(set) var held: HeldCard?
    @Published private var states: [Thing.ID: CheckState] = [:]

    private let checker: any CheckRequesting
    /// Counts the closes of the popover (`clear`). A check that began before
    /// a close and ends after it must not hold a card: the person left the
    /// popover, and the held card would show on their next open.
    private var closes = 0
    /// Counts the changes of `held`: each release (`dismissHeld`) and each
    /// hold. A check holds its card only when no change came while it ran:
    /// the person stepped, changed the tab or ignored a card, or another
    /// check took the card, and the result must not pull the card back.
    /// Its state is still recorded for the detail view.
    private var heldChanges = 0

    public init(checker: any CheckRequesting) {
        self.checker = checker
    }

    /// state gives the state of the check of the thing with this ID. A check
    /// from the Docker group card is keyed by the ID of the entry that it
    /// checks (the group's main entry), as the held card is.
    public func state(for id: Thing.ID) -> CheckState? {
        states[id]
    }

    /// check runs one check and keeps its result. `shownAt` is the time of the
    /// part of the output that showed the thing. With a `tab` the check comes
    /// from a card, so its result is held. With a `group` it follows
    /// `group.main`, and its state and held card are those of that entry;
    /// `after` gives the group as it shows once the result is applied, for
    /// the count of entries left. It gives false for a press that it refused
    /// because a check of the same thing still runs, so the caller does not
    /// treat that press as a check that ended (FixStarts, R704).
    @discardableResult
    public func check(
        _ thing: Thing, shownAt: Date, tab: UrgencyTab?, group: ShownDockerGroup?,
        after: @escaping () -> ShownDockerGroup?
    ) async -> Bool {
        let target = group?.main ?? thing
        let key = target.id
        // The scheduler would queue a second run for a second press, so the
        // controller refuses it, whatever the button does.
        if case .checking = states[key] { return false }
        states[key] = .checking(name: target.name)
        let closesAtPress = closes
        let heldChangesAtPress = heldChanges
        let result = await checker.check(ScanArea.of(kind: target.kind))
        let (outcome, shownID) = checkOutcome(before: target, shownAt: shownAt, result: result)
        let left = after()
        states[key] = .done(outcome, name: target.name, imagesLeft: group == nil ? nil : (left?.entries.count ?? 0))
        // A group check is held like any card check: the card keeps the
        // entry that was checked, and "Next" shows the group's next
        // entry with no result (spec 4, R674).
        if let tab, closes == closesAtPress, heldChanges == heldChangesAtPress {
            held = HeldCard(id: shownID ?? target.id, snapshot: target, outcome: outcome, tab: tab)
            heldChanges += 1
        }
        return true
    }

    /// dismissHeld lets the main view show the stepper's card again ("Next
    /// thing", a step, a tab change).
    public func dismissHeld() {
        held = nil
        heldChanges += 1
    }

    /// clear forgets every finished result and the held card, when the
    /// popover closes. A check that still runs keeps its state.
    public func clear() {
        closes += 1
        held = nil
        states = states.filter { if case .checking = $0.value { true } else { false } }
    }
}
