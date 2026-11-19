# The feed service (flare-pipeline) in a container. The engine and the app
# run on the Mac and are not in this image. deploy/docker/README.md says how
# to run it with docker compose.

# The 1.26 tag follows the Go patch releases, so a rebuild picks up security
# fixes of net/http and crypto/tls; go.mod asks for 1.26.3 or later.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
# The module download is its own layer, so a code change does not download
# the modules again.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY mapping ./mapping
# The SQLite driver is pure Go (modernc), so the binary needs no C library
# and runs on any Linux base.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath -ldflags='-s -w' -o /out/flare-pipeline ./cmd/flare-pipeline

FROM alpine:3.23
# git: the homebrew and nodejs sources keep Git clones (internal/source/gitsync).
# ca-certificates: every source is an https download.
# tzdata: log times can follow TZ when it is set.
# apk upgrade: the alpine:3.23 tag can keep an old package (such as zlib) for
# some time after the 3.23 repository has the fix; apk add does not upgrade the
# packages that are already in the image.
RUN apk upgrade --no-cache \
	&& apk add --no-cache git ca-certificates tzdata \
	&& addgroup -S -g 10001 flare \
	&& adduser -S -D -u 10001 -G flare -h /home/flare flare \
	&& mkdir -p /data /etc/flare-pipeline \
	&& chown flare:flare /data
COPY --from=build /out/flare-pipeline /usr/local/bin/flare-pipeline
COPY deploy/docker/hourly.sh /usr/local/bin/flare-hourly
COPY deploy/docker/import.sh /usr/local/bin/flare-import
COPY deploy/docker/export.sh /usr/local/bin/flare-export
# Compose mounts a config folder over /etc/flare-pipeline in the pipeline
# service, so nothing else that a run needs may go into this folder. The
# copy here is for the feed service, which has no mount and reads only
# out_dir (R421), and for any other container with no mount.
COPY deploy/docker/pipeline.yaml /etc/flare-pipeline/pipeline.yaml
# config.Load needs a home folder even when every path is absolute.
ENV HOME=/home/flare
USER flare
# A new named volume mounted at /data takes the owner of this folder, so the
# non-root user can write the database, the feed and the cache in it. There is
# no VOLUME line, so a one-off container without the named volume leaves no
# anonymous volume behind.
#
# The default --config is pipeline.yaml in the working folder, so commands in
# the container read the container config without --config.
WORKDIR /etc/flare-pipeline
ENTRYPOINT ["flare-pipeline"]
