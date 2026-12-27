BINARY   := lab
GO       ?= go
LDFLAGS  := -s -w
ARCHS    := amd64 arm64 riscv64 loong64
BINS     := $(addprefix $(BINARY)-,$(ARCHS))

DESTDIR  ?=
PREFIX   ?= /usr/local
BINDIR   ?= $(PREFIX)/bin
LIBDIR   ?= /usr/lib/penguins-lab
STATEDIR ?= /var/lib/penguins-lab

.PHONY: all build build-all test vet clean install uninstall $(BINS)

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/lab

build-all: $(BINS)

$(BINS): $(BINARY)-%:
	CGO_ENABLED=0 GOOS=linux GOARCH=$* $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $@ ./cmd/lab

test:
	$(GO) test -count=1 ./...

vet:
	$(GO) vet ./...

clean:
	rm -f $(BINARY) $(BINS)

install:
	@if [ ! -x "$(BINARY)" ]; then $(MAKE) build; fi
	install -d -m 0755 "$(DESTDIR)$(BINDIR)"
	install -m 0755 "$(BINARY)" "$(DESTDIR)$(BINDIR)/$(BINARY)"
	install -d -m 0755 "$(DESTDIR)$(LIBDIR)/archs"
	for arch_dir in archs/*/; do \
		[ -d "$$arch_dir" ] || continue; \
		arch=$$(basename "$$arch_dir"); \
		install -d -m 0755 "$(DESTDIR)$(LIBDIR)/archs/$$arch"; \
		for f in "$$arch_dir"*; do \
			[ -f "$$f" ] || continue; \
			install -m 0644 "$$f" "$(DESTDIR)$(LIBDIR)/archs/$$arch/$$(basename "$$f")"; \
		done; \
	done
	install -d -m 0755 "$(DESTDIR)$(STATEDIR)"
	install -d -m 0755 "$(DESTDIR)$(STATEDIR)/vms"
	install -d -m 0755 "$(DESTDIR)$(STATEDIR)/run"

uninstall:
	rm -f "$(DESTDIR)$(BINDIR)/$(BINARY)"
	rm -rf "$(DESTDIR)$(LIBDIR)"
	@if [ "$(PURGE)" = "1" ]; then \
		rm -rf "$(DESTDIR)$(STATEDIR)"; \
	else \
		rmdir "$(DESTDIR)$(STATEDIR)/vms" "$(DESTDIR)$(STATEDIR)/run" "$(DESTDIR)$(STATEDIR)" 2>/dev/null || true; \
	fi
