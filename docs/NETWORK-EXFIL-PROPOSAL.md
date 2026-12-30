# Proposal: Zero-Day Data Exfiltration Protection in Flare Network

This document compares all viable macOS architectures for catching and stopping zero-day data exfiltration in Flare Network. It is a decision proposal for owner review before implementation begins.

## Current baseline

The `feat/network` branch implements automatic, zero-privilege posture checks that run on every normal scan:

- Local Mac services listening on non-loopback interfaces for sensitive ports (`internal/network/ports.go`).
- Running Docker containers with sensitive host mounts, `--privileged`, or LAN-exposed sensitive ports (`internal/network/docker.go`).
- Watched code repositories with risky install hooks in `package.json` or `setup.py`, automatic `folderOpen` tasks in `.vscode/tasks.json`, and hardcoded auth tokens or plaintext HTTP registries in `.npmrc` (`internal/network/code.go`, `internal/network/repoconfig.go`).

These checks run with zero extra macOS privileges, work on managed Macs, and stay quiet during normal work.

## Gap: live zero-day exfiltration

The current checks inspect files, container config, and incoming listening ports. They do not inspect live outbound connections or catch unknown payloads at runtime.

A real zero-day supply-chain attack on a developer Mac typically behaves as follows:

1. Malicious code runs inside a normal runtime (`node`, `python`, `sh`, `curl`, a compiled binary, a VS Code extension, or an MCP server).
2. It reads `~/.ssh`, `~/.aws`, `~/.npmrc`, `.env`, Keychain items, or `process.env`.
3. It sends a single 50 to 100 ms HTTPS POST on port 443 to a newly registered domain or an abused service (such as Discord webhooks, Telegram, Cloudflare Workers, or ngrok), or opens a direct raw-IP TCP socket.
4. It exits immediately.

## Explicitly ruled out: periodic `lsof` or `libproc` outbound polling

Polling user TCP sockets every 1 to 2 seconds is not a viable solution for zero-day exfiltration:

- **Timing blind spot:** A 50 to 100 ms HTTPS POST starts and finishes cleanly between poll ticks.
- **Hostname blind spot:** Socket tables show only `node -> 104.18.x.x:443` (a CDN IP) with no hostname, TLS SNI, or HTTP path.
- **No prevention:** Polling only observes connections after credentials have already left the Mac.
- **Noise:** Browsers, chat apps, IDEs, and dev tools open hundreds of legitimate port 443 connections per minute.

## Viable options on macOS

### Option 1: Opt-in macOS Network Extension (`NEFilterDataProvider`)

This uses the same macOS System Extension framework as LuLu (open-source MIT, notarized DMG) and Little Snitch.

**How it works:**
- A lightweight Swift System Extension bundled inside `Flare.app` implements `NEFilterDataProvider`.
- Every outbound TCP and UDP flow passes through `handleNewFlow` synchronously before the first packet leaves the Mac.
- From `sourceAppAuditToken`, Flare gets the PID, executable path, code-signing Team ID and CDHash, and parent process chain (for example `npm -> sh -> node -> curl`).
- From the flow metadata and `handleOutboundData`, Flare gets the remote IP, port, `remoteHostname`, and TLS ClientHello SNI without installing a root CA or doing TLS MITM.

**How Flare avoids popup fatigue (developer-context scoping):**
- Signed Apple binaries and standard signed desktop apps (browsers, mail, chat) pass silently by default.
- Rules fire only on high-signal developer blast-radius contexts:
  1. Package-manager install or build trees (`npm`, `pnpm`, `yarn`, `bun`, `pip`, `uv`, `poetry`, `cargo`, `go`, `brew`, `gem`, `composer`) contacting any host outside their official registries or Git hosts.
  2. Script runtimes and CLI tools (`node`, `python`, `sh`, `bash`, `zsh`, `curl`, `wget`, `nc`, `ruby`, `perl`) connecting to raw IP addresses without SNI, unusual non-web ports, or known exfiltration drop-boxes (such as `webhook.site`, Discord webhooks, `api.telegram.org`, `ngrok`, `oastify.com`, `interact.sh`).
  3. Unsigned or ad-hoc binaries and scripts running from temporary folders, Downloads, or `node_modules`.
  4. AI agent and MCP server child processes contacting unexpected hosts.

