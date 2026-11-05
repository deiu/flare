import FlareKit
import SwiftUI

/// FlareApp is the menu bar app. This is a stub, so that the package builds
/// while the model comes first; the real popover replaces it (plan task 6).
@main
struct FlareApp: App {
    var body: some Scene {
        MenuBarExtra("Flare", systemImage: "flame") {
            Text("Flare")
        }
    }
}
