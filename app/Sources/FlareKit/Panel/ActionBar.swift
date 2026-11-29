import SwiftUI

// The action bar at the bottom of the pane (prototype `.actions`): the quiet
// buttons with words on the left ("Ignore", "Check again", or "Show again" of
// a gone update), and the main button on the right, with the sign of the
// Return key, because Return presses it (M7, R798; Task 8 gives the key).
// `panelActions` and `goneActions` decide which buttons show; the bar only
// draws them and runs the press it is given. The main button is the end
// button of the card (`cardEndButton`, B4, B5): the open button with its
// short fixed words (R736), "Open in Claude" with "Copy prompt" in its menu
// (R760, R787), or "Copy prompt"; or "Next". No button runs a command: the
// open button only opens an app, the App Store or System Settings, "Open in
// Claude" only fills the prompt into Claude Desktop, which sends nothing
// until the person presses Return there, and a prompt is made and copied
// only on a press (inventory-stays-on-the-mac).

/// ActionBar is the bar of the actions of one update or one gone result.
struct ActionBar: View {
    let actions: PanelActions
    /// The thing whose prompt the main button copies or opens
    /// (`cardPromptThing`: the main entry for the Docker group), or nil
    /// when the bar has no end button.
    let prompt: Thing?
    let ignore: () -> Void
    let checkAgain: () -> Void
    let showAgain: () -> Void
    let next: () -> Void

    /// Makes the row of the pane the person's choice before the main button
    /// acts (`PanePress`, R810); the presses of "Ignore" and "Check again"
    /// do it in their own functions.
    @Environment(\.panePress) private var press

    /// "Copied" for 2 seconds after "Copy prompt" or a press of "Open in
    /// Claude" that could only copy (R691). The bar is drawn again for each
    /// update (the pane gives it the update's ID), so a step to the next
    /// update never shows the copied words of the one before.
    private var copied = CopiedFlag(for: .seconds(2))

    init(
        actions: PanelActions, prompt: Thing? = nil, ignore: @escaping () -> Void = {},
        checkAgain: @escaping () -> Void = {}, showAgain: @escaping () -> Void = {}, next: @escaping () -> Void = {}
    ) {
        self.actions = actions
        self.prompt = prompt
        self.ignore = ignore
        self.checkAgain = checkAgain
        self.showAgain = showAgain
        self.next = next
    }

    var body: some View {
        HStack(spacing: 8) {
            ForEach(Array(actions.left.enumerated()), id: \.offset) { _, button in
                leftButton(button)
            }
            Spacer(minLength: 0)
            if let main = actions.main {
                mainButton(main)
            }
        }
        .padding(.horizontal, 14)
        .frame(height: ActionBar.height)
        .background(PanelTheme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(PanelTheme.line).frame(height: 1)
        }
    }

    /// The height of the bar (prototype `.actions`, min-height 54). It is a
    /// constant, so the test support reads it off the main actor.
    nonisolated static let height: CGFloat = 54

