import SwiftUI

// The card of the main view: one thing of the shown tab, above everything
// else (board D, "one card first; the rest waits"; popover redesign, spec
// 3.4). Its top line with the label and the step control, its icon, its
// title, its reason words and its effort, the result of a check, its fix
// steps, "Details", the "Ignore" and "Check again" icons and "Copy prompt"
// (rulings R533, R674 and R704). No button runs a command: a command line
// and the prompt only copy.

struct NextUpCard: View {
    let thing: Thing
    /// The label of the top line: "Do this first", "Docker images", both, or
    /// nil (cardTopLabel).
    let label: String?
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
    /// True once the person began the fix of the thing (FixStarts): the row
    /// then offers "Check again" in words (R704).
    var started = false
    /// Called when a Copy of the card copies a command, so the popover can
    /// record the start (FixStarts.started).
    var copied: () -> Void = {}

    /// The thing whose words the card says.
    private var words: Thing { group?.main ?? thing }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            VStack(alignment: .leading, spacing: 6) {
                if let top = topLine {
                    CardTopLine(words: top.words, stepper: top.arrows ? stepper : nil, step: step)
                }
                HStack(alignment: .top, spacing: 12) {
                    ThingIcon(thing: thing, size: 40)
                    VStack(alignment: .leading, spacing: 4) {
                        RowTitleText(thing: words, style: .title, lighter: .title)
                            .foregroundStyle(Theme.text)
                            // Three lines hold the longest titles of the
                            // owner's Mac; the full title is in the detail
                            // view.
                            .lineLimit(3)
                            .fixedSize(horizontal: false, vertical: true)
                        DetailReasonLine(thing: words)
                    }
                }
            }
            if let check {
                CheckResultView(state: check, thing: words, nextThing: nextThing)
            }
            // A fixed thing or one that left the list has no fix to show.
            let lines = check?.endsTheCard == true ? [] : cardLines(thing, group: group)
            if !lines.isEmpty {
                CardStepLines(lines: lines, copySignal: copySignal, copied: copied)
            }
            // The id gives each thing its own copied flag, so a step to the
            // next card never shows the copied line of the card before it.
            // A card that a check ended shows only "Next" (inside its result),
            // never "Details" next to it, so the card has one main button
            // (mockup 1.4).
            if offersCardActions(check) {
                let checking = check?.isChecking == true
                CardButtons(
                    thing: thing, open: open, ignore: ignore, checkAgain: checkAgain, checking: checking,
                    look: .of(started: started, checking: checking))
                    .id(thing.id)
            }
        }
        .padding(.horizontal, 14)
        // The arrows are 24 points high and carry their own room, so the
        // card starts closer to its edge with a top line (mockup 1.2).
        .padding(.top, topLine == nil ? 14 : 8)
        .padding(.bottom, 12)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Theme.cardFill))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Theme.cardBorder))
        .padding(.horizontal, 8)
        .padding(.top, 2)
        .padding(.bottom, 4)
    }

    /// topLine gives what the top line of the card holds, or nil for no
    /// line (R704): the words of the label and the step position, and
    /// whether the arrows show. A card that a check ended (fixed, or left
    /// the list) keeps only the arrows: they still let the card go and the
    /// arrow keys still work there (R674), but its label and the position
    /// would name a list that no longer holds the thing. Mockup 1.4 draws
    /// that card with no top line; the arrows are the builder's choice.
    private var topLine: (words: String?, arrows: Bool)? {
        let arrows = stepper?.showsButtons == true
        if check?.endsTheCard == true {
            return arrows ? (nil, true) : nil
        }
        let words = cardTopLine(label: label, position: arrows ? stepper?.position : nil)
        guard words != nil || arrows else { return nil }
        return (words, arrows)
    }
}

/// CardTopLine is the top line of the card (R704, mockups 1.2 and 1.3): the
/// label and the step position at the left, and the two arrows at the
/// right. The arrows are plain glyphs, because they move the person and do
/// not act; "Previous" and "Next" are their tooltips and VoiceOver labels.
/// The arrow keys are their shortcuts, so they work while the popover
/// window is key and no text field has the keyboard (the popover has none);
/// a disabled arrow at an end ignores its key. The line has the height of
/// the arrows also with words only, so the card is as tall with a step
/// control as without one.
struct CardTopLine: View {
    let words: String?
    /// The stepper whose arrows show; nil for no arrows.
    let stepper: NextUpStepper?
    let step: (NextUpStepper.Direction) -> Void

    var body: some View {
        HStack(spacing: 2) {
            if let words {
                CardTopWords(words: words)
            }
            Spacer(minLength: 8)
            if let stepper {
                IconButton(
                    symbol: "chevron.left", help: "Previous", enabled: stepper.canGoPrevious, size: .inRow,
                    look: .plain, key: .leftArrow
                ) { step(.previous) }
                IconButton(
                    symbol: "chevron.right", help: "Next", enabled: stepper.canGoNext, size: .inRow, look: .plain,
                    key: .rightArrow
                ) { step(.next) }
            }
        }
        // The glyphs of the plain arrows sit inside their 24 point targets,
        // so the line reaches into the card's padding to put the last glyph
        // near the edge, as in mockup 1.2.
        .padding(.trailing, -4)
        .frame(height: FlareButtonStyle.Size.inRow.height)
    }
}

