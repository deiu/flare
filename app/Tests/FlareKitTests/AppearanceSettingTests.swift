import AppKit
import Testing

@testable import FlareKit

// The setting "Appearance" of the General tab (R706): System, Light or Dark,
// System until the person picks another. The choice is kept in the app's
// defaults and becomes the appearance of the whole app; System leaves the
// app's appearance unset, so the app follows macOS.

@Test func appearanceSettingDefaultsToSystemAndKeepsTheChoice() {
    let store = DictStore()
    #expect(AppearanceSetting.choice(in: store) == .system)
    for choice in AppearanceChoice.allCases {
        AppearanceSetting.set(choice, in: store)
        #expect(AppearanceSetting.choice(in: store) == choice)
    }
    // A value that a later build might write reads as System, so an older
    // build never forces a look that the person did not pick in it.
    store.set("sepia", forKey: AppearanceSetting.key)
    #expect(AppearanceSetting.choice(in: store) == .system)
}

// Each choice becomes the appearance that AppKit gives every window of the
// app; System gives none, so macOS decides.
@Test(arguments: [
    (AppearanceChoice.system, NSAppearance.Name?.none),
    (.light, .some(.aqua)),
    (.dark, .some(.darkAqua)),
])
func eachAppearanceChoiceGivesItsAppKitAppearance(choice: AppearanceChoice, want: NSAppearance.Name?) {
    #expect(choice.appearanceName == want)
}
