/// The provider holds its client lock while changing the policy or taking
/// snapshots. A policy change, the replay and the recipients of a push must
/// agree on the same owner, even if a verdict is still in flight.
package final class ProviderSession {
    private let events = EventRingBuffer()
    private var pendingCount = 0
    private var detector = DestinationDetector()
    private var engine: FilterEngine?

    package init() {}

    /// A saved configuration alone cannot prove macOS accepted the filter.
    package var ready = false
    package var policy: FilterPolicy? {
        didSet {
            if oldValue?.ownerUID != policy?.ownerUID {
                events.clear()
                pendingCount = 0
                // A callback may still hold the previous engine. Give the
                // next owner fresh storage that callback cannot write to.
                detector = DestinationDetector()
            }
            engine = policy.map { FilterEngine(policy: $0, detector: detector) }
        }
    }

    package var activeEngine: FilterEngine? { ready ? engine : nil }
    package var activePolicy: FilterPolicy? { activeEngine?.policy }

    package func status(for uid: UInt32) -> ProviderStatusAck? {
        guard let policy = activePolicy, policy.ownerUID == uid else { return nil }
        return ProviderStatusAck(running: true, policy: policy, events: events.snapshot())
    }

    /// Only the first pending event schedules delivery. A burst cannot
    /// build an unbounded dispatch queue while the app is busy or absent.
    package func record(_ event: LiveNetworkEvent, under evaluated: FilterPolicy) -> Bool {
        guard activePolicy == evaluated else { return false }
        events.append(event)
        pendingCount = min(pendingCount + 1, FilterConstants.maxBufferedEvents)
        return pendingCount == 1
    }

    package func takePending() -> ArraySlice<LiveNetworkEvent> {
        defer { pendingCount = 0 }
        return events.snapshot().suffix(pendingCount)
    }
}
