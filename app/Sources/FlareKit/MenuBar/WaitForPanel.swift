/// waitForPanel waits until `shows` says that Flare's panel shows, with
/// `pause` between two checks, at most `maxPauses` pauses, and says whether
/// the panel showed. A click on "Flare cannot see" asks for the Health tab
/// and then opens the panel a turn later, so the view of the panel can see
/// the request before the panel shows. Settings must open after the panel
/// shows: the open closes the panel first (R765), and a panel that opens
/// after that would cover the Settings window. When the panel never shows (the
/// menu bar icon had no place on a screen, R794), the caller still opens
/// Settings after the bound, but only when the view of the panel exists.
/// Before the first show no view exists, so the request waits for the next
/// open.
@MainActor
public func waitForPanel(shows: () -> Bool, pause: () async -> Void, maxPauses: Int = 20) async -> Bool {
    for _ in 0..<maxPauses {
        if shows() { return true }
        await pause()
    }
    return shows()
}
