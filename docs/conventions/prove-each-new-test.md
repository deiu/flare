---
name: prove-each-new-test
subject: How a new test is shown to work.
requirement: >
  Each new test is seen to fail once for the right reason: before the code
  exists (test first), or, for a test added after, by breaking what it guards
  (invert the condition, drop the branch), watching it fail, and restoring
  the code.
purpose: >
  A test that has never failed may test nothing.
---
