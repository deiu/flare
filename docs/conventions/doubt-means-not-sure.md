---
name: doubt-means-not-sure
subject: Code that decides confidence, severity, exposure or urgency of a match.
requirement: >
  A match is `certain` only when the data proves it: a comparable installed
  version inside a published range and, for a mapped product, a mapping entry
  that is exact. Any doubt (a confidence hint, a version that cannot be
  compared, a backport that the data cannot see, a mapping entry that is not
  exact) gives `not_sure` with the reason. Missing blast radius data never
  lowers urgency: no Go call data keeps the normal tier, and a dependency
  whose type is unknown counts as runtime. The tier tables of the specs
  still apply as written, except that Apple's and Google's 'exploited' notes
  count like KEV (ruling R69), and that a finding of the Command Line Tools
  Python that is not certain, not malicious and not exploited is at the
  list tier at most (owner, ruling R667), and that a certain critical flaw
  of a dev dependency is at the top tier, not the list tier (owner, ruling
  R668). Ruling R69, as ruling R788 changes it, decides which due findings
  interrupt the person, in place of the notification tables of the specs:
  every new Urgent finding with a known fix interrupts. The engine
  notification of a host browser (R66) interrupts as any Urgent finding,
  marked not sure. An input that Flare cannot check goes
  to the "not checked" list with a reason; it is never skipped without a
  word.
purpose: >
  The owner's worst outcome is a false alarm that makes someone act with no
  real threat (engine design, section 1), and the next worst is a real
  problem hidden by a guess.
---
