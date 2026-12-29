# internal/guard: outgoing network and leak-surface findings

Builds the `guard` items of `finding.Output` (`item.go`) for the Guard view of the app. Everything runs locally on the Mac with no extra privileges and sends no request off the Mac.

- `KindEvent` is a runtime event from a guarded command or container. `KindExposure` is a passive leak-surface check from a scan.
- `DockerExposure` (`docker.go`) reads running containers from `internal/inventory/docker` and flags concrete host leak paths: sensitive bind mounts (`~`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.docker`, `~/.config/gh`, `~/.netrc`, `~/Library/Keychains`, `/`, or a `docker.sock` socket) and `--privileged`, with read-only fix steps in `Steps`. Stopped containers, normal project bind mounts and standalone `host` network mode are never flagged.
- `MergeByArea` merges the `guard` slice of a one-area check into the saved output so a check of one area replaces only that area's items.
