import SwiftUI

// The line of a ready update at the top of the main view, under the header
// and above the tabs (R791). It used to be a message of the bottom line,
// where "Docker was not running" or a scan error could hide it for weeks.
// Here no other message can, and a person sees at once that a new Flare
// waits.

/// UpdateLine draws "Flare <version> is available" and the button
/// "Update", which starts the check that the person starts.
struct UpdateLine: View {
    /// The height of the line: the button of 24 points in a row, with 8 above
    /// and below, as a line of the bottom line with a button. A fixed height
    /// keeps the popover from changing its size with the words.
    static let height: CGFloat = 40

    let version: String
    let update: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Image(systemName: "arrow.up.circle")
                .font(.system(size: 11))
                .foregroundStyle(Theme.quiet)
                .accessibilityHidden(true)
            Text("Flare \(version) is available")
                .font(Theme.text(.small))
                .foregroundStyle(Theme.soft)
                .lineLimit(1)
            Spacer(minLength: 0)
            Button(UpdateWords.update, action: update)
                .buttonStyle(FlareButtonStyle(.neutral, size: .inRow))
                .fixedSize()
                .help("Install the new version of Flare")
        }
        .padding(.leading, 16)
        .padding(.trailing, 12)
        .frame(maxWidth: .infinity, minHeight: Self.height, maxHeight: Self.height, alignment: .leading)
        .background(Theme.footerFill)
        .overlay(alignment: .bottom) { Rule(color: Theme.border) }
    }
}
