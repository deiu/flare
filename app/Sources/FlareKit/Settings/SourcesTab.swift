import SwiftUI

// The Sources tab of the Settings window (ruling R420), a form of groups as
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
            SettingsGroup {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Data sources")
                        .font(Theme.font(.body, .medium))
                        .foregroundStyle(Theme.t1)
                    Text(DataSources.changed)
                        .font(Theme.font(.label))
                        .foregroundStyle(Theme.t2)
                        .fixedSize(horizontal: false, vertical: true)
                    // The NVD asks for this notice word for word, so it
                    // stands on its own line at the top, not inside the list.
                    Text(DataSources.nvdNotice)
                        .font(Theme.font(.label, .medium))
                        .foregroundStyle(Theme.t1)
                        .fixedSize(horizontal: false, vertical: true)
                    Text(DataSources.fullNotice)
                        .font(Theme.font(.label))
                        .foregroundStyle(Theme.t3)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            SettingsGroup {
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
                .font(Theme.font(.body, .medium))
                .foregroundStyle(Theme.t1)
            line(source.takes, color: Theme.t2)
            if let license = source.license {
                line("License: \(license)", color: Theme.t2)
            }
            line(source.credit, color: Theme.t3)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func line(_ words: String, color: Color) -> some View {
        Text(words)
            .font(Theme.font(.label))
            .foregroundStyle(color)
            .fixedSize(horizontal: false, vertical: true)
    }
}
