import Combine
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
    func checkForUpdates() { checks += 1 }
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

@MainActor
@Test func theLineShowsAFoundVersionUntilTheSessionEnds() {
    let driver = FakeDriver()
    let model = UpdateModel(driver: driver)
    #expect(model.isOn)
    #expect(model.ready == nil)
    model.found(version: "0.3.0")
    #expect(model.ready == "0.3.0")
    model.update()
    #expect(driver.checks == 1)
    model.sessionEnded()
    #expect(model.ready == nil)
    model.checkNow()
    #expect(driver.checks == 2)
    model.automaticallyChecks = false
    #expect(!driver.automaticallyChecks)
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

@Test func theReadyLineSaysTheVersion() {
    #expect(UpdateWords.ready("0.3.0") == "Flare 0.3.0 is ready.")
}
