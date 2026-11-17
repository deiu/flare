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

/// layered resolves the light form of each layer, bottom first, and lays
/// them over each other: a fill with an alpha is seen with what is under it.
private func layered(_ layers: [Color]) throws -> [Double] {
    var result: [Double] = [1, 1, 1, 1]
    for layer in layers {
        result = over(try rgba(layer, .light), result)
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
// names no exception.
@MainActor
@Test func everyThemeColorHasALightAndADarkForm() throws {
    #expect(!Theme.tokens.isEmpty)
    for (name, color) in Theme.tokens {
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
// `cardBorder`), which only part the popover and whose dark forms are about
// 1.2 to 1 too, the grounds and fills themselves, and the level square of a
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
    // A pill (TagPill) and the box of a failed check put their words on 10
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
