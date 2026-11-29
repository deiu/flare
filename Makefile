# Build and test targets. Run `make` for the list.
# `feed`, `docker-start` and `docker-rebuild` run the pipeline and publish the
# owner's real feed; only the owner runs them. `install` replaces
# /Applications/Flare.app with build/Flare.app and opens it, so the app scans
# the owner's real data; only the owner runs it, and it never builds. No other
# target runs `serve`, the launchd job, the Docker services, the app or the
# engine against real data, and no other target installs anything.

.DEFAULT_GOAL := help

.PHONY: help engine pipeline feed docker-build docker-start docker-stop docker-rebuild \
	harness dry-run release-tool app mcpb site-images notarize install test-go test-swift docs test check fixture live clean

help:
	@echo "make engine          build bin/flare-engine"
	@echo "make pipeline        build bin/flare-pipeline"
	@echo "make feed            run the pipeline once and publish the real feed (FULL=1 adds --full)"
	@echo "make docker-build    build the feed service image (docker compose build; starts nothing)"
	@echo "make docker-start    start the Docker feed service; publishes the real feed (NEW_FEED=1: new feed)"
	@echo "make docker-stop     stop the Docker feed service (a run stops without a publish; the data stays)"
	@echo "make docker-rebuild  build again with new base images and restart; publishes the real feed"
	@echo "make harness         build bin/flare-harness"
	@echo "make dry-run         one dry run of an agent on copies, self-test first (ARGS=--no-self-test skips it); starts a real agent, only the owner"
	@echo "make release-tool   build bin/flare-release (check, prepare, upload, site, sources; upload sends to the release bucket, only the owner's release runs it)"
	@echo "make app             build build/Flare.app (Apple Development identity, else ad hoc) and build/Flare.mcpb"
	@echo "make mcpb            build only build/Flare.mcpb, the Claude Desktop Extension (installs nothing)"
	@echo "make site-images     draw the pictures of the homepage into site/images/ (test data only)"
	@echo "make notarize        build, notarize and staple build/Flare.app (uploads it to Apple)"
	@echo "make install         quit Flare, replace /Applications/Flare.app with build/Flare.app and open it (does not build)"
	@echo "make test-go         go vet and go test -race"
	@echo "make test-swift      swift test in app/"
	@echo "make docs            the docs gate"
	@echo "make test            test-go and test-swift"
	@echo "make check           test-go, test-swift and docs (the full gate)"
	@echo "make fixture         write the app fixture from a scan of golden inputs"
	@echo "make live PKG=x      live test of one source package (downloads a lot)"
	@echo "make clean           remove build/ (but not build/release/) and app/.build/"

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

# The Docker feed service (deploy/docker/README.md). FLARE_PROJECT is the
# compose project, and the volume is $(FLARE_PROJECT)_feed-data, so a test can
# use its own project name with a test FLARE_SIGNING_KEY and never touch the
# owner's volume. The name is not PROJECT, which a shell may already export
# for something else. LAUNCHD_JOB is the label that the guard looks for; a
# test can name a loaded job to see the refusal. Only NEW_FEED=1 lets the
# service start on an empty volume, so NEW_FEED=0 cannot start a new feed by
# mistake.
FLARE_PROJECT ?= flare
LAUNCHD_JOB ?= com.flare.pipeline
COMPOSE = docker compose -p $(FLARE_PROJECT)

# The two names go into shell commands, so a name with any other character
# (a space, a quote, ";") stops make before a recipe line runs. The check is
# plain make: it removes every allowed character and needs nothing to be
# left, and it needs exactly one word, since a space is not removed.
project_chars := a b c d e f g h i j k l m n o p q r s t u v w x y z 0 1 2 3 4 5 6 7 8 9 _ -
label_chars := $(project_chars) A B C D E F G H I J K L M N O P Q R S T U V W X Y Z .
strip_chars = $(if $(2),$(call strip_chars,$(subst $(firstword $(2)),,$(1)),$(wordlist 2,$(words $(2)),$(2))),$(1))
name_ok = $(and $(filter 1,$(words $(1))),$(if $(call strip_chars,$(1),$(2)),,ok))
check_project = $(if $(call name_ok,$(FLARE_PROJECT),$(project_chars)),,$(error FLARE_PROJECT must be one or more of a-z, 0-9, _ and -))
check_label = $(if $(call name_ok,$(LAUNCHD_JOB),$(label_chars)),,$(error LAUNCHD_JOB must be one or more of A-Z, a-z, 0-9, ., _ and -))
guard = scripts/docker-guard.sh "$(FLARE_PROJECT)" "$(LAUNCHD_JOB)" "$(if $(filter 1,$(NEW_FEED)),1,0)"

