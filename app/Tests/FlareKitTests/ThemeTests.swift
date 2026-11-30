import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The two palettes of Theme (R706): every color has a dark form, board D's,
// and a light form, and SwiftUI picks one by the color scheme of the view.
// The colors are resolved as SwiftUI draws them, through the environment,
// so a color that a view mixes or fades is checked as the view shows it.
//
// Each test runs on the main actor, as a view draws. A Theme color is an
// AppKit color with a provider, and SwiftUI resolves it through NSAppearance
// on the main thread: off the main thread, `Color.resolve(in:)` waits for the
// main thread (UpdateGroup.syncMain), which an idle test process never
// gives, so the test hangs at 0 % CPU (seen with Xcode 27.2 on macOS 27.2.1).

/// rgba resolves `color` for `scheme` to sRGB red, green, blue and alpha,
/// each clamped to 0...1. A mix can come out a hair outside the range.
private func rgba(_ color: Color, _ scheme: ColorScheme) throws -> [Double] {
    var environment = EnvironmentValues()
    environment.colorScheme = scheme
    let resolved = color.resolve(in: environment)
    let srgb = try #require(NSColor(cgColor: resolved.cgColor)?.usingColorSpace(.sRGB))
    return [srgb.redComponent, srgb.greenComponent, srgb.blueComponent, srgb.alphaComponent]
        .map { min(max(Double($0), 0), 1) }
}

/// over lays `top` over the opaque `bottom` as the screen does, and gives an
/// opaque color.
private func over(_ top: [Double], _ bottom: [Double]) -> [Double] {
    let alpha = top[3]
    return (0..<3).map { top[$0] * alpha + bottom[$0] * (1 - alpha) } + [1]
}

/// layered resolves the form of each layer for `scheme` (light unless the
/// test names another), bottom first, and lays them over each other: a fill
/// with an alpha is seen with what is under it.
private func layered(_ layers: [Color], _ scheme: ColorScheme = .light) throws -> [Double] {
    var result: [Double] = [1, 1, 1, 1]
    for layer in layers {
        result = over(try rgba(layer, scheme), result)
    }
    return result
}

