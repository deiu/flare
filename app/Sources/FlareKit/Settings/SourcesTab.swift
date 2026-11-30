import SwiftUI

// The Sources tab of the Settings window (ruling R420), a grouped form as
// every tab (R699): the sources of the vulnerability data in short form,
// with what Flare takes, the license and the credit of each, the NVD notice
// word for word and the line that points to the full notice in the feed.
// The list is static (DataSources), so the tab needs no model and runs no
// command.

/// SourcesTab is the fifth tab of the Settings window.
struct SourcesTab: View {
    var body: some View {
        // The list is taller than a 13 inch screen, so the form scrolls in
        // the cap of the Settings window (R738).
        SettingsForm {
            Section {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Data sources")
                        .font(PanelTheme.font(.body, .medium))
                        .foregroundStyle(PanelTheme.t1)
                    Text(DataSources.changed)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t2)
                        .fixedSize(horizontal: false, vertical: true)
                    // The NVD asks for this notice word for word, so it
                    // stands on its own line at the top, not inside the list.
                    Text(DataSources.nvdNotice)
                        .font(PanelTheme.font(.label, .medium))
                        .foregroundStyle(PanelTheme.t1)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(DataSources.fullNotice)
                        .font(PanelTheme.font(.label))
                        .foregroundStyle(PanelTheme.t3)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Section {
                ForEach(DataSources.all, id: \.name) { source in
                    SourceRow(source: source)
                }
            }
        }
        .textSelection(.enabled)
    }
}

/// SourceRow is one source of the list: its name, what Flare takes, the
/// license and the credit line.
private struct SourceRow: View {
    let source: DataSource

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(source.name)
                .font(PanelTheme.font(.body, .medium))
                .foregroundStyle(PanelTheme.t1)
            line(source.takes, color: PanelTheme.t2)
            if let license = source.license {
                line("License: \(license)", color: PanelTheme.t2)
            }
            line(source.credit, color: PanelTheme.t3)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func line(_ words: String, color: Color) -> some View {
        Text(words)
            .font(PanelTheme.font(.label))
            .foregroundStyle(color)
            .fixedSize(horizontal: false, vertical: true)
    }
}
