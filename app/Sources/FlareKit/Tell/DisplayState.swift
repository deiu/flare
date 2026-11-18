import CoreGraphics

// macOS delivers a notification quietly to Notification Center, with no
// banner, while the display sleeps (the owner's `dndDisplaySleep`). A Mac in
// a maintenance wake (DarkWake) runs Flare's timers with the display off, so
// a run that recorded then told the person nothing. The gate of the Teller
// reads the display, and the app catches up when the display wakes (ruling
// R735). The lock screen does not count: with "Allow notifications when the
// screen is locked" on (the macOS default, and the owner's setting), macOS
// shows banners there. With it off, a notification on the lock screen goes
// to the list only, and Flare does not read that setting.

/// DisplayState says whether a display of the Mac is awake now. A protocol,
/// so that the tests can give a fake and never read the real displays.
@MainActor
public protocol DisplayState {
    /// True when the person can see a banner on at least one display.
    var isAwake: Bool { get }
}

/// SystemDisplay reads the online displays of the Mac with CoreGraphics.
public struct SystemDisplay: DisplayState {
    public init() {}

    public var isAwake: Bool {
        displaysAwake(readOnlineDisplays())
    }

    /// readOnlineDisplays gives the sleep state of each online display (a
    /// display that is connected, also when it sleeps), or nil when
    /// CoreGraphics gives an error.
    private func readOnlineDisplays() -> [Bool]? {
        var count: UInt32 = 0
        guard CGGetOnlineDisplayList(0, nil, &count) == .success else { return nil }
        var ids = [CGDirectDisplayID](repeating: 0, count: Int(count))
        guard CGGetOnlineDisplayList(count, &ids, &count) == .success else { return nil }
        // A display can go between the two calls, so the second count wins.
        return ids.prefix(Int(count)).map { CGDisplayIsAsleep($0) != 0 }
    }
}

/// displaysAwake decides from the sleep state of each online display, or nil
/// when the read failed. A failed read says awake: the gate reads the display
/// before every scan, so a read that always fails would else silence Flare
/// for good. A read that worked and found no awake display says asleep, also
/// with no display at all: a closed lid with no other display can give an
/// empty list in a maintenance wake, and nobody sees a banner then.
func displaysAwake(_ asleep: [Bool]?) -> Bool {
    guard let asleep else { return true }
    return asleep.contains(false)
}
