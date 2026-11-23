# internal/inventory/lockfiles: the code dependency scan

Finds lock files in the chosen folders, reads them with OSV-Scalibr extractors, and adds direct, dev and chain data and the requirers of each package (`direct.go`).

- pnpm: the importers decide by name and version which packages are direct, also with no `package.json`. `DepInfo.Manifest` is relative to the lock folder.
- The pnpm `overrides:` map gives `DepInfo.Overrides`, range keys first. Parent selectors, and keys or values over 256 bytes or not printable, are left out. `finding.FixOfDep` decides which entry applies.
- `DepInfo.PeerOf`: the parents of a package that the lock file shows only as an auto-installed, non-optional peer (`pnpmPeerOnly`).
- `WatchNames` gives the lock file and manifest name globs for the watch list; a test ties it to the names that the scan reads.
