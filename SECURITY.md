# Security

## Report a vulnerability in Flare

Send a report to andrei.sambra@gmail.com. Do not open a public issue for a vulnerability.

Give these facts in the report:

- The version of Flare (Settings, About) or the commit.
- The part: the app, the engine (`flare-engine`), the pipeline (`flare-pipeline`), the feed or the homepage.
- The steps that show the problem, and what an attacker gets.

The fix comes in a new release, and the release notes give you credit if you want it.

## What counts

- Text from the feed or from a scanned file changes what a command does, in a command that Flare shows or builds (command injection).
- The engine accepts a feed that the keys in `internal/feedtrust/trust.json` did not sign, or accepts an older feed as a newer one.
- The app accepts an update that the Sparkle key did not sign.
- Data about the Mac of the user (the inventory, the findings, the paths) leaves the Mac. Agent access is not such a case: the person turns it on, and the MCP server gives the findings to the agent on the same Mac.
- The MCP server gives an agent more than its tools promise.

## What does not count

- A wrong or missing finding. That is a bug: open an issue.
- A vulnerability in a data source. Report it to the source.

## Keys

The private key of the public feed, the Sparkle key and the Apple Developer ID are with the maintainer only. They are not in this repo. `testdata/golden/feed/test.key` is a test key. It signs only test feeds, and no build trusts it.
