// swift-tools-version: 6.2

// The app is a Swift package and not an Xcode project (app stages design,
// section 3), so `swift build` and `swift test` work from the terminal and
// the diff of a change is plain text. scripts/build-app.sh makes the bundle.
import PackageDescription

let package = Package(
    name: "Flare",
    // The owner's Mac runs macOS 26; the app needs nothing older.
    platforms: [.macOS(.v26)],
    products: [
        .executable(name: "Flare", targets: ["Flare"]),
    ],
    targets: [
        // FlareKit holds everything that a unit test can reach: the model,
        // the engine runner, the presenter and the views. The executable
        // keeps only the SwiftUI entry point.
        .target(name: "FlareKit"),
        .executableTarget(name: "Flare", dependencies: ["FlareKit"]),
        // FlareIcon draws the app icon files for scripts/make-app-icon.sh.
        // It is not in the bundle; the bundle carries the committed .icns.
        .executableTarget(name: "FlareIcon", dependencies: ["FlareKit"]),
        .testTarget(
            name: "FlareKitTests",
            dependencies: ["FlareKit"],
            // .copy keeps the Fixtures folder as it is, so a test finds a
            // fixture by its folder and name.
            resources: [.copy("Fixtures")]
        ),
    ]
)
