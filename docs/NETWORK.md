# Flare Network: real-time protection

## What changes (owner)

Keep automatic checks for services, containers and code. Add optional live
protection for outbound connections on macOS 15 and later. A connection can
start and finish between two scans. Flare must decide on it while it happens,
even with the panel closed. A faster scan is not protection.

## Two independent paths (builder)

- **Scan only** is the default. The Go engine checks local configuration.
  It needs no extension. A scan finding describes access or a risk, not a
  transfer. Keep the existing checks on managed Macs.
- **Observe** is the first opt-in mode. With the user's approval, macOS runs
  a signed `NEFilterDataProvider` system extension. Evaluate new outbound
  TCP and UDP socket flows as macOS delivers them. Allow them and report
  matches to the app. Do not show a log of routine traffic.
- **Protect** needs a separate choice. Drop matching flows in the provider
  itself. Never wait for the app, a scan, disk, DNS, a prompt or a network
  lookup to decide. Keep enforcing the saved policy if the app quits.
  Turning protection off disables filtering. It does not disable scans.

## What counts as a match (builder)

Start narrow. Flag developer tools contacting known request collectors by
hostname. Match DNS labels, not substrings. Protect blocks these matches.
Also let the user specify an exact remote IP address to watch in Observe
and block in Protect, across apps for that user. This rule works without a
hostname. State its scope before saving it. No blanket exception for signed
interpreters. Skip loopback, incoming traffic and other users.

Use the flow's audit token to identify the user and source process. If the
destination is missing at flow creation, ask macOS for the first outbound
data before passing it. Command-line tools often lack a system hostname.
For a developer tool on TCP port 443, use the public server name from a
complete first TLS ClientHello if available. Bound the peek to one record.
Do not inspect application messages, store the bytes, or hold a partial
handshake waiting for more. Fragmented or encrypted names may be missed.
Allow traffic that cannot be matched. No hostname is not proof that the
caller used a literal IP. Do not infer a project, parent process, file read,
byte count or secret theft from a connection.

This is a connection filter, not one verdict per HTTP request. It cannot
guarantee coverage of existing connections, traffic behind another process,
encrypted request paths, or flows the OS does not deliver. It does not
decrypt TLS, change the shell, run a proxy or poll socket tables.

## Status, delivery and privacy (builder)

Use `OSSystemExtensionRequest` and `NEFilterManager` only for the bundled
filter. Ask for approval only on a user action. Bind the policy to the
enabling user. Confirm that the provider is running with the requested
policy before saying Observing or Protecting. Show waiting, unavailable or
interrupted states honestly. Restore status at launch and recover after
provider restarts. Never mistake a saved preference for live protection.

Use authenticated local IPC for live delivery. Check both peers and the
user. Only macOS installs a policy. The app checks the provider's current
policy over IPC, including its revision. Keep up to 200 recent matches in
memory for reconnect. The provider loses its history when it restarts.
Clear buffered and queued events on a change of owner. Send only the
time, process, destination, port, transport, rule and verdict needed for
review. No URLs, contents, arguments, credentials or outside lookups.
No engine database writes or automatic agent access. Losing the event
channel must not change the verdict.

## Panel (builder)

Keep Updates and Network in the same panel. A compact Real-time row opens
the controls in the pane. Explain the macOS approval, what gets blocked and
how to turn it off. Do not prompt on every launch. A build without the
extension must still work and explain why live protection is unavailable.

Put **Connections to review** above **Scan findings**. Group repeated
attempts by source, destination, port, transport, rule and verdict. Show
the count and last time. Do not change the selection as events arrive.
The detail pane says what happened, why it matched and what to check.
Show a rule review action. Mark reviewed removes only those occurrences
from the inbox. It never creates a network permission. Keep Ignore and
Undo for scan findings. New scans cannot erase live events. A policy block
alone does not mean a proven attack. Use words, not color alone.

When empty, distinguish a clear scan from active monitoring. Say when
monitoring is off or unavailable. Never claim all traffic was safe.

## Build and acceptance (builder)

The host is `dev.deiu.flare`. Embed `dev.deiu.flare.filter` under
`Contents/Library/SystemExtensions` only with matching signed profiles.
Sign the provider before the host. Developer ID uses
`content-filter-provider-systemextension`. The default unprovisioned
build must not request restricted capabilities. See `docs/RELEASES.md`.

1. Test the same decision path the provider calls with short TCP and UDP
   flows, no scan and no UI. Prove allow, observe, drop, missing metadata,
   unrelated traffic, host boundaries, user isolation and rule removal.
2. Deliver events without running the engine. Check repeated attempts,
   review, reappearance and a later scan. Render both panel themes.
3. On a provisioned test Mac, use a harmless test endpoint under the
   tester's control. Set its IP as the rule. Between scans, make a short
   connection in Observe and confirm delivery and a row. Repeat in Protect
   with the panel closed. Confirm the test receiver got no application
   data and Flare shows the block. Repeat with Flare quit, then reopen.
   Repeat for UDP, including a first write with no initial endpoint.
   Check unrelated traffic, disable, reconnect and denial of approval.
   Never test with secrets or a production feed. Unit tests cannot prove
   that macOS loaded the signed filter.
