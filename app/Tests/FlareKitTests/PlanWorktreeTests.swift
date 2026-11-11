import Foundation
import Testing

@testable import FlareKit

// A plan folder in a linked Git worktree that the engine did not fold into
// the main tree has a note (agent dry run 2, P6, R654); the view shows it, so
// the model must decode it, and an older engine without it must still decode.

private func folderJSON(extra: String) -> Data {
    Data(
        """
        {"folder": "/r/wt", "relative": "/r/wt", "tool": "npm", "lock_file": "package-lock.json",
         "steps": [], "closing": "Then run your tests."\(extra)}
        """.utf8)
}

@Test func aWorktreeFolderDecodesItsNote() throws {
    let note = "This folder is in a linked Git worktree on branch feature/x. Fix it on that branch."
    let folder = try JSONDecoder().decode(
        PlanFolder.self, from: folderJSON(extra: #", "worktree": true, "worktree_branch": "feature/x", "worktree_note": "\#(note)""#))
    #expect(folder.worktreeNote == note)
}

@Test func aFolderOfAnOlderEngineHasNoWorktreeNote() throws {
    let folder = try JSONDecoder().decode(PlanFolder.self, from: folderJSON(extra: ""))
    #expect(folder.worktreeNote.isEmpty)
}
