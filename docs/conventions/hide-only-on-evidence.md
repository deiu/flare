---
name: hide-only-on-evidence
subject: Code that decides whether a finding or an input is shown, hidden or listed as not checked.
requirement: >
  A finding that the person cannot act on, and that is not a real threat on
  this Mac, is noise. Flare hides it, but only on evidence: data from the
  source (for example, Debian's `unimportant` rating) or a fact about the
  input (for example, kernel headers in a container that runs on the host's
  kernel). Each hidden input goes to "not checked" once, with its reason,
  when the engine can see it. Data that can never apply on a Mac, or that
  the source rates as not mattering, the pipeline leaves out of the feed
  (Debian's kernel records and its `unimportant` entries, owner,
  2026-11-09), and `NOTICE.md` names each such filter, so the rule is
  written down once for every Mac. A record from the maker's own CNA that
  names no version counts as fixed in the first release of the maker that
  came out at least a year after the record (owner, 2026-12-07); a bound
  worked out from dates is never certain. A record value that is not a
  version of the installed line is evidence that the value is not about it:
  a calendar date in a range of a Mac app, against an installed version
  that does not start with a year, and a listed value that is not a version
  and has another leading version number than the installed version, or
  none (owner, 2026-12-07). A real flaw that has no fix yet is not noise.
  It stays, but it never interrupts the person, and it says what the person
  can do: wait, change the base image, or limit its use.
purpose: >
  The person sees only what matters and what they can act on, and nothing
  real is hidden by a guess (owner, 2026-11-09: "we need to filter out all
  the noise that users can't act on"; and on the pipeline filter: "There's no point adding more data that is useless and can't be acted on").
---
