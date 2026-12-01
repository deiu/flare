import CoreGraphics
import Testing

@testable import FlareKit

// The fade at the edges of the scroll views of the panel (`scrollFade`): a
// fade grows with the content that lies past its edge, to full strength
// after a whole fade height (12 points at the top, 18 at the bottom), so it
// comes in with the scroll and never jumps; content that fits has none.
// Each row: the offset, the height of the content and of the view, and the
// strength of the top fade and of the bottom fade.
@Test(arguments: [
    ("content that fits has no fade", 0.0, 300.0, 400.0, 0.0, 0.0),
    ("a long list at rest fades only at the bottom", 0, 1000, 400, 0, 1),
    ("the top fade comes in over the first points of scroll", 6, 1000, 400, 0.5, 1),
    ("the top fade is full after its height", 12, 1000, 400, 1, 1),
    ("the top fade stays full further down", 300, 1000, 400, 1, 1),
    ("the bottom fade goes out over the last points of scroll", 591, 1000, 400, 1, 0.5),
    ("the end of the scroll has no bottom fade", 600, 1000, 400, 1, 0),
    ("a bounce over the top has no top fade", -20, 1000, 400, 0, 1),
    ("a bounce past the end has no bottom fade", 640, 1000, 400, 1, 0),
] as [(String, CGFloat, CGFloat, CGFloat, CGFloat, CGFloat)])
func eachScrollGivesItsFade(
    row: String, offset: CGFloat, contentHeight: CGFloat, viewHeight: CGFloat, top: CGFloat, bottom: CGFloat
) {
    let fade = scrollFade(offset: offset, contentHeight: contentHeight, viewHeight: viewHeight)
    #expect(fade == ScrollFade(top: top, bottom: bottom), "\(row)")
}
