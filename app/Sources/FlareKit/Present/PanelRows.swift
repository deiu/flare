import Foundation

// The small rules of the rows and the pane of the two-part panel (plan of the
// two-part panel). Task 2 adds the rules of the list here; the tone of a
// reason is here already, because the reason box of the pane and the group
// headings of the list use the same mapping (B6).

/// PanelTone is the color of a reason in the panel. Only a threat has a
/// color (O7).
enum PanelTone: Equatable {
    /// Red: used in real attacks, or a malicious package.
    case attack
    /// Apricot: a critical flaw, also one only in dev dependencies, which
    /// is a critical flaw heading and apricot today (B6, R802).
    case critical
    /// No color: every other reason, a thing in doubt, and a code that this
    /// app does not know.
    case calm
}

/// panelTone gives the tone of the reason of `thing`. It reads the code of
/// the reason sign (`ReasonSign.of`), so a thing in doubt is calm whatever
/// its engine code (doubt-means-not-sure).
func panelTone(of thing: Thing) -> PanelTone {
    panelTone(code: ReasonSign.of(thing).code)
}

/// panelTone gives the tone of a reason code, or of `not_sure`, for a
/// heading that has only the code. It is the mapping of ReasonColor, which
/// the old views keep until the delete task.
func panelTone(code: String) -> PanelTone {
    switch code {
    case "exploited", "malicious": .attack
    case "critical", "critical_dev": .critical
    default: .calm
    }
}

/// paneEyebrow gives the small label over the title of the pane, or nil for
/// none. Only the first row of the Urgent tab has one, "Do this first"
/// (O2), because only that update is the most urgent of all; the card of
/// another tab named its tab, which the tab bar of the panel already shows.
/// A selected thing that the tab does not list (`index` nil) is no first
/// row, so it has none.
func paneEyebrow(tab: UrgencyTab, index: Int?) -> String? {
    guard let index, tab == .urgent, index == 0 else { return nil }
    return cardLabel(tab: tab, index: index)
}
