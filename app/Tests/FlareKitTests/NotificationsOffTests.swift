import Foundation
import Testing

@testable import FlareKit

// The line "Notifications are off" and its button (app stages 3 and 4 plan,
// Task 10; ruling R198). A wrong button is a button that does nothing: once
// macOS has a "no", a request for permission shows no dialog, so only System
// Settings can turn the notifications on.

// A "no" and the alert style None both read as denied (ruling R180; the
// map is tested in AlertContentTests), so both get "Turn on". A launch read
// that got no answer in time leaves notAsked (ruling R210), so the button
// asks.
@Test(arguments: [
    ("a no or the style None opens System Settings", NotifyPermission.denied, NotificationsOff?.some(.turnOn)),
    ("not asked yet asks", .notAsked, .some(.allow)),
    ("allowed shows no line", .allowed, .none),
])
func eachPermissionGetsItsButton(name: String, permission: NotifyPermission, want: NotificationsOff?) {
    #expect(NotificationsOff(permission) == want, "\(name)")
}

// The URL is the contract with System Settings, so its text is checked. The
// URL with the bundle ID opens Flare's own notification settings; the pane
// alone is the fallback when macOS does not open it.
@Test(arguments: [
    ("the app's own settings open", "dev.deiu.flare", [true],
     ["x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=dev.deiu.flare"], true),
    ("the pane is the fallback", "dev.deiu.flare", [false, true],
     ["x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=dev.deiu.flare",
      "x-apple.systempreferences:com.apple.Notifications-Settings.extension"], true),
    ("no bundle ID opens the pane", nil, [true],
     ["x-apple.systempreferences:com.apple.Notifications-Settings.extension"], true),
    ("nothing opens", "dev.deiu.flare", [false, false],
     ["x-apple.systempreferences:com.apple.Notifications-Settings.extension?id=dev.deiu.flare",
      "x-apple.systempreferences:com.apple.Notifications-Settings.extension"], false),
] as [(String, String?, [Bool], [String], Bool)])
func turnOnOpensTheNotificationSettingsOfFlare(
    name: String, bundleID: String?, answers: [Bool], wantTried: [String], wantOpened: Bool
) {
    var tried: [String] = []
    let opened = openNotificationSettings(bundleID: bundleID) { url in
        tried.append(url.absoluteString)
        return answers[tried.count - 1]
    }
    #expect(tried == wantTried, "\(name)")
    #expect(opened == wantOpened, "\(name)")
}

// R669: the one pick of what Flare says about the macOS permission, for the
// switch row of the General tab and for the popover line. With Flare's own
// switch off nothing shows, whatever macOS says, so the popover does not
// nag a person who chose the quiet.
@Test(arguments: [
    ("allowed gives the quiet line", true, NotifyPermission.allowed, MacNotificationsLine?.some(.allowed)),
    ("a no opens System Settings", true, .denied, .some(.needed(.turnOn))),
    ("not asked asks", true, .notAsked, .some(.needed(.allow))),
    ("the switch off gives no line", false, .denied, .none),
    ("the switch off gives no line when allowed", false, .allowed, .none),
])
func theMacLineFollowsTheSwitchAndThePermission(
    name: String, switchOn: Bool, permission: NotifyPermission, want: MacNotificationsLine?
) {
    #expect(MacNotificationsLine(switchOn: switchOn, permission: permission) == want, "\(name)")
}

// R790: macOS can show Flare's notifications as banners that go away. The
// line says so only when they are allowed and the style is temporary.
@Test func aTemporaryStyleGivesTheLineAndItsButton() {
    let line = MacNotificationsLine(switchOn: true, permission: .allowed, style: .temporary)
    #expect(line == .temporary)
    #expect(
        line?.sentence
            == "Flare's notifications go away after a few seconds. Set them to Persistent to keep them on screen.")
    #expect(MacNotificationsLine.temporaryButton == "Open Notification Settings")
}

@Test(arguments: [NotifyStyle.persistent, .unknown])
func aPersistentOrUnknownStyleGivesTheAllowedLine(style: NotifyStyle) {
    #expect(MacNotificationsLine(switchOn: true, permission: .allowed, style: style) == .allowed)
}

@Test(arguments: [NotifyStyle.persistent, .temporary, .unknown])
func theSwitchOffGivesNoLineWhateverTheStyle(style: NotifyStyle) {
    #expect(MacNotificationsLine(switchOn: false, permission: .allowed, style: style) == nil)
}

@Test func aStyleChangesNoLineWhenMacOSDoesNotAllow() {
    #expect(MacNotificationsLine(switchOn: true, permission: .denied, style: .temporary) == .needed(.turnOn))
}

@Test func theSystemNotifierMapsTheAlertStyles() {
    #expect(SystemNotifier.style(alertStyle: .alert) == .persistent)
    #expect(SystemNotifier.style(alertStyle: .banner) == .temporary)
    #expect(SystemNotifier.style(alertStyle: .none) == .unknown)
}
