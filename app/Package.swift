// swift-tools-version: 6.1

// The app is a Swift package and not an Xcode project (app stages design,
// section 3), so `swift build` and `swift test` work from the terminal and
// the diff of a change is plain text. scripts/build-app.sh makes the bundle.
import PackageDescription

let package = Package(
    name: "Flare",
    // The owner's Macs run macOS 15 and macOS 26 (owner decision of
    // 2026-11-09), so the app builds with Swift 6.1 and runs on macOS 15
    // and later.
    platforms: [.macOS(.v15)],
    products: [
        .executable(name: "Flare", targets: ["Flare"]),
    ],
    targets: [
        // FlareKit holds everything that a unit test can reach: the model,
        // the engine runner, the presenter and the views. The executable
        // keeps only the SwiftUI entry point.
        .target(name: "FlareKit"),
        .executableTarget(name: "Flare", dependencies: ["FlareKit"]),
        .testTarget(
            name: "FlareKitTests",
            dependencies: ["FlareKit"],
            // .copy keeps the Fixtures folder as it is, so a test finds a
            // fixture by its folder and name.
            resources: [.copy("Fixtures")]
        ),
    ]
)
