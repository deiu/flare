import AppKit
import CoreServices
import Foundation
import UniformTypeIdentifiers

// The reads that the editor list makes of the Mac: which apps macOS says can
// open a folder, which apps it says can open plain text, when the person
// last used an app, and the name and bundle ID of an app. They sit behind a
// protocol, so the order of the list is plain logic and its tests give a
// fake Mac instead of reading this one. Flare
// keeps no list of editors, and it reads no config file of any app (repo fix
// plan design, section 4.0).

/// EditorEnvironment is what EditorChooser reads of the Mac.
public protocol EditorEnvironment: Sendable {
    /// appsThatOpen gives the apps that macOS says can open `url`
    /// (Launch Services).
    func appsThatOpen(_ url: URL) -> [URL]
    /// appsThatOpenPlainText gives the apps that macOS says can open plain
    /// text (Launch Services).
    func appsThatOpenPlainText() -> [URL]
    /// lastUsed gives the date when the person last opened `app`, or nil
    /// when macOS has none.
    func lastUsed(_ app: URL) -> Date?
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

    public func appsThatOpenPlainText() -> [URL] {
        NSWorkspace.shared.urlsForApplications(toOpen: UTType.plainText)
    }

    /// lastUsed reads the last used date that Spotlight keeps in the
    /// metadata of the app bundle. It reads that one item only: no
    /// Spotlight query, no file of the app, and no network. An app that
    /// Spotlight does not index gives nil.
    public func lastUsed(_ app: URL) -> Date? {
        guard let item = MDItemCreateWithURL(kCFAllocatorDefault, app as CFURL) else {
            return nil
        }
        return MDItemCopyAttribute(item, kMDItemLastUsedDate) as? Date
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
