import Testing

@testable import FlareKit

// The engine joins every package of a step into one command, so a refresh of
// 85 packages is one line of about 1,200 characters. A long command or
// snippet shows four lines and a button; a short one shows in full. The
// test runs on the main actor because isLong is a member of a view.
@MainActor
@Test(arguments: [
    ("a short command", "npm install 'lodash@4.17.21'", false),
    ("a command of 85 packages", "npm update " + (1...85).map { "'pkg-\($0)'" }.joined(separator: " "), true),
    ("a snippet of four lines", "\"overrides\": {\n  \"ws\": \"8.17.1\"\n}\n", false),
    ("a snippet of five lines", "\"overrides\": {\n  \"a\": \"1\",\n  \"b\": \"2\",\n  \"c\": \"3\"\n}", true),
])
func aLongCommandShowsFourLines(name: String, text: String, want: Bool) {
    #expect(CodeBlock.isLong(text) == want, "\(name)")
}
