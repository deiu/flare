# Docker in one group, by what you change: design

Date: 2026-11-10. Status: approved by the owner on 2026-11-10 ("Looks good"), with the builder check's points settled in section 6.

Marks: **(owner)** the owner decided it; **(my call)** the author chose it, and the owner can change it; **(builder)** left to the builder.

## 1. Why

Today each Docker image on the Mac is its own thing, for example "Rebuild golang:1.25 on a newer tag", with "Used in real attacks" and the effort "Rebuild". The owner (2026-11-10): "it's not very helpful for the user what they see in the app, vs what Claude suggests. As a user, what I want to see is which docker files (repos) need to be updated and what command (if any) should I run." **(owner)**

The same scan read by Claude through the MCP server gave the useful answer: `golang:1.25` is not used by any container or Dockerfile, the Dockerfiles use `golang:1.25-alpine` only to compile, the shipped images start from `alpine:3.21` or distroless, so the command is `docker rmi golang:1.25` (or `docker pull` if it is still needed).

## 2. Goals, non-goals, anti-goals

Goals:

- One item in the main list, "Docker images", that opens a group **(owner: "its own group (e.g., docker images)")**. The group is laid out by what the person changes (mockup A, chosen by the owner on 2026-11-10: "A is better"):
  1. **Dockerfiles**, grouped by repo, then by `FROM` line.
  2. **Running containers.**
  3. **Unused images.**
- Each entry says what to do and gives the command when there is one.
- Images that can do no harm today (an image no container runs and no Dockerfile uses, and an image used only in a build stage of a Dockerfile) are never urgent **(owner: "never urgent")**: they never raise the group's urgency, never notify, and sit at the bottom as cleanup, with their command.
- An image that was built on this Mac is linked to its repo when Flare can prove which repo built it **(owner: "Link it to a repo")**: a Compose file in the chosen code folders that names the image and its build folder, or the image's own source label (`org.opencontainers.image.source` that points into a chosen folder or a known repo) **(my call: the two kinds of evidence)**. Without such evidence, the image is listed as "Built on this Mac" with `docker build --pull` and no repo.
- The MCP answers give the same group, so an agent and the app say the same thing.

Non-goals:

- No change to how image packages are matched, to their findings, keys or severity.
- No command that Flare runs. Flare shows commands; the person or an agent runs them.

Anti-goals:

- A command for the wrong place: a `docker build` in a folder that did not build the image, or a `docker compose up -d` in a folder that does not hold the container's Compose project.
- "Used in real attacks" on an image that nothing runs and nothing ships.

## 3. The group

### 3.1 Dockerfiles (by repo)

For each repo with Dockerfiles in the chosen code folders (the engine already reads them for base images, `inventory.BaseImageInfo`), and each `FROM` line:

- **Build stage or shipped.** A `FROM` line is a build stage when a later stage of the same Dockerfile copies from it and it is not the last stage; the last stage is shipped **(my call: the rule; builder: the parser)**. A build stage is never urgent.
- **What to do**, one of:
  - **Pull again:** the image on this Mac with the same reference has findings whose fix is in a newer build of the same tag (a fixed version exists in the feed for its release). Command: `docker build --pull -t <image> <context>` in the Dockerfile's folder, when the build command is known (from a Compose file); else `docker build --pull` with the folder named.
  - **Change the tag:** the base image's release is at its end of life (today's rebuild action, R457). The entry names the new tag to write on that line.
  - **No fix yet:** the image's findings have no fix; the entry says so and names what the person can do (wait, or change the base image), never urgent unless the image ships and is reachable **(my call, per `hide-only-on-evidence.md`: a real flaw with no fix stays, but does not interrupt)**.
  - **Flare cannot check it:** the image is not pulled on this Mac, so Flare has no package data; the entry says so and gives `docker pull <image>` so the next scan can check it.
- The urgency of a Dockerfile entry comes from the image's findings, as today, but only for a shipped stage.

### 3.2 Running containers

For each running container whose image has findings:

- The entry names the container and its image, and the command `docker pull <image>`.
- When Docker records a Compose project for the container (the labels `com.docker.compose.project` and `com.docker.compose.project.working_dir`), the next step is `docker compose up -d` in that folder; else the step is "Stop the container and start it again from the new image" **(my call)**.
- Urgency as today (a running container with an exposed port counts as reachable).

