import SwiftUI

// The hidden buttons of the keys of the panel (plan of the two-part panel,
// Task 8), as the old popover's `keyButtons`: SwiftUI gives a key to a
// button with `keyboardShortcut`, and the button works only while it is in
// the view tree and enabled. So each control puts the buttons of its own keys
// beside it (`PanelCommand.owner`): the root the keys of the list and of the
// app, the action bar Return, ⌘I and ⌘K, and the note of an Ignore ⌘Z. A
// button is off where its key must not act (`PanelCommand.isEnabled`), and
// VoiceOver skips it: the visible buttons say the same.

/// KeyButtons are the hidden buttons of the keys of `owner`, each of which
/// runs `perform` with its command while `state` enables it.
struct KeyButtons: View {
    let owner: PanelKeyOwner
    let state: PanelKeyState
    let perform: (PanelCommand) -> Void

    var body: some View {
        ForEach(PanelCommand.allCases.filter { $0.owner == owner }, id: \.self) { command in
            Button(command.words) { perform(command) }
                .keyboardShortcut(command.key, modifiers: command.modifiers)
                .disabled(!command.isEnabled(state))
                .opacity(0)
                .frame(width: 0, height: 0)
                .accessibilityHidden(true)
        }
    }
}

extension PanelCommand {
    /// The title of the hidden button of the key. Nothing shows or reads
    /// it; the visible button of each command has its own words.
    fileprivate var words: String {
        switch self {
        case .up: "Previous update"
        case .down: "Next update"
        case .mainButton: "Main button"
        case .tab1, .tab2, .tab3: tab?.title ?? ""
        case .search, .find: "Search"
        case .ignore: "Ignore"
        case .checkAgain: CheckWords.checkAgain
        case .undo: "Undo"
        case .scanNow: "Scan now"
        case .settings: "Settings"
        case .quit: "Quit Flare"
        case .escape: "Back"
        }
    }
}
