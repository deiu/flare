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
    ("no release yet", ["CFBundleShortVersionString": "0.0.0", "CFBundleVersion": "873"], "Development build (873)"),
    ("no release and no build", ["CFBundleShortVersionString": "0.0.0"], AboutTab.noVersion),
    ("no info", nil, AboutTab.noVersion),
] as [(String, [String: String]?, String)])
func theVersionLineFollowsTheBundleKeys(row: String, info: [String: String]?, want: String) {
    #expect(versionLine(info) == want, "\(row)")
}
