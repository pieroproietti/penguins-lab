BINARY := lab
GO     ?= go

.PHONY: all build test clean

all: build

build:
	$(GO) build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/lab

test:
	$(GO) test ./...

clean:
	rm -f $(BINARY)
