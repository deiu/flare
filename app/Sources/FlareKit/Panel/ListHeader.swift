import AppKit
import SwiftUI

// The header of the list column (prototype `.q-head`; plan of the two-part
// panel, Tasks 7 and 8): the mark, "Flare", the "Update" pill of a ready
// update (O5), the search button, the scan button and the more menu (B16).
// The tooltips and the menu show the signs of the keys of `PanelCommand`, as
// the prototype does ("Search (/)", "Scan now (⌘R)", "⌘," and "⌘Q"). It is 50
// points high, with the prototype's padding of 16 points at the left and 10
// at the right. The time of the last scan is not here any more: it moved to
// the status line at the bottom of the list (O4), which draws nothing while
// Flare works fine, and the status view has it always. What the header
// offers is `panelHeaderOffer`; the pill shows in every state, as the update
// line of the old main view did (R791).

/// ListHeader is the top of the list column.
struct ListHeader: View {
    /// The spark of the mark is lit while the Urgent tab has updates.
    let lit: Bool
    let offer: PanelHeaderOffer
    /// A scan runs: the ring takes the place of the arrow, and the button
    /// takes no click.
    let scanning: Bool
    /// The version of a ready update of Flare (`UpdateModel.ready`), or nil.
    let update: String?
    let installUpdate: () -> Void
    let scanNow: () -> Void
    /// The search field shows: the search button looks pressed.
    let searchOn: Bool
    /// Opens the search, or closes it while it shows.
    let toggleSearch: () -> Void
    let menu: PanelMenuActions

    var body: some View {
        HStack(spacing: 8) {
            PanelMark(lit: lit)
            Text("Flare")
                .font(Theme.font(.wordmark, .semibold))
                .tracking(-0.15)
                .accessibilityAddTraits(.isHeader)
            Spacer(minLength: 0)
            if let update {
                UpdatePill(version: update, action: installUpdate)
            }
            if offer.search {
                // A second click closes the search, as in the prototype.
                HeaderIconButton(
                    symbol: "magnifyingglass", label: "Search", help: PanelCommand.search.help("Search"),
                    pressed: searchOn, action: toggleSearch)
            }
            if offer.scan {
                ScanButton(scanning: scanning, action: scanNow)
            }
            MoreMenu(
                update: update, advisoriesOn: offer.advisories, ignoredOn: offer.ignored, actions: menu)
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .frame(height: 50)
    }
}

/// PanelMenuActions are the items of the more menu that act outside the
/// header: Settings, the Ignored list, the status view, the move of the
/// content to the other surface, the update item and Quit.
struct PanelMenuActions {
    let settings: () -> Void
    var advisories: () -> Void = {}
    /// The SF Symbol of "Advisories".
    static let advisoriesSymbol = "info.circle"
    var networkView: () -> Void = {}
    /// The SF Symbol of "Network".
    static let networkSymbol = "network"
    let ignored: () -> Void
    /// "Flare status": opens the status view at its top
    /// (`pressStatusItem`).
    let status: () -> Void
    /// The SF Symbol of "Flare status". PanelSurfaceTests checks that this
    /// macOS draws it, because a name with a typo gives an empty slot in the
    /// menu.
    static let statusSymbol = "waveform.path.ecg"
    /// The item that moves the content to the other surface
    /// (`panelSurfaceItem`), nil when the app gave no way to move it.
    var surface: PanelSurfaceItem? = nil
    /// Moves the content to the surface of the item.
    var move: (PanelSurface) -> Void = { _ in }
    /// The update item ("Check for updates" or "Update to Flare <version>…",
    /// `panelUpdateItem`), nil in a build that does not check for updates.
    var update: PanelUpdateItem? = nil
    /// Starts the Sparkle check behind `update`.
    var checkUpdate: () -> Void = {}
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
                    .font(Theme.font(.caption, .semibold))
            }
            .foregroundStyle(Theme.accent)
            .padding(.horizontal, 9)
            .frame(height: 22)
            .background(pill.fill(hovered ? Theme.accentTint : .clear))
            .overlay(pill.strokeBorder(Theme.accentLine, lineWidth: 1))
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
/// 28 by 28 points, the glyph in `t3`, and `t1` on the hover fill. A pressed
/// button (the search while it shows, prototype `[aria-pressed="true"]`) has
/// the `soft` fill and the glyph in `t1`.
private struct HeaderIconButton: View {
    let symbol: String
    /// The words that VoiceOver reads, with no key sign.
    let label: String
    /// The tooltip, with the sign of the key.
    let help: String
    var pressed = false
    let action: () -> Void
    @State private var hovered = false

