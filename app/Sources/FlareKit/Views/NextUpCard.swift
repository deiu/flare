import SwiftUI

// The card of the main view: one thing of the shown tab, above everything
// else (board D, "one card first; the rest waits"; popover redesign, spec
// 3.4). Its icon, a small label, its title, its reason words and its
// effort, the result of a check, its fix steps, "Details", the "Ignore" and
// "Check again" icons and "Copy prompt", and the steps through the tab
// (rulings R533 and R674). No button runs a command: a command
// line and the prompt only copy.

struct NextUpCard: View {
    let thing: Thing
    /// "Do this first" or the tab's name (cardLabel).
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
    /// takes the words of its main entry and the summary of its entries
    /// (ruling R571). The icon and the open button stay those of the group.
    var group: ShownDockerGroup?
    /// What the check of this card says, or nil before any press.
    var check: CheckState?
    /// Starts a check of the thing; nil hides the button, for a popover with
    /// no controller.
    var checkAgain: (() -> Void)?
    /// Goes on to the next card after a result that ends this one; nil for a
    /// card with nothing to go on to.
    var nextThing: (() -> Void)?

    /// The thing whose words the card says.
    private var words: Thing { group?.main ?? thing }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(alignment: .top, spacing: 12) {
                ThingIcon(thing: thing, size: 40)
                VStack(alignment: .leading, spacing: 4) {
                    // The label is written in plain case and drawn in
                    // capitals, as board D draws its card label, so VoiceOver
                    // reads words and not letters.
                    Text(label)
                        .textCase(.uppercase)
                        .font(Theme.font(11, .medium))
                        .kerning(0.66)
                        .foregroundStyle(Theme.accent)
                    RowTitleText(thing: words, size: 17, weight: .semibold, lighter: .medium)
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
                CardStepLines(lines: lines)
            }
            // The id gives each thing its own copied flag, so a step to the
            // next card never shows the copied line of the card before it.
            let offers = offersCardActions(check)
            CardButtons(
                thing: thing, open: open, ignore: offers ? ignore : nil, checkAgain: offers ? checkAgain : nil,
                checking: check?.isChecking == true)
                .id(thing.id)
            if let stepper, stepper.showsButtons {
                HStack(spacing: 10) {
                    stepButton("Previous", symbol: "chevron.left", enabled: stepper.canGoPrevious, key: .leftArrow) {
                        step(.previous)
                    }
                    Spacer(minLength: 0)
                    Text(stepper.position)
                        .font(Theme.font(11))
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
            .font(Theme.font(12))
            .foregroundStyle(sign.color)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// CardButtons is the row of buttons of the card. "Details" is the main
/// button, in the accent color, with the tooltip "View finding"; the soft
/// icons "Ignore" and "Check again" follow it (owner, 2026-11-16). Each is as
/// wide as its content, because a full-width button was louder than the
/// card's title (owner, 2026-11-06). "Copy prompt" sits at the right edge
/// (owner, 2026-11-12), apart from the buttons that act on the list. The
/// Docker group has no Ignore (R571). The row is its own view, so the copied
/// flag is its own state.
struct CardButtons: View {
    let thing: Thing
    let open: () -> Void
    let ignore: (() -> Void)?
    /// Starts a check; nil hides the icon.
    let checkAgain: (() -> Void)?
    /// True while the check runs: the icon turns and takes no press.
    let checking: Bool

    /// The copied line shows for 4 seconds, as under the fix of the detail
    /// view.
    private var copied = CopiedFlag(for: .seconds(4))

    init(
        thing: Thing, open: @escaping () -> Void, ignore: (() -> Void)?, checkAgain: (() -> Void)? = nil,
        checking: Bool = false
    ) {
        self.thing = thing
        self.open = open
        self.ignore = ignore
        self.checkAgain = checkAgain
        self.checking = checking
    }

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            HStack(spacing: 8) {
                Button(action: open) {
                    Text("Details")
                        .font(Theme.font(12, .semibold))
                        .foregroundStyle(Theme.ground)
                        .padding(.horizontal, 14)
                        .frame(minHeight: 28)
                        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.accent))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help("View finding")
                if let ignore, showsIgnore(thing) {
                    CardIconButton(symbol: "eye.slash", help: "Ignore", action: ignore)
                }
                if let checkAgain {
                    CheckAgainButton(checking: checking, action: checkAgain)
                }
                Spacer(minLength: 0)
                if cardCopiesPrompt(thing) {
                    // The prompt is made only on a press, because a repo plan
                    // can hold hundreds of packages and the card draws often.
                    Button {
                        if let text = cardPrompt(for: thing) {
                            Opener.copy(text)
                            copied.show()
                        }
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: "sparkles")
                                .font(.system(size: 10, weight: .semibold))
                            Text("Copy prompt")
                                .font(Theme.font(12, .medium))
                        }
                        .foregroundStyle(Theme.accent)
                        .padding(.horizontal, 10)
                        .frame(minHeight: 28)
                        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(Theme.softFill))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help("Copy a prompt for your agent")
                }
            }
            if copied.isOn {
                CopiedLine(words: "Copied. Paste it into your agent.")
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
                Text(word).font(Theme.font(11, .medium))
                if key == .rightArrow { Image(systemName: symbol).font(.system(size: 9, weight: .semibold)) }
            }
            .foregroundStyle(enabled ? Theme.accent : Theme.muted.opacity(0.5))
            .frame(minHeight: 24)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .keyboardShortcut(key, modifiers: [])
    }
}

/// CardStepLines is the quiet block of fix steps on the card (ruling R544):
/// the numbered steps, each command in a one-line code block with Copy, and
/// "…" when the detail view has more.
struct CardStepLines: View {
    let lines: [CardLine]

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                switch line {
                case .step(let number, let text):
                    Text("\(number). \(text)")
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.soft)
                        .fixedSize(horizontal: false, vertical: true)
                case .command(let text, let copy):
                    CodeBlock(text: text, copyText: copy, copiedWords: "Copied. Paste it into a terminal.", oneLine: true)
                case .summary(let text):
                    Text(text)
                        .font(Theme.font(12, .medium))
                        .foregroundStyle(Theme.text)
                        .fixedSize(horizontal: false, vertical: true)
                case .folder(let folder):
                    Text("In \(folder)")
                        .font(Theme.font(11))
                        .foregroundStyle(Theme.quiet)
                        .lineLimit(2)
                        .truncationMode(.middle)
                case .more:
                    Text("…")
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.quiet)
                        .accessibilityLabel("More steps in the finding")
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
