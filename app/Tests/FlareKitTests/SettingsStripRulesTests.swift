import SwiftUI
import Testing

@testable import FlareKit

// The rules of the drawn Settings in the pane: the tabs of the strip and the
// look of one tab. The views only draw what these give; SettingsRenderTests
// and PanelSettingsRenderTests draw them.

// The strip shows the five tabs in their order, each with its name and its
// SF Symbol. General shows only with the parts that it needs, Code Folders
// and Agent Access only with their models, and a tab that the strip does not
// show is never the selected one: the first tab of the strip is.
@Test(arguments: [
    ("every tab, General", SettingsTab.general, true, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "General"),
    ("every tab, Agent Access", .agent, true, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "Agent Access"),
    ("every tab, About", .about, true, true, true, ["General", "Code Folders", "Agent Access", "Sources", "About"], "About"),
    ("no engine, Sources", .sources, true, false, false, ["General", "Sources", "About"], "Sources"),
    ("no engine, Code Folders asked", .folders, true, false, false, ["General", "Sources", "About"], "General"),
    ("no agent model, Agent Access asked", .agent, true, true, false, ["General", "Code Folders", "Sources", "About"], "General"),
    ("no folders model, Agent Access", .agent, true, false, true, ["General", "Agent Access", "Sources", "About"], "Agent Access"),
    ("no Settings parts, General asked", .general, false, false, false, ["Sources", "About"], "Sources"),
] as [(String, SettingsTab, Bool, Bool, Bool, [String], String)])
func theStripShowsTheTabsInTheirOrder(
    name: String, selected: SettingsTab, general: Bool, folders: Bool, agent: Bool, names: [String], shown: String
) {
    let items = settingsTabItems(selected: selected, general: general, folders: folders, agent: agent)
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
