import AppKit

// The setting "Appearance" of the General tab (R706, the owner's request of
// 2026-11-16): the app follows macOS, or stays light, or stays dark. Every
// color of Theme has a form for each appearance, so the choice only has to
// reach AppKit; it is applied to the whole app (NSApp.appearance) and not to
// each view, so the popover, the detail views, the Settings window and its
// sheets change together and at once.

/// AppearanceChoice is one of the three choices of the setting "Appearance".
public enum AppearanceChoice: String, CaseIterable, Sendable {
    case system, light, dark

    /// title is the word of the choice in the picker.
    public var title: String {
        switch self {
        case .system: "System"
        case .light: "Light"
        case .dark: "Dark"
        }
    }

    /// appearanceName is the AppKit appearance of the choice; nil for
    /// System, because an app with no appearance of its own follows macOS,
    /// also when the person changes it later.
    public var appearanceName: NSAppearance.Name? {
        switch self {
        case .system: nil
        case .light: .aqua
        case .dark: .darkAqua
        }
    }
}

/// AppearanceSetting keeps the choice in the app's defaults as
/// `appearance`. System is the default (my call: the standard for a Mac
/// app), so only Light and Dark are stored, as NotificationSetting stores
/// only its "off".
public enum AppearanceSetting {
    public static let key = "appearance"

    /// choice gives the stored choice, and System when nothing or an
    /// unknown word is stored.
    public static func choice(in store: any ChoiceStore) -> AppearanceChoice {
        store.string(forKey: key).flatMap(AppearanceChoice.init(rawValue:)) ?? .system
    }

    public static func set(_ choice: AppearanceChoice, in store: any ChoiceStore) {
        store.set(choice == .system ? nil : choice.rawValue, forKey: key)
    }

    /// apply gives `app` the appearance of `choice`. Every window of the app
    /// that sets no appearance of its own takes it at once, and SwiftUI
    /// gives its views the matching color scheme. The menu bar icon must
    /// keep the look of the menu bar; QA 4ah checks it under each choice.
    @MainActor
    public static func apply(_ choice: AppearanceChoice, to app: NSApplication) {
        app.appearance = choice.appearanceName.flatMap(NSAppearance.init(named:))
    }
}
