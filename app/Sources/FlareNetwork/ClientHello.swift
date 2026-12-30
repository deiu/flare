import Foundation

/// BSD sockets often have no remoteHostname. A complete first TLS record can
/// still supply a public server name. Never search arbitrary bytes for a name,
/// reassemble a stream, or keep the bytes after the outbound callback.
public enum ClientHello {
    /// One TLS plaintext record plus its five-byte header bounds the peek.
    public static let peekLimit = 16_384 + 5

    /// An incomplete, ambiguous or unsupported hello carries no usable name.
    public static func serverName(in data: Data) -> String? {
        var input = Cursor(bytes: data.prefix(peekLimit))
        guard input.number(1) == 22, input.number(1) == 3, input.number(1) != nil,
            var record = input.vector(2), record.number(1) == 1,
            var hello = record.vector(3), hello.take(34) != nil,
            hello.vector(1) != nil, hello.vector(2) != nil, hello.vector(1) != nil,
            var extensions = hello.vector(2), hello.bytes.isEmpty
        else { return nil }

        var name: String?
        while !extensions.bytes.isEmpty {
            guard let kind = extensions.number(2), var value = extensions.vector(2) else { return nil }
            guard kind == 0 else { continue }
            guard name == nil, var names = value.vector(2), value.bytes.isEmpty,
                names.number(1) == 0, let host = names.vector(2), names.bytes.isEmpty,
                (1...253).contains(host.bytes.count), let text = String(data: host.bytes, encoding: .ascii)
            else { return nil }
            for label in text.split(separator: ".", omittingEmptySubsequences: false) {
                guard (1...63).contains(label.utf8.count), label.first != "-", label.last != "-",
                    label.allSatisfy({ $0.isLetter || $0.isNumber || $0 == "-" })
                else { return nil }
            }
            name = text
        }
        return name
    }

    /// Each sub-vector is confined to its enclosing field, even when a peer
    /// or an untrusted local process supplied the length.
    private struct Cursor {
        var bytes: Data

        mutating func take(_ count: Int) -> Data? {
            guard count <= bytes.count else { return nil }
            defer { bytes = bytes.dropFirst(count) }
            return bytes.prefix(count)
        }

        mutating func number(_ width: Int) -> Int? {
            take(width)?.reduce(0) { ($0 << 8) | Int($1) }
        }

        mutating func vector(_ width: Int) -> Cursor? {
            guard let count = number(width), let field = take(count) else { return nil }
            return Cursor(bytes: field)
        }
    }
}
