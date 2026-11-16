# Docker images: no "pull" step that cannot help

Date: 2026-11-16. State: approved by the owner on 2026-11-16 ("both rules then"), as described in chat; this file writes it down.

Each decision has a mark that tells who made it: **(owner)**, **(my call)** or **(builder)**.

## 1. Intent

In the QA of "Check again", the owner ran `docker pull 'golang:1.25'`, pressed Check again, and Flare said "None of the 78 flaws is fixed yet", and the card still said "Pull a new copy of golang:1.25" with the same `docker pull` command. The owner: "The issue was that the finding was still there, recommending to run the `docker pull 'golang:1.25'` command." **(owner)**

What the evidence showed (2026-11-16): the pull worked. The tag `golang:1.25` now named image `699337d62055`, built on 2026-08-19, and the check scanned that image. No newer copy of the tag exists, because Go 1.25 left support when Go 1.27 came out, and the official images of an unsupported Go release are no longer rebuilt. 89 of its flaws have a Debian fix that the image does not hold. So a pull can never fix them, and a step that can never succeed must not stay. **(owner)**

## 2. Goals, non-goals and anti-goals

### Goals

Two rules, both from facts already on the Mac **(owner: "both rules")**:

1. **A tag of a release out of support.** When the tag of an image names a release cycle that the end-of-life data of the feed marks as out of support (for example `golang:1.25`, Go 1.25), the image's action is no longer "Pull a new copy". It is "Move to a supported tag": it names the supported line to move to, as the Dockerfile rule R457 does for base images, and it gives no `docker pull` of the old tag.
2. **A tag that was pulled after its flaws were found.** When the tag is still in support, but Docker's record of when the tag was last set on this Mac (the image's `Metadata.LastTagTime`, the time of the last pull or tag) is later than the time Flare first showed this image's flaws, the step says: "You pulled <tag> on <date>. The flaws are still in that copy, so a new pull helps only after the image is rebuilt." It gives no command, and the image falls to the Low tab until a newer copy arrives **(owner)**.
3. In every other case "Pull a new copy" stays as today.

### Non-goals

- No request to a registry **(owner)**. To learn whether a newer copy exists, Flare would have to ask the registry (Docker Hub for `golang`), which would tell it every image on the Mac. `docs/conventions/inventory-stays-on-the-mac.md` forbids it.
- No change to the Dockerfile rules (R437, R457), to the image scan, or to the matching of packages.
- No automatic pull and no command that runs.

### Anti-goals

- A flaw never leaves the list because of these rules. They change the step, the effort and (rule 2) the tier, never the finding itself (`docs/conventions/hide-only-on-evidence.md`).
- Rule 2 never hides an image that is used by a running container and has a flaw that is exploited or malicious: such an image keeps its tier, and only its step changes **(my call)**, as R558 keeps a malicious package in a used image alerting.
- When Flare cannot read the tag time, or the time is older than the first sight of the flaws, rule 2 does not apply (`docs/conventions/doubt-means-not-sure.md`).

## 3. What is left to the builder

- Where the tag time comes from in the Docker API (`ImageInspect`'s `Metadata.LastTagTime`, or the image list), and how it is stored with the image input so that the scan cache still works **(builder)**.
- What "the time Flare first showed this image's flaws" is in the engine database: for example the earliest notified or seen time of the image entry's finding keys. It must survive a restart and a Check again **(builder)**.
- How the tag of a pulled image maps to a release cycle: the table and the release names that the Dockerfile rules already use (`BaseImageInfo`, `internal/inventory/releases.go`, R437) **(builder)**.
- Which supported line rule 1 names: the same choice as R457 for a Dockerfile **(builder)**.
- The words of the two new steps and their effort codes, in the app's `DockerWords` and the engine's `texts.go` **(builder)**, in plain words like the existing steps.
- A ruling in `docs/superpowers/rulings.md` for each rule, and a QA step: the owner's `golang:1.25` case gives rule 1 **(my call)**.
