import SwiftUI

// The short note above the footer after an Ignore (popover redesign, spec
// 4.1; ruling R550). The words and the 5 second wait are the controller's
// (`IgnoreController.note`); the view only draws the note that shows now.

/// IgnoreNoteSlot shows the note of the controller while there is one. It
/// observes the controller itself, as NotificationsOffLine observes the
/// teller, because the popover takes the controller as an optional and an
/// optional cannot be observed; without this the note would not show or
/// clear until something else redrew the popover.
struct IgnoreNoteSlot: View {
    @ObservedObject var ignore: IgnoreController
    let undo: (Thing.ID) -> Void

    var body: some View {
        if let note = ignore.note {
            IgnoreNoteView(note: note, undo: undo)
        }
    }
}

/// IgnoreNoteView is one note: "<name> ignored" with Undo, or a failure
/// with the engine's reason and no Undo (R550).
struct IgnoreNoteView: View {
    let note: IgnoreNote
    let undo: (Thing.ID) -> Void

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            // A failure says so with the color of an error, as the footer
            // does, so it does not read as a done ignore.
            Image(systemName: note.undo == nil ? "exclamationmark.circle" : "eye.slash")
                .font(.system(size: 11))
                .foregroundStyle(note.undo == nil ? Theme.urgent : Theme.quiet)
            Text(note.text)
                .font(Theme.text(.small))
                .foregroundStyle(Theme.soft)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 0)
            if let id = note.undo {
                Button { undo(id) } label: {
                    Text("Undo")
                        .font(Theme.text(.smallMedium))
                        .foregroundStyle(Theme.accent)
                        .padding(.horizontal, 6)
                        .frame(minHeight: 28)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .fixedSize()
            }
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 6)
        .frame(maxWidth: .infinity, minHeight: 40, alignment: .leading)
        .background(Theme.surface.mix(with: Theme.accent, by: 0.06))
        .overlay(alignment: .top) { Rule(color: Theme.border) }
    }
}
