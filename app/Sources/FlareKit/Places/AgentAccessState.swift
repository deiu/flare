import Foundation

// Whether agent access is on, for the editor button of a repo (ruling R732).
// With Claude Desktop as the editor and access on, the button fills a prompt
// that asks for the Flare tools, so the button must know the access state.
// AgentModel knows it only after the Agent access tab has shown, so the
// popover keeps its own copy: the detail view of a repo reads it from the
// engine when it shows, and the app copies each change of the tab into it.
// Nothing reads it on a draw.

/// AgentAccessState is the last known agent access, for the popover.
@MainActor
public final class AgentAccessState: ObservableObject {
    /// True when the last read or the Agent access tab said that access is
    /// on. It starts off, so the button opens the folder, as it did before
    /// R732, until a read says otherwise.
    @Published public private(set) var on = false

    private let runner: any SettingsRunning
    /// The number of changes from the tab, so a read that started before
    /// one can tell that its answer is older.
    private var changes = 0

    public init(runner: some SettingsRunning) {
        self.runner = runner
    }

    /// refresh reads the access with `flare-engine settings`, which takes
    /// no lock and writes nothing. A read that fails gives off: the button
    /// then opens the folder, which needs no access. A read that a change of
    /// the tab passed changes nothing, because its answer is older than what
    /// the tab stored. A cancelled read changes nothing either: its view went
    /// away, and the runner ends a cancelled read as a failure, which would
    /// read as off.
    public func refresh() async {
        let started = changes
        let result = await runner.settings()
        guard !Task.isCancelled, changes == started else { return }
        if case .success(let settings) = result {
            on = settings.agentAccess
        } else {
            on = false
        }
    }

    /// set takes the access that the Agent access tab shows after a read or
    /// a change, so the button follows the tab at once.
    public func set(_ value: Bool) {
        changes += 1
        on = value
    }
}
