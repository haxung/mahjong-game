.DEFAULT_GOAL := help

GO ?= go
PACKAGES ?= ./...
RACE_TIMEOUT ?= 20m
CONFIG ?= config.example.toml
export GOWORK := off

LINT_TOOL = $(GO) tool -modfile=tools/golangci-lint/go.mod golangci-lint

.PHONY: help tools fmt fmt-check lint vet test test-race check manifest manifest-check pprof

help:
	@printf '%s\n' \
	  'build/install   Build bin/mahjong-server or install under PREFIX/bin' \
	  'run             Run with config.example.toml' \
	  'docker-build    Build local container image' \
	  'deploy-check    Check startup scripts and Compose configuration' \
	  'compose-up/down Start or stop the local Docker Compose stack' \
	  'deps            Tidy business module dependencies' \
	  'web-deps/dev    Install locked web dependencies / start Vite' \
	  'web-build/check Build web client / check types and unit tests' \
	  'web-audio-calls Generate original chi/pon/kan cue MP3s and manifest' \
	  'web-fmt/check   Format web sources / check their formatting' \
	  'web-browser/e2e Install Chromium / run browser integration tests' \
	  'tools           Prepare isolated tool dependencies' \
	  'fmt             Format Go source and imports (modifies files)' \
	  'fmt-check       Check formatting without modifying files' \
	  'manifest        Update the rule implementation manifest intentionally' \
	  'manifest-check  Verify the rule implementation manifest' \
	  'lint            Run static analysis and architecture constraints' \
	  'vet             Run standalone go vet' \
	  'test            Run Go tests' \
	  'test-race       Run Go tests with the race detector' \
	  'pprof           Inspect PROFILE with PPROF_ARGS (default -top)' \
	  'check           Verify manifest, formatting, lint, then tests' \
	  'Use PACKAGES=./rules/riichi to narrow lint, vet and test targets.'

tools:
	$(GO) -C tools/golangci-lint mod tidy

fmt:
	$(LINT_TOOL) fmt --config .golangci.yml

fmt-check:
	@diff_output="$$($(LINT_TOOL) fmt --diff --config .golangci.yml)" || exit $$?; \
	if [ -n "$$diff_output" ]; then printf '%s\n' "$$diff_output"; exit 1; fi

manifest:
	$(GO) run ./cmd/rulemanifest

manifest-check:
	$(GO) run ./cmd/rulemanifest -check

lint:
	$(LINT_TOOL) run --config .golangci.yml $(PACKAGES)

vet:
	$(GO) vet $(PACKAGES)

test:
	$(GO) test $(PACKAGES)

test-race:
	$(GO) test -race -timeout=$(RACE_TIMEOUT) $(PACKAGES)

PROFILE ?=
PPROF_ARGS ?= -top
pprof:
	$(GO) tool pprof $(PPROF_ARGS) "$(PROFILE)"

check:
	$(MAKE) manifest-check
	$(MAKE) fmt-check
	$(MAKE) lint
	$(MAKE) test

PREFIX ?= $(HOME)/.local
DOCKER_BUILD_FLAGS ?=
.PHONY: build install run docker-build deploy-check compose-up compose-down deps
build:
	$(GO) build -trimpath -o bin/mahjong-server ./cmd/server
	install -d bin/licenses
	install -m 644 LICENSE bin/licenses/AGPL-3.0.txt
	install -m 644 licenses/PROJECT-NOTICE.txt licenses/GO-DEPENDENCIES.txt licenses/GO-STDLIB.txt bin/licenses/
install: build
	install -d "$(DESTDIR)$(PREFIX)/bin"
	install -m 755 bin/mahjong-server "$(DESTDIR)$(PREFIX)/bin/mahjong-server"
	install -d "$(DESTDIR)$(PREFIX)/share/mahjong-server/licenses"
	install -m 644 bin/licenses/AGPL-3.0.txt bin/licenses/PROJECT-NOTICE.txt bin/licenses/GO-DEPENDENCIES.txt bin/licenses/GO-STDLIB.txt "$(DESTDIR)$(PREFIX)/share/mahjong-server/licenses/"
run:
	$(GO) run ./cmd/server -config "$(CONFIG)"
docker-build:
	docker build $(DOCKER_BUILD_FLAGS) -t mahjong-server:v1.0.0 .
deploy-check:
	bash -n build.sh deploy/entrypoint.sh
	sh -n test.sh
	docker compose config --quiet
compose-up:
	docker compose up -d --build
compose-down:
	docker compose down
deps:
	$(GO) mod tidy

NPM ?= npm
WEB_HOST ?= 127.0.0.1
WEB_TEST_ARGS ?=
.PHONY: web-deps web-dev web-build web-check web-e2e
web-deps:
	$(NPM) --prefix web ci
web-dev:
	$(NPM) --prefix web run dev -- --host $(WEB_HOST)
web-build:
	$(NPM) --prefix web run build
web-check:
	$(NPM) --prefix web run check
web-e2e:
	$(NPM) --prefix web run test:e2e -- $(WEB_TEST_ARGS)

.PHONY: web-browser
web-browser:
	cd web && $(NPM) exec playwright install chromium

.PHONY: web-fmt web-fmt-check
web-fmt:
	$(NPM) --prefix web run format
web-fmt-check:
	$(NPM) --prefix web run format:check

.PHONY: web-audio-calls
web-audio-calls:
	python3 tools/audio/calls.py
