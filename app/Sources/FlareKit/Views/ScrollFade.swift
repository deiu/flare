import SwiftUI

// The fade at the edges of the scroll views of the panel (R833): a row that
// scrolls under the tab bar or over the status zone fades out toward that
// edge, in place of a hard cut. The content fades only
// where it continues past the edge, so a list at rest at its top and a list
// at the end of its scroll show their first and last rows at full strength.
// `scrollFade` is the rule; the modifier only reads the scroll geometry and
// applies the rule as a mask, so the scroll indicator fades with the
// content.

/// ScrollFade is the strength of the fade at the top and at the bottom edge
/// of a scroll view, each from 0 (no fade) to 1 (the content is gone at the
/// edge).
struct ScrollFade: Equatable {
    var top: CGFloat
    var bottom: CGFloat

    /// The heights of the two fades, in points. The bottom one is higher,
    /// because a row that leaves at the bottom has more of the list after
    /// it, and the last row of a long list should read as cut.
    static let topHeight: CGFloat = 12
    static let bottomHeight: CGFloat = 18
    /// No fade: the content shows whole up to both edges.
    static let none = ScrollFade(top: 0, bottom: 0)
}

/// scrollFade gives the fade of a scroll view whose content is
/// `contentHeight` high in a view `viewHeight` high, scrolled down by
/// `offset` points. Each fade grows with the content that lies past its
/// edge, to full strength once a whole fade height of content lies past it,
/// so the fade comes in over the first points of a scroll and never jumps.
/// Content that fits the view has no fade.
func scrollFade(offset: CGFloat, contentHeight: CGFloat, viewHeight: CGFloat) -> ScrollFade {
    let above = max(offset, 0)
    let below = max(contentHeight - viewHeight - offset, 0)
    return ScrollFade(
        top: min(above / ScrollFade.topHeight, 1), bottom: min(below / ScrollFade.bottomHeight, 1))
}

extension View {
    /// scrollEdgeFade fades the content of this scroll view toward an edge
    /// past which it continues (`scrollFade`). It also gives the content
    /// margins as high as the fades, in place of that much of the caller's
    /// padding: a scroll with no anchor (`scrollTo`) stops at the margins, so
    /// a row that a key or a notification brings into sight comes to rest
    /// whole, clear of the fades, and content at rest or at the end of the
    /// scroll sits clear of them too.
    func scrollEdgeFade() -> some View {
        contentMargins(.top, ScrollFade.topHeight, for: .scrollContent)
            .contentMargins(.bottom, ScrollFade.bottomHeight, for: .scrollContent)
            .modifier(ScrollEdgeFade())
    }
}

/// ScrollEdgeFade reads the scroll geometry (a public call of macOS 15) and
/// masks the scroll view with the fade of `scrollFade`.
private struct ScrollEdgeFade: ViewModifier {
    @State private var fade = ScrollFade.none

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: ScrollFade.self) { geometry in
                scrollFade(
                    offset: geometry.visibleRect.minY, contentHeight: geometry.contentSize.height,
                    viewHeight: geometry.visibleRect.height)
            } action: { _, new in
                fade = new
            }
            .mask {
                VStack(spacing: 0) {
                    LinearGradient(
                        colors: [.black.opacity(1 - fade.top), .black], startPoint: .top, endPoint: .bottom
                    )
                    .frame(height: ScrollFade.topHeight)
                    Rectangle().fill(.black)
                    LinearGradient(
                        colors: [.black, .black.opacity(1 - fade.bottom)], startPoint: .top, endPoint: .bottom
                    )
                    .frame(height: ScrollFade.bottomHeight)
                }
            }
    }
}
