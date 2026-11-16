import SwiftUI

// The Settings window (app stages 3 and 4 plan, Task 14; ruling R193): a
// SwiftUI Settings scene with one tab per part. The open panel of the code
// folders and the long error lines of the Health page need a real window,
// and the popover closes when another window takes the focus. Task 14 builds
// General, Task 16 "Code folders", Task 17 "Agent access" and Task 18
// "Health". The owner's request of 2026-11-11 adds "About", which holds the
// data sources since R702.

/// SettingsView is the content of the Settings window.
public struct SettingsView: View {
    @ObservedObject var navigation: SettingsNavigation
    let store: any ChoiceStore
    let teller: Teller?
    let login: LoginModel
    let folders: FoldersModel?
    let agent: AgentModel?
    let presenter: Presenter?
    let now: () -> Date
    let notificationsButton: (NotificationsOff) -> Void
    let timeChanged: () -> Void
    let scanOnChange: (Bool) -> Void
    let appearanceChanged: (AppearanceChoice) -> Void
    /// The update model, or nil; the About tab shows its group only when the
    /// build has update keys (R677).
    let update: UpdateModel?

    /// Makes the window's content. `navigation` holds the tab that shows,
    /// for the life of the app. The General tab keeps the summary time in
    /// `store` and calls `timeChanged` after each change; `login` is the
    /// start at login setting; `teller` holds the switch "Notifications"
    /// (R669) and the macOS state, and `notificationsButton` is the button
    /// of that state. `folders` is the Code folders
    /// tab and `agent` the Agent access tab; nil leaves a tab out, in a
    /// build without the engine, where no command can run. `presenter` gives
    /// the last scan output to the Health tab, which counts ages from `now`
    /// and reads the reasons of the last scan from `store`; nil leaves the
    /// tab out. `scanOnChange` is called with the new state of the switch
    /// "Scan when something changes", and `appearanceChanged` with the new
    /// choice of the setting "Appearance", to apply it to the app.
    public init(
        navigation: SettingsNavigation, store: some ChoiceStore, teller: Teller?, login: LoginModel,
        folders: FoldersModel? = nil, agent: AgentModel? = nil, presenter: Presenter? = nil,
        now: @escaping () -> Date = Date.init,
        notificationsButton: @escaping (NotificationsOff) -> Void,
        timeChanged: @escaping () -> Void,
        scanOnChange: @escaping (Bool) -> Void = { _ in },
        appearanceChanged: @escaping (AppearanceChoice) -> Void = { _ in },
        update: UpdateModel? = nil
    ) {
        self.update = update
        self.navigation = navigation
        self.store = store
        self.teller = teller
        self.login = login
        self.folders = folders
        self.agent = agent
        self.presenter = presenter
        self.now = now
        self.notificationsButton = notificationsButton
        self.timeChanged = timeChanged
        self.scanOnChange = scanOnChange
        self.appearanceChanged = appearanceChanged
    }

    public var body: some View {
        TabView(selection: $navigation.tab) {
            GeneralTab(
                store: store, teller: teller, login: login, notificationsButton: notificationsButton,
                timeChanged: timeChanged, scanOnChange: scanOnChange, appearanceChanged: appearanceChanged
            )
            .tabItem { Label("General", systemImage: "gearshape") }
            .tag(SettingsTab.general)
            if let folders {
                FoldersTab(model: folders)
                    .tabItem { Label("Code Folders", systemImage: "folder") }
                    .tag(SettingsTab.folders)
            }
            if let agent {
                AgentTab(model: agent)
                    .tabItem { Label("Agent Access", systemImage: "sparkles") }
                    .tag(SettingsTab.agent)
            }
            if let presenter {
                HealthTab(presenter: presenter, now: now, store: store, navigation: navigation)
                    .tabItem { Label("Health", systemImage: "stethoscope") }
                    .tag(SettingsTab.health)
            }
            // About is static (the version comes from the bundle, and the
            // sources and their licenses are part of the app, R420 and
            // R702), so it shows in every build, also one without the
            // engine.
            AboutTab(update: update)
                .tabItem { Label("About", systemImage: "info.circle") }
                .tag(SettingsTab.about)
        }
        .frame(width: settingsWidth)
        .background(Theme.surface)
        // No color scheme is forced here: the window takes the appearance
        // that the setting "Appearance" gives the whole app (R706), and its
        // native controls and the colors of Theme follow it.
        // The native controls (switches, the picker) take the one accent
        // of the app and not the system blue (R690).
        .tint(Theme.accent)
    }
}

