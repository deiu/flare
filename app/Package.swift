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
    // Sparkle checks for and installs app updates in a release build
    // (release design, section 5). It is pinned to one exact version, so a
    // resolve never brings in code that nobody read (R678).
    dependencies: [
        .package(url: "https://github.com/sparkle-project/Sparkle", exact: "2.6.4"),
    ],
    targets: [
        // FlareKit holds everything that a unit test can reach: the model,
        // the engine runner, the presenter and the views. The executable
        // keeps only the SwiftUI entry point.
        .target(name: "FlareKit"),
        // Only the executable links Sparkle; FlareKit reaches it through
        // UpdateDriving, so FlareKit and the test bundle never link it (R678).
        // scripts/build-app.sh puts Sparkle.framework in Contents/Frameworks,
        // and the rpath lets the binary find it there.
        .executableTarget(
            name: "Flare",
            dependencies: [
                "FlareKit",
                .product(name: "Sparkle", package: "Sparkle"),
            ],
            linkerSettings: [
                .unsafeFlags(["-Xlinker", "-rpath", "-Xlinker", "@executable_path/../Frameworks"]),
            ]
        ),
        // The constructor of the test bundle: it turns off font smoothing
        // before any test runs, as the app does at its start, because macOS
        // reads that value only once in a process. It is C because Swift has
        // no constructor.
        .target(name: "FlareTestStart", path: "Tests/FlareTestStart"),
        .testTarget(
            name: "FlareKitTests",
            dependencies: ["FlareKit", "FlareTestStart"],
            // .copy keeps the Fixtures folder as it is, so a test finds a
            // fixture by its folder and name.
            resources: [.copy("Fixtures")]
        ),
    ]
)
