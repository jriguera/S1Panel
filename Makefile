# s1panel build and test helpers. `make help` lists the targets.
#
# The daemon only builds for Linux (termios ioctls), so `build` cross-compiles and
# `test` runs the full suite in a golang container. `test-local` runs the packages that
# also build on macOS.

VERSION      ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BIN          ?= $(CURDIR)/bin/s1panel
DOCKER       ?= docker
GO_VERSION   ?= 1.27
DOCKER_IMAGE ?= golang:$(GO_VERSION)-bookworm
MODCACHE     ?= s1panel-modcache
LDFLAGS      := -s -w -X main.version=$(VERSION)

# Packages that compile on any OS (everything but cmd, daemon and led).
LOCAL_PKGS = $(shell go -C src list ./... | grep -v -e /cmd/ -e /internal/daemon -e /internal/led)

DOCKER_RUN = $(DOCKER) run --rm -v "$(CURDIR)":/src -v $(MODCACHE):/go/pkg/mod -w /src $(DOCKER_IMAGE)

SYSTEM_SCREENS = 1 2 3 4 5 6 9 10 11 12
DEMO_SCREENS   = 1 2 3 4

.PHONY: help build install test test-local vet fmt fmt-check check render clean tidy

help: ## show this help
	@grep -E '^[a-zA-Z0-9_-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

build: ## static linux/amd64 binary in $(BIN)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C src build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/s1panel

install: build ## install binary to $(DESTDIR)/usr/local/bin
	install -D -m 0755 $(BIN) $(DESTDIR)/usr/local/bin/s1panel

test: ## full vet + race tests + linux build in Docker
	$(DOCKER_RUN) sh -c 'cd src && go vet ./... && go test -race ./... && CGO_ENABLED=0 go build -o /dev/null ./cmd/s1panel && echo BUILD_OK'

test-local: ## tests for the OS-independent packages on this machine
	go -C src test -race $(LOCAL_PKGS)

vet: ## go vet for linux
	GOOS=linux go -C src vet ./...

fmt: ## gofmt -w
	gofmt -w src

fmt-check: ## fail if anything is not gofmt'ed
	@out=$$(gofmt -l src); if [ -n "$$out" ]; then echo "not gofmt'ed:"; echo "$$out"; exit 1; fi

check: fmt-check vet test ## everything CI should run

render: ## regenerate renders/ (system and simple_demo themes) in Docker
	$(DOCKER_RUN) sh -c 'set -e; go -C src build -o /tmp/s1panel ./cmd/s1panel; \
	  for s in $(SYSTEM_SCREENS); do /tmp/s1panel render --config examples/system.yaml --screen $$s --out renders/system/s$$s.png; done; \
	  for s in $(DEMO_SCREENS); do /tmp/s1panel render --config examples/simple_demo.yaml --screen $$s --out renders/simple_demo/screen$$s.png; done'

tidy: ## go mod tidy
	go -C src mod tidy

clean: ## remove build output
	rm -rf bin
