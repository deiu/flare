import Foundation
import Testing

@testable import FlareKit

// The version line of the About tab (owner request of 2026-11-11). Only
// scripts/build-app.sh writes the version keys, so the tab must also read a
// bundle with none, or with empty ones, and never show an empty line.

@Test(arguments: [
    ("same build", ["CFBundleShortVersionString": "0.1.0", "CFBundleVersion": "0.1.0"], "Version 0.1.0"),
    ("other build", ["CFBundleShortVersionString": "0.1.0", "CFBundleVersion": "412"], "Version 0.1.0 (412)"),
    ("no build", ["CFBundleShortVersionString": "0.1.0"], "Version 0.1.0"),
    ("empty build", ["CFBundleShortVersionString": "0.1.0", "CFBundleVersion": " "], "Version 0.1.0"),
    ("build only", ["CFBundleVersion": "412"], AboutTab.noVersion),
    ("no info", nil, AboutTab.noVersion),
] as [(String, [String: String]?, String)])
func theVersionLineFollowsTheBundleKeys(row: String, info: [String: String]?, want: String) {
    #expect(versionLine(info) == want, "\(row)")
}

// The data sources of the About pane (R702): the first three show, the rest
// fold under one row, and no source is lost between the two.

@Test func theAboutPaneListsEverySourceOnce() {
    let shown = AboutSources.shown
    let folded = AboutSources.folded
    #expect(shown.count >= 3)
    #expect(Set((shown + folded).map(\.name)) == Set(DataSources.all.map(\.name)))
    #expect((shown + folded).count == DataSources.all.count)
    #expect(AboutSources.moreWords == "\(folded.count) more sources")
}

@Test func noCreditedSourceIsBehindTheFold() {
    #expect(!AboutSources.folded.isEmpty)
    for source in AboutSources.folded {
        #expect(!source.creditInView, "\(source.name): its credit is behind the fold")
    }
}

@Test func aCreditThatMustShowIsOpen() {
    let creditSources = DataSources.all.filter(\.creditInView)
    #expect(!creditSources.isEmpty)
    for source in creditSources {
        #expect(AboutSources.startsOpen(source), "\(source.name): its credit is behind a click")
    }
    // A source with no such need stays closed, so the pane is short.
    for source in DataSources.all where !source.creditInView {
        #expect(!AboutSources.startsOpen(source), "\(source.name)")
    }
}

// A license that asks for credit, a copyright line or its own text where the
// data is used must have its source open, so a source added later with such
// a license is not left folded by mistake.
@Test func aLicenseThatAsksForCreditMarksItsSource() {
    let asks = ["CC BY", "MIT", "Apache", "Terms of Use"]
    for source in DataSources.all {
        let needs = source.license.map { license in asks.contains { license.contains($0) } } ?? false
        if needs { #expect(source.creditInView, "\(source.name): \(source.license ?? "")") }
    }
}
