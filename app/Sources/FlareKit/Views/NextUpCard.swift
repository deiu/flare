import SwiftUI

// The card of the main view: one thing of the shown tab, above everything else
// (board D, "one card first; the rest waits"; popover redesign, spec 3.4). Its
// icon, a small label, its title, its reason words and its effort, the result
// of a check, its details (the count chips and what the fix changes, R749; the
// steps and commands are in "Details"), "Details", the "Ignore" and "Check
// again" icons, "Open in Claude" when Claude Desktop is installed and the card
// has a prompt (R750, R760, R787), else "Copy prompt", or, for an app, macOS
// and Safari, the open button (R736), and the steps through the tab (rulings
// R533 and R674). No button runs a command: the prompt only copies, "Open in
// Claude" only fills the prompt into Claude Desktop, which sends nothing until
// the person presses Return, and the open button only opens an app, the App
// Store (R737) or System Settings.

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
    /// takes the words and the details of its main entry, and counts the
    /// other entries (rulings R571 and R749). The icon and the open button
    /// stay those of the group.
    var group: ShownDockerGroup?
    /// What the check of this card says, or nil before any press.
    var check: CheckState?
    /// Starts a check of the thing; nil hides the button, for a popover with
    /// no controller.
    var checkAgain: (() -> Void)?
    /// Goes on to the next card after a result that ends this one; nil for a
    /// card with nothing to go on to.
    var nextThing: (() -> Void)?
    /// The file check of the open button (openTarget). A render test gives
    /// its own, because the apps of its outputs are not on the Mac that runs
    /// it.
    var exists: (String) -> Bool = { FileManager.default.fileExists(atPath: $0) }
    /// Claude Desktop, as the popover found it when its panel showed, or nil
    /// when it is not installed: every card with a prompt then keeps "Copy
    /// prompt" (rulings R750, R760 and R787).
    var claude: EditorApp?
    /// The time of the "Updated" note; a render test fixes it.
    var now: Date = Date()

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
                CheckResultView(state: check, thing: words, nextThing: nextThing, now: now)
            } else if let note = updateNote(words, outcome: nil, now: now) {
                // No press needed: the thing was updated and still has flaws.
                // The thing's own flaw list is what a "not fixed" check would
                // list, so the box reuses that rule.
                let left = flawsStillThere(.notFixed(count: words.flawList.isEmpty ? words.flaws : words.flawList.count), thing: words)
                UpdatedBox(note: note, flaws: left.flaws, remaining: left.remaining)
            }
            // A fixed thing or one that left the list has nothing left to
            // fix, so its details would be stale.
            if check?.endsTheCard != true {
                CardDetailsBlock(details: cardDetails(thing, group: group))
            }
            // The id gives each thing its own copied flag, so a step to the
            // next card never shows the copied line of the card before it.
            // A card that a check ended shows only "Next" (inside its result),
            // never "Details" next to it, so the card has one main button
            // (mockup 1.4).
            if offersCardActions(check) {
                let prompt = cardPromptThing(thing, groupMain: group?.main)
                CardButtons(
                    thing: thing, end: cardEndButton(for: thing, prompt: prompt, exists: exists, claude: claude),
                    prompt: prompt,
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
/// 2026-11-12), apart from the buttons that act on the list: "Open in Claude"
/// with "Copy prompt" in its menu (R750, R760, R787), "Copy prompt", whose
/// words become "Copied" after a press (R691), or the open button of an app,
/// macOS and Safari (R736). Each is neutral, so "Details" stays the one main
/// button of the card (mockup 1.4). The Docker group has no Ignore (R571). The
/// row is its own view, so the copied flag is its own state.
struct CardButtons: View {
    let thing: Thing
    /// The button at the right edge (cardEndButton).
    let end: CardEndButton
    /// The thing whose prompt "Copy prompt" copies (cardPromptThing). The
    /// press of "Open in Claude" opens the link of this thing too, so the
    /// Docker group card opens the link of its main entry (R787).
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
            case .openInClaude(let claude, _):
                // The prompt, the link and the agent folder are made only on
                // a press (claudeCardPress), as the prompt of "Copy prompt".
                // The fallback of a link that macOS cannot open is the
                // folder of the link in Claude Desktop (Opener.perform): the
                // repo, or the agent folder of every other kind, whose
                // location is no folder to start in (rulings R760 and R787).
                // An agent folder that cannot be made gives the copy of the
                // prompt.
                OpenInClaudeButton(
                    copied: copied.isOn, help: end.help, spokenLabel: end.spokenLabel,
                    open: {
                        switch claudeCardPress(for: prompt) {
                        case .open(let open):
                            Task { await Opener.perform(open, with: claude, on: WorkspacePlaces()) }
                        case .copy(let text):
                            Opener.copy(text)
                            copied.show()
                        case .nothing:
                            break
                        }
                    },
                    copy: copyPrompt)
            case .copyPrompt:
                Button(action: copyPrompt) {
                    CopyLabel(words: "Copy prompt", symbol: "sparkles", isOn: copied.isOn)
                }
                .buttonStyle(FlareButtonStyle(.neutral))
                .help(ifAny: end.help)
            case .none:
                EmptyView()
            }
        }
    }

    /// copyPrompt copies the prompt of the card and shows "Copied". The
    /// prompt is made only on a press, because a repo plan can hold hundreds
    /// of packages and the card draws often.
    private func copyPrompt() {
        if let text = cardPrompt(for: prompt) {
            Opener.copy(text)
            copied.show()
        }
    }
}

