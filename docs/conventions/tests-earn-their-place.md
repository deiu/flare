---
name: tests-earn-their-place
subject: Which tests a change adds.
requirement: >
  A test is added only when it catches a mistake an agent can make: a decision
  with branches (one table test per decision, a row per branch: version
  ranges, confidence, urgency tiers, fix choice); a contract between two
  programs (the feed format, the signed manifest, the finding JSON that the
  app reads: golden bytes or a fixture); a security or privacy rule (a bad
  signature or hash refuses the data; no inventory in a request); a crash,
  an ordering or a limit the code claims to handle (a run killed during
  publish, a source that fails, the memory cap); or a named defect, whose test
  fails first. A false alarm found by the harness always becomes a golden
  layer 1 case. A list of cases that a spec or plan calls the minimum is a
  floor. No test restates a constant, checks a getter, tests a library or a
  test fake, or repeats a path that another test covers (add a row).
purpose: >
  A test earns its place by catching a mistake, not by adding to a count;
  every useless test is code that the next change has to keep green.
---