**Modes:**
- **Observe and alert (safe default):** Logs flagged flows as `Observed` Runtime events in Flare's Network tab without breaking builds.
- **Block or ask (opt-in strict mode):** Drops or pauses flagged flows before byte 1 leaves the Mac.

**Strengths:**
- Catches 100% of live outbound TCP and UDP flows, including 10 ms port 443 bursts and direct raw-IP scripts.
- Can stop exfiltration before credentials leave the Mac.
- Zero daily CLI friction: developers run normal commands.

**Limits and trade-offs:**
- Requires requesting the Developer ID `com.apple.developer.networking.networkextension` (`content-filter-provider`) entitlement from Apple.
- Requires bundling and signing a `.systemextension` target inside `Flare.app` and a one-time user toggle in System Settings.
- Strict corporate MDMs can block third-party System Extensions, so this layer must remain strictly opt-in.
- Standard DNS lookups go through `mDNSResponder`, so DNS tunneling attribution requires pairing with `NEDNSProxyProvider` later (direct UDP port 53 from non-system processes is caught).
- Sees network flows only, not local file reads.

### Option 2: Opt-in Endpoint Security (`ES_EVENT_TYPE_AUTH_OPEN`)

This uses the same macOS Endpoint Security framework as Santa and BlockBlock.

**How it works:**
- A System Extension subscribes to `ES_EVENT_TYPE_AUTH_OPEN` on sensitive developer paths (`~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.npmrc`, `~/.config/gh`, `~/.netrc`, `.env`, browser cookie stores, Keychain files).
- When a non-allowlisted process tree tries to open a protected path, Flare blocks the read before the process receives any bytes and records a `Blocked` Runtime event.

**Strengths:**
- Stops credential theft regardless of exfiltration channel (HTTPS, DNS tunneling, ICMP, or staging to another file).
- Zero daily CLI friction.

**Limits and trade-offs:**
- Apple manually gatekeeps `com.apple.developer.endpoint-security.client`. Approval is slow and aimed primarily at dedicated EDR vendors.
- Does not catch exfiltration of data the process is allowed to read (such as `process.env` or project source code).
- Subject to the same System Extension and corporate MDM limits as Option 1.

### Option 3: Zero-privilege automatic package-manager Seatbelt (`sandbox-exec` shims)

This requires no System Extension and no Apple entitlements, and it works on locked-down corporate Macs.

**How it works:**
- A one-time opt-in toggle in Flare Settings installs thin wrapper scripts in `~/.flare/bin` ahead of `PATH` for `npm`, `pnpm`, `yarn`, `bun`, `pip`, `uv`, `cargo`, and `go`.
- Developers still type `npm install` normally.
- Each shim wraps the command in macOS `sandbox-exec` with a per-ecosystem Seatbelt profile that denies reads of `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.netrc`, and Keychain, and restricts outbound network access to official registries or Flare's local proxy.
- Blocked attempts are written directly to Flare's local database as `Blocked` Runtime events.

**Strengths:**
- Catches and blocks zero-day `postinstall`, `setup.py`, and build-script exfiltration (including 10 ms port 443, raw TCP, and DNS tunneling).
- Zero root privileges, zero Apple entitlements, and works under strict MDM.

**Limits and trade-offs:**
- Covers only shimmed tools. Standalone binaries, VS Code extensions, MCP servers, and direct `node` or `python` scripts run outside the shims are not covered.
- Modifies `PATH` in shell setup, which some developers dislike, and strict Seatbelt profiles can break unusual monorepo build scripts.
- Apple marks `sandbox-exec` deprecated (it still works on current macOS, but has no long-term platform guarantee).

