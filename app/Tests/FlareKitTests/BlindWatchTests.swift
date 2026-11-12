import Foundation
import Testing

@testable import FlareKit

// The app's "Flare cannot see" alert (ruling R186). A wrong branch alerts a
// person whose Mac was only off for days (plan Review Focus 6), alerts with
// no scan ever known, alerts twice in one episode, or never alerts again
// after the first episode.

/// BlindStep is one event that the watch sees, at a number of hours after a
/// fixed start.
private enum BlindStep: Sendable {
    /// A scan output, or the saved output of `last`, made at this hour.
    case output(Double)
    /// A failed or locked scan at this hour.
    case failure(Double)
    /// What macOS says about Flare's notifications from now on.
    case permission(NotifyPermission)
    /// Whether macOS refuses the posts from now on.
    case failPosts(Bool)
    /// Flare's own switch "Notifications" from now on (R669).
    case switchOn(Bool)
    /// The app quits and starts again: a new watch on the same store.
    case relaunch
}

/// BlindRow is one sequence of events and the whole days of each alert that
/// it must post, in order.
private struct BlindRow: Sendable, CustomTestStringConvertible {
    let name: String
    let steps: [BlindStep]
    let want: [Int]
    var testDescription: String { name }
}

/// hour gives the time `h` hours after a fixed start.
private func hour(_ h: Double) -> Date {
    Date(timeIntervalSince1970: 1_793_000_000 + h * 3600)
}

@MainActor
@Test(arguments: [
    // 72 hours is the engine's `blindAfter`: the first failure is 21 hours
    // old here, but the last good scan is only 71 hours old.
    BlindRow(
        name: "a last good scan 71 hours old gives none",
        steps: [.output(0), .failure(50), .failure(71)], want: []),
    // 12 hours is the engine's `blindConfirm`: the first failure only
    // starts the wait. The alert comes once per episode.
    BlindRow(
        name: "a failure 11 hours after the first gives none",
        steps: [.output(0), .failure(73), .failure(84)], want: []),
    BlindRow(
        name: "the first failure waits 12 hours, then one alert",
        steps: [.output(0), .failure(73), .failure(85), .failure(100)], want: [3]),
    // A newer output ends the episode, so the wait of 12 hours starts again
    // from the next failure.
    BlindRow(
        name: "an output ends the wait of an earlier failure",
        steps: [.output(0), .failure(73), .output(80), .failure(152)], want: []),
    BlindRow(
        name: "a new output starts a new episode that alerts again",
        steps: [.output(0), .failure(73), .failure(85), .output(90), .failure(163), .failure(190)],
        want: [3, 4]),
    // The wait of 12 hours starts at the first failure that finds the last
    // good scan 72 hours old. An older failure, before the Mac was off for
    // days, must not let the first scan after wake alert at once.
    BlindRow(
        name: "the wait starts at the first failure after 72 hours",
        steps: [.output(0), .failure(1), .failure(110), .failure(122)], want: [5]),
    // Plan Review Focus 6: the Mac was off for 5 days, and the first scan
    // after launch succeeds. `last` gives the same old time at each launch.
    BlindRow(
        name: "a Mac that was off for days and then scans gives none",
        steps: [.output(-120), .relaunch, .output(-120), .output(0), .failure(1), .failure(14)], want: []),
    // Doubt gives no alarm: with no output ever, the watch cannot say how
    // long Flare has been blind.
    BlindRow(
        name: "no last good scan ever gives none",
        steps: [.failure(0), .failure(100), .failure(200)], want: []),
    // `last` gives the same time at each launch. Only a newer output ends
    // the episode, or an app that relaunches more often than every 12
    // hours would never alert.
    BlindRow(
        name: "a relaunch keeps the first failure",
        steps: [.output(-96), .failure(0), .relaunch, .output(-96), .failure(12)], want: [4]),
    // The permission is read again right before the post, and an alert that
    // could not show is not given for the episode: it comes at a later
    // failure, with the days of that time.
    BlindRow(
        name: "an alert without permission is not given and comes later",
        steps: [.output(0), .failure(73), .permission(.denied), .failure(85), .permission(.allowed), .failure(97)],
        want: [4]),
    // R669: with Flare's own switch off, the alert does not show; it
    // comes at a failure after the switch is on again.
    BlindRow(
        name: "an alert with the switch off is not given and comes later",
        steps: [.output(0), .failure(73), .switchOn(false), .failure(85), .switchOn(true), .failure(97)],
        want: [4]),
    BlindRow(
        name: "an alert that macOS refused comes later",
        steps: [.output(0), .failure(73), .failPosts(true), .failure(85), .failPosts(false), .failure(97)],
        want: [4]),
])
private func theBlindWatchAlertsOncePerEpisode(row: BlindRow) async {
    let store = DictStore()
    let notifier = FakeNotifier(.allowed)
    // The teller's permission timer waits on a clock that never moves, so
    // only the fake's answer counts.
    let teller = Teller(notifier: notifier, clock: TestClock())
    var watch = BlindWatch(store: store, teller: teller)
    for step in row.steps {
        switch step {
        case .output(let h): watch.sawOutput(generated: hour(h))
        case .failure(let h): await watch.scanFailed(at: hour(h))
        case .permission(let permission): notifier.current = permission
        case .failPosts(let fail): notifier.failPosts = fail
        case .switchOn(let on): teller.setSwitch(on)
        case .relaunch: watch = BlindWatch(store: store, teller: teller)
        }
    }
    #expect(notifier.posted == row.want.map { blindNotification(days: $0) })
}

// A second failure can come while the first alert waits for macOS to say
// the permission (up to 10 seconds, ruling R210). It must not post a second
// alert of the same episode.
@MainActor
@Test func aFailureDuringTheAlertPostsNoSecondAlert() async {
    let store = DictStore()
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    let watch = BlindWatch(store: store, teller: teller)
    watch.sawOutput(generated: hour(0))
    await watch.scanFailed(at: hour(73))
    let gate = Gate()
    notifier.permissionGate = gate
    var done = 0
    for _ in 0..<2 {
        Task {
            await watch.scanFailed(at: hour(85))
            done += 1
        }
    }
    await settle()
    gate.open()
    await eventually("both failures") { done == 2 }
    #expect(notifier.posted == [blindNotification(days: 3)])
}

// An output can come while the alert waits for macOS to say the permission.
// That output ends the episode, so the alert of the old episode must not
// show.
@MainActor
@Test func anOutputDuringTheAlertStopsIt() async {
    let store = DictStore()
    let notifier = FakeNotifier(.allowed)
    let teller = Teller(notifier: notifier, clock: TestClock())
    let watch = BlindWatch(store: store, teller: teller)
    watch.sawOutput(generated: hour(0))
    await watch.scanFailed(at: hour(73))
    let gate = Gate()
    notifier.permissionGate = gate
    var done = false
    Task {
        await watch.scanFailed(at: hour(85))
        done = true
    }
    await settle()
    watch.sawOutput(generated: hour(84))
    gate.open()
    await eventually("the failure") { done }
    #expect(notifier.posted.isEmpty)
}
