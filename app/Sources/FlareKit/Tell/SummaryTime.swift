import Foundation

// The time of the daily summary (rulings R184 and R194). Only the app runs
// the summary, so the time lives in the app's UserDefaults and not in the
// engine. It is a wall clock time in the Mac's time zone: a person who
// chose 9:00 wants 9:00 also after a change of daylight saving time or of
// the time zone, so every date comes from the calendar and never from a
// count of 24 hours.

/// SummaryTime is the hour and minute of the daily summary.
public struct SummaryTime: Sendable, Equatable {
    public var hour: Int
    public var minute: Int

    /// standard is 9:00, the time of the summary until the person chooses
    /// another (ruling R194).
    public static let standard = SummaryTime(hour: 9, minute: 0)

    // The keys in the app's UserDefaults. Stage 4 writes them from the
    // Settings window through save.
    static let hourKey = "summaryHour"
    static let minuteKey = "summaryMinute"

    /// init makes a time from its hour (0 to 23) and minute (0 to 59).
    public init(hour: Int, minute: Int) {
        self.hour = hour
        self.minute = minute
    }

    /// load reads the stored time. A value that is missing or cannot be read
    /// gives 9:00 for the whole time: an hour with a minute of another time
    /// would be a time that the person never chose.
    public static func load(from store: some ChoiceStore) -> SummaryTime {
        guard let hour = store.string(forKey: hourKey).flatMap({ Int($0) }),
            let minute = store.string(forKey: minuteKey).flatMap({ Int($0) }),
            (0...23).contains(hour), (0...59).contains(minute)
        else { return .standard }
        return SummaryTime(hour: hour, minute: minute)
    }

    /// save stores the time.
    public func save(to store: some ChoiceStore) {
        store.set(String(hour), forKey: Self.hourKey)
        store.set(String(minute), forKey: Self.minuteKey)
    }

    /// The first summary time after `date`. Stage 2 gives it to `tomorrow --until`.
    public func next(after date: Date, calendar: Calendar) -> Date {
        // A time that a change to daylight saving time skips (3:30 in a
        // night that jumps from 3:00 to 4:00) comes at the first time after
        // it, so that day still gets its summary. nextDate gives nil only
        // for a time out of range, which only a caller of init can make;
        // a day later is then as good as any time.
        calendar.nextDate(
            after: date, matching: components, matchingPolicy: .nextTime, repeatedTimePolicy: .first,
            direction: .forward) ?? date.addingTimeInterval(86_400)
    }

    /// The last summary time at or before `date`.
    public func latest(atOrBefore date: Date, calendar: Calendar) -> Date {
        // The search goes forward from the start of the day of `date`, and
        // then of the day before, because a backward search of Foundation
        // does not give reliable dates across a change of daylight saving
        // time.
        let today = calendar.startOfDay(for: date)
        let candidate = next(after: today.addingTimeInterval(-1), calendar: calendar)
        if candidate <= date { return candidate }
        let yesterday = calendar.date(byAdding: .day, value: -1, to: today) ?? today.addingTimeInterval(-86_400)
        return next(after: yesterday.addingTimeInterval(-1), calendar: calendar)
    }

    private var components: DateComponents {
        DateComponents(hour: hour, minute: minute)
    }
}
