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
- **Protect** needs a separate choice. Drop high-risk flows and saved blocks
  in the provider. Never wait for the app, a scan, disk, DNS, a prompt or a network
  lookup to decide. Keep enforcing the saved policy if the app quits.
  Turning protection off disables filtering. It does not disable scans.

## What counts as a match (builder)

Skip loopback, incoming traffic and other users. No blanket exception for
signed interpreters. Check explicit decisions before automatic signals.

- **Block** matches an exact hostname when visible, or an exact IP, across
  apps and ports for this user. Report it in Observe and drop it in Protect.
  A block wins if the hostname and IP have conflicting decisions.
- **Allow** suppresses automatic reports and blocks for that exact destination.
  Neither decision covers subdomains. An IP can serve unrelated sites.
- **Unfamiliar destination** is a reason to review, never enough to block.
  Keep up to 1,024 pairs of tool name and external destination in memory
  for the active user. Skip local traffic and common registry and code
  hosts for this check. Use the hostname when visible, otherwise the IP.
  Count later sightings under the same report ID. A replay replaces a
  smaller count, never adds to it. A first sighting can recur after
  eviction or a provider restart. Never save this history to disk.
- **High risk** means a package or build tool itself connects to a known
  service that lets others read incoming requests. Match whole DNS labels.
  Protect blocks this combination even on retries. A general interpreter
  or transfer tool reaching the same service warrants review, not a block.

Use the flow's audit token to identify the user and source process. If the
destination is missing at flow creation, ask macOS for the first outbound
data before passing it. Command-line tools often lack a system hostname.
For a developer tool on TCP port 443, use the public server name from a
complete first TLS ClientHello if available. Bound the peek to one record.
Do not inspect application messages, store the bytes, or hold a partial
handshake waiting for more. Fragmented or encrypted names may be missed.
Allow traffic that cannot be matched. No hostname is not proof that the
caller used a literal IP. Do not infer a file read, byte count or secret theft
from a connection.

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
Save only explicit destination choices (up to 128) with the filter policy.
Keep them when switching modes or turning filtering off. Carry a previously
saved IP forward as a Block decision without changing the mode.
Clear buffered and queued events on a change of owner. Send only the
count, time, process, safe process context (PID, binary path, enclosing app,
script path or subcommand, working directory, parent process), destination,
port, transport, rule and verdict needed for review. Never read environment
variables or forward URLs, contents, inline code, arbitrary flags, credentials
or outside lookups. No engine database writes or automatic agent access.
Losing the event channel must not change the verdict.

## Panel (builder)

Keep Updates and Network in the same panel. A compact Real-time row opens
the controls in the pane. Explain the macOS approval, what gets blocked and
how to turn it off. Do not prompt on every launch. A build without the
extension must still work and explain why live protection is unavailable.

Put **Connections to review** above **Scan findings**. Show one row per
tool and verdict so an observation never hides a block. Show the attempt
count and last time for the row and for each destination in the pane.
The port, transport and reason describe the latest attempt at the selected
destination. Do not change that selection as events arrive.
The detail pane says what happened, why it matched and what to check.
**Investigate** shows the local evidence and suggests what to check.
**Allow** and **Block** require confirmation of the exact destination and
scope. They affect future connections only and never switch modes. Offer
them only on a real connection, not a scan finding. Let the person remove
a choice in **Manage exceptions**. Do not ask for IPs or domains up front.
**Mark reviewed** removes only the selected destination's reports.
Counter updates do not reopen a reviewed report. A new block still appears.
Review never creates a network permission. Keep Ignore and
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
   tester's control. Between scans, use a developer tool to reach a new
   public destination in Observe. Confirm delivery and a row. Choose Block
   from the row. Verify that Observe still allows it. Repeat in Protect
   with the panel closed. Confirm the test receiver got no application
   data and Flare shows the block. Repeat with Flare quit, then reopen.
   Remove the exception and verify delivery resumes. Repeat for UDP,
   including a first write with no initial endpoint.
   Check unrelated traffic, disable, reconnect and denial of approval.
   Never test with secrets or a production feed. Unit tests cannot prove
   that macOS loaded the signed filter.
