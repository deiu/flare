import SwiftUI

// The action bar at the bottom of the pane (prototype `.actions`): the quiet
// buttons with words on the left ("Ignore", "Check again", or "Show again" of
// a gone update), and the main button on the right, with the sign of the
// Return key, because Return presses it (M7, R798). The keys of the bar are
// hidden buttons of the bar itself (Task 8): Return runs the action of the
// main button, ⌘I of "Ignore" and ⌘K of "Check again", the very actions of
// the visible buttons, and each key is off while its button does not show
// (`PanelKeyState.bar`). `Presenter.paneBar` decides which buttons show; the
// bar only draws them and runs the press it is given. The main button is the end
// button (`cardEndButton`, B4, B5; the name keeps the word of the old card):
// the open button with its short fixed words (R736), "Open in <Agent>" with
// other installed agents and "Copy prompt" in its menu (R760, R787), or
// "Copy prompt"; or "Next". No button runs a command: the open button only
// opens an app, the App Store or System Settings, "Open in <Agent>" only fills
// the prompt into the chosen agent app, which sends nothing until the person
// presses Return there, and a prompt is made and copied only on a press
// (inventory-stays-on-the-mac). The bar of the status view
// (plan Task 11, `statusBar`) has "Copy the technical details" on the left
// and "Scan Now" as its main button, or "Scanning…" while a scan runs.

/// ActionBar is the bar of the actions of one update or one gone result.
struct ActionBar: View {
    let actions: PanelActions
    /// The thing whose prompt the main button copies or opens
    /// (`cardPromptThing`: the main entry for the Docker group), or nil
    /// when the bar has no end button.
    let prompt: Thing?
    /// Runs a press of the bar on what the pane shows (`pressBar`), with the
    /// effect of an end button, which only the bar has.
    let press: (PanelBarPress, () -> Void) -> Void
    /// The key state of the panel, to which the bar adds its own buttons.
    let keys: PanelKeyState
    /// The key of the pane of the bar (`panelSubmitKey`): its row, or the
    /// ID of its gone result, which a request of Return names.
    let row: PanelSubmitKey?
    /// The open request of Return in the focused search field, which the
    /// bar answers when `panelSubmitPress` gives a press, also when the bar
    /// appears after the request.
    let submit: PanelSubmit?
    /// Tells the root that the bar answered the request of this token.
    let answered: (Int) -> Void
    /// Starts a scan, for "Scan Now" of the status view (`pressScanNow`).
    let scanNow: () -> Void
    /// Remembers an agent app chosen from the split button's menu so it leads
    /// the action bar next time.
    let pickAgent: (AgentApp) -> Void

    /// "Copied" for 2 seconds after "Copy prompt", a press of "Open in
    /// <Agent>" that could only copy, or "Copy the technical details" (R691).
    /// The bar is drawn again for each update (the pane gives it the update's
    /// ID), so a step to the next update never shows the copied words of the
    /// one before.
    private var copied = CopiedFlag(for: .seconds(2))

    init(
        actions: PanelActions, prompt: Thing? = nil, press: @escaping (PanelBarPress, () -> Void) -> Void,
        keys: PanelKeyState, row: PanelSubmitKey?, submit: PanelSubmit?, answered: @escaping (Int) -> Void,
        scanNow: @escaping () -> Void = {}, pickAgent: @escaping (AgentApp) -> Void = { _ in }
    ) {
        self.actions = actions
        self.prompt = prompt
        self.press = press
        self.keys = keys
        self.row = row
        self.submit = submit
        self.answered = answered
        self.scanNow = scanNow
        self.pickAgent = pickAgent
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
        .background {
            KeyButtons(owner: .bar, state: keys.bar(actions)) { command in
                if let barPress = PanelBarPress(command, main: actions.main) { run(barPress) }
            }
        }
        // Return in the focused search field: the field's request, the one
        // path of Return while the field has the focus, when the hidden
        // button is off. A bar that appears in the same update as the
        // request (a new update after a letter) answers it too (`initial`).
        .onChange(of: submit, initial: true) {
            guard let submit,
                let barPress = panelSubmitPress(submit, row: row, keys: keys.bar(actions), main: actions.main)
            else { return }
            answered(submit.token)
            run(barPress)
        }
        .background(Theme.actionBarFill)
        .overlay(alignment: .top) {
            Rectangle().fill(Theme.line).frame(height: 1)
        }
    }

