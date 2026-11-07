# Build and test targets. Run `make` for the list.
# Only `feed` runs the pipeline (it publishes the owner's real feed). No target
# runs `serve`, the launchd job, the Docker services, the app or the engine
# against real data, and no target installs anything.

.DEFAULT_GOAL := help

.PHONY: help engine pipeline feed docker-build harness app notarize test-go test-swift \
	docs test check fixture live clean

help:
	@echo "make engine        build bin/flare-engine"
	@echo "make pipeline      build bin/flare-pipeline"
	@echo "make feed          run the pipeline once and publish the real feed (FULL=1 adds --full)"
	@echo "make docker-build  build the feed service image (docker compose build; starts nothing)"
	@echo "make harness       build bin/flare-harness"
	@echo "make app           build build/Flare.app (Apple Development identity, else ad hoc)"
	@echo "make notarize      build, notarize and staple build/Flare.app (uploads it to Apple)"
	@echo "make test-go       go vet and go test -race"
	@echo "make test-swift    swift test in app/"
	@echo "make docs          the docs gate"
	@echo "make test          test-go and test-swift"
	@echo "make check         test-go, test-swift and docs (the full gate)"
	@echo "make fixture       write the app fixture from a scan of golden inputs"
	@echo "make live PKG=x    live test of one source package (downloads a lot)"
	@echo "make clean         remove build/ and app/.build/"

engine:
	go build -o bin/flare-engine ./cmd/flare-engine

pipeline:
	go build -o bin/flare-pipeline ./cmd/flare-pipeline

# One pipeline run with the owner's config, the same data and feed folder as the
# launchd job: it publishes the real feed. FULL=1 downloads every source again
# (about 25 minutes and 340 MB of memory); use it only when deploy/README.md says to run
# --full. Only FULL=1 adds it, so FULL=0 cannot start the long run by mistake.
# The run lock stops it when the launchd job runs.
feed: pipeline
	@if [ ! -f pipeline.local.yaml ]; then \
		echo "error: pipeline.local.yaml is missing (see deploy/README.md)" >&2; \
		exit 1; \
	fi
	bin/flare-pipeline run --config pipeline.local.yaml $(if $(filter 1,$(FULL)),--full)

# Builds the image of the docker-compose.yml services. It starts no container:
# `docker compose up` with the owner's key publishes the real feed, so only the
# owner starts it (deploy/docker/README.md).
docker-build:
	docker compose build

harness:
	go build -o bin/flare-harness ./cmd/flare-harness

app:
	scripts/build-app.sh

notarize:
	scripts/build-app.sh --notarize

test-go:
	go vet ./... && go test -race ./...

test-swift:
	cd app && swift test

# The empty NODE_OPTIONS is on purpose: a stale value exported by the harness
# breaks node (see .claude/CLAUDE.md).
docs:
	NODE_OPTIONS= node scripts/check-agent-docs.mjs

test: test-go test-swift

check: test-go test-swift docs

fixture:
	scripts/app-fixture.sh

# A live test downloads a lot (the cvelist one about 650 MB), so it runs for
# one package only.
live:
	@case "$(PKG)" in \
	"" | */* | *..*) \
		echo "error: PKG must be one package name, for example: make live PKG=kev" >&2; \
		exit 1;; \
	esac; \
	if [ ! -d "internal/source/$(PKG)" ]; then \
		echo "error: internal/source/$(PKG) is not a folder" >&2; \
		exit 1; \
	fi
	FLARE_LIVE=1 go test ./internal/source/$(PKG)/

# bin/ stays: the agent MCP config and the command line use bin/flare-engine,
# so a clean must not break them.
clean:
	rm -rf build app/.build
