import SwiftUI

// The card of the main view: one thing of the shown tab, above everything
// else (board D, "one card first; the rest waits"; popover redesign, spec
// 3.4). Its icon, a small label, its title, its reason words and its
// effort, the result of a check, its fix steps, "Details", the "Ignore" and
// "Check again" icons, "Copy prompt" or, for an app, macOS and Safari, the
// open button (R736), and the steps through the tab (rulings R533 and R674).
// No button runs a command: a command line and the prompt only copy, and the
// open button only opens an app, the App Store (R737) or System Settings.

struct NextUpCard: View {
    let thing: Thing
    /// "Do this first", the tab's name, or for the Docker group "Docker
    /// images" (cardLabel).
    let label: String
    /// Nil when the card has one thing only: no step buttons then.
    var stepper: NextUpStepper?
    var step: (NextUpStepper.Direction) -> Void = { _ in }
    /// Opens the detail view of the thing, as "How to fix" did.
    let open: () -> Void
    /// Ignores the thing; nil hides the button, for a popover with no
    /// controller (a render test that is not about it). The Docker group
    /// never has the button (showsIgnore).
    var ignore: (() -> Void)?
    /// The Docker group as it shows, when `thing` is the group: the card
    /// takes the words of its main entry and its first command (rulings R571
    /// and R697; the counts of the entries are in the group view). The icon
    /// and the open button stay those of the group.
    var group: ShownDockerGroup?
    /// What the check of this card says, or nil before any press.
    var check: CheckState?
    /// Starts a check of the thing; nil hides the button, for a popover with
    /// no controller.
    var checkAgain: (() -> Void)?
    /// Goes on to the next card after a result that ends this one; nil for a
    /// card with nothing to go on to.
    var nextThing: (() -> Void)?
    /// Raised by the popover when ⌘C copies the card's first command, so its
    /// block shows "Copied" (CodeBlock).
    var copySignal: Int?
    /// The file check of the open button (openTarget). A render test gives
    /// its own, because the apps of its outputs are not on the Mac that runs
    /// it.
    var exists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }

    /// The thing whose words the card says.
    private var words: Thing { group?.main ?? thing }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                ThingIcon(thing: thing, size: 40)
                VStack(alignment: .leading, spacing: 4) {
                    // No capitals and no letter spacing: the label is plain
                    // words in the section style (R690).
                    CardLabelText(label: label)
                    RowTitleText(thing: words, style: .title, lighter: .title)
                        .foregroundStyle(Theme.text)
                        // Three lines hold the longest titles of the owner's
                        // Mac; the full title is in the detail view.
                        .lineLimit(3)
                        .fixedSize(horizontal: false, vertical: true)
                    reasonLine
                }
            }
            if let check {
                CheckResultView(state: check, thing: words, nextThing: nextThing)
            }
            // A fixed thing or one that left the list has no fix to show.
            let lines = check?.endsTheCard == true ? [] : cardLines(thing, group: group)
            if !lines.isEmpty {
                CardStepLines(lines: lines, copySignal: copySignal)
            }
            // The id gives each thing its own copied flag, so a step to the
            // next card never shows the copied line of the card before it.
            // A card that a check ended shows only "Next" (inside its result),
            // never "Details" next to it, so the card has one main button
            // (mockup 1.4).
            if offersCardActions(check) {
                let prompt = cardPromptThing(thing, groupMain: group?.main)
                CardButtons(
                    thing: thing, end: cardEndButton(for: thing, prompt: prompt, exists: exists), prompt: prompt,
                    open: open, ignore: ignore, checkAgain: checkAgain, checking: check?.isChecking == true)
                    .id(thing.id)
            }
            if let stepper, stepper.showsButtons {
                HStack(spacing: 10) {
                    stepButton("Previous", symbol: "chevron.left", enabled: stepper.canGoPrevious, key: .leftArrow) {
                        step(.previous)
                    }
                    Spacer(minLength: 0)
                    Text(stepper.position)
                        .font(Theme.text(.caption))
                        .monospacedDigit()
                        .foregroundStyle(Theme.muted)
                    Spacer(minLength: 0)
                    stepButton("Next", symbol: "chevron.right", enabled: stepper.canGoNext, key: .rightArrow) {
                        step(.next)
                    }
                }
            }
        }
        .padding(.horizontal, 14)
        .padding(.top, 14)
        .padding(.bottom, 12)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Theme.cardFill))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.cardBorder))
        .padding(.horizontal, 8)
        .padding(.top, 2)
        .padding(.bottom, 4)
    }

    /// The reason line (spec 3.4): the reason words in the reason color,
    /// with no glyph in front (owner, 2026-11-12: "keep only the text"),
    /// then "· " and the full effort words. It is one Text, so it wraps as
    /// text and never cuts the effort.
    private var reasonLine: some View {
        let sign = ReasonSign.of(words)
        return Text("\(words.reason.label)\(Text(" · \(words.effort.label)").foregroundStyle(Theme.muted))")
            .font(Theme.text(.small))
            .foregroundStyle(sign.color)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// CardButtons is the row of buttons of the card. "Details" is the main
/// button, with the tooltip "View finding"; the neutral icons "Ignore" and
/// "Check again" follow it (owner, 2026-11-16). Each is as wide as its
/// content, because a full-width button was louder than the card's title
/// (owner, 2026-11-06). The button of `end` sits at the right edge (owner,
/// 2026-11-12), apart from the buttons that act on the list: "Copy prompt",
/// whose words become "Copied" after a press (R691), or the open button of an
/// app, macOS and Safari (R736). The open button is neutral, so "Details"
/// stays the one main button of the card. The Docker group has no Ignore
/// (R571). The row is its own view, so the copied flag is its own state.
struct CardButtons: View {
    let thing: Thing
    /// The button at the right edge (cardEndButton).
    let end: CardEndButton
    /// The thing whose prompt "Copy prompt" copies (cardPromptThing).
    let prompt: Thing
    let open: () -> Void
    let ignore: (() -> Void)?
    /// Starts a check; nil hides the icon.
    let checkAgain: (() -> Void)?
    /// True while the check runs: the icon turns and takes no press.
    let checking: Bool

    private var copied = CopiedFlag(for: .seconds(2))

    init(
        thing: Thing, end: CardEndButton, prompt: Thing? = nil, open: @escaping () -> Void, ignore: (() -> Void)?,
        checkAgain: (() -> Void)? = nil, checking: Bool = false
    ) {
        self.thing = thing
        self.end = end
        self.prompt = prompt ?? thing
        self.open = open
        self.ignore = ignore
        self.checkAgain = checkAgain
        self.checking = checking
    }

    var body: some View {
        HStack(spacing: 8) {
            Button("Details", action: open)
                .buttonStyle(FlareButtonStyle(.main))
                .help("View finding")
            if let ignore, showsIgnore(thing) {
                IconButton(symbol: "eye.slash", help: "Ignore", action: ignore)
            }
            if let checkAgain {
                CheckAgainButton(checking: checking, action: checkAgain)
            }
            Spacer(minLength: 0)
            switch end {
            case .open(let words, let target):
                Button { target.open() } label: {
                    HStack(spacing: 5) {
                        // The symbols of the detail view's open button:
                        // the gear for Software Update only, so an app and
                        // the App Store share the app symbol.
                        Image(systemName: target == .softwareUpdate ? "gear" : "arrow.up.forward.app")
                            .font(.system(size: 10, weight: .semibold))
                        Text(words.words)
                    }
                }
                .buttonStyle(FlareButtonStyle(.neutral))
                .help(ifAny: end.help)
                .accessibilityLabel(end.spokenLabel ?? words.words)
            case .copyPrompt:
                // The prompt is made only on a press, because a repo plan
                // can hold hundreds of packages and the card draws often.
                Button {
                    if let text = cardPrompt(for: prompt) {
                        Opener.copy(text)
                        copied.show()
                    }
                } label: {
                    CopyLabel(words: "Copy prompt", symbol: "sparkles", isOn: copied.isOn)
                }
                .buttonStyle(FlareButtonStyle(.neutral))
                .help(ifAny: end.help)
            case .none:
                EmptyView()
            }
        }
    }
}

extension NextUpCard {
    /// A link-style step button. The arrow keys are shortcuts of the two
    /// buttons, so they work while the popover window is key and no text
    /// field has the keyboard (the popover has none); no focus code is
    /// needed. A disabled button ignores its key.
    func stepButton(
        _ word: String, symbol: String, enabled: Bool, key: KeyEquivalent, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            HStack(spacing: 3) {
                if key == .leftArrow { Image(systemName: symbol).font(.system(size: 9, weight: .semibold)) }
                Text(word).font(Theme.text(.captionSemibold))
                if key == .rightArrow { Image(systemName: symbol).font(.system(size: 9, weight: .semibold)) }
            }
            .foregroundStyle(enabled ? Theme.accent : Theme.muted.opacity(0.5))
            .frame(minHeight: 24)
            .hoverFill(outset: 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .keyboardShortcut(key, modifiers: [])
        // The words name the act; the tooltip names the key, which the card
        // shows nowhere else.
        .help(key == .leftArrow ? "Shortcut: left arrow key" : "Shortcut: right arrow key")
    }
}

/// CardLabelText is the small label over the title of the card. Its first
/// part is the accent label; a part after " · " (the "Docker images" of
/// "Do this first · Docker images", R697) is quiet words, as mockup 5.2 sets
/// them, so the line keeps one accent word.
struct CardLabelText: View {
    let label: String

    var body: some View {
        if let dot = label.range(of: " · ") {
            Text(
                "\(Text(label[..<dot.lowerBound]).font(Theme.text(.captionSemibold)).foregroundStyle(Theme.accent))\(Text(label[dot.lowerBound...]).font(Theme.text(.caption)).foregroundStyle(Theme.muted))"
            )
        } else {
            Text(label)
                .font(Theme.text(.captionSemibold))
                .foregroundStyle(Theme.accent)
        }
    }
}

/// CardStepLines is the quiet block of fix steps on the card (ruling R544):
/// the numbered steps, each command in a one-line code block with Copy, "…"
/// when the detail view has more, and for the Docker group the line that
/// counts what Details holds (R697).
struct CardStepLines: View {
    let lines: [CardLine]
    /// The copy signal of the first command, which ⌘C copies.
    var copySignal: Int?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            let copyLine = cardCopyLine(lines)
            ForEach(Array(lines.enumerated()), id: \.offset) { index, line in
                switch line {
                case .step(let number, let text):
                    Text("\(number). \(text)")
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                case .command(let text, let copy):
                    CodeBlock(
                        text: text, copyText: copy, oneLine: true, copySignal: index == copyLine ? copySignal : nil)
                case .folder(let folder):
                    Text("In \(folder)")
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(2)
                        .truncationMode(.middle)
                case .moreInDetails(let commands, let steps):
                    Text(cardMoreWords(commands: commands, steps: steps))
                        .font(Theme.text(.caption))
                        .foregroundStyle(Theme.quiet)
                        .fixedSize(horizontal: false, vertical: true)
                case .more:
                    Text("…")
                        .font(Theme.text(.body))
                        .foregroundStyle(Theme.quiet)
                        .accessibilityLabel("More steps in the finding")
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
