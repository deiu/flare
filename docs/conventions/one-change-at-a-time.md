---
name: one-change-at-a-time
subject: The scope of a commit.
requirement: >
  A commit does one thing. A refactor is never folded into a feature or a fix;
  it goes in a commit of its own, before or after. A plan task is one commit
  unless the task says otherwise.
purpose: >
  A reviewer can judge only a diff whose every line serves one purpose, and a
  revert must undo one decision, not two.
---
