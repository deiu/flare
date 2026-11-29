import AppKit
import SwiftUI

// The header of the list column (prototype `.q-head`; plan of the two-part
// panel, Task 7): the mark, "Flare", the "Update" pill of a ready update
// (O5), the search button, the scan button and the more menu (B16). It is 50
// points high, with the prototype's padding of 16 points at the left and 10
// at the right. The time of the last scan is not here any more: it moved to
// the status line at the bottom of the list (O4). What the header offers is
// `panelHeaderOffer`; the pill shows in every state, as the update line of
// the old main view did (R791).

/// ListHeader is the top of the list column.
struct ListHeader: View {
    /// The mark is lit while the Urgent tab has updates.
    let lit: Bool
    let offer: PanelHeaderOffer
    /// A scan runs: the ring takes the place of the arrow, and the button
    /// takes no click.
    let scanning: Bool
    /// The version of a ready update of Flare (`UpdateModel.ready`), or nil.
    let update: String?
    let installUpdate: () -> Void
    let scanNow: () -> Void
    let menu: PanelMenuActions

    var body: some View {
        HStack(spacing: 8) {
            PanelMark(lit: lit)
            Text("Flare")
                .font(PanelTheme.font(.wordmark, .semibold))
                .tracking(-0.15)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 0)
            if let update {
                UpdatePill(version: update, action: installUpdate)
            }
            if offer.search {
                // Task 8 gives the search its field and its keys; until then
                // the button is in its place and does nothing.
                HeaderIconButton(symbol: "magnifyingglass", help: "Search", action: {})
            }
            if offer.scan {
                ScanButton(scanning: scanning, action: scanNow)
            }
            MoreMenu(update: update, ignoredOn: offer.ignored, actions: menu, installUpdate: installUpdate)
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .frame(height: 50)
    }
}

/// PanelMenuActions are the items of the more menu that act outside the
/// header: Settings, the Ignored list and Quit.
struct PanelMenuActions {
    let settings: () -> Void
    let ignored: () -> Void
    let quit: () -> Void
}

/// UpdatePill is "Update" with its arrow in the accent color and a thin
/// accent ring (prototype `.pill`): 22 points high, 11.5 point semibold
/// words. The tooltip holds the sentence of the old update line (O5), so the
/// pill says what it updates to.
private struct UpdatePill: View {
    let version: String
    let action: () -> Void
    @State private var hovered = false
    /// The shape of the pill: a rounded rectangle with a radius a little
    /// under half its height. A `Capsule`, and a radius of half the height,
    /// drew small marks at the two ends of the ring in the renders.
    private let pill = RoundedRectangle(cornerRadius: 9, style: .continuous)

    var body: some View {
        Button(action: action) {
            HStack(spacing: 5) {
                Image(systemName: "arrow.up.circle")
                    .font(.system(size: 12, weight: .medium))
                    .accessibilityHidden(true)
                Text(UpdateWords.update)
                    .font(PanelTheme.font(.caption, .semibold))
            }
            .foregroundStyle(PanelTheme.accent)
            .padding(.horizontal, 9)
            .frame(height: 22)
            .background(pill.fill(hovered ? PanelTheme.accentTint : .clear))
            .overlay(pill.strokeBorder(PanelTheme.accentLine, lineWidth: 1))
            .contentShape(pill)
        }
        .buttonStyle(.plain)
        .fixedSize()
        .onHover { hovered = $0 }
        .help(UpdateWords.ready(version))
        .accessibilityLabel(UpdateWords.update)
        .accessibilityHint(UpdateWords.ready(version))
    }
}

/// HeaderIconButton is a glyph button of the header (prototype `.icon-btn`):
/// 28 by 28 points, the glyph in `t3`, and `t1` on the hover fill.
private struct HeaderIconButton: View {
    let symbol: String
    let help: String
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            HeaderGlyph(symbol: symbol, hovered: hovered)
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(help)
        .accessibilityLabel(help)
    }
}

