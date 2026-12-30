BINARY      := lab
DAEMON_BIN  := labdaemon
PROXY_BIN   := labproxy
SETUP_BIN   := lab-setup
GO          ?= go
GOFLAGS     := -trimpath

# CalVer UTC timestamp tag format: vYYYY-MM-DD-HHMM (e.g. v2026-12-28-0745)
BUILD_TIME  := $(shell date -u +v%Y-%m-%d-%H%M)
VERSION     ?= $(BUILD_TIME)
RAW_VERSION := $(patsubst setup-%,%,$(strip $(VERSION)))
PKG_VERSION := $(patsubst v%,%,$(RAW_VERSION))
APP_VERSION := $(if $(filter devel ci,$(PKG_VERSION)),$(PKG_VERSION),v$(PKG_VERSION))
# Sanitized Debian/RPM package Version field (strips leading 'v' and replaces '-' with '.')
DEB_VERSION := $(subst -,.,$(PKG_VERSION))
TAG         ?= $(APP_VERSION)

LDFLAGS     := -s -w \
	-X main.AppVersion=$(APP_VERSION) \
	-X github.com/pieroproietti/penguins-lab/internal/cli.AppVersion=$(APP_VERSION)

ARCHS       := amd64 arm64 riscv64 loong64
HOST_ARCH   := $(shell $(GO) env GOARCH)
TARGET_ARCH ?= $(HOST_ARCH)
BINS        := $(addprefix $(BINARY)-,$(ARCHS))
DAEMON_BINS := $(addprefix $(DAEMON_BIN)-,$(ARCHS))
PROXY_BINS  := $(addprefix $(PROXY_BIN)-,$(ARCHS))
SETUP_BINS  := $(addprefix $(SETUP_BIN)-,$(ARCHS))
PAYLOAD_DIR := cmd/lab-setup/payload
DIST_DIR    ?= dist

DESTDIR     ?=
PREFIX      ?= /usr/local
BINDIR      ?= $(PREFIX)/bin

.NOTPARALLEL:

.PHONY: all build build-all setup setup-all release release-dry-run tag print-version test vet check clean install uninstall \
	$(BINS) $(DAEMON_BINS) $(PROXY_BINS) $(SETUP_BINS)

all: build

build:
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/lab
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(DAEMON_BIN) ./cmd/labdaemon
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(PROXY_BIN) ./cmd/labproxy

build-all: $(BINS) $(DAEMON_BINS) $(PROXY_BINS)

$(BINS): $(BINARY)-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $@ ./cmd/lab

$(DAEMON_BINS): $(DAEMON_BIN)-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $@ ./cmd/labdaemon

$(PROXY_BINS): $(PROXY_BIN)-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $@ ./cmd/labproxy

setup: $(SETUP_BIN)-$(TARGET_ARCH)

setup-all: $(SETUP_BINS)

