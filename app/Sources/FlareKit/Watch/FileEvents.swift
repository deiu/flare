import Foundation

// The file events that the watch rules read (event scans design, section 2).
// They are a small copy of the FSEvents flags, so that the rules and their
// tests do not depend on CoreServices, and a fake source in a test can give
// any event that a real stream can give (R596).

/// FileEventFlags are the parts of an FSEvents flag set that the watch rules
/// read. Several FSEvents flags map to one flag here when the rules treat
/// them alike.
public struct FileEventFlags: OptionSet, Sendable, Hashable {
    public let rawValue: UInt32

    public init(rawValue: UInt32) {
        self.rawValue = rawValue
    }

    /// The item is a folder. It says what the item is, not what happened to
    /// it, so it is never the change of an event.
    public static let isDir = FileEventFlags(rawValue: 1 << 0)
    /// The item was made.
    public static let created = FileEventFlags(rawValue: 1 << 1)
    /// The item was removed.
    public static let removed = FileEventFlags(rawValue: 1 << 2)
    /// The item was renamed, or moved in or out of a watched folder.
    public static let renamed = FileEventFlags(rawValue: 1 << 3)
    /// The content of the item changed.
    public static let modified = FileEventFlags(rawValue: 1 << 4)
    /// Only the metadata of the item changed: `ItemXattrMod`,
    /// `ItemInodeMetaMod`, `ItemChangeOwner` or `ItemFinderInfoMod`. macOS
    /// writes extended attributes on app bundles when they are used, so an
    /// event with only this flag never counts (R588).
    public static let metadata = FileEventFlags(rawValue: 1 << 5)
    /// Events were lost or merged below this path: `MustScanSubDirs`,
    /// `UserDropped` or `KernelDropped`.
    public static let mustRescan = FileEventFlags(rawValue: 1 << 6)
    /// The watched folder itself, or a folder above it, was moved or removed.
    public static let rootChanged = FileEventFlags(rawValue: 1 << 7)
}

/// FileEvent is one path that changed, with what happened to it.
public struct FileEvent: Sendable, Equatable {
    public let path: String
    public let flags: FileEventFlags

    public init(path: String, flags: FileEventFlags) {
        self.path = path
        self.flags = flags
    }
}
