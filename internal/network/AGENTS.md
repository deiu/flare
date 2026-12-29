# internal/network: outgoing network and leak-surface findings

Builds the `network` items of `finding.Output` (`item.go`) for the Network view of the app. Everything runs locally on the Mac with no extra privileges and sends no request off the Mac.

- `KindEvent` is a runtime event from a monitored command or container. `KindExposure` is a passive leak-surface check from a scan.
- `DockerExposure` (`docker.go`) reads running containers from `internal/inventory/docker` and flags concrete host leak paths: sensitive bind mounts (`~`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.kube`, `~/.docker`, `~/.config/gh`, `~/.netrc`, `~/Library/Keychains`, `/`, or a `docker.sock` socket) and `--privileged`, with read-only fix steps in `Steps`. Stopped containers, normal project bind mounts and standalone `host` network mode are never flagged.
- `CodeExposure` (`code.go`) walks watched code folders with the same skip/symlink/exclusion rules as `lockfiles` and flags high-signal install-script patterns in `package.json` lifecycle hooks (plus local scripts they directly invoke) and Python `setup.py` files (remote pipe-to-shell, host credential paths, encoded payload execution, bulk env exfiltration, install-time data upload, reverse shells), ignoring comments, docstrings and localhost URLs. `CodeExposurePath` extracts the path from a code-exposure ID so one-area merges keep items under unread folders.
- `MergeByArea` merges the `network` slice of a one-area check into the saved output so a check of one area replaces only that area's items.
