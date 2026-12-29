# internal/inventory/docker: the Docker scan

Talks to the Docker API over the local socket only, and only when Docker already runs (`client.go`). No request leaves the Mac.

## Images (`images.go`, `client.go`)

- OS packages come from dpkg and apk. Kernel header packages of a Debian or Ubuntu image are listed once per image as `kernel_headers`, not as components. Other packages whose source `feed.LeftOutSource` names (also a signed kernel `linux-signed-<arch>` and `shim-signed`) are listed once per image as `source_left_out`.
- The container list holds every state, stopped ones too, with the Compose labels, mounts and network mode; exposure comes from running containers, and running containers are also inspected under one shared deadline for `HostConfig.Privileged`.
- `inspectImage` gives the tag time and the build or pull origin of each tagged image. A local build of the containerd store has a RepoDigest, so `Built` is `BuiltHere` or no digest. All inspects of one list share a 30 second deadline; a failed inspect gives the zero time and fails nothing.
- `linkByLabel` links a built image tagged `<project>-<service>` to its Compose service through a container of the same project. The labels are only compared.

## Dockerfiles and Compose files (`dockerfile.go`, `compose.go`)

- Base images map to end-of-life cycles, also distroless by name, and an unknown image by a release name at the end of its tag (`BaseImageInfo.CycleIn`).
- A Compose base file of `extends` (`FileUse.Extended`) carries, for each extended service, the project services that extend it (`ComposeRef.Users`).
- A Compose file that uses a named volume, network, secret or config that the files of the command do not declare is no complete project (`ComposeRef.Undeclared`) and gets no command.
- `WatchNames` gives the Dockerfile and Compose name globs for the watch list.

## Proof that nothing uses an image

- A chosen folder is not read in full (`Result.Read`) when a file names a use that Flare cannot read: a reference with a variable anywhere, `extends`, or `include`.
- It gives no proof (`Result.Skipped`) when a folder that the walk skips by name holds a Dockerfile or Compose file, or holds an excluded folder, and when the walk met an excluded folder (also inside a skipped worktree). An excluded folder is never listed or read.
- In a skipped worktree the files are read for use only (`FileUse.Worktree`): no component, no input, and a worktree ref only raises the use state. A file there that cannot be read in full still blocks the proof.
- `UseOf` (`use.go`) gives one `inventory.DockerUse` per image: used, build stage only or unused, only on proof. It builds the `image_not_pulled` entries from the real files only. The repo of a built image is set only on evidence. `NormalizeRef` is the one form of a reference.

`Events` (`events.go`) streams only the allow list `EventActions` for `flare-engine docker-events`.
