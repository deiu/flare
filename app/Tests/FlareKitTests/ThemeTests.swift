import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The two palettes of Theme (R706): every color has a dark form and a
// light form, and SwiftUI picks one by the color scheme of the view.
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
func rgba(_ color: Color, _ scheme: ColorScheme) throws -> [Double] {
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

// A token whose light form is its dark form would show a dark color on the
// light panel. No token is meant to stay the same, so the test names no
// exception. The tile tints are tokens too (`Theme.tiles`).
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

// The two-part panel keeps WCAG AA for words in both schemes: 4.5 to 1 for
// each color of words on each ground where the panel puts words (review of
// Task 1 of the plan of the two-part panel). The grounds: the list column
// (`ink0`) with its tab track, its shown tab, its selected and hovered rows;
// the pane (`ink1`) with a chip or a step number on `soft`, the calm box and
// the action bar. A tone puts its words on its own tinted box or chip too.
// The shared buttons of Views/ (plan Task 16) have rows of their own only
// where no row of the panel has their ground: a neutral button on a page of
// the welcome window is a "chip or step number" on the pane (and a "hovered
// small button in the pane"), a Copy in a code block of Settings is a "Copy
// in the command box"; a plain button in the footer of the welcome window is
// the "action bar". Settings draws the prototype's groups (`calmTint` on
// `ink1`) and its tab strip (on `ink0`), so every color of words that a
// group or the strip holds has a row or a check of its own below.
// `t4` is not here: it is for marks and lines
// only. Lines and fills are not held to a ratio.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func thePanelPaletteMeetsTheContrastOfWords(scheme: ColorScheme) throws {
    let P = Theme.self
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
        // "Back" of the welcome window, a neutral button on the strip of
        // its footer, which has the ground of the action bar, at rest and
        // under the pointer.
        ("neutral button in the welcome footer", [P.actionBarFill, P.soft], [P.t2]),
        ("hovered neutral button in the welcome footer", [P.actionBarFill, P.softHi], [P.t1]),
        // A group of Settings (`SettingsGroup`): the name of a setting, a
        // sentence, a second line, a footer's words above it and the mail
        // address of About; a folder row of Code Folders, selected and under
        // the pointer; a neutral button in a row ("Open Login Items", "Check
        // for updates", the plus and the minus) and under the pointer; the
        // mail address under the pointer; a command block with its words and
        // its lead; its Copy is the "Copy in the command box" above, one
        // `calmTint` lighter. The name of a group and the footer are on the
        // page, the "pane" row.
        ("Settings group", [P.ink1, P.calmTint], all),
        ("selected folder row in a Settings group", [P.ink1, P.calmTint, P.accentTint], [P.t2]),
        ("hovered folder row in a Settings group", [P.ink1, P.calmTint, P.hover], [P.t2]),
        ("neutral button in a Settings group", [P.ink1, P.calmTint, P.soft], [P.t2]),
        ("hovered neutral button in a Settings group", [P.ink1, P.calmTint, P.softHi], [P.t1]),
        ("hovered mail address in a Settings group", [P.ink1, P.calmTint, P.accentTint], [P.accent]),
        ("command block in a Settings group", [P.ink1, P.calmTint, P.well], [P.t1, P.t3]),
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
            failures.append("\(name) on \(groundName): \(String(format: "%.2f", ratio)) < 4.5")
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
    // "Esc to close" in the search field, on its `soft` fill over the list.
    try check("the hint", SearchField.hintColor, on: "the search field", [P.ink0, P.soft])
    // "Copied" in the command box, and "Updated to <version>" in the updated
    // box, red when every flaw is sure and calm when one is not. The attack
    // words on a hovered flaw row.
    try check("ok", P.ok, on: "Copy in the command box", [P.ink1, P.well, P.soft])
    try check("ok", P.ok, on: "hovered Copy in the command box", [P.ink1, P.well, P.softHi])
    // The tags of a flaw in the updated box in doubt, which is calm. The box
    // of the facts of the status view is the same ground (`StatusFacts`:
    // `calmTint` on the pane), so this row also holds the value of
    // "Vulnerability data" with a red light of the data.
    try check("attack", P.attack, on: "the calm box", [P.ink1, P.calmTint])
    // The value of "Vulnerability data" in the box of the facts with a
    // yellow light of the data, and for old data with no light.
    try check("aging", P.aging, on: "the box of the facts of the status view", [P.ink1, P.calmTint])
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
    // The drawn controls of a Settings group (`Views/FormControls.swift`),
    // on the prototype's group (`calmTint` on `ink1`). Each color is read
    // from the code that draws it, and is checked here whatever token it
    // is, so a later change of one to a color that fails is caught: the
    // words of a segment that is not selected, of the menu button of
    // "Connect an agent" and the digits of the time field on `soft`; the
    // menu button under the pointer on `softHi`; the selected segment on its
    // raised fill (`RaisedSegment`, the opaque `ink3`).
    let group = [P.ink1, P.calmTint]
    let menuWords = FlareButtonStyle.Look.neutral.words
    let softControl = "soft control in a Settings group"
    try check("a segment that is not selected", SegmentWords.color(selected: false), on: softControl, group + [P.soft])
    try check("the menu button", menuWords.rest, on: softControl, group + [P.soft])
    try check("the digits of the time field", TimeField.digits, on: softControl, group + [P.soft])
    try check("the menu button", menuWords.lit, on: "hovered menu button in a Settings group", group + [P.softHi])
    try check("the selected segment", SegmentWords.color(selected: true), on: "its raised fill", [P.ink3])
    // The warning glyph of a problem row in a Settings group, a mark that
    // keeps 4.5 to 1 here, as the words of the same tone.
    try check("aging", P.aging, on: "Settings group", group)
    // Each tab of the Settings strip in each of its states, with the colors
    // read from its look (`SettingsTabLook`): its glyph and its name on its
    // fill over the strip (`ink0`).
    for (selected, hovered) in [(true, false), (true, true), (false, true), (false, false)] {
        let look = SettingsTabLook.of(selected: selected, hovered: hovered)
        let state = selected ? "selected" : hovered ? "under the pointer" : "at rest"
        try check("a tab of the Settings strip", look.words.color, on: "its fill \(state)", [P.ink0, look.fill.color])
    }
    // "Fixed" at the end of a held row, on the list and as the selected row.
    try check("ok", P.ok, on: "selected row", [P.ink0, P.accentTint])
    try check("onAccent", P.onAccent, on: "accent", [P.accent])
    try check("onAccent", P.onAccent, on: "hovered accent", [P.accentHi])
    #expect(failures.isEmpty, "\(failures.joined(separator: "\n"))")
}