# Builds the image. It starts no container.
docker-build:
	$(check_project)$(COMPOSE) build

# With the owner's key, this publishes the real feed: the guard refuses while
# the launchd job is loaded, or when the volume is empty and NEW_FEED is not 1.
# `up` builds the image when it is missing.
docker-start:
	@$(check_project)$(check_label)$(guard)
	$(COMPOSE) up -d

# A run that goes stops without a publish (exit code 1); the volume stays.
docker-stop:
	$(check_project)$(COMPOSE) stop

# New base images (Go and Alpine fixes) and new code, then new containers on
# the same volume. The same guard as docker-start, since it also starts the
# service.
docker-rebuild:
	@$(check_project)$(check_label)$(guard)
	$(COMPOSE) build --pull
	$(COMPOSE) up -d --force-recreate

# One dry run of an agent on copies (scripts/dry-run.sh), with the self-test of
# the sandbox first; ARGS=--no-self-test skips it and ARGS passes other options
# on. It starts real agent sessions and reads the real engine database to make
# its copy; only the owner runs it.
dry-run:
	scripts/dry-run.sh --self-test $(ARGS)

harness:
	go build -o bin/flare-harness ./cmd/flare-harness

release-tool:
	go build -o bin/flare-release ./cmd/flare-release

app:
	scripts/build-app.sh

# The Claude Desktop Extension alone. make app builds it too and puts it in
# the app. It runs the engine of /Applications/Flare.app, so it needs no
# build of the app.
mcpb:
	scripts/build-mcpb.sh

notarize:
	scripts/build-app.sh --notarize

# A copy over the old app makes macOS stop the engine with SIGKILL "Code
# Signature Invalid" (README.md, section 2, "Install"), because macOS keeps
# the signature of each file in memory. So the old app goes first and ditto
# writes new files. The checks of build/Flare.app come before killall and
# rm, so that a missing build, or a part build that scripts/build-app.sh left
# when a step after its rm failed, never replaces a working app. The target
# does not depend on `app`: the owner picks the build (make app or make
# notarize, with or without FLARE_FEED_URL), and a build here could replace
# it with another one. The wait gives Flare about 5 seconds to exit, because
# `open` of the same app ID only brings an old Flare that still runs to the
# front, and the new build would not start; when it is still there after
# that, the target stops and changes nothing. The wait looks only at the
# processes of this user, as killall does. A scan that the old Flare started
# can still run for a while; the new Flare then meets the scan lock once and
# scans at its next time.
install:
	@if [ ! -d build/Flare.app ]; then \
		echo "error: build/Flare.app is missing; run make app first" >&2; \
		exit 1; \
	fi
	@if ! codesign --verify --deep --strict build/Flare.app 2>/dev/null; then \
		echo "error: build/Flare.app is not a valid signed build; run make app again" >&2; \
		exit 1; \
	fi
	killall Flare 2>/dev/null || true
	@i=0; while pgrep -x -U "$$(id -u)" Flare >/dev/null; do \
		if [ $$i -ge 50 ]; then \
			echo "error: Flare did not quit within about 5 seconds; quit it and run make install again" >&2; \
			exit 1; \
		fi; \
		sleep 0.1; i=$$((i + 1)); \
	done
	rm -rf /Applications/Flare.app
	ditto build/Flare.app /Applications/Flare.app
	open /Applications/Flare.app

test-go:
	go vet ./... && go test -race ./...

test-swift:
	cd app && swift test

# The pictures of the homepage, drawn by the render tests with test data into
# site/images/ (only agent.png until stage 4 of the plan of the two-part
# panel, B17). It writes files in the repo and nothing else.
site-images:
	cd app && FLARE_WRITE_SITE_IMAGES=1 swift test --filter writeTheSiteImages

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
# so a clean must not break them. build/release/ stays too: between the
# upload and step 10 of /release it holds the only record of a release that
# is live (final review M6).
clean:
	find build -mindepth 1 -maxdepth 1 ! -name release -exec rm -rf {} + 2>/dev/null || true
	rm -rf app/.build