/// contrast is the WCAG 2 contrast ratio of two opaque sRGB colors.
private func contrast(_ a: [Double], _ b: [Double]) -> Double {
    func luminance(_ c: [Double]) -> Double {
        let linear = c.prefix(3).map { $0 <= 0.04045 ? $0 / 12.92 : pow(($0 + 0.055) / 1.055, 2.4) }
        return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
    }
    let (la, lb) = (luminance(a), luminance(b))
    return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// A token whose light form is its dark form would show board D's dark color
// on the light popover. No token is meant to stay the same, so the test
// names no exception. The tokens of the two-part panel (PanelTheme) are
// checked the same way.
@MainActor
@Test func everyThemeColorHasALightAndADarkForm() throws {
    #expect(!Theme.tokens.isEmpty)
    #expect(!PanelTheme.tokens.isEmpty)
    for (name, color) in Theme.tokens + PanelTheme.tokens {
        let light = try rgba(color, .light)
        let dark = try rgba(color, .dark)
        let differs = zip(light, dark).contains { abs($0 - $1) > 1.0 / 255 }
        #expect(differs, "\(name) has one color in both appearances")
    }
}

// The light palette passes WCAG AA where the views draw it: 4.5 to 1 for
// words, 3 to 1 for glyphs and the strokes of a sign. Words sit on the
// popover (`surface`), the card, a code block (`ground`), a neutral button
// (also on the card and in a code block, and under the pointer), a row under
// the pointer and the bottom line; a pill or a box puts its
// words on a faint fill of their own color; the main button puts its words
// on the accent, also on its lighter form under the pointer. A glyph tile puts its glyph on a faint fill of its tint.
// Not held to 3 to 1: the separator lines (`border`, `divider`,
// `cardBorder`), which only part the parts of a window and whose dark forms
// are about 1.2 to 1 too, the grounds and fills themselves, and the level square of a
// flaw, whose level word stands next to it.
@MainActor
@Test func theLightPaletteMeetsTheContrastOfItsUse() throws {
    let grounds: [(String, [Color])] = [
        ("surface", [Theme.surface]),
        ("card", [Theme.surface, Theme.cardFill]),
        ("ground", [Theme.ground]),
        ("neutral button", [Theme.surface, Theme.softFill]),
        ("hovered row", [Theme.surface, Theme.hover]),
        ("bottom line", [Theme.surface, Theme.footerFill]),
        // A neutral button on the card ("Copy prompt") and in a code block
        // ("Copy") lies over two fills.
        ("neutral button on the card", [Theme.surface, Theme.cardFill, Theme.softFill]),
        ("neutral button in a code block", [Theme.ground, Theme.softFill]),
        // The same buttons under the pointer (R733).
        ("hovered neutral button", [Theme.surface, Theme.softFillHover]),
        ("hovered neutral button on the card", [Theme.surface, Theme.cardFill, Theme.softFillHover]),
        ("hovered neutral button in a code block", [Theme.ground, Theme.softFillHover]),
    ]
    let words: [(String, Color)] = [
        ("text", Theme.text), ("soft", Theme.soft), ("muted", Theme.muted), ("quiet", Theme.quiet),
        ("accent", Theme.accent), ("urgent", Theme.urgent), ("apricot", Theme.apricot),
        ("notSure", Theme.notSure), ("fresh", Theme.fresh), ("aging", Theme.aging),
    ]
    let glyphs: [(String, Color)] = [
        ("faint", Theme.faint), ("notSure", Theme.notSure), ("urgent", Theme.urgent), ("accent", Theme.accent),
        ("fresh", Theme.fresh), ("aging", Theme.aging),
    ] + Theme.tiles
    var failures: [String] = []
    func check(_ name: String, _ color: Color, on groundName: String, _ layers: [Color], _ least: Double) throws {
        let ratio = contrast(try layered(layers + [color]), try layered(layers))
        if ratio < least {
            failures.append("\(name) on \(groundName): \(String(format: "%.2f", ratio)) < \(least)")
        }
    }
    for (name, color) in words {
        for (groundName, layers) in grounds {
            try check(name, color, on: groundName, layers, 4.5)
        }
    }
    for (name, color) in glyphs {
        for (groundName, layers) in grounds.prefix(2) {
            try check(name, color, on: groundName, layers, 3)
        }
    }
    // A pill and the box of a failed check put their words on 10
    // to 14 % of their own color; a glyph tile and the all clear tile put
    // their glyph on 14 % of its tint.
    for (name, color) in [("urgent", Theme.urgent), ("apricot", Theme.apricot), ("muted", Theme.muted)] {
        for (groundName, layers) in grounds.prefix(2) {
            try check(name, color, on: "its pill on \(groundName)", layers + [color.opacity(0.14)], 4.5)
            try check(name, color, on: "its box on \(groundName)", layers + [color.opacity(0.10)], 4.5)
        }
    }
    for (name, color) in Theme.tiles + [("accent", Theme.accent), ("urgent", Theme.urgent), ("fresh", Theme.fresh)] {
        for (groundName, layers) in grounds.prefix(2) {
            try check(name, color, on: "its tile on \(groundName)", layers + [color.opacity(0.14)], 3)
        }
    }
    try check("onAccent", Theme.onAccent, on: "accent", [Theme.accent], 4.5)
    try check("onAccent", Theme.onAccent, on: "hovered accent", [Theme.accentHover], 4.5)
    #expect(failures.isEmpty, "\(failures.joined(separator: "\n"))")
}

// The two-part panel keeps WCAG AA for words in both schemes: 4.5 to 1 for
// each color of words on each ground where the panel puts words (review of
// Task 1 of the plan of the two-part panel). The grounds: the list column
// (`ink0`) with its tab track, its shown tab, its selected and hovered rows;
// the pane (`ink1`) with a chip or a step number on `soft`, the calm box and
// the action bar. A tone puts its words on its own tinted box or chip too.
// `t4` is not here: it is for marks and lines only. Lines and fills are not
// held to a ratio.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func thePanelPaletteMeetsTheContrastOfWords(scheme: ColorScheme) throws {
    let P = PanelTheme.self
    // Each ground names the colors of the words that the panel puts on it.
    // A selected row has no `t3`: its effort turns `t2`, as the prototype's
    // `.row[aria-selected] .eff`.
    let all = [P.t1, P.t2, P.t3, P.accent]
    let grounds: [(String, [Color], [Color])] = [
        ("list", [P.ink0], all),
        ("tab track", [P.ink0, P.soft], all),
        ("shown tab", [P.ink0, P.soft, P.ink3], all),
        // A selected row has no `t3`, also the row of a held fixed result:
        // its quiet name turns `t2` there, as the effort does. Its "Fixed"
        // is `ok`, below.
        ("selected row", [P.ink0, P.accentTint], [P.t1, P.t2]),
        ("hovered row", [P.ink0, P.hover], all),
        // "Show again" and "Add folders…" in the list, and the ways out of
        // the calm pane of an empty tab, with their hover.
        ("small button", [P.ink0, P.soft], [P.t2]),
        ("hovered small button", [P.ink0, P.softHi], [P.t1]),
        // "Ignore", "Check again" and "Show again" of the Docker pane, small
        // buttons on the pane under the pointer.
        ("hovered small button in the pane", [P.ink1, P.softHi], [P.t1]),
        ("hovered way out", [P.ink1, P.hover], [P.t1, P.t3]),
        ("pane", [P.ink1], all),
        ("chip or step number", [P.ink1, P.soft], all),
        ("calm box", [P.ink1, P.calmTint], all),
        // The command box of the pane: the command and "$" on `well`, and
        // its Copy, a small button on `well`, with its hover. "In <folder>"
        // is above the box, on the pane.
        ("command box", [P.ink1, P.well], [P.t1, P.t3]),
        ("Copy in the command box", [P.ink1, P.well, P.soft], [P.t2]),
        ("hovered Copy in the command box", [P.ink1, P.well, P.softHi], [P.t1]),
        // A flaw row under the pointer, and "Show all N flaws" or "Show the
        // full command" under the pointer.
        ("hovered flaw row", [P.ink1, P.hover], all),
        // The repo plan (Task 5): the words of a folder box on the calm
        // box, a folded folder row under the pointer, the number of a step,
        // and "Show all N packages" under the pointer, all inside the box of
        // a folder. A command box of a step needs no row of its own: `well`
        // covers the box under it, so it is the "command box" above.
        ("hovered folder row", [P.ink1, P.calmTint, P.hover], all),
        ("step number in a folder", [P.ink1, P.calmTint, P.soft], [P.t2]),
        ("hovered more link in a folder", [P.ink1, P.calmTint, P.accentTint], [P.accent]),
        ("hovered more link", [P.ink1, P.accentTint], [P.accent]),
        ("action bar", [P.actionBarFill], all),
        ("hovered button in the action bar", [P.actionBarFill, P.hover], all),
        // The "Update" pill of the header under the pointer (Task 7); the
        // box of a message of the status zone is `soft` on the list, the
        // "tab track" row above.
        ("hovered Update pill", [P.ink0, P.accentTint], [P.accent]),
        // The small note of an Ignore above the action bar (O6): its words
        // and "Undo", with the hover of "Undo"; a failed note has its words
        // on the attack tint.
        ("small note", [P.ink1, P.ink3], [P.t1, P.accent]),
        ("hovered Undo", [P.ink1, P.ink3, P.accentTint], [P.accent]),
        ("failed small note", [P.ink1, P.attackTint], [P.t1]),
    ]
    let names: [(Color, String)] = [(P.t1, "t1"), (P.t2, "t2"), (P.t3, "t3"), (P.accent, "accent")]
    let tones: [(String, Color, Color)] = [
        ("attack", P.attack, P.attackTint), ("critical", P.critical, P.criticalTint),
        ("ok", P.ok, P.okTint), ("aging", P.aging, P.agingTint),
    ]
    var failures: [String] = []
    func check(_ name: String, _ color: Color, on groundName: String, _ layers: [Color]) throws {
        let ratio = contrast(try layered(layers + [color], scheme), try layered(layers, scheme))
        if ratio < 4.5 {
            failures.append("\(name) on \(groundName): \(String(format: "%.2f", ratio))")
        }
    }
    for (groundName, layers, colors) in grounds {
        for (color, name) in names where colors.contains(color) {
            try check(name, color, on: groundName, layers)
        }
    }
    // The words in a box of their tone sit on the tone's tint, and the box
    // also has the box of the tone in it (t2 sentence, t3 heading words).
    for (name, color, tint) in tones {
        for (groundName, layers, _) in grounds.filter({ ["list", "pane"].contains($0.0) }) {
            try check(name, color, on: groundName, layers)
            try check(name, color, on: "its box on \(groundName)", layers + [tint])
        }
        try check("t2", P.t2, on: "the \(name) box", [P.ink1, tint])
        // The detail of the reason and the not checked sentence are `t3` in
        // the reason box of every tone.
        try check("t3", P.t3, on: "the \(name) box", [P.ink1, tint])
    }
    // "Copied" in the command box, and "Updated to <version>" in the updated
    // box, red when every flaw is sure and calm when one is not. The attack
    // words on a hovered flaw row.
    try check("ok", P.ok, on: "Copy in the command box", [P.ink1, P.well, P.soft])
    try check("ok", P.ok, on: "hovered Copy in the command box", [P.ink1, P.well, P.softHi])
    // The tags of a flaw in the updated box in doubt, which is calm.
    try check("attack", P.attack, on: "the calm box", [P.ink1, P.calmTint])
    try check("ok", P.ok, on: "the attack box", [P.ink1, P.attackTint])
    try check("ok", P.ok, on: "the calm box", [P.ink1, P.calmTint])
    try check("attack", P.attack, on: "hovered flaw row", [P.ink1, P.hover])
    // The reason word of a Docker entry under the pointer: "Critical" in
    // its tone on the hover of the entry head (Task 6). "Exploited" there
    // is the attack row above, and a calm word is `t2`.
    try check("critical", P.critical, on: "hovered Docker entry", [P.ink1, P.hover])
    // In the box of a plan folder: "Malicious" on a package line, the note
    // to rotate the secrets, the title of a step under the pointer, and the
    // number of the remove step on its attack tint.
    try check("critical", P.critical, on: "a folder box", [P.ink1, P.calmTint])
    try check("accentHi", P.accentHi, on: "a folder box", [P.ink1, P.calmTint])
    try check("attack", P.attack, on: "the number of a remove step", [P.ink1, P.calmTint, P.attackTint])
    // "Fixed" at the end of a held row, on the list and as the selected row.
    try check("ok", P.ok, on: "selected row", [P.ink0, P.accentTint])
    try check("onAccent", P.onAccent, on: "accent", [P.accent])
    try check("onAccent", P.onAccent, on: "hovered accent", [P.accentHi])
    #expect(failures.isEmpty, "\(failures.joined(separator: "\n"))")
}

// The tile of the status view (plan Task 11, R818 point 5) has the color of
// the lamp of the status line for the three tones with a color, so the tile
// and the lamp never say different things. The glyph of the tile is the only
// sign of its state, so it keeps 3 to 1 on its own tint over the pane, in
// both schemes; that is why the quiet tone draws its glyph in `t3` and not
// in the lamp's `t4`, a mark that is under 3 to 1 on the light ground.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func theTileOfTheStatusViewHasTheColorOfTheLampAndCanBeSeen(scheme: ColorScheme) throws {
    for tone in [StatusTone.working, .aging, .attention, .quiet] {
        let tile = try rgba(tone.tileColor, scheme)
        if tone != .quiet {
            let lamp = try rgba(tone.lampColor, scheme)
            #expect(tile == lamp, "\(tone): the tile is not the color of the lamp")
        }
        // The tile is the glyph's color at 17 % over the pane (`StatusTile`).
        let ground = [PanelTheme.ink1, tone.tileColor.opacity(0.17)]
        let ratio = contrast(try layered(ground + [tone.tileColor], scheme), try layered(ground, scheme))
        #expect(ratio >= 3, "\(tone): the glyph of the tile is \(String(format: "%.2f", ratio)) to 1")
    }
}
