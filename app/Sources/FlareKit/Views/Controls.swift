import SwiftUI

// The small controls that Settings and the panel use: the command block of
// Settings with its Copy button and the button that shows the rest of a
// capped block, the copied state of a copy button (Settings and the panel),
// "Scan now" in words (the Health tab) and the flow layout of the chips (the
// pane). `CopiedFlag` is the one that Settings and the panel share now; the
// command block and the flow layout were shared with the views of the old
// popover too, and stayed here when those views went.

/// CodeBlock is a command or a snippet in a mono block whose text can be
/// selected, with a "Copy" button. The block shows `text`; Copy puts
/// `copyText` on the clipboard, which for a command is the full cd line, and
/// shows "Copied" in its Copy button for 2 seconds. A long text shows its
/// first `lines` lines and a button with `moreWords` that shows it all; Copy
/// gives the full text in both states.
struct CodeBlock: View {
    let text: String
    /// The text that Copy gives. nil hides the Copy button: the text still
    /// shows and can be selected, but Flare does not offer a line that is
    /// not safe to paste (ruling R291).
    let copyText: String?
    let moreWords: String

    @State private var showsAll = false
    private var copied = CopiedFlag(for: .seconds(2))

    /// `moreWords` is the button of a long text; a block whose text is never
    /// long leaves the words out.
    init(text: String, copyText: String?, moreWords: String = "") {
        self.text = text
        self.copyText = copyText
        self.moreWords = moreWords
    }

    /// The lines that a long text shows before its button.
    static let lines = 4

    /// isLong says whether `text` takes more than four lines in the block.
    /// It counts characters and line ends and does not measure the drawn
    /// text, so the cap is the same in a window and in ImageRenderer, which
    /// draws once and never sees a measured state. The cap was set for the
    /// block of the old popover, about 29 mono characters wide, so 120
    /// characters always wrap to more than four lines there; a shorter text
    /// that wraps to five shows in full, which costs a line and never hides
    /// text without a button.
    static func isLong(_ text: String) -> Bool {
        text.split(separator: "\n", omittingEmptySubsequences: false).count > lines || text.count > 120
    }

    var body: some View {
        let capped = Self.isLong(text) && !showsAll
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .top, spacing: 8) {
                Text(text)
                    .font(Theme.text(.code))
                    .foregroundStyle(Theme.text)
                    .lineLimit(capped ? Self.lines : nil)
                    .truncationMode(.tail)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.vertical, 4)
                if let copyText {
                    CopyButton(isOn: copied.isOn) { copy(copyText) }
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 8)
            .padding(.vertical, 8)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Theme.ground))
            .overlay(RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Theme.border))
            if capped {
                ShowMoreButton(words: moreWords) { showsAll = true }
            }
        }
    }

    /// copy fills the clipboard and shows the copied line, so the person
    /// sees that the click worked and where the text goes. It runs nothing.
    private func copy(_ copyText: String) {
        Opener.copy(copyText)
        copied.show()
    }
}


/// CopyButton is the "Copy" button of a code block; the block says what was
/// copied by its words, which become "Copied" for a moment (R691). It is a
/// neutral button of the row size (24 points high), as it sits inside a
/// command block.
struct CopyButton: View {
    var isOn = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            CopyLabel(words: "Copy", isOn: isOn)
                .frame(minWidth: 52)
        }
        .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
        .help("Copy to the clipboard")
    }
}

/// ShowMoreButton shows the rest of a capped list in place.
struct ShowMoreButton: View {
    let words: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Text(words)
                .font(Theme.text(.smallMedium))
                .foregroundStyle(Theme.accent)
                .frame(minHeight: 28)
                .hoverFill(outset: 6)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }
}

/// CopiedFlag is the state of a copy button: on after a click, and off
/// again after `duration`, when the button's words go back (R691). The Copy
/// of a command and "Copy prompt" share it, so both treat a second click the
/// same way.
struct CopiedFlag: DynamicProperty {
    let duration: Duration
    @State private var on = false
    @State private var reset: Task<Void, Never>?

    init(for duration: Duration) {
        self.duration = duration
    }