/// HeaderGlyph is the label of a glyph button of the header: the glyph at
/// the prototype's 15 points on a square of 28 with a corner of 7.
private struct HeaderGlyph: View {
    let symbol: String
    let hovered: Bool

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(hovered ? PanelTheme.t1 : PanelTheme.t3)
            .frame(width: 28, height: 28)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous).fill(hovered ? PanelTheme.hover : .clear))
            .contentShape(Rectangle())
            .accessibilityHidden(true)
    }
}

/// ScanButton is "Scan now" (`arrow.clockwise`, R713). While a scan runs
/// the ring of R784 takes the place of the arrow and the button takes no
/// click; with Reduce motion on the ring stands still, and the status zone
/// says "Scanning…" in words (`statusScanWordsAbove` above a message). The
/// button keeps its 28 points, so the header never moves when a scan starts
/// or ends (one layout, also beside the "Update" pill).
private struct ScanButton: View {
    let scanning: Bool
    let action: () -> Void
    @State private var hovered = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.panelReduceMotion) private var renderReduceMotion

    var body: some View {
        Button(action: action) {
            if scanning {
                ScanRing(size: 13, lineWidth: 1.8, turning: !(renderReduceMotion ?? reduceMotion))
                    .frame(width: 28, height: 28)
            } else {
                HeaderGlyph(symbol: "arrow.clockwise", hovered: hovered)
            }
        }
        .buttonStyle(.plain)
        .disabled(scanning)
        .onHover { hovered = $0 }
        // Today's words of the button, also in its two states.
        .help(scanning ? "Scanning" : "Scan now")
        .accessibilityLabel(scanning ? "Scanning" : "Scan now")
    }
}

extension EnvironmentValues {
    /// panelReduceMotion stands in for Reduce motion in the scan button and
    /// the status zone, for a render test only: SwiftUI gives no way to set
    /// Reduce motion, and a render of a scan with Reduce motion must show the
    /// still ring and the line "Scanning…" above a message.
    @Entry var panelReduceMotion: Bool? = nil
}

/// MoreMenu is the last button of the header (B16): "Settings…", "Ignored
/// updates" (off while nothing is ignored), "Update to Flare <version>…"
/// while an update is ready (the item of the old gear menu), and "Quit
/// Flare" after a line. "Keep open in a window" comes with stage 3 (O8). The keys of Settings and Quit come with
/// the key map of Task 8 (`PanelCommand`).
///
/// The menu takes the button look of SwiftUI and not the pop-up button of
/// AppKit, as the old gear did: SwiftUI draws the glyph, so the render tests
/// draw it too.
private struct MoreMenu: View {
    let update: String?
    /// "Ignored updates" is on (`PanelHeaderOffer.ignored`).
    let ignoredOn: Bool
    let actions: PanelMenuActions
    let installUpdate: () -> Void
    @State private var hovered = false

    var body: some View {
        Menu {
            Button(action: actions.settings) { Label("Settings…", systemImage: "gearshape") }
            Button(action: actions.ignored) { Label("Ignored updates", systemImage: "eye.slash") }
                .disabled(!ignoredOn)
            if let update {
                Button(action: installUpdate) {
                    Label("Update to Flare \(update)…", systemImage: "arrow.up.circle")
                }
            }
            Divider()
            Button(action: actions.quit) { Label("Quit Flare", systemImage: "power") }
        } label: {
            HeaderGlyph(symbol: "ellipsis", hovered: hovered)
        }
        .menuStyle(.button)
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .fixedSize()
        .onHover { hovered = $0 }
        .help("More")
        .accessibilityLabel("More")
        // A ready update, which the menu lists, is named in the hint, so
        // VoiceOver announces it, as on the old gear.
        .accessibilityHint(update.map { UpdateWords.ready($0) } ?? "")
    }
}