    @ViewBuilder private func leftButton(_ button: PanelLeftButton) -> some View {
        switch button {
        case .ignore:
            GhostButton(words: "Ignore", symbol: "eye.slash", action: ignore)
        case .checkAgain:
            GhostButton(words: CheckWords.checkAgain, symbol: "arrow.clockwise", action: checkAgain)
        case .checking(let turns):
            // A check runs: the ring and the words, with no press, as the
            // prototype's "Checking"; the ring stands still with Reduce
            // motion on (R674).
            HStack(spacing: 6) {
                ScanRing(size: 13, lineWidth: 1.8, turning: turns)
                    .frame(width: 15)
                Text(CheckAgainLook.checkingWords)
                    .font(PanelTheme.font(.small, .medium))
            }
            .foregroundStyle(PanelTheme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .accessibilityElement(children: .combine)
        case .showAgain:
            GhostButton(words: CheckWords.showAgain, symbol: "eye", action: showAgain)
                .help("Stop ignoring this item")
        }
    }

    @ViewBuilder private func mainButton(_ main: PanelMainButton) -> some View {
        switch main {
        case .next:
            PrimaryButton(words: CheckWords.next, symbol: nil, action: next)
                .help("Show the next item")
        case .end(let end):
            endButton(end)
        }
    }

    @ViewBuilder private func endButton(_ end: CardEndButton) -> some View {
        switch end {
        case .open(let words, let target):
            PrimaryButton(words: words.words, symbol: nil) { press { target.open() } }
                .help(ifAny: end.help)
                .accessibilityLabel(end.spokenLabel ?? words.words)
        case .openInClaude(let claude, _):
            HStack(spacing: 0) {
                PrimaryButton(
                    words: "Open in Claude", symbol: "sparkles", copied: copied.isOn, key: false, trailing: .split
                ) {
                    press { openInClaude(claude) }
                }
                .help(ifAny: end.help)
                .accessibilityLabel(copied.isOn ? CopyLabel.copied : end.spokenLabel ?? "Open in Claude")
                // The menu holds "Copy prompt", because Flare cannot see a
                // link that Claude Desktop takes but does not fill, and the
                // person then still has the prompt (R750).
                Menu {
                    Button("Copy prompt") { press { copyPrompt() } }
                } label: {
                    Image(systemName: "chevron.up")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(PanelTheme.onAccent)
                        .frame(width: 26, height: 30)
                        .contentShape(Rectangle())
                }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .menuIndicator(.hidden)
                .fixedSize()
                .background(
                    UnevenRoundedRectangle(
                        cornerRadii: RectangleCornerRadii(bottomTrailing: 8, topTrailing: 8), style: .continuous
                    )
                    .fill(PanelTheme.accent)
                )
                .overlay(alignment: .leading) {
                    Rectangle().fill(PanelTheme.onAccent.opacity(0.22)).frame(width: 1)
                }
                .help("Copy a prompt for your agent")
                .accessibilityLabel("More: Copy prompt")
            }
        case .copyPrompt:
            PrimaryButton(words: "Copy prompt", symbol: "sparkles", copied: copied.isOn) { press { copyPrompt() } }
                .help(ifAny: end.help)
        case .none:
            EmptyView()
        }
    }

    /// openInClaude makes the prompt, the link and the agent folder only on
    /// the press (`claudeCardPress`), as the card does (R760, R787). The
    /// fallback of a link that macOS cannot open is the folder of the link
    /// in Claude Desktop (`Opener.perform`); an agent folder that cannot be
    /// made gives the copy of the prompt.
    private func openInClaude(_ claude: EditorApp) {
        guard let prompt else { return }
        switch claudeCardPress(for: prompt) {
        case .open(let open):
            Task { await Opener.perform(open, with: claude, on: WorkspacePlaces()) }
        case .copy(let text):
            Opener.copy(text)
            copied.show()
        case .nothing:
            break
        }
    }

    /// copyPrompt copies the prompt of the update and shows "Copied". The
    /// prompt is made only on a press, because a repo plan can hold hundreds
    /// of packages and the pane draws often.
    private func copyPrompt() {
        if let prompt, let text = cardPrompt(for: prompt) {
            Opener.copy(text)
            copied.show()
        }
    }
}

/// GhostButton is a quiet button of the action bar: a glyph and words, with
/// no fill until the pointer is over it.
private struct GhostButton: View {
    let words: String
    let symbol: String
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                // The prototype's glyph is 14 points square; an SF Symbol of
                // that size is wider, so it takes a smaller size in a
                // frame of that width.
                Image(systemName: symbol)
                    .font(.system(size: 12))
                    .frame(width: 15)
                Text(words)
                    .font(PanelTheme.font(.small, .medium))
            }
            .foregroundStyle(hovered ? PanelTheme.t1 : PanelTheme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? PanelTheme.hover : .clear)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}

/// PrimaryButton is the main button of the pane: the accent fill, its words
/// and, unless it is the left part of a split button, the sign of Return.
/// With `copied` its words say "Copied" for the time of the flag, in the
/// same width (`CopyLabel`).
private struct PrimaryButton: View {
    enum Trailing { case rounded, split }

    let words: String
    let symbol: String?
    let copied: Bool
    let key: Bool
    let trailing: Trailing
    let action: () -> Void
    @State private var hovered = false

    init(
        words: String, symbol: String?, copied: Bool = false, key: Bool = true, trailing: Trailing = .rounded,
        action: @escaping () -> Void
    ) {
        self.words = words
        self.symbol = symbol
        self.copied = copied
        self.key = key
        self.trailing = trailing
        self.action = action
    }

    var body: some View {
        let radius: CGFloat = 8
        let corners =
            trailing == .split
            ? RectangleCornerRadii(topLeading: radius, bottomLeading: radius)
            : .init(topLeading: radius, bottomLeading: radius, bottomTrailing: radius, topTrailing: radius)
        Button(action: action) {
            HStack(spacing: 8) {
                CopyLabel(words: words, symbol: symbol, isOn: copied)
                    .font(PanelTheme.font(.small, .semibold))
                if key {
                    // The prototype's corner-down-left; SF's "return" is
                    // larger than the key sign holds.
                    Image(systemName: "arrow.turn.down.left")
                        .font(.system(size: 9.5, weight: .semibold))
                        .frame(minWidth: 18, minHeight: 18)
                        .background(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .fill(PanelTheme.onAccent.opacity(0.16))
                        )
                        .accessibilityHidden(true)
                }
            }
            .lineLimit(1)
            .foregroundStyle(PanelTheme.onAccent)
            .padding(.leading, 13)
            .padding(.trailing, key ? 6 : 12)
            .frame(height: 30)
            .background(
                UnevenRoundedRectangle(cornerRadii: corners, style: .continuous)
                    .fill(hovered ? PanelTheme.accentHi : PanelTheme.accent)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}
