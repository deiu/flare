import SwiftUI

// The box of the flaws that stay open (`paneUpdated`): of an update that was
// updated and still has flaws, with no check (Part B row 22), and of a
// "partly" or "not fixed" result of "Check again" (Part B row 21, drawn by
// `CheckBanner`). "Updated to <version> <time>" in the green of a done act
// when the update has one, then what stays open, then the flaws that stay,
// at most 5, and "and N more". A flaw row shows its
// level in plain words and every tag of `flawTags`, as the flaw rows of the
// pane (`PaneFlawLine`, R807). It is in the attack tone
// only when every flaw is sure; with a flaw in doubt it has the calm look and
// quieter words, because Flare is not sure that the flaws apply
// (doubt-means-not-sure). It sits above the reason box, so the person reads
// first that the update or the check did not fix everything.

/// PaneUpdatedBox draws `paneUpdated` of one update.
struct PaneUpdatedBox: View {
    let box: PaneUpdated

    var body: some View {
        let note = box.note
        let shape = RoundedRectangle(cornerRadius: 10, style: .continuous)
        VStack(alignment: .leading, spacing: 6) {
            if let title = note.title {
                HStack(alignment: .firstTextBaseline, spacing: 7) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 12))
                        .accessibilityHidden(true)
                    Text(title)
                        .font(Theme.font(.small, .semibold))
                        .lineBox(.small)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .foregroundStyle(Theme.ok)
            }
            Text(note.headline)
                .font(Theme.font(.small, .medium))
                .foregroundStyle(note.sure ? Theme.attack : Theme.t2)
                .lineBox(.small)
                .fixedSize(horizontal: false, vertical: true)
            if !box.rows.isEmpty {
                VStack(alignment: .leading, spacing: 3) {
                    ForEach(box.rows, id: \.flaw.id) { row in
                        let flaw = row.flaw
                        HStack(spacing: 8) {
                            PanelFlawMark(mark: flawMark(flaw))
                            Text(flaw.id)
                                .font(Theme.mono(.tiny))
                                .foregroundStyle(Theme.t2)
                                .lineLimit(1)
                                .truncationMode(.middle)
                            Text(levelWords(flaw.level))
                                .foregroundStyle(Theme.t2)
                            ForEach(row.tags, id: \.words) { tag in
                                Text(tag.words)
                                    .font(Theme.font(.caption, tag.attack ? .semibold : .regular))
                                    .foregroundStyle(tag.attack ? Theme.attack : Theme.t2)
                            }
                        }
                        .font(Theme.font(.caption))
                        .lineLimit(1)
                        .lineBox(.caption)
                    }
                    if let more = box.more {
                        Text(CheckWords.more(more))
                            .font(Theme.font(.caption))
                            .foregroundStyle(Theme.t2)
                            .lineBox(.caption)
                    }
                }
                .padding(.top, 2)
            }
        }
        .padding(.vertical, 10)
        .padding(.leading, 14)
        .padding(.trailing, 12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(shape.fill(note.sure ? Theme.attackTint : Theme.calmTint))
        .overlay(shape.strokeBorder(note.sure ? Theme.attackLine : Theme.line, lineWidth: 1))
    }
}
