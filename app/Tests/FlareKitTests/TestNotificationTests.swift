import Foundation
import Testing

@testable import FlareKit

// The hidden test notification of the live check QA 4bq (R793).

// The request is one-shot: a key that stayed would post a notification at
// every launch, and a wrong value that stayed would sit in the defaults.
// `defaults write -bool true` reads as "1" through the string store, and
// `-bool false` as "0".
@Test(arguments: [
    (stored: "1", posts: true),
    (stored: "0", posts: false),
])
func theTestNotificationRequestIsTakenOnce(row: (stored: String, posts: Bool)) {
    let store = DictStore()
    store.set(row.stored, forKey: TestNotification.key)
    #expect(TestNotification.take(from: store) == row.posts)
    #expect(store.string(forKey: TestNotification.key) == nil)
    #expect(!TestNotification.take(from: store))
}

// The live check needs a click that reaches the popover's main view, and a
// banner that shows also while the popover is open.
@Test func theTestNotificationShowsAndOpensTheMainView() {
    let content = TestNotification.content
    #expect(NotificationTarget(userInfo: content.userInfo) == .main)
    #expect(NotificationLook.of(content.kind, panelOpen: true).banner)
}
