import SwiftUI

// The calm block that takes the place of the lists when there is nothing to
// list: the all-clear view of board D, and the same block for the first scan,
// an engine that needs an update and an engine missing from the bundle.

/// MessageBlock is a tile with a glyph, a title and one line under it, as
/// the "Nothing urgent today" block of board D.
struct MessageBlock: View {
    let symbol: String
    let title: String
    let line: String?
    var tint: Color = Theme.accent

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            RoundedRectangle(cornerRadius: 9, style: .continuous)
                .fill(Theme.surface.mix(with: tint, by: 0.14))
                .frame(width: 36, height: 36)
                .overlay {
                    Image(systemName: symbol)
                        .font(.system(size: 15, weight: .semibold))
                        .foregroundStyle(tint)
                }
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(Theme.font(15, .medium))
                    .foregroundStyle(Theme.text)
                    .fixedSize(horizontal: false, vertical: true)
                if let line {
                    Text(line)
                        .font(Theme.font(12))
                        .foregroundStyle(Theme.muted)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 16)
        .padding(.top, 12)
        .padding(.bottom, 20)
    }
}

/// AllClearView is shown when a scan found no thing at all. Board D's words
/// ("Nothing urgent today. Done, or moved to tomorrow.") are for a day whose
/// This week and Later lists still have things; here every list is empty, so
/// the words say that (plan task 6).
struct AllClearView: View {
    var body: some View {
        MessageBlock(
            symbol: "checkmark",
            title: "Nothing to do",
            line: "Your Mac and code are up to date as far as Flare can see.")
    }
}
