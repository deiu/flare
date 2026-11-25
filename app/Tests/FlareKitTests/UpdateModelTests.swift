import Combine
import Foundation
import Testing

@testable import FlareKit

// The update model sits behind a protocol, so these tests never link Sparkle
// (R678). A local build has neither update key and must show no update
// line and no controls (R677).

/// FakeDriver stands in for Sparkle's updater.
@MainActor
private final class FakeDriver: UpdateDriving {
    var automaticallyChecks = true
    var canCheck = true
    var checks = 0
    var probes = 0
    func checkForUpdates() { checks += 1 }
    func probe() { probes += 1 }
}

/// FakeTell stands in for `Teller.tell`. It gives the listed results in
/// turn, then `.told`, and keeps each post.
@MainActor
private final class FakeTell {
    var results: [Teller.TellResult]
    var posts: [NotificationContent] = []

    init(_ results: [Teller.TellResult] = []) { self.results = results }

    func tell(_ content: NotificationContent) async -> Teller.TellResult {
        posts.append(content)
        return results.isEmpty ? .told : results.removeFirst()
    }
}

/// withDefaults gives a test its own defaults domain and removes it after,
/// so no test reads what another one wrote.
@MainActor
private func withDefaults(_ body: (UserDefaults) async throws -> Void) async rethrows {
    let name = "flare.tests.update.\(UUID().uuidString)"
    let defaults = UserDefaults(suiteName: name)!
    defer { defaults.removePersistentDomain(forName: name) }
    try await body(defaults)
}

@Test(arguments: [
    ("no info", nil, false),
    ("only the feed", ["SUFeedURL": "https://example.com/appcast.xml"], false),
    ("only the key", ["SUPublicEDKey": "abc"], false),
    ("an http feed", ["SUFeedURL": "http://example.com/appcast.xml", "SUPublicEDKey": "abc"], false),
    ("an empty key", ["SUFeedURL": "https://example.com/appcast.xml", "SUPublicEDKey": "  "], false),
    ("both keys", ["SUFeedURL": "https://example.com/appcast.xml", "SUPublicEDKey": "abc"], true),
] as [(String, [String: String]?, Bool)])
func updatesAreOffWithoutBothKeys(name: String, info: [String: String]?, on: Bool) {
    #expect(UpdateKeys.enabled(info) == on, "\(name)")
}

// A probe that finds no update clears the line: the person installed the
// update, or skipped it (spec Part 1, point 1).
@MainActor
@Test func noneFoundClearsTheLine() {
    let model = UpdateModel(driver: FakeDriver())
    model.found(version: "0.5.0")
    #expect(model.ready == "0.5.0")
    model.noneFound()
    #expect(model.ready == nil)
}

// The end of a session that the person started asks for a probe at once,
// and only that probe moves the line: a dismissed window leaves the update
// as it was (spec Part 1, point 1, R791).
@MainActor
@Test func theEndOfASessionProbesAtOnceAndKeepsTheLine() {
    let driver = FakeDriver()
    let model = UpdateModel(driver: driver)
    model.found(version: "0.5.0")
    model.sessionEnded()
    #expect(driver.probes == 1)
    #expect(model.ready == "0.5.0")
}

// "Update" starts a check that the person starts, which reads the appcast
// again and so offers the newest version, not the one that a probe found.
@MainActor
@Test func updateStartsACheckThatThePersonStarts() {
    let driver = FakeDriver()
    let model = UpdateModel(driver: driver)
    model.found(version: "0.5.0")
    model.update()
    #expect(driver.checks == 1)
    #expect(driver.probes == 0)
}

@MainActor
@Test func theModelSaysWhenTheDriverCanNoLongerCheck() {
    let driver = FakeDriver()
    let model = UpdateModel(driver: driver)
    var published = 0
    let watch = model.objectWillChange.sink { published += 1 }
    driver.canCheck = false
    model.canCheckChanged()
    #expect(!model.canCheck)
    #expect(published == 1)
    watch.cancel()
}

@MainActor
@Test func aModelWithNoDriverShowsNothing() {
    let model = UpdateModel(driver: nil)
    #expect(!model.isOn)
    model.found(version: "0.3.0")
    #expect(model.ready == nil)
    #expect(!model.automaticallyChecks)
}

// The gear item's VoiceOver hint says what the update line and the
// notification say, so the person hears the same words (R791).
@Test func theReadyLineSaysTheVersion() {
    #expect(UpdateWords.ready("0.3.0") == "Flare 0.3.0 is available.")
}

// A probe runs each hour, so the same version is found each hour; only the
// first find posts (spec anti-goal: no notification each hour for one
// version). The words are the spec's.
@MainActor
@Test func aFoundVersionIsAnnouncedOnce() async {
    await withDefaults { defaults in
        let tell = FakeTell()
        let model = UpdateModel(
            driver: FakeDriver(), announcer: UpdateAnnouncer(tell: tell.tell, withdraw: { _ in }, defaults: defaults))
        model.found(version: "0.5.0")
        await eventually("the first post") { tell.posts.count == 1 }
        await eventually("the record") { defaults.string(forKey: UpdateAnnouncer.key) == "0.5.0" }
        model.found(version: "0.5.0")
        await settle()
        #expect(tell.posts.count == 1)
        let post = tell.posts[0]
        #expect(post.id == "update")
        #expect(post.thread == "update")
        #expect(post.kind == .update)
        #expect(post.title == "Flare 0.5.0 is available")
        #expect(post.body == "Click to update.")
        #expect(post.target == .update)
    }
}