/// SettingsForm is a pane of the Settings window as a standard grouped form
/// (R699). Each pane's height comes from its content, up to `maxHeight`.
///
/// A grouped Form is a scroll of its own, and asked for its minimum size (an
/// offer of 0 points) it answers 0. On macOS 15 the Settings window reads
/// only its content's minimum and maximum, so it would keep a short saved
/// frame and open as a strip (R676). CappedHeight with `shrinks` gives the
/// form's full height to that question, and its ideal height to the
/// maximum, so the window opens at the height of the pane and follows it
/// when the pane grows. Only a window that gives less than that height
/// makes the form smaller, and it then scrolls, so no row is cut.
struct SettingsForm<Content: View>: View {
    /// The cap of the pane's height: with the window's toolbar the window
    /// stays on the 800 point high screen of a 13 inch Mac, and a longer
    /// form (many code folders) scrolls.
    var maxHeight: CGFloat = 600
    /// The ID of a row that the form brings into view when it shows and
    /// when the ID changes, or nil.
    var scrollTo: AnyHashable?
    /// A pane that scrolls on its own terms gets the form's scroll here when
    /// the form shows and each time `scrollAsk` changes. The Health tab needs
    /// it: it scrolls a part to the top of the window and then clears the
    /// ask, so the same part can be asked again later (R676), which a plain
    /// `scrollTo` would not see as a change.
    var scrolls: ((ScrollViewProxy) -> Void)?
    var scrollAsk: AnyHashable?
    let content: () -> Content

    init(
        maxHeight: CGFloat = 600, scrollTo: AnyHashable? = nil, scrolls: ((ScrollViewProxy) -> Void)? = nil,
        scrollAsk: AnyHashable? = nil, @ViewBuilder content: @escaping () -> Content
    ) {
        self.maxHeight = maxHeight
        self.scrollTo = scrollTo
        self.scrolls = scrolls
        self.scrollAsk = scrollAsk
        self.content = content
    }

    var body: some View {
        CappedHeight(maxHeight: maxHeight, shrinks: true) {
            // The reader adds no layout of its own, so the form keeps its
            // ideal height (R662). With no anchor the form moves only as far
            // as it must, so a row already in sight stays put.
            ScrollViewReader { proxy in
                Form {
                    content()
                }
                .formStyle(.grouped)
                .font(Theme.text(.body))
                // The form draws on the surface of the window, as the other
                // tabs do, and not on the system's window color.
                .scrollContentBackground(.hidden)
                .onChange(of: scrollTo, initial: true) { _, id in
                    if let id { proxy.scrollTo(id) }
                }
                .onChange(of: scrollAsk, initial: true) {
                    scrolls?(proxy)
                }
            }
        }
        .frame(width: settingsWidth)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
    }
}

/// FormHeader is the name of a group of a Settings form (the caption style
/// of a section name, proposal 4.1).
struct FormHeader: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.text(.captionSemibold))
            .foregroundStyle(Theme.soft)
    }
}

/// FormFooter is the line under a group of a Settings form: a fact that the
/// rows do not say. It starts at the left edge of the group, as the mockup
/// draws it, and not at the right, where macOS puts a footer.
struct FormFooter: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.text(.caption))
            .foregroundStyle(Theme.quiet)
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// FormSubtitle is the second line of a row's label: the help text of a
/// control, shown only when it adds a fact (R699).
struct FormSubtitle: View {
    let words: String

    init(_ words: String) {
        self.words = words
    }

    var body: some View {
        Text(words)
            .font(Theme.text(.caption))
            .foregroundStyle(Theme.muted)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// ProblemRow is a row of a Settings form that says what is wrong, with the
/// warning glyph, and the button that fixes it at its right (the macOS
/// state of notifications, a login item that waits for approval).
struct ProblemRow: View {
    let words: String
    let button: String
    let action: () -> Void

    var body: some View {
        LabeledContent {
            Button(button, action: action)
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .fixedSize()
        } label: {
            Label {
                Text(words)
                    .fixedSize(horizontal: false, vertical: true)
            } icon: {
                Image(systemName: "exclamationmark.triangle")
                    .foregroundStyle(Theme.apricot)
            }
        }
    }
}
