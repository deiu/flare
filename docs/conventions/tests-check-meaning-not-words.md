---
name: tests-check-meaning-not-words
subject: What a test asserts.
requirement: >
  A test asserts outcomes: the records stored, the findings and their
  confidence, tier and action, the exit code, the files written. It does not
  assert log text or the exact wording of an error message; compare errors
  with `errors.Is` against an exported error value. Exact text is asserted
  only where the text is the contract (an action command such as
  `brew upgrade <formula>`, a JSON field name). A test does not count calls on
  a fake unless the count is the rule (for example, "a cached input is not
  read again").
purpose: >
  A test pinned to wording breaks on every harmless edit and still misses the
  real regression.
---

About 20 existing tests check error text with `strings.Contains(err.Error(), ...)`
(for example in `internal/mapping/mapping_test.go`), and
`internal/source/eol/eol_test.go` checks log text. They came before this rule.
Change them when you change those tests for another reason.
