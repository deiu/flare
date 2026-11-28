import Testing

@testable import FlareKit

// A click on "Flare cannot see" opens Settings only once the popover's panel
// shows, so that the open closes the popover and the popover does not open
// later on top of Settings (R765). The panel never shows when no menu bar
// icon was found; Settings still opens after the bound. The pause is a
// counter, so no test sleeps.
@MainActor
@Test(arguments: [
    (name: "the panel shows at once", showsAfter: 0, showed: true),
    (name: "the panel shows after three pauses", showsAfter: 3, showed: true),
    (name: "the panel never shows", showsAfter: Int.max, showed: false),
])
func theHealthOpenWaitsForThePanel(name: String, showsAfter: Int, showed: Bool) async {
    var pauses = 0
    let result = await waitForPanel(shows: { pauses >= showsAfter }, pause: { pauses += 1 }, maxPauses: 20)
    #expect(result == showed)
    // The wait ends as soon as the panel shows, and never runs past its
    // bound.
    #expect(pauses == min(showsAfter, 20))
}
