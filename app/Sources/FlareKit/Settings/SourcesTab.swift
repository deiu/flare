import SwiftUI

// The Sources tab of the Settings window (ruling R420): the sources of the
// vulnerability data in short form, with what Flare takes, the license and
// the credit of each, the NVD notice word for word and the line that points
// to the full notice in the feed. The list is static (DataSources), so the
// tab needs no model and runs no command.

/// SourcesTab is the fifth tab of the Settings window.
struct SourcesTab: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 6) {
                Text("Data sources")
                    .font(Theme.text(.bodyMedium))
                    .foregroundStyle(Theme.text)
                Text(DataSources.changed)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.soft)
                    .fixedSize(horizontal: false, vertical: true)
                // The NVD asks for this notice word for word, so it stands
                // on its own line at the top, not inside the list.
                Text(DataSources.nvdNotice)
                    .font(Theme.text(.smallMedium))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                Text(DataSources.fullNotice)
                    .font(Theme.text(.small))
                    .foregroundStyle(Theme.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            // The list is taller than a 13 inch screen, and the Settings
            // window takes the height of a tab when the tab shows (R296, R676), so
            // the tab has one fixed height and the list scrolls.
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(DataSources.all, id: \.name) { source in
                        SourceRow(source: source)
                    }
                }
            }
        }
        .padding(.vertical, 8)
        .frame(width: settingsWidth, height: Self.height, alignment: .topLeading)
        .background(Theme.surface)
        .foregroundStyle(Theme.text)
        .textSelection(.enabled)
    }

    /// The height of the tab in points, as the Agent access tab, so the
    /// window stays on a 13 inch screen.
    static let height: CGFloat = 580
}

/// SourceRow is one source: its name, what Flare takes, the license and the
/// credit line, under a rule.
private struct SourceRow: View {
    let source: DataSource

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(source.name)
                .font(Theme.text(.bodyMedium))
                .foregroundStyle(Theme.text)
            line(source.takes, color: Theme.soft)
            if let license = source.license {
                line("License: \(license)", color: Theme.soft)
            }
            line(source.credit, color: Theme.muted)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .top) { Rule() }
    }

    private func line(_ words: String, color: Color) -> some View {
        Text(words)
            .font(Theme.text(.caption))
            .foregroundStyle(color)
            .fixedSize(horizontal: false, vertical: true)
    }
}
