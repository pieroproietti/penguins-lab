BINARY  := lab
GO      ?= go
LDFLAGS := -s -w
ARCHS   := amd64 arm64 riscv64 loong64
BINS    := $(addprefix $(BINARY)-,$(ARCHS))

.PHONY: all build build-all test vet clean $(BINS)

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
