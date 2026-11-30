/// waitForPanel waits until `shows` says that Flare's panel shows, with
/// `pause` between two checks, at most `maxPauses` pauses, and says whether
/// the panel showed. `MenuBarController` uses it for a show before the menu
/// bar item has its place (the pending show and its retry, R794). Before
/// plan Task 11 the open of the Health tab of Settings after a click on
/// "Flare cannot see" used it too; that click now shows the status view of
/// the panel, which needs no wait.
@MainActor
public func waitForPanel(shows: () -> Bool, pause: () async -> Void, maxPauses: Int = 20) async -> Bool {
    for _ in 0..<maxPauses {
        if shows() { return true }
        await pause()
    }
    return shows()
}
