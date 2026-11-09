---
name: hide-only-on-evidence
subject: Code that decides whether a finding or an input is shown, hidden or listed as not checked.
requirement: >
  A finding that the person cannot act on, and that is not a real threat on
  this Mac, is noise. Flare hides it, but only on evidence: data from the
  source (for example, Debian's `unimportant` rating) or a fact about the
  input (for example, kernel headers in a container that runs on the host's
  kernel). Each hidden input goes to "not checked" once, with its reason. A
  real flaw that has no fix yet is not noise. It stays, but it never
  interrupts the person, and it says what the person can do: wait, change
  the base image, or limit its use.
purpose: >
  The person sees only what matters and what they can act on, and nothing
  real is hidden by a guess (owner, 2026-11-09: "we need to filter out all
  the noise that users can't act on").
---
