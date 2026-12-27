BINARY      := lab
SETUP_BIN   := lab-setup
GO          ?= go
GOFLAGS     := -trimpath

BUILD_TIME  := $(shell date +%y.%m.%d-%H%M)
VERSION     ?= $(BUILD_TIME)
PKG_VERSION := $(patsubst v%,%,$(patsubst setup-%,%,$(VERSION)))
APP_VERSION := $(if $(filter devel,$(PKG_VERSION)),devel,v$(PKG_VERSION))

LDFLAGS     := -s -w \
	-X main.AppVersion=$(APP_VERSION) \
	-X github.com/pieroproietti/penguins-lab/internal/cli.AppVersion=$(APP_VERSION)

ARCHS       := amd64 arm64 riscv64 loong64
HOST_ARCH   := $(shell $(GO) env GOARCH)
TARGET_ARCH ?= $(HOST_ARCH)
BINS        := $(addprefix $(BINARY)-,$(ARCHS))
SETUP_BINS  := $(addprefix $(SETUP_BIN)-,$(ARCHS))
PAYLOAD_DIR := cmd/lab-setup/payload
DIST_DIR    ?= dist

DESTDIR     ?=
PREFIX      ?= /usr/local
BINDIR      ?= $(PREFIX)/bin

.NOTPARALLEL:

.PHONY: all build build-all setup setup-all release test vet check clean install uninstall \
	$(BINS) $(SETUP_BINS)

all: build

build:
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/lab

build-all: $(BINS)

$(BINS): $(BINARY)-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $@ ./cmd/lab

setup: $(SETUP_BIN)-$(TARGET_ARCH)

setup-all: $(SETUP_BINS)

$(SETUP_BINS): $(SETUP_BIN)-%:
	@set -e; \
	trap 'rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime' EXIT; \
	rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime; \
	echo "==> Building payload binary lab for linux/$* ($(APP_VERSION))..."; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(PAYLOAD_DIR)/lab ./cmd/lab; \
	mkdir -p $(PAYLOAD_DIR)/archs; \
	cp -R archs/. $(PAYLOAD_DIR)/archs/; \
	if [ -d runtime ] && [ "$*" = "$(HOST_ARCH)" ] && [ -n "$$(ls -A runtime 2>/dev/null)" ]; then \
		echo "==> Embedding local runtime/ into $@..."; \
		mkdir -p $(PAYLOAD_DIR)/runtime; \
		cp -RP runtime/. $(PAYLOAD_DIR)/runtime/; \
	fi; \
	echo "==> Packaging self-contained installer $@ ($(APP_VERSION), linux/$*)..."; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $@ ./cmd/lab-setup; \
	echo "==> Built static installer: ./$@"

release: build-all setup-all
	@set -e; \
	rm -rf $(DIST_DIR); \
	for arch in $(ARCHS); do \
		mkdir -p $(DIST_DIR)/linux-$$arch; \
		cp -f $(BINARY)-$$arch $(DIST_DIR)/linux-$$arch/$(BINARY); \
		cp -f $(SETUP_BIN)-$$arch $(DIST_DIR)/$(SETUP_BIN)-$$arch; \
	done; \
	echo "==> Release assets ready in $(DIST_DIR)/$(SETUP_BIN)-{amd64,arm64,riscv64,loong64} ($(APP_VERSION))"

test:
	CGO_ENABLED=0 $(GO) test -count=1 ./...

vet:
	CGO_ENABLED=0 $(GO) vet ./...

check: vet test

install: $(SETUP_BIN)-$(HOST_ARCH)
	@root_arg=""; \
	if [ -n "$(DESTDIR)" ]; then root_arg="--root $(DESTDIR)"; fi; \
	./$(SETUP_BIN)-$(HOST_ARCH) --prefix "$(DESTDIR)$(BINDIR)" $$root_arg --no-prerequisites

uninstall: $(SETUP_BIN)-$(HOST_ARCH)
	@root_arg=""; \
	if [ -n "$(DESTDIR)" ]; then root_arg="--root $(DESTDIR)"; fi; \
	if [ "$(PURGE)" = "1" ]; then \
		./$(SETUP_BIN)-$(HOST_ARCH) uninstall --purge --yes --prefix "$(DESTDIR)$(BINDIR)" $$root_arg; \
	else \
		./$(SETUP_BIN)-$(HOST_ARCH) uninstall --prefix "$(DESTDIR)$(BINDIR)" $$root_arg; \
	fi

clean:
	rm -f $(BINARY) $(BINS) $(SETUP_BIN) $(SETUP_BINS)
	rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime
	rm -rf $(DIST_DIR)