/// wordsWidth gives the width, in points, of `words` in the system font at
/// `size` and `weight`, as a view draws them.
private func wordsWidth(_ words: String, _ size: PanelTextSize, _ weight: NSFont.Weight) -> CGFloat {
    NSAttributedString(string: words, attributes: [.font: NSFont.systemFont(ofSize: size.points, weight: weight)])
        .size().width
}

// The warm light of the corner (`EmberGlow`) lies over the top of the list
// column in every state (R833), over the words and over their
// ground, so each kind of word that can lie in its reach keeps 4.5 to 1, and
// each mark 3 to 1, with the light over both, in both schemes. Each kind is
// measured at the point of its box that is nearest to the center of the
// light, from the layout numbers of the column (points from its top left
// corner), or at a point nearer to the center, which only makes the light
// stronger: the header is 50 points high; the track of the tabs (32 points)
// or the search field (30 points) starts under it, and the tabs and the
// field span the center of the light across; a list starts under the track,
// or under the header in all clear, and its words scroll up to the top fade
// (`ScrollFade.topHeight`), over which they fade out. The light at each
// point is `EmberGlow.strength(at:)`, which `theGlowShowsWithNoUrgentUpdate`
// holds to the drawn light.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func theWordsUnderTheLightOfTheCornerKeepTheirContrast(scheme: ColorScheme) throws {
    let P = Theme.self
    let center = EmberGlow.center
    // The wordmark, 8 points after the mark of 20 points, which starts 16
    // points in.
    let wordmark = CGPoint(x: 16 + 20 + 8, y: center.y)
    // The words of the "Update" pill are farthest left when the search, the
    // scan and the more buttons (28 points each, 8 apart, 10 points in from
    // the line of 1 point at the right edge) show after it: they end 9
    // points in from the right end of the pill.
    let pillEnd = P.listWidth - 1 - 10 - 3 * (28 + 8) - 9
    let pill = CGPoint(x: pillEnd - wordsWidth(UpdateWords.update, .caption, .semibold), y: center.y)
    // The tabs start 2 points into their track; the search field and the
    // back row of the Ignored list start right under the header.
    let tabs = CGPoint(x: center.x, y: 50 + 2)
    let underHeader = CGPoint(x: center.x, y: 50)
    // "Esc to close" ends 9 points in from the right end of the field, which
    // is 12 points in from the line at the right edge of the column.
    let hintEnd = P.listWidth - 1 - 12 - 9
    let hint = CGPoint(x: hintEnd - wordsWidth(PanelSearchWords.escapeHint, .caption, .regular), y: 50)
    // The progress line, 10 points under the track of the tabs.
    let progress = CGPoint(x: center.x, y: 50 + 32 + 10)
    // The top of a list of updates under its fade, and the name of a row
    // there, after the tile of 24 points of a row 16 points in.
    let listTop = CGPoint(x: center.x, y: 50 + 32 + ScrollFade.topHeight)
    let rowName = CGPoint(x: 16 + 24 + 10, y: listTop.y)
    // The top of the all clear list under its fade.
    let allClearTop = CGPoint(x: center.x, y: 50 + ScrollFade.topHeight)
    // Each kind: its point, the layers of its ground, the colors of its
    // words or its mark, and the least ratio.
    let kinds: [(String, CGPoint, [Color], [Color], Double)] = [
        ("the wordmark", wordmark, [P.ink0], [P.t1], 4.5),
        ("the words of the Update pill", pill, [P.ink0], [P.accent], 4.5),
        ("the words of the hovered Update pill", pill, [P.ink0, P.accentTint], [P.accent], 4.5),
        (
            "the name and the count of a tab that is not selected", tabs, [P.ink0, P.soft],
            [SegmentWords.color(selected: false), PanelTabBar.countColor], 4.5
        ),
        (
            "the name and the count of the selected tab", tabs, [P.ink0, P.soft, P.ink3],
            [SegmentWords.color(selected: true), PanelTabBar.countColor], 4.5
        ),
        ("the placeholder and the typed words of the search field", underHeader, [P.ink0, P.soft],
         [SearchField.placeholderColor, P.t1], 4.5),
        ("the hint of the search field", hint, [P.ink0, P.soft], [SearchField.hintColor], 4.5),
        ("the words of the progress line", progress, [P.ink0], [P.t3], 4.5),
        // The heading of a group in each tone, and its count, at the top of
        // the list; the heading of the first group is there at rest too.
        ("the heading of a group", listTop, [P.ink0], [P.t3, P.attack, P.critical], 4.5),
        // A held fixed row has a quiet name (`t3`) under the pointer.
        ("the quiet name of a row under the pointer", rowName, [P.ink0, P.hover], [P.t3], 4.5),
        // "Fixed lately", its rows, and "Ignored N" with its hover.
        ("the words of the all clear list", allClearTop, [P.ink0], [P.t3], 4.5),
        ("a hovered link of the all clear list", allClearTop, [P.ink0, P.hover], [P.t1], 4.5),
        ("the back row of the Ignored list", underHeader, [P.ink0], [P.t1, IgnoredBackRow.countColor], 4.5),
        (
            "the hovered back row of the Ignored list", underHeader, [P.ink0, P.hover],
            [P.t1, IgnoredBackRow.countColor], 4.5
        ),
        ("the back row of the Advisories list", underHeader, [P.ink0], [P.t1, AdvisoriesBackRow.countColor], 4.5),
        (
            "the hovered back row of the Advisories list", underHeader, [P.ink0, P.hover],
            [P.t1, AdvisoriesBackRow.countColor], 4.5
        ),
        (
            "the note of the Advisories list", CGPoint(x: center.x, y: 50 + 34), [P.ink0],
            [AdvisoriesList.noteColor], 4.5
        ),
        // The marks, at the center of the light, the strongest point: the
        // glyphs of the header buttons, at rest, under the pointer and
        // pressed; the glyph of the search field; the dot of the Urgent tab
        // on the track and on the raised tab.
        ("the glyph of a header button", center, [P.ink0], [P.t3], 3),
        ("the glyph of a hovered header button", center, [P.ink0, P.hover], [P.t1], 3),
        ("the glyph of the pressed search button", center, [P.ink0, P.soft], [P.t1], 3),
        ("the glyph of the search field", center, [P.ink0, P.soft], [P.t3], 3),
        ("the dot of the Urgent tab", center, [P.ink0, P.soft], [P.attack], 3),
        ("the dot of the selected Urgent tab", center, [P.ink0, P.soft, P.ink3], [P.attack], 3),
    ]
    var failures: [String] = []
    for (name, point, ground, colors, least) in kinds {
        let light = P.emberGlow.opacity(EmberGlow.strength(at: point))
        for color in colors {
            let ratio = contrast(
                try layered(ground + [color, light], scheme), try layered(ground + [light], scheme))
            if ratio < least {
                failures.append("\(name) at \(point): \(String(format: "%.2f", ratio)) < \(least)")
            }
        }
    }
    #expect(failures.isEmpty, "\(failures.joined(separator: "\n"))")
}

