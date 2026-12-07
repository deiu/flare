import AppKit
import SwiftUI
import Testing

@testable import FlareKit

// The all clear illustration: the app's copy of the drawing is the file that
// the owner edits, every role of the drawing has a color in each scheme, and
// each scheme draws in its own colors, whatever the appearance of the Mac.

/// artFile is the path of `app/Resources/art/all-clear.svg`, found from this
/// file, because the drawing is no resource of the test bundle.
private func artFile(_ testFile: String = #filePath) -> URL {
    URL(fileURLWithPath: testFile)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appending(path: "Resources/art/all-clear.svg")
}

/// roles gives each class name that the shapes of `svg` use.
private func roles(_ svg: String) -> Set<String> {
    let regex = /class="([^"]+)"/
    return Set(svg.matches(of: regex).flatMap { $0.output.1.split(separator: " ").map(String.init) })
}

// The app holds the drawing as text in the code (scripts/embed-art.py). An
// edit of the file with no run of the script would leave the app with the
// old drawing.
@Test func theArtInTheCodeIsTheArtFile() throws {
    let file = try String(contentsOf: artFile(), encoding: .utf8)
    #expect(AllClearArtData.svg == file, "run: python3 -I scripts/embed-art.py")
}

// A shape whose class has no rule draws in black, so every class of the
// drawing needs a rule in the palette of each scheme, and the palette must
// take the place of the file's own style block.
@MainActor
@Test func everyRoleOfTheArtHasAColorInBothSchemes() throws {
    let used = roles(AllClearArtData.svg)
    #expect(!used.isEmpty)
    for scheme in [ColorScheme.dark, .light] {
        let svg = AllClearArt.svg(scheme)
        let styles = svg.components(separatedBy: "<style").count - 1
        #expect(styles == 1 && !svg.contains("prefers-color-scheme"), "\(scheme): the file's palette is still in")
        let palette = AllClearArt.palette(scheme)
        for role in used {
            #expect(palette.contains(".\(role){"), "\(role) has no color in \(scheme)")
        }
    }
}

/// colors gives the count of each opaque color of `image`, drawn at half the
/// size of the drawing, as #RRGGBB.
@MainActor
private func colors(_ image: NSImage) throws -> [String: Int] {
    let rep = try #require(
        NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: 588, pixelsHigh: 345, bitsPerSample: 8, samplesPerPixel: 4,
            hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    image.draw(in: NSRect(x: 0, y: 0, width: 588, height: 345))
    NSGraphicsContext.restoreGraphicsState()
    var counts: [String: Int] = [:]
    for y in 0..<rep.pixelsHigh {
        for x in 0..<rep.pixelsWide {
            guard let color = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), color.alphaComponent > 0.99
            else { continue }
            let parts = [color.redComponent, color.greenComponent, color.blueComponent]
                .map { Int(($0 * 255).rounded()) }
            counts["#" + parts.map { String(format: "%02X", $0) }.joined(), default: 0] += 1
        }
    }
    return counts
}

// Each scheme draws the laptop in its own `surface` color: `t1` of the dark
// scheme, the white `ink2` of the light one, and never the other's. NSImage
// picks the rules of the file's own palette by the appearance of the Mac,
// which neither the drawing appearance nor a test can change; so on a dark
// Mac the light image, and on a light Mac the dark image, would draw in the
// other scheme's colors if the app kept the file's palette.
@MainActor
@Test func eachSchemeDrawsTheArtInItsOwnColors() throws {
    let dark = try colors(try #require(AllClearArt.image(.dark)))
    let light = try colors(try #require(AllClearArt.image(.light)))
    let darkSurface = Theme.hex(Theme.t1, .dark)
    let lightSurface = Theme.hex(Theme.ink2, .light)
    #expect(dark[darkSurface, default: 0] > 1000 && dark[lightSurface, default: 0] == 0)
    #expect(light[lightSurface, default: 0] > 1000 && light[darkSurface, default: 0] == 0)
}

/// rules gives each class rule of a CSS text: the class, then each property
/// with its value. A missing opacity is 1, the value that the app leaves out.
private func rules(_ css: String) -> [String: [String: String]] {
    var out: [String: [String: String]] = [:]
    for match in css.matches(of: /\.([a-z-]+)\{([^}]*)\}/) {
        var properties: [String: String] = [:]
        for part in match.output.2.split(separator: ";") {
            let pair = part.split(separator: ":", maxSplits: 1).map(String.init)
            guard pair.count == 2 else { continue }
            let value = pair[0].hasSuffix("-opacity") ? String(Double(pair[1]) ?? -1) : pair[1].uppercased()
            properties[pair[0]] = value
        }
        for paint in ["fill", "stroke"] where properties[paint] != nil && properties[paint + "-opacity"] == nil {
            properties[paint + "-opacity"] = String(1.0)
        }
        out[String(match.output.1)] = properties
    }
    return out
}

// The file's own palette is the preview that the owner sees in a browser, and
// the app's palette comes from `Theme.allClearArt`. They must give the same
// paint, color and opacity for each role in each scheme: a role with the wrong
// paint fills a line shape (its class rule wins over `fill="none"`), and a
// changed token would leave the preview with colors that the app does not use.
@MainActor
@Test func theAppPaintsEachRoleAsTheFilePreviewDoes() throws {
    let file = AllClearArtData.svg
    let css = try #require(file.firstMatch(of: /<style id="palette">([\s\S]*?)<\/style>/)).output.1
    let media = try #require(css.range(of: "@media (prefers-color-scheme: dark){"))
    let filePalettes: [ColorScheme: [String: [String: String]]] = [
        .light: rules(String(css[..<media.lowerBound])), .dark: rules(String(css[media.upperBound...])),
    ]
    for scheme in [ColorScheme.light, .dark] {
        #expect(rules(AllClearArt.palette(scheme)) == filePalettes[scheme], "\(scheme)")
    }
}
