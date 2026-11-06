import AppKit
import Foundation

// The reads that the editor list makes of the Mac: which apps macOS says can
// open a folder, which app opens a file by default, and the name and bundle
// ID of an app. They sit behind a protocol, so the order of the list is plain
// logic and its tests give a fake Mac instead of reading this one. Flare
// keeps no list of editors, and it reads no config file of any app (repo fix
// plan design, section 4.0).

/// EditorEnvironment is what EditorChooser reads of the Mac.
public protocol EditorEnvironment: Sendable {
    /// appsThatOpen gives the apps that macOS says can open `url`
    /// (Launch Services).
    func appsThatOpen(_ url: URL) -> [URL]
    /// defaultApp gives the app that macOS opens `url` with, or nil.
    func defaultApp(for url: URL) -> URL?
    /// displayName gives the name of the app that a person sees.
    func displayName(of app: URL) -> String
    /// bundleID gives the bundle ID of the app, or nil for a bundle with none.
    func bundleID(of app: URL) -> String?
}

/// MacEditorEnvironment asks the real Mac.
public struct MacEditorEnvironment: EditorEnvironment {
    public init() {}

    public func appsThatOpen(_ url: URL) -> [URL] {
        NSWorkspace.shared.urlsForApplications(toOpen: url)
    }

    public func defaultApp(for url: URL) -> URL? {
        NSWorkspace.shared.urlForApplication(toOpen: url)
    }

    public func displayName(of app: URL) -> String {
        let name = FileManager.default.displayName(atPath: app.path)
        return name.hasSuffix(".app") ? String(name.dropLast(4)) : name
    }

    public func bundleID(of app: URL) -> String? {
        Bundle(url: app)?.bundleIdentifier
    }
}

/// ChoiceStore keeps the choices of the person: UserDefaults in the app, a
/// dictionary in tests.
public protocol ChoiceStore: Sendable {
    func string(forKey key: String) -> String?
    func set(_ value: String?, forKey key: String)
}

/// DefaultsChoiceStore keeps the choices in UserDefaults.
public struct DefaultsChoiceStore: ChoiceStore, @unchecked Sendable {
    private let defaults: UserDefaults

    public init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    public func string(forKey key: String) -> String? {
        defaults.string(forKey: key)
    }

    public func set(_ value: String?, forKey key: String) {
        defaults.set(value, forKey: key)
    }
}
