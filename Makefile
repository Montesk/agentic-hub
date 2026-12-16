# agentic-hub — make targets (README.md has them with a line each; `make help` lists them).
# Recipes run in bash: /bin/sh on Linux, and on Windows the sh of Git (below), so they work the same from
# PowerShell, cmd, the IDE terminal and Git Bash (make: winget install ezwinports.make; Git for Windows).
# (Do not run a bare `bash` from PowerShell: that is the bash of WSL. `make` picks the one of Git.)
ifeq ($(OS),Windows_NT)
GIT_HOME := $(patsubst %/bin/sh.exe,%,$(firstword $(wildcard C:/PROGRA~1/Git/bin/sh.exe C:/PROGRA~2/Git/bin/sh.exe)))
ifeq ($(GIT_HOME),)
$(error Git for Windows not found: make runs its recipes in the bash of Git. winget install Git.Git)
endif
SHELL := $(GIT_HOME)/bin/sh.exe
export PATH := $(GIT_HOME)/usr/bin;$(PATH)
EXE := .exe
endif

PKG := github.com/Montesk/agentic-hub
HUB := build/go/hub$(EXE)
# Explicit ARGS replaces the whole argument list, including unpark's default --all.
# Ignore unrelated ARGS inherited from the parent shell.
hub_args = $(if $(filter command,$(origin ARGS)),$(value ARGS),$(1))
# Set GO to select a toolchain. On Windows, also check the versioned SDKs in the user profile.
GO  ?= $(or $(lastword $(sort $(wildcard $(subst \,/,$(USERPROFILE))/go/go*/bin/go.exe))),go)
# The pinned linter image contains Go and the C compiler used by the race detector.
GOLINT_IMG := golangci/golangci-lint:v2.15.0
GO_DOCKER  := docker run --rm -v "$(CURDIR):/src" -v agentic-hub-gomod:/go/pkg/mod -v agentic-hub-golangci:/root/.cache $(GOLINT_IMG) sh -c
VERSION := $(shell git describe --tags --always --dirty)
COMMIT  := $(shell git rev-parse HEAD)
LDFLAGS := -s -w -X $(PKG)/internal/version.Version=$(VERSION) -X $(PKG)/internal/version.Commit=$(COMMIT)
BUILD := "$(GO)" build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: help check tidy gen lint lint-fix test test-host build dist test-dist doctor projects chats parking unpark secrets skill skill-install

help:
	$(info --- the iteration: between two features, and before every commit and push)
	$(info make check                       - tidy + gen + lint + test, in this order)
	$(info make tidy                        - go mod tidy, go mod vendor (vendor/ is local, not committed))
	$(info make gen                         - go generate ./...)
	$(info make lint                        - golangci-lint, in its pinned Docker image)
	$(info make lint-fix                    - the same, and it repairs what it can: empty lines, formatting)
	$(info make test                        - go test -race ./..., in the same image)
	$(info make test-host                   - go test ./... locally without Docker or -race)
	$(info --- the tool)
	$(info For CLI targets below, ARGS='...' replaces all shortcut arguments, e.g. make unpark ARGS=--all)
	$(info make build                       - $(HUB), with the version and the commit in it)
	$(info make dist                        - macOS, Linux and Windows archives and SHA-256 checksums in build/dist)
	$(info make test-dist                   - build the archives and test a standalone Linux install in Docker)
	$(info make doctor                      - hub check: the configuration, and the folder of each project)
	$(info make projects                    - the projects the hub knows)
	$(info make chats [FOR=project]         - the chats, the newest message first)
	$(info make parking [ALL=1]             - the sessions that wait at the hub; ALL=1 also the ones that left)
	$(info make unpark [WHO=name]           - every session stops waiting; WHO is one session or one project)
	$(info make secrets                     - the secrets that wait to be taken: names only)
	$(info make skill                       - print the skill that teaches an agent to use the hub)
	$(info make skill-install [AGENT=name] [PROJECT=id] - codex, claude (default) or all, for this user or one project)
	@exit 0

# --- the iteration

check: tidy gen lint test

tidy:
	"$(GO)" mod tidy
	"$(GO)" mod vendor

gen:
	"$(GO)" generate ./...

# Git Bash would rewrite /src into a Windows path on its way to docker.exe.
lint lint-fix test test-dist: export MSYS_NO_PATHCONV := 1

lint:
	$(GO_DOCKER) "cd /src && golangci-lint run ./..."

lint-fix:
	$(GO_DOCKER) "cd /src && golangci-lint run --fix ./..."

test:
	$(GO_DOCKER) "cd /src && go test -race -count=1 ./..."
	$(SHELL) scripts/test-make.sh "$(MAKE)"

test-host:
	"$(GO)" test -count=1 ./...

# --- the tool

build:
	$(BUILD) -o $(HUB) ./cmd/hub
	@echo built $(HUB) $(VERSION)

# Stable asset names let the release URL select the version.
dist:
	@set -eu; \
	mkdir -p build/dist; \
	for os in darwin linux windows; do \
		bin=hub; \
		if [ "$$os" = windows ]; then bin=hub.exe; fi; \
		for arch in amd64 arm64; do \
			name="hub_$${os}_$$arch"; \
			echo "building $$name $(VERSION)"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(BUILD) -o "build/$$name/$$bin" ./cmd/hub; \
			tar -czf "build/dist/$$name.tar.gz" LICENSE -C "build/$$name" "$$bin"; \
		done; \
	done
	cd build/dist && $(if $(shell command -v sha256sum),sha256sum,shasum -a 256) hub_*.tar.gz > checksums.txt

test-dist: dist
	docker run --rm -i --network=none --user 65534:65534 -v "$(CURDIR)/build/dist:/dist:ro" \
		alpine:3.24 sh -eu -s -- "$(VERSION)" "$(COMMIT)" < scripts/test-dist.sh

doctor: build
	$(HUB) check $(call hub_args)

projects: build
	$(HUB) projects $(call hub_args)

chats: build
	$(HUB) chat list $(call hub_args,$(if $(FOR),--for $(FOR)))

parking: build
	$(HUB) parking $(call hub_args,$(if $(ALL),--all))

unpark: build
	$(HUB) unpark $(call hub_args,$(or $(WHO),--all))

secrets: build
	$(HUB) secret list $(call hub_args)

skill: build
	$(HUB) skill show $(call hub_args)

skill-install: build
	$(HUB) skill install $(call hub_args,$(if $(PROJECT),--project $(PROJECT),--user) $(if $(AGENT),--agent "$(AGENT)"))
