---
name: prove-each-new-test
subject: How a new test is shown to work.
requirement: >
  Each new test is seen to fail once for the right reason: before the code
  exists (test first), or, for a test added after, by breaking what it guards
  (invert the condition, drop the branch), watching it fail, and restoring
  the code. One break for each rule that a test guards is enough: a table or
  a walk that guards one rule needs one break, not one for each row. Make a
  break by hand, one at a time, and restore it before the next step. Never
  write a script that edits the source to make breaks, and run the test
  under a time limit.
purpose: >
  A test that has never failed may test nothing.
---
