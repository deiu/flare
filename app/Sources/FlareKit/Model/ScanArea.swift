import Foundation

/// ScanArea is one of the three areas that a scan reads. A check of one
/// thing scans the area of its kind (check again design, section 5).
public enum ScanArea: String, Sendable, CaseIterable {
    case mac, code, docker

    /// The area of a thing kind. It is the rule of `things.KindArea` in the
    /// engine, which the same fixture (`thing-areas.json`) tests on both
    /// sides: a repo is code, the Docker group, its entries and an image are
    /// Docker, and every other kind, also one that a later engine adds, is a
    /// Mac thing, as the engine's thing ID gives it.
    public static func of(kind: String) -> ScanArea {
        switch kind {
        case "repo": .code
        case "image", "docker_entry", "docker": .docker
        default: .mac
        }
    }
}
