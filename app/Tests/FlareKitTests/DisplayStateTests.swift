import Foundation
import Testing

@testable import FlareKit

// R735: a failed read of the displays says awake, so a read that always
// fails never silences Flare. A read that worked with no awake display says
// asleep, also an empty list, which a closed lid can give.
@Test(arguments: [
    ("a failed read", nil, true),
    ("no display", [], false),
    ("every display asleep", [true, true], false),
    ("one display awake", [true, false], true),
] as [(String, [Bool]?, Bool)])
func theDisplaysAreAwakeWhenOneOfThemIs(name: String, asleep: [Bool]?, awake: Bool) {
    #expect(displaysAwake(asleep) == awake, "\(name)")
}