// The drawn switch (`SwitchLook`) is the only sign of its state, so its marks
// keep 3 to 1, the ratio of a mark (WCAG 1.4.11), in both schemes: the knob
// on its track, and the outer edge of the switch (its ring, or else its
// track) on the ground around it. The grounds: a Settings group (the
// prototype's `calmTint` on `ink1`) and a box of the welcome window
// (`well`). The focus ring, in the accent, keeps 3 to 1 on the same grounds.
// A disabled switch is not held to a ratio, as WCAG does not hold it.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func theMarksOfTheDrawnSwitchCanBeSeen(scheme: ColorScheme) throws {
    let P = Theme.self
    let grounds: [(String, [Color])] = [("Settings group", [P.ink1, P.calmTint]), ("welcome box", [P.ink1, P.well])]
    var failures: [String] = []
    func check(_ name: String, _ top: [Color], on bottom: [Color]) throws {
        let ratio = contrast(try layered(top, scheme), try layered(bottom, scheme))
        if ratio < 3 {
            failures.append("\(name): \(String(format: "%.2f", ratio)) < 3")
        }
    }
    for (groundName, ground) in grounds {
        for isOn in [true, false] {
            let look = SwitchLook.of(isOn: isOn, isEnabled: true)
            let state = isOn ? "on" : "off"
            let track = ground + [look.track.color]
            try check("the knob of a switch that is \(state), on \(groundName)", track + [look.knob.color], on: track)
            let edge = look.ring ?? look.track
            try check("the edge of a switch that is \(state), on \(groundName)", ground + [edge.color], on: ground)
        }
        try check("the focus ring on \(groundName)", ground + [FocusRingColor.color], on: ground)
    }
    // The focus ring of a tab of the Settings strip lies on the edge of the
    // pill, inside it (`SettingsTabRing`): its outer side meets the strip,
    // and its inner side the fill of the pill, of a selected tab or of a tab
    // under the pointer.
    for (name, ground) in [
        ("the strip", [P.ink0]), ("a selected tab", [P.ink0, P.accentTint]), ("a tab under the pointer", [P.ink0, P.hover]),
    ] {
        try check("the focus ring of a Settings tab on \(name)", ground + [FocusRingColor.color], on: ground)
    }
    #expect(failures.isEmpty, "\(failures.joined(separator: "\n"))")
}

