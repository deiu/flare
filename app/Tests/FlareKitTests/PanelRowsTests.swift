import Foundation
import Testing

@testable import FlareKit

// The small rules of the rows and the pane of the two-part panel: the tone of
// a reason (O7, B6) and the label over the title of the pane (O2).

/// reasonThing makes a thing with this reason code and doubt.
private func reasonThing(_ code: String, notSure: Bool = false) throws -> Thing {
    let json = """
        {"id": "x", "place": "mac", "kind": "app", "name": "Example", "location": "/Applications/Example.app",
         "when": "today", "reason": {"code": "\(code)", "label": "words"}, "not_sure": \(notSure),
         "effort": {"code": "update", "label": "words"}, "action": {"type": "update_app", "title": "Update Example"},
         "flaws": 1, "critical": 0}
        """
    return try JSONDecoder().decode(Thing.self, from: Data(json.utf8))
}

@Test(arguments: [
    ("exploited", "exploited", false, PanelTone.attack),
    ("malicious", "malicious", false, .attack),
    ("critical", "critical", false, .critical),
    ("a critical flaw in a dev dependency", "critical_dev", false, .critical),
    ("reachable", "reachable", false, .calm),
    ("a thing in doubt with an exploited code", "exploited", true, .calm),
    ("an unknown code", "something_new", false, .calm),
])
func onlyAThreatGivesTheReasonAColor(name: String, code: String, notSure: Bool, want: PanelTone) throws {
    #expect(panelTone(of: try reasonThing(code, notSure: notSure)) == want, "\(name)")
}

@Test(arguments: [
    ("the first row of the Urgent tab", UrgencyTab.urgent, 0 as Int?, cardLabel(tab: .urgent, index: 0) as String?),
    ("the second row of the Urgent tab", .urgent, 1, nil),
    ("the first row of the High tab", .high, 0, nil),
    ("a thing that the Urgent tab does not list", .urgent, nil, nil),
])
func onlyTheFirstUrgentRowHasTheEyebrow(name: String, tab: UrgencyTab, index: Int?, want: String?) {
    #expect(paneEyebrow(tab: tab, index: index) == want, "\(name)")
}