### 3.3 Unused images

An image that no running container uses and no Dockerfile in the chosen folders names (by reference or digest) is unused. One entry lists them all, never urgent, with `docker rmi <refs>` and the note "If you still need one, pull a new copy: `docker pull <ref>`".

### 3.4 Built on this Mac

An image that Docker says was built locally (no registry digest) is linked to a repo as in section 2 and listed there with its rebuild command; without evidence it is listed under "Built on this Mac" with `docker build --pull` and no folder.

## 4. Where it shows

- **App:** one row "Docker images" in the main list with a short count ("3 Dockerfiles in 2 repos · 1 running container · 2 unused images") and its urgency; clicking it opens the group (mockup A, `scratchpad/mockups/docker-group-v1.html` of the session; the builder redraws it in the app's style). Each entry has its command with a Copy button.
- **MCP:** `flare_updates` gives one update for the Docker group, and `flare_update` with its ID gives the group: sections, entries, commands and the findings of each entry (paged like a repo plan). `flare_actions` keeps one action per entry.
- **Notifications:** only an urgent entry of a shipped stage or a running container can notify.

## 6. Points settled after the builder check (my calls unless marked)

1. **Dockerfile findings move.** The base-image findings of Dockerfiles (today in the repo thing, `repo|<group>`) move to the Docker group, listed there by repo; the repo thing and its plan keep only the code dependencies. A repo with only Dockerfiles leaves the main list. Old repo things leave by the rules of R471 and R474 (no false done rows; marks follow when they can). This follows the owner's choice of a group of its own over a step of the repo plan.
2. **Docker not running, or a partial read.** The engine stores the use of each image (containers, Compose lines) from the last scan where Docker answered, and uses it while Docker is off. An image whose use was never seen counts as used, so no urgency is lost on a guess (`hide-only-on-evidence.md`). A `FROM` line whose image is not on the Mac says "Flare cannot check it" only when Docker answered; with Docker off it says "Docker is not running".
3. **Only what Flare found.** The group lists entries with findings, plus the `FROM` lines that Flare cannot check (as their own short list, like "not checked"). Unused images without findings are not listed: cleanup of clean images is not a security step.
4. **Each finding counts once.** One entry owns each finding, in this order: a shipped `FROM` line, a running or stopped container, an image built on this Mac with its repo, a build-stage `FROM` line, an unused image. Other entries that use the same image name it ("also used by ...") without counting its findings again.
5. **"Never urgent" is the `list` tier at most** **(owner: "never urgent")**: no notification, no daily summary. This changes a rule that the owner approved: the tier table of the engine design (a KEV finding notifies at any severity) no longer applies to an unused image or a build-stage-only image. The engine gets a new fact for the use of a finding's image.
6. **Stopped containers and Compose lines count as use.** A container that exists but is stopped uses its image (and `docker rmi` would fail), listed under containers as "stopped", with urgency as for a running one minus exposure. A Compose `image:` line in a chosen folder also counts as use.
7. **Shipped stages.** A stage is shipped unless Flare proves it is only a build stage: a later stage copies from it, it is not the last stage, and no Compose `build.target` and no other evidence names it as the target. A stage whose role is not proven counts as shipped.
8. **Commands for built images.** For a running container of an image built on this Mac, the command is the rebuild in its repo (or `docker build --pull` with no folder), never `docker pull`, which could fetch an unrelated image of the same name.

9. **No fix yet, once per package** **(owner, 2026-11-10, "yes")**. Findings with no fix are not listed per image. The group has one entry per package (for example "glibc: no fix yet, in node:22-bookworm-slim, postgres:15, redis:7 and seedling-kb-sync:dev") with what the person can do (wait, or change the base image), never urgent (`list` tier at most). It owns those findings for the count rule of point 4. Findings with a fix stay with their Dockerfile line or container.

## 5. Left to the builder

- How the engine models the group (a new thing kind, or the image things re-grouped under one thing with a plan like a repo's), and the IDs, so that "Tomorrow" marks and done things keep working.
- The Dockerfile stage parser and how a `FROM` image is matched to a local image (reference, then digest).
- The app view, in the style of the repo plan view.
