import Foundation
import NetworkExtension

// Start macOS NetworkExtension system extension mode so the runtime loads
// FlareFilterProvider from Info.plist and services socket flow callbacks.
autoreleasepool {
    NEProvider.startSystemExtensionMode()
}

dispatchMain()
