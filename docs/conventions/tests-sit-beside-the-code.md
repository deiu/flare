---
name: tests-sit-beside-the-code
subject: Where a test lives and what it is called.
requirement: >
  A Go test is in the `*_test.go` file beside the code it tests, and its
  fixtures are in `internal/<package>/testdata/`. The golden sets are the
  exception: they are in `testdata/golden/<...>` at the repo root (the
  engine's set, and the pipeline's conversion set in
  `testdata/golden/pipeline/`), because more than one package uses them. A test name is a sentence in CamelCase that
  states the behaviour it proves (`TestPublishCrashKeepsOldManifest`, not
  `TestPublish2`). A table test names each row.
purpose: >
  A test beside its code is found and changed with it, and a sentence name
  says what broke when it fails, without opening it.
---

Exemplars: `internal/actions/actions_test.go` (one table test for a decision
with branches) and `internal/osvjson/osvjson_test.go` with its fixtures in
`internal/osvjson/testdata/`.

Some existing names are not sentences (`TestAll`, `TestBest`,
`TestEcosystem`). They came before this rule; rename one when you change that
test for another reason.