    /// isOn says whether the button shows "Copied".
    var isOn: Bool { on }

    /// show turns the flag on and starts the time again. A second click
    /// cancels the timer of the first, so an older timer never ends the
    /// "Copied" of a newer click.
    @MainActor
    func show() {
        on = true
        reset?.cancel()
        reset = Task { @MainActor in
            try? await Task.sleep(for: duration)
            if !Task.isCancelled {
                on = false
            }
        }
    }
}

/// ScanNowButton is "Scan now" in words, for the Health tab, whose text
/// says "Press Scan now". While a scan runs it shows a ring and
/// "Scanning…" and takes no click. Both labels are laid out and only one
/// shows, so the button keeps the width of the wider one and does not jump
/// when a scan starts or ends.
struct ScanNowButton: View {
    let scanning: Bool
    /// The words of the button. The verdict row of the Health tab says
    /// "Scan Now", as the menus of macOS write a command (R701).
    var words = "Scan now"
    /// The look and size of the button: plain words by default, and a
    /// neutral button of the row size in the verdict row of the Health tab,
    /// as mockup 6.4 draws it (R701).
    var look: FlareButtonStyle.Look = .plain
    var size: FlareButtonStyle.Size = .regular
    let action: () -> Void

    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Button(action: action) {
            ZStack {
                Text(words)
                    .opacity(scanning ? 0 : 1)
                HStack(spacing: 5) {
                    // The ring exists only while a scan runs, so it never
                    // turns out of sight. The clear color keeps its place,
                    // because an empty view with a frame takes no width.
                    ZStack {
                        Color.clear
                        if scanning {
                            // The ring takes the colors of Theme, so it shows
                            // in the light and the dark scheme (R706, R784).
                            // With Reduce motion it stands still.
                            ScanRing(turning: !reduceMotion)
                        }
                    }
                    .frame(width: Self.spinnerSize, height: Self.spinnerSize)
                    Text("Scanning…")
                }
                .opacity(scanning ? 1 : 0)
            }
        }
        // The plain look by default: words only, because a scan is a quiet
        // act that Flare also does by itself (R691). While a scan runs the
        // button is disabled, and keeps its full opacity so the ring
        // stays readable.
        .buttonStyle(FlareButtonStyle(look, size: size, dimsWhenDisabled: false))
        .disabled(scanning)
        .accessibilityLabel(scanning ? "Scanning" : words)
    }

    /// The side of the ring, in points.
    private static let spinnerSize: CGFloat = 16
}

/// ChipFlow lays its subviews out in lines, left to right, and starts a new
/// line when the next one does not fit. It reads only the ideal sizes of its
/// subviews in the pass that asks, and keeps no stored measure, so its height
/// is right on the first layout pass (R662).
struct ChipFlow: Layout {
    let spacing: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        arrange(width: proposal.width ?? .infinity, subviews: subviews).size
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let places = arrange(width: bounds.width, subviews: subviews).places
        for (subview, place) in zip(subviews, places) {
            subview.place(
                at: CGPoint(x: bounds.minX + place.origin.x, y: bounds.minY + place.origin.y),
                proposal: ProposedViewSize(place.size))
        }
    }

    /// arrange gives the frame of each subview in lines no wider than
    /// `width`, and the size of the whole. A subview wider than a line gets
    /// the line's width, so its words are cut in its own place.
    private func arrange(width: CGFloat, subviews: Subviews) -> (size: CGSize, places: [CGRect]) {
        var places: [CGRect] = []
        var x: CGFloat = 0
        var y: CGFloat = 0
        var lineHeight: CGFloat = 0
        var widest: CGFloat = 0
        for subview in subviews {
            var size = subview.sizeThatFits(.unspecified)
            size.width = min(size.width, width)
            if x > 0, x + size.width > width {
                y += lineHeight + spacing
                x = 0
                lineHeight = 0
            }
            places.append(CGRect(origin: CGPoint(x: x, y: y), size: size))
            x += size.width + spacing
            lineHeight = max(lineHeight, size.height)
            widest = max(widest, x - spacing)
        }
        return (CGSize(width: widest, height: places.isEmpty ? 0 : y + lineHeight), places)
    }
}
