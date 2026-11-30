import SwiftUI

// The one command box of the panel (prototype `.cmd` and `.where`; plan of the
// two-part panel, Task 3). The repo plan (Task 5) uses it for the commands,
// checks and cooldown commands of a step, and for the override snippet, which
// has no "$" and its own words for the button; the pane of the Docker group
// uses it for the commands of an entry and the pull command of a FROM line
// that Flare cannot check. Settings has its own `CodeBlock` of Views/, with
// the well and the hairline of this box, because the boxes of Settings are
// narrower and cap a command by their own count (`CodeBlock.isLong`). The box
// only shows and copies: the app runs no command of a thing, so its one
// button puts the copy text that the caller gives on the clipboard
// (`actionCopyText`, `dockerCopyText`), and a command with no copy text (a
// control character, R291) shows with no button.

/// CommandBox is one command in the well, with its folder above it, "$" in
/// front of it and "Copy" at its end.
struct CommandBox: View {
    /// The folder that the command runs in, or "" for none.
    let folder: String
    let command: String
    /// The text that Copy gives, or nil for no Copy button.
    let copy: String?
    /// The words of the button under a long text: today's "Show the full
    /// command", or "Show the full snippet" for the override snippet.
    let moreWords: String
    /// False for a text that is not a command (the override snippet, which
    /// goes into a file): it shows with no "$" in front, as the prototype's
    /// `.cmd.snippet`.
    let prompt: Bool
    /// Where the box sits, which with the surface gives the most characters
    /// that one of its lines holds (`commandLineChars`), for the cap of a
    /// long text.
    let place: CommandBoxPlace

    @State private var showsAll = false
    private var copied = CopiedFlag(for: .seconds(2))
    /// Makes the row of the pane the person's choice before Copy acts
    /// (`PanePress`, R810).
    @Environment(\.panePress) private var press
    /// The surface decides how wide the pane is, so the line count of the
    /// box comes from it (`commandLineChars`).
    @Environment(\.panelSurface) private var surface

    init(
        folder: String = "", command: String, copy: String?, moreWords: String = "Show the full command",
        prompt: Bool = true, place: CommandBoxPlace = .pane
    ) {
        self.folder = folder
        self.command = command
        self.copy = copy
        self.moreWords = moreWords
        self.prompt = prompt
        self.place = place
    }

    var body: some View {
        // The cap is `paneCommandIsLong`, the rule of a long command at the
        // width of the box: it counts characters and lines, never the drawn
        // text, so it is the same on every draw (R662).
        let capped = paneCommandIsLong(command, lineChars: commandLineChars(place, on: surface)) && !showsAll
        let shape = RoundedRectangle(cornerRadius: 9, style: .continuous)
        VStack(alignment: .leading, spacing: 0) {
            if !folder.isEmpty {
                // Today's words of a command with a folder; the folder is
                // mono, as the prototype's `.where .mono`.
                Text("In \(Text(folder).font(Theme.mono(.caption)))")
                    .font(Theme.font(.caption))
                    .foregroundStyle(Theme.t3)
                    .lineBox(.caption)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(.bottom, 6)
            }
            HStack(alignment: .top, spacing: 10) {
                // "$" is a mark of the prompt, outside the text that a
                // person selects, so a selection never holds it.
                HStack(alignment: .firstTextBaseline, spacing: 0) {
                    if prompt {
                        Text("$ ")
                            .foregroundStyle(Theme.t3)
                            .accessibilityHidden(true)
                    }
                    Text(command)
                        .foregroundStyle(Theme.t1)
                        .lineLimit(capped ? paneCommandLines : nil)
                        .truncationMode(.tail)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                .font(Theme.mono())
                .lineBox(18, size: .mono)
                .padding(.top, 3)
                if let copy {
                    Button {
                        press {
                            Opener.copy(copy)
                            copied.show()
                        }
                    } label: {
                        CopyWords(copied: copied.isOn)
                    }
                    .buttonStyle(PanelSmallButtonStyle())
                    .help("Copy to the clipboard")
                }
            }
            .padding(.top, 9)
            .padding(.bottom, 9)
            .padding(.leading, 12)
            .padding(.trailing, 9)
            .background(shape.fill(Theme.well))
            .overlay(shape.strokeBorder(Theme.line, lineWidth: 1))
            if capped {
                MoreLink(words: moreWords) { showsAll = true }
                    .padding(.top, 6)
            }
        }
    }
}

/// CopyWords is the label of a Copy button: "Copy", and "Copied" in the
/// green of a done act for 2 seconds after a click (R691; the prototype's
/// `.btn.done`).
private struct CopyWords: View {
    let copied: Bool

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: copied ? "checkmark" : "doc.on.doc")
                .font(.system(size: 10, weight: .semibold))
                .accessibilityHidden(true)
            Text(copied ? "Copied" : "Copy")
        }
        .foregroundStyle(copied ? AnyShapeStyle(Theme.ok) : AnyShapeStyle(.foreground))
    }
}

/// MoreLink is a button in the accent that shows more in place (prototype
/// `.more-link`): "Show the full command", "Show all N flaws". Its words are
/// the caller's; the fill shows while the pointer is over it. Its press makes
/// the row of the pane the person's choice first (`PanePress`, R810, each
/// press claims its row).
struct MoreLink: View {
    let words: String
    let action: () -> Void
    @State private var hovered = false
    @Environment(\.panePress) private var press

    var body: some View {
        Button {
            press(action)
        } label: {
            Text(words)
                .font(Theme.font(.small, .semibold))
                .foregroundStyle(Theme.accent)
                .padding(.horizontal, 8)
                .frame(height: 28)
                .background(
                    RoundedRectangle(cornerRadius: 7, style: .continuous)
                        .fill(hovered ? Theme.accentTint : .clear)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        // The words line up with the text above, as the prototype's
        // negative margin; the fill reaches out into the margin.
        .padding(.leading, -8)
    }
}
