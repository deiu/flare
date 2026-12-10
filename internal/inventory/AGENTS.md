# internal/inventory: inventory types, folders and the walker

The types of what a scan finds (`inventory.go`): components, the inputs that Flare could not check, `DockerUse`, `BaseImageInfo`, and the scan cache contract (`Input`, `Cache`). Each scanner is a sub-package with its own `AGENTS.md`.

- The engine keeps what a scanner read from an input until the input changes or a new build runs; a new build reads the inputs again by itself. Images are the exception: a change of what `docker` fills in a Component from an image raises `slowCacheVersion` in `internal/engine/engine.go`.
- `Reasons` lists every not checked reason code; a test ties it to the constants. Add a new reason there.
- Never part of the finding key: `Component.Docker` (also out of `componentID`), `BaseImageInfo.Stage` and `Ref`, `Location.Group`, `Location.Branch`, `Location.Detached`, `DockerUse.TaggedAt` and `DockerUse.Release` (the last two are set after the input cache).
- `ManagerGoToolchain` is shared by the runtime scan, `internal/finding` and `internal/things`.

## Repos (`repo.go`)

- `IsLinkedWorktree`: a `.git` file that points into `<main>/.git/worktrees/<name>` of a main repo that still exists. A submodule is not one.
- `GroupOf` (`Location.Group`): the main working folder of a linked worktree, or the project folder below the chosen folder when the repo is the home folder or above it.
- `WorktreeBranch` is in the lock file fingerprint.

## Folders and the walk (`folders.go`, `walk.go`)

- `ResolveFolders` is the one resolve of the chosen folders in a scan; a gone or unreadable one is not checked.
- The walker never follows a link, walks each chosen folder once and never enters a chosen folder from another one, so each file reaches the scanners once.
- `SkipDirNames` is shared with the watch list.
- `Folders.SkipWorktrees` (unless `scan_worktrees` is on): no entry into a linked worktree below a chosen folder; each one is listed as not checked, and the engine keeps one entry for each folder. A chosen folder that is a worktree is read from its own root and never listed.
- `Folders.Exclude` (the `excluded_folders` setting, every scan): no entry into an excluded folder below a chosen folder, checked before the name skip and the worktree check, also under `/System/Volumes/Data`; each one met is in `Excluded` and listed as not checked. A chosen folder at or inside one is read from its own root. `InExcluded` lets the deepest folder win, as `Covers` does.
- `Folders.SkipHomeData`: the walk does not enter `<home>/Library` or `<home>/.Trash`, and lists the cloud folders as not checked.
- `Folders.WalkNoting` also gives each folder that it skips by name; `FindName` lists such a folder by file name only, never reading a file or following a link. This feeds the proof that nothing uses an image.

`releases.go` has the Debian and Ubuntu release names of image tags, shared by the Docker scan and `internal/finding`.