$(SETUP_BINS): $(SETUP_BIN)-%:
	@set -e; \
	trap 'rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/labdaemon $(PAYLOAD_DIR)/labproxy $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime' EXIT; \
	rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/labdaemon $(PAYLOAD_DIR)/labproxy $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime; \
	echo "==> Building payload binaries (lab, labdaemon, labproxy) for linux/$* ($(APP_VERSION))..."; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(PAYLOAD_DIR)/lab ./cmd/lab; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(PAYLOAD_DIR)/labdaemon ./cmd/labdaemon; \
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o $(PAYLOAD_DIR)/labproxy ./cmd/labproxy; \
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
	mkdir -p $(DIST_DIR); \
	for arch in $(ARCHS); do \
		pkg_dir="penguins-lab-$(APP_VERSION)-linux-$$arch"; \
		stage_dir="$(DIST_DIR)/_stage/$$pkg_dir"; \
		mkdir -p "$(DIST_DIR)/linux-$$arch" "$$stage_dir/archs"; \
		install -m 0755 "$(BINARY)-$$arch" "$(DIST_DIR)/linux-$$arch/$(BINARY)"; \
		install -m 0755 "$(DAEMON_BIN)-$$arch" "$(DIST_DIR)/linux-$$arch/$(DAEMON_BIN)"; \
		install -m 0755 "$(PROXY_BIN)-$$arch" "$(DIST_DIR)/linux-$$arch/$(PROXY_BIN)"; \
		install -m 0755 "$(BINARY)-$$arch" "$$stage_dir/$(BINARY)"; \
		install -m 0755 "$(DAEMON_BIN)-$$arch" "$$stage_dir/$(DAEMON_BIN)"; \
		install -m 0755 "$(PROXY_BIN)-$$arch" "$$stage_dir/$(PROXY_BIN)"; \
		cp -R archs/. "$$stage_dir/archs/"; \
		cp -f README.md "$$stage_dir/README.md"; \
		if [ -f CHANGELOG.md ]; then cp -f CHANGELOG.md "$$stage_dir/CHANGELOG.md"; fi; \
		if [ -f LICENSE ]; then cp -f LICENSE "$$stage_dir/LICENSE"; fi; \
		tar -C "$(DIST_DIR)/_stage" -czf "$(DIST_DIR)/$$pkg_dir.tar.gz" "$$pkg_dir"; \
		install -m 0755 "$(SETUP_BIN)-$$arch" "$(DIST_DIR)/$(SETUP_BIN)-$(APP_VERSION)-$$arch"; \
	done; \
	rm -rf "$(DIST_DIR)/_stage"; \
	( cd "$(DIST_DIR)" && sha256sum \
		penguins-lab-$(APP_VERSION)-linux-*.tar.gz \
		$(SETUP_BIN)-$(APP_VERSION)-* \
		> SHA256SUMS ); \
	echo "==> Release assets ready in $(DIST_DIR)/ ($(APP_VERSION), deb/rpm version: $(DEB_VERSION)):" ; \
	ls -1 "$(DIST_DIR)"/penguins-lab-$(APP_VERSION)-linux-*.tar.gz "$(DIST_DIR)"/$(SETUP_BIN)-$(APP_VERSION)-* "$(DIST_DIR)/SHA256SUMS"

release-dry-run: check
	@$(MAKE) --no-print-directory release VERSION="$(APP_VERSION)"
	@set -e; \
	ver_out="$$("./$(DIST_DIR)/linux-$(HOST_ARCH)/$(BINARY)" --version)"; \
	echo "==> Verifying injected version: $$ver_out"; \
	case "$$ver_out" in \
		*" $(APP_VERSION)") ;; \
		*) echo "ERROR: expected '$(APP_VERSION)' in '$$ver_out'" >&2; exit 1 ;; \
	esac; \
	echo "==> Verifying SHA256SUMS..."; \
	( cd "$(DIST_DIR)" && sha256sum -c SHA256SUMS ); \
	echo "==> Dry-run succeeded. To tag and publish $(APP_VERSION):"; \
	echo "    git tag -a $(APP_VERSION) -m \"Release $(APP_VERSION)\""; \
	echo "    git push origin $(APP_VERSION)"

tag:
	@set -e; \
	case "$(TAG)" in \
		v20[0-9][0-9]-[0-1][0-9]-[0-3][0-9]-[0-2][0-9][0-5][0-9]) ;; \
		*) echo "ERROR: TAG '$(TAG)' must match CalVer format vYYYY-MM-DD-HHMM (e.g. v2026-12-28-0745)" >&2; exit 1 ;; \
	esac; \
	if ! git diff --quiet || ! git diff --cached --quiet; then \
		echo "ERROR: working tree has uncommitted changes; commit or stash before tagging." >&2; \
		exit 1; \
	fi; \
	git tag -a "$(TAG)" -m "Release $(TAG)"; \
	echo "==> Created local annotated tag $(TAG). Push to trigger GitHub Release:"; \
	echo "    git push origin $(TAG)"

print-version:
	@echo "APP_VERSION=$(APP_VERSION)"
	@echo "PKG_VERSION=$(PKG_VERSION)"
	@echo "DEB_VERSION=$(DEB_VERSION)"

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
	rm -f $(BINARY) $(DAEMON_BIN) $(PROXY_BIN) $(BINS) $(DAEMON_BINS) $(PROXY_BINS) $(SETUP_BIN) $(SETUP_BINS)
	rm -rf $(PAYLOAD_DIR)/lab $(PAYLOAD_DIR)/labdaemon $(PAYLOAD_DIR)/labproxy $(PAYLOAD_DIR)/archs $(PAYLOAD_DIR)/runtime
	rm -rf $(DIST_DIR)