    /// The height of the bar (prototype `.actions`, min-height 54). It is a
    /// constant, so the test support reads it off the main actor.
    nonisolated static let height: CGFloat = 54

    @ViewBuilder private func leftButton(_ button: PanelLeftButton) -> some View {
        switch button {
        case .ignore:
            GhostButton(words: "Ignore", symbol: "eye.slash") { run(.ignore) }
                .help(PanelCommand.ignore.help("Ignore"))
        case .checkAgain:
            GhostButton(words: CheckWords.checkAgain, symbol: "arrow.clockwise") { run(.checkAgain) }
                .help(PanelCommand.checkAgain.help(CheckWords.checkAgain))
        case .checking(let turns):
            // A check runs: the ring and the words, with no press, as the
            // prototype's "Checking"; the ring stands still with Reduce
            // motion on (R674).
            HStack(spacing: 6) {
                ScanRing(size: 13, lineWidth: 1.8, turning: turns)
                    .frame(width: 15)
                Text(CheckAgainLook.checkingWords)
                    .font(Theme.font(.small, .medium))
            }
            .foregroundStyle(Theme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .accessibilityElement(children: .combine)
        case .showAgain:
            GhostButton(words: CheckWords.showAgain, symbol: "eye") { run(.showAgain) }
                .help("Stop ignoring this item")
        case .copyDetails:
            // The words that the button of the Health tab had; "Copied" in
            // their place for 2 seconds, as the prototype's button.
            GhostButton(
                words: copied.isOn ? CopyLabel.copied : "Copy the technical details",
                symbol: copied.isOn ? "checkmark" : "doc.on.doc"
            ) { run(.copyDetails) }
        }
    }

    @ViewBuilder private func mainButton(_ main: PanelMainButton) -> some View {
        switch main {
        case .next:
            PrimaryButton(words: CheckWords.next, symbol: nil) { run(.next) }
                .help("Show the next item")
        case .end(let end):
            endButton(end)
        case .scanNow:
            PrimaryButton(words: "Scan Now", symbol: "arrow.clockwise") { run(.scanNow) }
        case .done:
            PrimaryButton(words: SettingsDoneWords.title, symbol: nil, key: main.showsReturnSign) { run(.done) }
                .help(SettingsDoneWords.help)
        case .scanning(let turns):
            // A scan runs: the ring and the words that the button of the
            // Health tab had then, with no press, as "Checking…" of a check.
            HStack(spacing: 6) {
                ScanRing(size: 13, lineWidth: 1.8, turning: turns)
                    .frame(width: 15)
                Text(statusScanningWords)
                    .font(Theme.font(.small, .medium))
            }
            .foregroundStyle(Theme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .accessibilityElement(children: .combine)
        }
    }

    /// run is a press of the bar, by a click, by a key or by Return in the
    /// search field: `pressBar` through `press`, with the effect of the end
    /// button for the main button (`endEffect`). "Open in Claude" and "Copy
    /// prompt" show "Copied" when they copy, also after Return.
    private func run(_ barPress: PanelBarPress) {
        switch barPress {
        case .end:
            if case .end(let end) = actions.main { press(.end) { endEffect(end)() } }
        case .copyDetails:
            // The press copies the text that it made; the bar shows "Copied".
            press(.copyDetails) { copied.show() }
        case .scanNow:
            press(.scanNow) { scanNow() }
        case .ignore, .checkAgain, .showAgain, .next, .done:
            press(barPress) {}
        }
    }

    /// endEffect is what the end button `end` does once the press made its
    /// row the person's choice: it opens, or it opens the agent, or it copies.
    private func endEffect(_ end: CardEndButton) -> () -> Void {
        switch end {
        case .open(_, let target): { target.open() }
        case .openInAgent(let agent, _, _): { openInAgent(agent) }
        case .copyPrompt: { copyPrompt() }
        case .none: {}
        }
    }

    @ViewBuilder private func endButton(_ end: CardEndButton) -> some View {
        switch end {
        case .open(let words, _):
            PrimaryButton(words: words.words, symbol: nil) { run(.end) }
                .help(ifAny: end.help)
                .accessibilityLabel(end.spokenLabel ?? words.words)
        case .openInAgent(let agent, let others, _):
            let title = "Open in \(agent.name)"
            HStack(spacing: 0) {
                // The split button shows no sign of Return, as the
                // prototype's; Return still presses its main part (M7).
                PrimaryButton(
                    words: title, symbol: "sparkles", copied: copied.isOn, key: false, trailing: .split
                ) {
                    run(.end)
                }
                .help(ifAny: end.help)
                .accessibilityLabel(copied.isOn ? CopyLabel.copied : end.spokenLabel ?? title)
                // The menu holds any other installed agent apps and "Copy
                // prompt", because Flare cannot see a link that an agent app
                // takes but does not fill, and the person then still has the
                // prompt (R750).
                Menu {
                    ForEach(others) { other in
                        Button("Open in \(other.name)") {
                            press(.end) {
                                pickAgent(other)
                                openInAgent(other)
                            }
                        }
                    }
                    if !others.isEmpty { Divider() }
                    Button("Copy prompt") { press(.end) { copyPrompt() } }
                } label: {
                    Image(systemName: "chevron.up")
                        .font(.system(size: 11, weight: .bold))
                        .foregroundStyle(Theme.onAccent)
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
                    .fill(Theme.accent)
                )
                .overlay(alignment: .leading) {
                    Rectangle().fill(Theme.onAccent.opacity(0.22)).frame(width: 1)
                }
                .help(others.isEmpty ? "Copy a prompt for your agent" : "Open in another agent, or copy the prompt")
                .accessibilityLabel(others.isEmpty ? "More: Copy prompt" : "More: other agents or copy prompt")
            }
        case .copyPrompt:
            PrimaryButton(words: "Copy prompt", symbol: "sparkles", copied: copied.isOn) { run(.end) }
                .help(ifAny: end.help)
        case .none:
            EmptyView()
        }
    }

    /// openInAgent makes the prompt, the link and (when the agent needs it)
    /// the agent folder only on the press (`agentCardPress`), as the old card
    /// did (R760, R787). A link that macOS cannot open falls back to its
    /// folder or copies the prompt (`Opener.performAgent`).
    private func openInAgent(_ agent: AgentApp) {
        guard let prompt else { return }
        let press = agentCardPress(for: prompt, agent: agent)
        Task {
            let didCopy = await Opener.performAgent(
                press, with: agent, on: WorkspacePlaces(), copy: Opener.copy)
            if didCopy { copied.show() }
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
                    .font(Theme.font(.small, .medium))
            }
            .foregroundStyle(hovered ? Theme.t1 : Theme.t2)
            .padding(.horizontal, 10)
            .frame(height: 30)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous).fill(hovered ? Theme.hover : .clear)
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
                    .font(Theme.font(.small, .semibold))
                if key, let sign = PanelCommand.mainButton.symbol {
                    Image(systemName: sign)
                        .font(.system(size: 9.5, weight: .semibold))
                        .frame(minWidth: 18, minHeight: 18)
                        .background(
                            RoundedRectangle(cornerRadius: 5, style: .continuous)
                                .fill(Theme.onAccent.opacity(0.16))
                        )
                        .accessibilityHidden(true)
                }
            }
            .lineLimit(1)
            .foregroundStyle(Theme.onAccent)
            .padding(.leading, 13)
            .padding(.trailing, key ? 6 : 12)
            .frame(height: 30)
            .background(
                UnevenRoundedRectangle(cornerRadii: corners, style: .continuous)
                    .fill(hovered ? Theme.accentHi : Theme.accent)
            )
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
    }
}
