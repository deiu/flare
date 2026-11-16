import Foundation
import Testing

@testable import FlareKit

// The summary time decides when the daily summary is due (rulings R184 and
// R194). A wrong day or hour gives a summary that comes twice, or never.

/// bucharest is a calendar in a zone with daylight saving time, so the tests
/// see a day of 23 or 25 hours.
private func bucharest() throws -> Calendar {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = try #require(TimeZone(identifier: "Europe/Bucharest"))
    return calendar
}

/// local makes a date from the local wall clock of `calendar`.
private func local(
    _ calendar: Calendar, _ year: Int, _ month: Int, _ day: Int, _ hour: Int, _ minute: Int, _ second: Int = 0
) throws -> Date {
    try #require(
        calendar.date(
            from: DateComponents(year: year, month: month, day: day, hour: hour, minute: minute, second: second)))
}

@Test(arguments: [
    // (name, now (hour, minute, second) on 2026-11-06, next day of November, latest day of November)
    ("before the time", (8, 59, 0), 6, 5),
    ("at the time", (9, 0, 0), 7, 6),
    ("after the time", (10, 0, 0), 7, 6),
])
func theNextTimeIsTodayBeforeItAndTomorrowAfterIt(
    name: String, now: (Int, Int, Int), nextDay: Int, latestDay: Int
) throws {
    let calendar = try bucharest()
    let date = try local(calendar, 2026, 11, 6, now.0, now.1, now.2)
    let time = SummaryTime.standard
    #expect(time.next(after: date, calendar: calendar) == (try local(calendar, 2026, 11, nextDay, 9, 0)), "\(name)")
    #expect(
        time.latest(atOrBefore: date, calendar: calendar) == (try local(calendar, 2026, 11, latestDay, 9, 0)),
        "\(name)")
}

// On 2026-10-25 the clocks of Bucharest go back one hour, so that day has
// 25 hours; on 2026-03-29 they go forward, and 03:30 does not exist. The
// summary keeps the wall clock time the person chose, and a time that the
// day skips comes at the first time after it.
@Test(arguments: [
    ("9:00 after the change back", 9, 0, (2026, 10, 24, 10, 0), (2026, 10, 25, 9, 0), (2026, 10, 24, 9, 0)),
    ("9:00 the day after the change back", 9, 0, (2026, 10, 25, 10, 0), (2026, 10, 26, 9, 0), (2026, 10, 25, 9, 0)),
    ("a time that the change forward skips", 3, 30, (2026, 3, 29, 1, 0), (2026, 3, 29, 4, 0), (2026, 3, 28, 3, 30)),
])
func theTimeCrossesADaylightSavingChange(
    name: String, hour: Int, minute: Int, now: (Int, Int, Int, Int, Int), next: (Int, Int, Int, Int, Int),
    latest: (Int, Int, Int, Int, Int)
) throws {
    let calendar = try bucharest()
    let time = SummaryTime(hour: hour, minute: minute)
    let date = try local(calendar, now.0, now.1, now.2, now.3, now.4)
    #expect(
        time.next(after: date, calendar: calendar) == (try local(calendar, next.0, next.1, next.2, next.3, next.4)),
        "\(name)")
    #expect(
        time.latest(atOrBefore: date, calendar: calendar)
            == (try local(calendar, latest.0, latest.1, latest.2, latest.3, latest.4)),
        "\(name)")
}

@Test(arguments: [
    ("nothing stored", nil, nil),
    ("an hour that is not a number", "nine", "0"),
    ("an hour out of range", "24", "0"),
    ("a minute out of range", "9", "60"),
    ("a negative minute", "9", "-1"),
    ("a minute without an hour", nil, "30"),
])
func anUnreadableStoredTimeIsNine(name: String, hour: String?, minute: String?) {
    let store = DictStore()
    store.set(hour, forKey: "summaryHour")
    store.set(minute, forKey: "summaryMinute")
    #expect(SummaryTime.load(from: store) == .standard, "\(name)")
}

// The time of the daily summary can change only while Flare can show the
// summary: the switch "Send notifications" is on and macOS shows Flare's
// notifications as banners or alerts. When macOS has not asked yet the time
// stays enabled, because the macOS row asks with one click. A build with no
// notifier (no teller) keeps the time enabled.
@Test(arguments: [
    ("switch on, macOS allows", true, NotifyPermission?.some(.allowed), true),
    ("switch on, macOS not asked", true, .some(.notAsked), true),
    ("switch on, macOS says no or no banner style", true, .some(.denied), false),
    ("switch off, macOS allows", false, .some(.allowed), false),
    ("switch off, macOS not asked", false, .some(.notAsked), false),
    ("switch off, macOS says no", false, .some(.denied), false),
    ("no notifier", true, nil, true),
] as [(String, Bool, NotifyPermission?, Bool)])
func theSummaryTimeIsEnabledOnlyWhileFlareCanShowTheSummary(
    row: String, switchOn: Bool, permission: NotifyPermission?, enabled: Bool
) {
    #expect(summaryTimeEnabled(switchOn: switchOn, permission: permission) == enabled, "\(row)")
}