// A glyph tile (`GlyphTile`) puts its glyph in its tint on a fill of the same
// tint (`GlyphTile.fillOpacity`), and the glyph is the only sign of the kind
// of a thing with no icon, so it keeps 3 to 1, the ratio of a glyph, in both
// schemes. The grounds: a row of the list, the selected and the hovered row,
// and the header of the pane.
@MainActor
@Test(arguments: [ColorScheme.light, .dark])
func theGlyphOfEachTileCanBeSeenOnItsTint(scheme: ColorScheme) throws {
    let P = Theme.self
    let grounds: [(String, [Color])] = [
        ("list", [P.ink0]), ("selected row", [P.ink0, P.accentTint]), ("hovered row", [P.ink0, P.hover]),
        ("pane", [P.ink1]),
    ]
    var failures: [String] = []
    for (name, tint) in P.tiles {
        for (groundName, layers) in grounds {
            let tile = layers + [tint.opacity(GlyphTile.fillOpacity)]
            let ratio = contrast(try layered(tile + [tint], scheme), try layered(tile, scheme))
            if ratio < 3 {
                failures.append("\(name) on its tile on \(groundName): \(String(format: "%.2f", ratio)) < 3")
            }
        }
    }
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
        // The tile is the glyph's color at its fill over the pane
        // (`StatusTile.fillOpacity`).
        let ground = [Theme.ink1, tone.tileColor.opacity(StatusTile.fillOpacity)]
        let ratio = contrast(try layered(ground + [tone.tileColor], scheme), try layered(ground, scheme))
        #expect(ratio >= 3, "\(tone): the glyph of the tile is \(String(format: "%.2f", ratio)) to 1")
    }
}

