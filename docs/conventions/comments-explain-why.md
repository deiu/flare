---
name: comments-explain-why
subject: Comments in Go and Swift code.
requirement: >
  A comment is one or more full sentences that say why the code has this
  shape: the constraint, the decision, the failure it prevents, or the spec
  section or ruling it follows. It does not repeat what the next line does.
  Every exported name has a doc comment. New code has as many comments as the
  code around it.
purpose: >
  The next reader is usually an agent with no memory of the decision. The code
  shows only what was chosen, never why, or what was ruled out.
---

House style: `internal/publish/publish.go` (the crash-safety comments) and
`internal/feed/manifest.go`.