/// CardTopWords draws the words of the top line in the caption style:
/// "Do this first" in the accent, the one sign of the most urgent thing of
/// all, and every other word (the group's name, the step position) muted,
/// as mockups 1.3 and 5.2 set them. No capitals and no letter spacing
/// (R690). The figures are tabular, so the words do not shift as the
/// position counts.
struct CardTopWords: View {
    let words: String

    var body: some View {
        Group {
            if words.hasPrefix(cardFirstWords) {
                let rest = String(words.dropFirst(cardFirstWords.count))
                Text(
                    "\(Text(cardFirstWords).font(Theme.text(.captionSemibold)).foregroundStyle(Theme.accent))\(Text(rest).font(Theme.text(.caption)).foregroundStyle(Theme.muted))"
                )
            } else {
                Text(words)
                    .font(Theme.text(.caption))
                    .foregroundStyle(Theme.muted)
            }
        }
        .monospacedDigit()
        .lineLimit(1)
    }
}

/// CardButtons is the row of buttons of the card. "Details" is the main
/// button, with the tooltip "View finding"; the neutral icons "Ignore" and
/// "Check again" follow it (owner, 2026-11-16). Each is as wide as its
/// content, because a full-width button was louder than the card's title
/// (owner, 2026-11-06). "Copy prompt" sits at the right edge (owner,
/// 2026-11-12), apart from the buttons that act on the list, and its words
/// become "Copied" after a press (R691). After a copy "Check again" shows
/// its words and "Copy prompt" folds to its icon (`look`, R704), so the row
/// keeps about its width; a check that runs changes neither. The Docker
/// group has no Ignore (R571). The row is its own view, so the copied flag is its own
/// state.
struct CardButtons: View {
    let thing: Thing
    let open: () -> Void
    let ignore: (() -> Void)?
    /// Starts a check; nil hides the button.
    let checkAgain: (() -> Void)?
    /// True while the check runs: the button takes no press and says so.
    let checking: Bool
    /// How "Check again" and "Copy prompt" show (CardRowLook).
    let look: CardRowLook

    private var copied = CopiedFlag(for: .seconds(2))

    init(
        thing: Thing, open: @escaping () -> Void, ignore: (() -> Void)?, checkAgain: (() -> Void)? = nil,
        checking: Bool = false, look: CardRowLook = .of(started: false, checking: false)
    ) {
        self.thing = thing
        self.open = open
        self.ignore = ignore
        self.checkAgain = checkAgain
        self.checking = checking
        self.look = look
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
                if look.checkAgainWords {
                    // The thin accent ring of mockup 1.3 marks the next step
                    // without a second lavender fill next to "Details". A
                    // button that takes no press while its check runs is no
                    // step to take, so it loses the ring then.
                    CheckAgainButton(words: true, checking: checking, action: checkAgain)
                        .overlay(
                            RoundedRectangle(cornerRadius: FlareButtonStyle.Size.regular.radius, style: .continuous)
                                .strokeBorder(Theme.accent.opacity(checking ? 0 : 0.5))
                        )
                        .fixedSize()
                        .layoutPriority(1)
                } else {
                    CheckAgainButton(checking: checking, action: checkAgain)
                }
            }
            Spacer(minLength: 0)
            if cardCopiesPrompt(thing) {
                if look.promptAsIcon {
                    // The icon shows the check mark for the time of the
                    // flag, as the words show "Copied".
                    IconButton(
                        symbol: copied.isOn ? "checkmark" : "sparkles", help: "Copy prompt",
                        spokenWords: copied.isOn ? CopyLabel.copied : nil
                    ) { copyPrompt() }
                } else {
                    Button {
                        copyPrompt()
                    } label: {
                        CopyLabel(words: "Copy prompt", symbol: "sparkles", isOn: copied.isOn)
                    }
                    .buttonStyle(FlareButtonStyle(.neutral))
                    .help("Copy a prompt for your agent")
                }
            }
        }
    }

    /// copyPrompt copies the prompt of the card. The prompt is made only on
    /// a press, because a repo plan can hold hundreds of packages and the
    /// card draws often. A copied prompt is not a start of the fix: the
    /// agent may not run it, so the row keeps its look (R704 names the
    /// card's Copy only).
    private func copyPrompt() {
        if let text = cardPrompt(for: thing) {
            Opener.copy(text)
            copied.show()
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
    /// Called when a Copy of a command copies its text.
    var copied: () -> Void = {}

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
                        text: text, copyText: copy, oneLine: true, copySignal: index == copyLine ? copySignal : nil,
                        onCopy: copied)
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