// Text draws with no font smoothing in the whole test process, as in the app
// (`drawTextWithoutSmoothing`), so the weights of `Theme.font` have the stems
// of the prototype. With smoothing the stem of "Flare" in the wordmark is
// about 0.35 pixels wider at scale 2, so a step of 0.1 tells the two apart.
// The SwiftUI word must have the stem of CoreText with smoothing turned off,
// and CoreText with smoothing asked for must draw the same, because the
// value of the process caps what a context may ask. A value of
// `AppleFontSmoothing` that the person set on this Mac, for every app or for
// the test process, wins over the value that Flare registers, in the app
// and here.
@MainActor
@Test func textDrawsWithNoFontSmoothing() throws {
    let ink = 0.1
    let ground = 0.93
    let word = Text("Flare").font(Theme.font(.wordmark, .semibold))
        .foregroundStyle(Color(white: ink))
        .padding(10)
        .frame(width: 100, height: 40, alignment: .topLeading)
        .background(Color(white: ground))
    // A window on a 1x screen can resample the glyph when captured at 2x.
    // Draw both words directly into the same kind of 2x bitmap instead.
    let image = try wordmarkBitmap { cg in
        ImageRenderer(content: word).render(rasterizationScale: 2) { _, draw in draw(cg) }
    }
    let swiftUI = stemWidth(image, ink: ink, ground: ground)
    let plain = stemWidth(try coreTextWord(smooth: false, ink: ink, ground: ground), ink: ink, ground: ground)
    let smooth = stemWidth(try coreTextWord(smooth: true, ink: ink, ground: ground), ink: ink, ground: ground)
    #expect(plain > 2, "the measure found no stem: \(plain) pixels")
    #expect(abs(swiftUI - plain) < 0.1, "the SwiftUI stem is \(swiftUI) pixels, with no smoothing \(plain)")
    #expect(abs(smooth - plain) < 0.1, "a context that asks for smoothing gets it: \(smooth) against \(plain)")
}

/// Both renderers need the same scale and color space to compare edge pixels.
@MainActor
private func wordmarkBitmap(_ draw: (CGContext) -> Void) throws -> NSBitmapImageRep {
    let rep = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: 200, pixelsHigh: 80, bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
    let context = try #require(NSGraphicsContext(bitmapImageRep: rep))
    NSGraphicsContext.saveGraphicsState()
    defer { NSGraphicsContext.restoreGraphicsState() }
    NSGraphicsContext.current = context
    let cg = context.cgContext
    cg.scaleBy(x: 2, y: 2)
    draw(cg)
    return rep
}

/// coreTextWord draws "Flare" in the wordmark font at scale 2 with CoreText,
/// in a context that asks for font smoothing or turns it off.
@MainActor
private func coreTextWord(smooth: Bool, ink: Double, ground: Double) throws -> NSBitmapImageRep {
    try wordmarkBitmap { cg in
        cg.setFillColor(NSColor(white: ground, alpha: 1).cgColor)
        cg.fill(CGRect(x: 0, y: 0, width: 100, height: 40))
        cg.setAllowsFontSmoothing(true)
        cg.setShouldSmoothFonts(smooth)
        NSAttributedString(
            string: "Flare",
            attributes: [
                .font: NSFont.systemFont(ofSize: PanelTextSize.wordmark.points, weight: .semibold),
                .foregroundColor: NSColor(white: ink, alpha: 1),
            ]
        ).draw(at: CGPoint(x: 10, y: 10))
    }
}

/// stemWidth gives the mean width in pixels of the ink of the stem of the
/// first letter, an "F", over the rows between its middle bar and its foot:
/// each pixel counts by how far it is from the ground toward the ink.
private func stemWidth(_ rep: NSBitmapImageRep, ink: Double, ground: Double) -> Double {
    func cover(_ x: Int, _ y: Int) -> Double {
        guard let color = rep.colorAt(x: x, y: y)?.usingColorSpace(.deviceRGB) else { return 0 }
        let light = (color.redComponent + color.greenComponent + color.blueComponent) / 3
        return min(max((ground - light) / (ground - ink), 0), 1)
    }
    var left = rep.pixelsWide
    var top = rep.pixelsHigh
    var bottom = 0
    for y in 0..<rep.pixelsHigh {
        for x in 0..<rep.pixelsWide where cover(x, y) > 0.2 {
            left = min(left, x)
            top = min(top, y)
            bottom = max(bottom, y)
        }
    }
    guard bottom > top else { return 0 }
    let rows = (top + (bottom - top) * 65 / 100)...(top + (bottom - top) * 90 / 100)
    var sum = 0.0
    for y in rows {
        var x = max(left - 3, 0)
        while x < rep.pixelsWide && (x < left || cover(x, y) > 0.01) {
            sum += cover(x, y)
            x += 1
        }
    }
    return sum / Double(rows.count)
}