@MainActor
@Test func aNewerVersionIsAnnouncedAgain() async {
    await withDefaults { defaults in
        let tell = FakeTell()
        let model = UpdateModel(
            driver: FakeDriver(), announcer: UpdateAnnouncer(tell: tell.tell, withdraw: { _ in }, defaults: defaults))
        model.found(version: "0.5.0")
        await eventually("the record of 0.5.0") { defaults.string(forKey: UpdateAnnouncer.key) == "0.5.0" }
        model.found(version: "0.6.0")
        await eventually("the record of 0.6.0") { defaults.string(forKey: UpdateAnnouncer.key) == "0.6.0" }
        #expect(tell.posts.map(\.title) == ["Flare 0.5.0 is available", "Flare 0.6.0 is available"])
    }
}

// The gate dropped the post (the switch "Notifications" was off, or macOS
// said no), so the version is not recorded and the next probe posts it
// (spec Part 1, point 2, R791).
@MainActor
@Test func aMissedPostIsTriedAtTheNextFind() async {
    await withDefaults { defaults in
        let tell = FakeTell([.missed])
        let model = UpdateModel(
            driver: FakeDriver(), announcer: UpdateAnnouncer(tell: tell.tell, withdraw: { _ in }, defaults: defaults))
        model.found(version: "0.5.0")
        await eventually("the missed post") { tell.posts.count == 1 }
        await settle()
        #expect(defaults.string(forKey: UpdateAnnouncer.key) == nil)
        model.found(version: "0.5.0")
        await eventually("the second post") { tell.posts.count == 2 }
        await eventually("the record") { defaults.string(forKey: UpdateAnnouncer.key) == "0.5.0" }
    }
}

// A post that waits for the display counts as told, as the Teller says for
// every held post (R735), so the next find does not post it again.
@MainActor
@Test func aHeldPostCountsAsAnnounced() async {
    await withDefaults { defaults in
        let tell = FakeTell([.held])
        let model = UpdateModel(
            driver: FakeDriver(), announcer: UpdateAnnouncer(tell: tell.tell, withdraw: { _ in }, defaults: defaults))
        model.found(version: "0.5.0")
        await eventually("the record") { defaults.string(forKey: UpdateAnnouncer.key) == "0.5.0" }
        model.found(version: "0.5.0")
        await settle()
        #expect(tell.posts.count == 1)
    }
}

// A check that the person starts shows the version in Sparkle's window, so
// the probe at the end of that session must not post it; the line still
// shows it (spec Part 1, point 2, R791).
@MainActor
@Test func aVersionThatThePersonSawIsNotAnnounced() async {
    await withDefaults { defaults in
        let tell = FakeTell()
        let model = UpdateModel(
            driver: FakeDriver(), announcer: UpdateAnnouncer(tell: tell.tell, withdraw: { _ in }, defaults: defaults))
        model.seen(version: "0.5.0")
        model.found(version: "0.5.0")
        await settle()
        #expect(tell.posts.isEmpty)
        #expect(model.ready == "0.5.0")
        // A newer version that the person did not see still posts.
        model.found(version: "0.6.0")
        await eventually("the post of 0.6.0") { tell.posts.count == 1 }
    }
}

// Flare's notifications stay on screen (R790), so the notification of a
// version would stay after the person installed it, and a click on it would
// show "You're up to date". A probe that finds no version removes it, and
// the first probe after the relaunch into the new version is such a probe.
// The record stays, so the same version is never announced again.
@MainActor
@Test func aProbeThatFindsNoVersionRemovesTheUpdateNotification() async {
    await withDefaults { defaults in
        let notifier = FakeNotifier(.allowed)
        let teller = Teller(notifier: notifier, display: FakeDisplay(awake: true), clock: TestClock())
        let model = UpdateModel(
            driver: FakeDriver(),
            announcer: UpdateAnnouncer(tell: teller.tell, withdraw: teller.withdraw, defaults: defaults))
        model.found(version: "0.5.0")
        await eventually("the post") { notifier.posted.count == 1 }
        #expect(notifier.removed.isEmpty)
        model.noneFound()
        #expect(notifier.removed == ["update"])
        #expect(defaults.string(forKey: UpdateAnnouncer.key) == "0.5.0")
    }
}

// The first start of this build takes the value of Sparkle's own switch
// from the defaults, and only while the probe switch has no value. Sparkle's
// getter would read the bundle, whose key is now false, so a person who
// never touched the switch would lose the checks (R791).
@Test(arguments: [
    ("never touched", nil, nil, true),
    ("Sparkle on", true, nil, true),
    ("Sparkle off", false, nil, false),
    ("already copied", true, false, false),
] as [(String, Bool?, Bool?, Bool)])
func theProbeSwitchKeepsTheValueThatSparkleHeld(name: String, sparkle: Bool?, probe: Bool?, on: Bool) {
    let suite = "flare.tests.update.\(UUID().uuidString)"
    let defaults = UserDefaults(suiteName: suite)!
    defer { defaults.removePersistentDomain(forName: suite) }
    if let sparkle { defaults.set(sparkle, forKey: "SUEnableAutomaticChecks") }
    if let probe { defaults.set(probe, forKey: UpdateProbeSwitch.key) }
    #expect(UpdateProbeSwitch.isOn(in: defaults) == on, "\(name)")
    // The driver turns Sparkle's own checks off at each start; the copied
    // value stays.
    defaults.set(false, forKey: "SUEnableAutomaticChecks")
    #expect(UpdateProbeSwitch.isOn(in: defaults) == on, "\(name), next start")
}