/// OpenInClaudeButton is the split button "Open in Claude ▾" at the right end
/// of the card of a repo (ruling R750), a Homebrew tool or a runtime (ruling
/// R760), an extension, an image, a Docker entry or the Docker group (ruling
/// R787). The main part opens Claude Desktop's Code tab in the repo, or in
/// the agent folder of Flare, with the prompt filled in; the arrow opens a
/// menu with "Copy prompt", because Flare cannot see a link that Claude
/// Desktop takes but does not fill, and the person then still has the
/// prompt. It has the neutral look, so "Details" stays the one main button
/// of the card (mockup 1.4), and the shape of the editor button of the
/// detail view, in the size of a card button. After "Copy prompt" its words
/// say "Copied" for 2 seconds (R691), because a menu item shows nothing.
struct OpenInClaudeButton: View {
    let copied: Bool
    let help: String?
    let spokenLabel: String?
    let open: () -> Void
    let copy: () -> Void

    /// The radius of a card button (FlareButtonStyle, regular size).
    private let radius: CGFloat = 7

    var body: some View {
        // The two parts have a gap of one point between their fills, so the
        // split reads with no line of its own color.
        HStack(spacing: 1) {
            Button(action: open) {
                // A row with no room left (a check that says "Checking…" in
                // words with Reduce motion on, R674) gets the glyph alone, not
                // "Open in Claude" broken over four lines; the tooltip and
                // VoiceOver still say what opens.
                ViewThatFits(in: .horizontal) {
                    CopyLabel(words: "Open in Claude", symbol: "arrow.up.forward.app", isOn: copied)
                    Image(systemName: copied ? "checkmark" : "arrow.up.forward.app")
                        .font(.system(size: 10, weight: .semibold))
                }
                .lineLimit(1)
                .padding(.leading, 12)
                .padding(.trailing, 10)
                .frame(minHeight: 28)
                // Each part lights alone, with the corners of its side.
                .hoverFill(.neutral, corners: RectangleCornerRadii(topLeading: radius, bottomLeading: radius))
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .help(ifAny: help)
            .accessibilityLabel(copied ? CopyLabel.copied : spokenLabel ?? "Open in Claude")
            Menu {
                Button("Copy prompt", action: copy)
            } label: {
                Image(systemName: "chevron.down")
                    .font(.system(size: 9, weight: .bold))
                    .frame(width: 24, height: 28)
                    .contentShape(Rectangle())
            }
            .menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            .hoverFill(.neutral, corners: RectangleCornerRadii(bottomTrailing: radius, topTrailing: radius))
            .help("Copy a prompt for your agent")
            .accessibilityLabel("More: Copy prompt")
        }
        .font(Theme.text(.smallMedium))
        .foregroundStyle(Theme.soft)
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

/// CardDetailsBlock is the quiet block of details on the card (R749): the
/// count chips of the detail view (R696), then the fix lines in the small
/// soft text and the count of the rest in the quiet caption. Each fix line
/// is one line, cut in the middle, so a long package name keeps its versions
/// at the end and the block keeps its height; the whole line is in Details.
struct CardDetailsBlock: View {
    let details: CardDetails

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !details.chips.isEmpty {
                CountChipsView(chips: details.chips)
            }
            if !details.lines.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(Array(details.lines.enumerated()), id: \.offset) { _, line in
                        lineView(line)
                    }
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func lineView(_ line: CardDetail) -> some View {
        switch line {
        case .package(_, _, _, _, let dev):
            // "dev" is a quiet mark, as on a package line of the plan view
            // (planPackageLine), so the eye reads the name and the versions.
            Text("\(Text(cardDetailWords(line)).foregroundStyle(Theme.soft))\(Text(dev ? " · dev" : "").foregroundStyle(Theme.quiet))")
                .font(Theme.text(.small))
                .monospacedDigit()
                .lineLimit(1)
                .truncationMode(.middle)
        case .fix:
            Text(cardDetailWords(line))
                .font(Theme.text(.small))
                .foregroundStyle(Theme.soft)
                .lineLimit(1)
                .truncationMode(.middle)
        case .more, .otherEntries:
            Text(cardDetailWords(line))
                .font(Theme.text(.caption))
                .foregroundStyle(Theme.quiet)
                .lineLimit(1)
        }
    }
}