    var body: some View {
        Button(action: action) {
            HeaderGlyph(symbol: symbol, hovered: hovered, pressed: pressed)
        }
        .buttonStyle(.plain)
        .onHover { hovered = $0 }
        .help(help)
        .accessibilityLabel(label)
        .accessibilityAddTraits(pressed ? .isSelected : [])
    }
}

/// HeaderGlyph is the label of a glyph button of the header: the glyph at
/// the prototype's 15 points on a square of 28 with a corner of 7.
private struct HeaderGlyph: View {
    let symbol: String
    let hovered: Bool
    var pressed = false

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .medium))
            .foregroundStyle(hovered || pressed ? Theme.t1 : Theme.t3)
            .frame(width: 28, height: 28)
            .background(
                RoundedRectangle(cornerRadius: 7, style: .continuous)
                    .fill(pressed ? Theme.soft : hovered ? Theme.hover : .clear))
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
        // Today's words of the button, also in its two states, and the sign
        // of its key, as the prototype's tooltip has it.
        .help(scanning ? "Scanning" : PanelCommand.scanNow.help("Scan now"))
        .accessibilityLabel(scanning ? "Scanning" : "Scan now")
    }
}

extension EnvironmentValues {
    /// panelReduceMotion stands in for Reduce motion in the scan button, the
    /// status zone and the pane (the tile of the first scan, the ring of a
    /// check in the action bar and under a Docker entry), for a test only:
    /// SwiftUI gives no way to set Reduce motion, and a render of a scan with
    /// Reduce motion must show the still ring and the line "Scanning…" above
    /// a message, and a test of the pane must not depend on the setting of
    /// the Mac that runs it.
    @Entry var panelReduceMotion: Bool? = nil
}

/// MoreMenu is the last button of the header (B16): "Settings…", "Check for
/// updates" or "Update to Flare <version>…" in a release build
/// (`panelUpdateItem`), "Ignored updates" (off while nothing is ignored),
/// "Flare status" (the way to the status view while the status zone draws no
/// line, because Flare works fine), "Keep open in a window" on the panel or
/// "Back to the menu bar" on the window (`panelSurfaceItem`, O8), and "Quit
/// Flare" after a line. "Settings…" and "Quit Flare" show the signs of their
/// keys (`PanelCommand`, B16), as the items of the old gear did.
///
/// The menu takes the button look of SwiftUI and not the pop-up button of
/// AppKit, as the old gear did: SwiftUI draws the glyph, so the render tests
/// draw it too. The key of an item is meant to work only while the menu is
/// open, so that ⌘, and ⌘Q never run twice next to the hidden buttons of the
/// root; no test can show it, and the owner's live check of the panel must
/// show it.
private struct MoreMenu: View {
    let update: String?
    /// "Advisories" is on (`PanelHeaderOffer.advisories`).
    let advisoriesOn: Bool
    /// "Ignored updates" is on (`PanelHeaderOffer.ignored`).
    let ignoredOn: Bool
    let actions: PanelMenuActions
    @State private var hovered = false

    var body: some View {
        Menu {
            Button(action: actions.settings) { Label("Settings…", systemImage: "gearshape") }
                .keyboardShortcut(PanelCommand.settings.key, modifiers: PanelCommand.settings.modifiers)
            if let item = actions.update {
                Button(action: actions.checkUpdate) {
                    Label(item.words, systemImage: item.symbol)
                }
                .disabled(!item.enabled)
            }
            Button(action: actions.advisories) { Label("Advisories", systemImage: PanelMenuActions.advisoriesSymbol) }
                .disabled(!advisoriesOn)
            Button(action: actions.networkView) { Label("Network", systemImage: PanelMenuActions.networkSymbol) }
            Button(action: actions.ignored) { Label("Ignored updates", systemImage: "eye.slash") }
                .disabled(!ignoredOn)
            Button(action: actions.status) { Label("Flare status", systemImage: PanelMenuActions.statusSymbol) }
            if let item = actions.surface {
                Button { actions.move(item.moves) } label: { Label(item.words, systemImage: item.symbol) }
            }
            Divider()
            Button(action: actions.quit) { Label("Quit Flare", systemImage: "power") }
                .keyboardShortcut(PanelCommand.quit.key, modifiers: PanelCommand.quit.modifiers)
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
