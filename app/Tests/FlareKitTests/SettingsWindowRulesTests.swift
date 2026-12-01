import SwiftUI
import Testing

@testable import FlareKit

// The rules of the drawn Settings window: the tabs of the strip, the look of
// one tab, and the height of the window's content. The views only draw what
// these give; SettingsRenderTests draws them.

// The strip shows the five tabs in their order, each with its name and its
// SF Symbol. Code Folders and Agent Access show
// only with their models, and a tab that the strip does not show is never
// the selected one: General is.
@Test(arguments: [
    ("every tab, General", SettingsTab.general, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "General"),
    ("every tab, Agent Access", .agent, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "Agent Access"),
    ("every tab, About", .about, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "About"),
    ("no engine, Sources", .sources, false, false, ["General", "Sources", "About"], "Sources"),
    ("no engine, Code Folders asked", .folders, false, false, ["General", "Sources", "About"], "General"),
    ("no agent model, Agent Access asked", .agent, true, false, ["General", "Code Folders", "Sources", "About"], "General"),
    ("no folders model, Agent Access", .agent, false, true, ["General", "Agent Access", "Sources", "About"], "Agent Access"),
] as [(String, SettingsTab, Bool, Bool, [String], String)])
func theStripShowsTheTabsInTheirOrder(
    name: String, selected: SettingsTab, folders: Bool, agent: Bool, names: [String], shown: String
) {
    let items = settingsTabItems(selected: selected, folders: folders, agent: agent)
    #expect(items.map(\.name) == names, "\(name)")
    #expect(items.filter(\.selected).map(\.name) == [shown], "\(name)")
    let glyphs: [String: String] = [
        "General": "gearshape", "Code Folders": "folder", "Agent Access": "sparkles",
        "Sources": "books.vertical", "About": "info.circle",
    ]
    for item in items {
        #expect(item.glyph == glyphs[item.name], "\(name): \(item.name)")
    }
    let tabs: [String: SettingsTab] = [
        "General": .general, "Code Folders": .folders, "Agent Access": .agent, "Sources": .sources, "About": .about,
    ]
    #expect(items.allSatisfy { tabs[$0.name] == $0.tab }, "\(name)")
}

// The selected tab has the accent tint and `t1` also under the pointer; a
// tab under the pointer has the hover of the panel's quiet buttons; any
// other tab is bare with `t3`.
@Test(arguments: [
    ("selected", true, false, SettingsTabLook.Mark.accentTint, SettingsTabLook.Mark.t1),
    ("selected under the pointer", true, true, .accentTint, .t1),
    ("under the pointer", false, true, .hover, .t1),
    ("at rest", false, false, .clear, .t3),
] as [(String, Bool, Bool, SettingsTabLook.Mark, SettingsTabLook.Mark)])
func theLookOfATabFollowsItsState(
    name: String, selected: Bool, hovered: Bool, fill: SettingsTabLook.Mark, words: SettingsTabLook.Mark
) {
    #expect(SettingsTabLook.of(selected: selected, hovered: hovered) == SettingsTabLook(fill: fill, words: words), "\(name)")
}

// The content of the window is the strip plus the tab's content, at most the
// strip plus the cap, up to a whole point, with no offer of a height (an
// offer of 0, of infinity or none: the window asks for its minimum and its
// maximum, R676). Any other offer is the window's own height: the content
// takes it and the tab gets what the strip leaves, so a taller tab scrolls
// under the strip and a window that does not follow cuts no row.
@Test(arguments: [
    ("a short tab, no offer", 45.0, 300.0, nil, 345.0, 300.0),
    ("a short tab, an offer of 0", 45.0, 300.0, 0.0, 345.0, 300.0),
    ("a short tab, an offer of infinity", 45.0, 300.0, CGFloat.infinity, 345.0, 300.0),
    ("a tab of part of a point", 44.5, 300.25, nil, 345.0, 300.25),
    ("a tab at the cap", 45.0, settingsMaxHeight, nil, 45.0 + settingsMaxHeight, settingsMaxHeight),
    ("a tab taller than the cap", 45.0, 900.0, nil, 45.0 + settingsMaxHeight, settingsMaxHeight),
    ("a tab taller than the cap, an offer of 0", 45.0, 900.0, 0.0, 45.0 + settingsMaxHeight, settingsMaxHeight),
    ("a window taller than the content", 45.0, 300.0, 500.0, 500.0, 455.0),
    ("a window shorter than the content", 45.0, 300.0, 200.0, 200.0, 155.0),
    ("a window shorter than the strip", 45.0, 300.0, 30.0, 30.0, 0.0),
    ("no strip, a tab drawn alone", 0.0, 900.0, nil, settingsMaxHeight, settingsMaxHeight),
] as [(String, CGFloat, CGFloat, CGFloat?, CGFloat, CGFloat)])
func theWindowIsTheStripAndTheTabUpToTheCap(
    name: String, strip: CGFloat, tab: CGFloat, offered: CGFloat?, window: CGFloat, shown: CGFloat
) {
    #expect(settingsHeights(strip: strip, tab: tab, offered: offered) == SettingsHeights(window: window, tab: shown), "\(name)")
}