### Option 4: Local egress proxy (`HTTP_PROXY` / `HTTPS_PROXY`)

**How it works:**
- An unprivileged local proxy on `127.0.0.1` inspects HTTP `CONNECT` hostnames for tools configured to use it (shell env, `.npmrc`, `.gitconfig`, Docker proxy).

**Limits and trade-offs:**
- Any zero-day payload that ignores `HTTP_PROXY` and opens a raw TCP socket bypasses the proxy completely.
- Not viable as a standalone zero-day defense. Useful only inside Option 3, where Seatbelt forces outbound sockets to reach only `127.0.0.1`.

### Option 5: Two-tier hybrid architecture (recommended)

Combine the zero-privilege baseline with an optional real-time System Extension so Flare works on every Mac while offering full zero-day protection where the OS allows it:

1. **Tier 1 (always on, zero privileges, shipped on `feat/network`):** Passive posture checks for local listening ports, Docker mounts and ports, install hooks, VS Code `folderOpen` tasks, and `.npmrc`. Optionally add Option 3 (opt-in package-manager Seatbelt shims) if MDM-locked Macs need install-time blocking without System Extensions.
2. **Tier 2 (opt-in "Real-Time Network Protection", Option 1):** Bundle the `NEFilterDataProvider` System Extension inside `Flare.app`, off by default until enabled in Settings. Scope rules strictly to developer contexts (package-manager trees, script raw-IP and drop-box connections, unsigned or temporary binaries, MCP and agent subprocesses). Start in Observe mode with an opt-in Block mode for install trees and untrusted binaries.
3. **Future Tier 3 (optional, long-term, Option 2):** Request Apple's Endpoint Security entitlement later to add secret-vault file protection alongside the Network Extension.

## Comparison

| Criterion | Option 1 (`NEFilterDataProvider`) | Option 2 (`EndpointSecurity`) | Option 3 (`sandbox-exec` shims) | Option 4 (HTTP proxy only) | Option 5 (Two-tier hybrid) |
|---|---|---|---|---|---|
| Catches 50 ms port 443 zero-day `postinstall` | Yes | Yes (if file read) | Yes | Easily bypassed | Yes |
| Catches standalone raw-IP script | Yes | No (no secret file) | No (unshimmed) | No (bypassed) | Yes |
| Blocks before byte 1 leaves | Yes | Yes (blocks read) | Yes (shimmed tools) | Cooperative clients only | Yes |
| Zero daily CLI friction | Yes | Yes | Yes (after PATH setup) | Yes | Yes |
| Works on strict MDM Macs | No | No | Yes | Yes | Tier 1 yes; Tier 2 opt-in |
| Apple entitlement approval | Medium | High | None | None | Medium (Tier 2 only) |

## Items for owner review before implementation

1. **Apple Developer ID entitlement:** Confirm whether to request the Developer ID `com.apple.developer.networking.networkextension` (`content-filter-provider`) entitlement on the existing Apple Developer account.
2. **App build pipeline:** `app/` is currently a SwiftPM package assembled by `scripts/build-app.sh`. Bundling a macOS System Extension requires adding a signed `.systemextension` target and provisioning profile to the build and release scripts (`scripts/build-app.sh` and `docs/RELEASES.md`).
3. **MDM priority:** Decide whether MDM-locked Macs (where System Extensions are disabled) also need Option 3 (`sandbox-exec` shims for `npm`, `pnpm`, `yarn`, `pip`) in the near term, or if Tier 1 passive checks plus Tier 2 opt-in Network Extension is the right scope.
4. **Default Tier 2 enforcement:** Decide whether Tier 2 starts in **Observe and alert** mode globally, or blocks unauthorized outbound hosts inside package-manager install trees by default.
5. **Design principle update:** `docs/DESIGN.md` currently states that Flare stays read-only and uses no System Extensions. Adopting Option 1 or Option 5 updates that principle to "zero privileges and read-only by default, with an opt-in System Extension for real-time egress protection."
