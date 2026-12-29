import SwiftUI

// The search field under the header of the list (prototype `.q-search`; plan
// of the two-part panel, Task 8, B9, B10): 30 points high, a soft fill with a
// corner of 8, the glyph in `t3`, the placeholder in `t2`, the words in `t1`,
// and a ring of `accentLine` while it has the focus. It takes the focus when it
// shows, as the prototype's search does, so the person types at once. While
// it has the focus, 1 2 3, `/`, ⌘I, ⌘K and ⌘Z are off, so the field takes
// them (B9, `PanelCommand.isEnabled`); up, down, Return and Escape still act.
// The field also runs up, down and Escape itself, with the same function as
// the hidden buttons of the root, in case the field takes those keys before
// the buttons do (only a live check can show which one takes them); a key
// that one of the two takes does not reach the other. Return is the field's
// own while it has the focus: the hidden Return button is off then, and the
// submit of the field presses the main button of the bar (`submit`), so one
// press of Return runs once. "Esc to close" sits at the right side of the
// field while it shows, so the person knows how to leave the search; it
// takes its own width, and the typed words get the room that is left.

/// SearchField is the field of the search.
struct SearchField: View {
    @Binding var query: String
    var focused: FocusState<Bool>.Binding
    /// Placeholder text and accessibility label for the field.
    var placeholder: String = PanelSearchWords.placeholder
    /// Runs a key that the field takes: up, down or Escape.
    let key: (PanelCommand) -> Void
    /// Return in the field: the main button of the bar.
    let submit: () -> Void
    /// Stands in for the focus in a render, which has no focus.
    @Environment(\.panelSearchFocused) private var renderFocused

    /// The color of the placeholder: `t2`, not the prototype's `t3`, because
    /// the start of the field lies in the reach of the warm light of the
    /// corner (`EmberGlow`), under which `t3` on the `soft` fill is about 4.0
    /// to 1 in the light scheme (`ThemeTests`).
    static let placeholderColor = Theme.t2

    /// The color of "Esc to close": `t3`, which keeps 4.5 to 1 on the `soft`
    /// fill of the field in both schemes; the hint sits at the right end of
    /// the field, past the reach of the light (`ThemeTests`).
    static let hintColor = Theme.t3

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 12.5, weight: .medium))
                .foregroundStyle(Theme.t3)
                .accessibilityHidden(true)
            TextField(
                "", text: $query,
                prompt: Text(placeholder).foregroundStyle(Self.placeholderColor)
            )
            .textFieldStyle(.plain)
            .font(Theme.font(.body))
            .foregroundStyle(Theme.t1)
            .focused(focused)
            .accessibilityLabel(placeholder)
            .onKeyPress(.upArrow) {
                key(.up)
                return .handled
            }
            .onKeyPress(.downArrow) {
                key(.down)
                return .handled
            }
            .onExitCommand { key(.escape) }
            .onSubmit(submit)
            // VoiceOver reads the hint with the field, not as a second
            // element.
            .accessibilityHint(PanelSearchWords.escapeHint)
            Text(PanelSearchWords.escapeHint)
                .font(Theme.font(.caption))
                .foregroundStyle(Self.hintColor)
                .lineLimit(1)
                .fixedSize()
                .layoutPriority(1)
                .accessibilityHidden(true)
        }
        .padding(.horizontal, 9)
        .frame(height: 30)
        .background(shape.fill(Theme.soft))
        .overlay {
            if renderFocused ?? focused.wrappedValue {
                shape.strokeBorder(Theme.accentLine, lineWidth: 1.5)
            }
        }
        .padding(.horizontal, 12)
        .padding(.bottom, 8)
        .onAppear { focused.wrappedValue = true }
    }
}

extension EnvironmentValues {
    /// panelSearchFocused stands in for the focus of the search field, for a
    /// render test only: a window that never shows gives no focus, and the
    /// render of the focused field must show its ring.
    @Entry var panelSearchFocused: Bool? = nil
}
