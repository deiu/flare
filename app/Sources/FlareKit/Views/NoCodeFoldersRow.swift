import SwiftUI

// The quiet row of the main view while no code folder is chosen (welcome
// design, section 8). A person who skipped the code page of the welcome, or
// who removed every folder, must still learn that Flare reads no code, and
// find the way to the Folders tab. The row is a note and not a thing to
// fix: it has no tile, no tint and no count.

/// showsNoCodeRow says whether the main view ends with the quiet row. It
/// shows only in the views that list results (the all clear block and the
/// tabs), and only after a read of the settings that worked found no
/// folder: before a read, and after a failed one, the list is unknown, so
/// the row must not say that Flare checks no code.
public func showsNoCodeRow(state: Screen.State, hasRead: Bool, folders: [String]) -> Bool {
    switch state {
    case .allClear, .things: hasRead && folders.isEmpty
    case .firstScan, .needsUpdate: false
    }
}

/// NoCodeFoldersRow is "Flare checks no code yet." with "Add folders…",
/// below the lists and above the bottom line. The words are muted and the
/// row has no fill, so it reads as a note next to the rows of things and
/// apart from the bottom line, which has a fill of its own (R693).
struct NoCodeFoldersRow: View {
    /// Opens the Folders tab of the Settings window.
    let add: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: "folder")
                .font(.system(size: 11))
                .foregroundStyle(Theme.quiet)
                .accessibilityHidden(true)
            Text("Flare checks no code yet.")
                .font(Theme.text(.small))
                .foregroundStyle(Theme.muted)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            Button("Add folders…", action: add)
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .fixedSize()
                .help("Choose the folders where you keep your code")
        }
        .padding(.leading, 16)
        .padding(.trailing, 12)
        .padding(.vertical, 8)
        // A button of 24 points and the padding, as the bottom line with a
        // button (BottomLineView.minHeight), so the two rows have one height.
        .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }
}
