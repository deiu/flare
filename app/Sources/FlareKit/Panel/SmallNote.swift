import SwiftUI

// The small note of an Ignore (O6, Part B row 12; R550, R801): "<name>
// ignored" with "Undo" for its 5 seconds, or a note that says that an Ignore
// or a Show again did not happen, in the attack tone, with no Undo and the
// engine's reason in full. It sits above the action bar, and at the bottom of
// the pane when the pane has no bar (B14), so it is under every state of the
// pane: an Undo is still in reach when the Ignore emptied the tab, and a
// failed Show again of the Ignored list says why. The prototype draws a toast
// at the bottom center of the pane; the plan puts the note above the bar, in
// the layout, so it never covers a step or a command. `smallNote` decides
// the words and the tone.

/// SmallNoteSlot draws the note of the ignore controller, if one shows. It
/// observes the controller itself, so the note goes after its time with no
/// other change of the panel (the old `thePopoverGivesTheLineBackWhenTheNoteGoes`).
/// ⌘Z is a hidden button of the note (Task 8): it runs the Undo of the note,
/// and it is there only while the note shows its Undo (`PanelKeyState.note`).
struct SmallNoteSlot: View {
    let ignore: IgnoreController?
    let undo: (Thing.ID) -> Void
    /// The key state of the panel, to which the note adds its Undo.
    let keys: PanelKeyState

    var body: some View {
        if let ignore {
            NoteReader(ignore: ignore, undo: undo, keys: keys)
        }
    }

    /// NoteReader reads the note of the controller that it observes, because
    /// a property wrapper cannot be optional.
    private struct NoteReader: View {
        @ObservedObject var ignore: IgnoreController
        let undo: (Thing.ID) -> Void
        let keys: PanelKeyState

        var body: some View {
            if let note = ignore.note {
                // The note lines up with the parts of the pane above it.
                SmallNote(look: smallNote(note), undo: undo)
                    .padding(.horizontal, 24)
                    .padding(.vertical, 8)
                    .background {
                        KeyButtons(owner: .note, state: keys.note(note)) { _ in
                            if let id = note.undo { undo(id) }
                        }
                    }
            }
        }
    }
}

/// SmallNote is the note itself: a glyph, the words, and "Undo" when the
/// note has one.
struct SmallNote: View {
    let look: SmallNoteLook
    let undo: (Thing.ID) -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: look.failed ? "exclamationmark.circle" : "eye.slash")
                .font(.system(size: 13))
                .foregroundStyle(look.failed ? PanelTheme.attack : PanelTheme.t3)
                .frame(width: 16)
                .accessibilityHidden(true)
            Text(look.text)
                .font(PanelTheme.font(.body, .medium))
                .foregroundStyle(PanelTheme.t1)
                .lineLimit(look.lineLimit)
                .lineBox(.body)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let id = look.undo {
                UndoButton { undo(id) }
            }
        }
        .padding(.leading, 14)
        .padding(.trailing, look.undo == nil ? 14 : 6)
        .padding(.vertical, 7)
        .frame(minHeight: 38)
        .background(shape.fill(look.failed ? PanelTheme.attackTint : PanelTheme.ink3))
        .overlay(shape.strokeBorder(look.failed ? PanelTheme.attackLine : PanelTheme.line2, lineWidth: 1))
    }
}

/// UndoButton is "Undo" of the note, the prototype's `.text-btn`: accent
/// words with the accent tint under the pointer.
private struct UndoButton: View {
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            Text("Undo")
                .font(PanelTheme.font(.label, .semibold))
                .foregroundStyle(PanelTheme.accent)
                .padding(.horizontal, 8)
                .frame(height: 26)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(hovered ? PanelTheme.accentTint : .clear)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help("Show it again in its tab")
    }
}
