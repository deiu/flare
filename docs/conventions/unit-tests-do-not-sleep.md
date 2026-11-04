---
name: unit-tests-do-not-sleep
subject: Time, waiting and the network in tests.
requirement: >
  A new unit test does not sleep for real longer than 50 ms; it injects the
  clock (a `now` parameter or field) or waits on a channel. A unit test never
  calls the real network: it uses `httptest` or a fixture. A test that needs
  a real source is a live test, in a `live_test.go` file, and skips unless
  `FLARE_LIVE=1`.
purpose: >
  Real sleeps make the suite slow and flaky, and a test that needs the network
  fails for reasons that have nothing to do with the code.
---

The three sleeps of 100 to 200 ms in `internal/fetch/fetch_test.go` and
`internal/source/osv/osv_test.go` came before this rule. Replace them when
you change those tests for another reason. Live test exemplar:
`internal/source/nodejs/live_test.go`.
