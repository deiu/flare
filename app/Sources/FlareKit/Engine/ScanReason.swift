import Foundation

/// ScanReason says why the app started a scan (ruling R592). A scan can have
/// more than one, because a burst of events, a request while a scan runs and
/// a locked retry each join their reasons into one scan. The order of the
/// cases is the order in which the Health tab lists their words.
public enum ScanReason: String, Codable, CaseIterable, Sendable {
    case launch, feed, apps, code, docker, daily, scanNow, folders, showAgain, summary
}
