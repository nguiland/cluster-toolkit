
GO ?= go
BINARY := nguiland
CMD := ./cmd/nguiland
BIN_DIR := bin
DIST_DIR := dist

# Platforms supported by the prebuilt-binary launcher.
PLATFORMS ?= darwin/arm64 darwin/amd64 linux/arm64 linux/amd64

.PHONY: all build build-all dist run test vet fmt fmt-check check clean

all: check build

build:
	mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -o $(BIN_DIR)/$(BINARY) $(CMD)

build-all:
	@set -eu; \
	for platform in $(PLATFORMS); do \
		os=$${platform%/*}; \
		arch=$${platform#*/}; \
		output="$(BIN_DIR)/$$os-$$arch/$(BINARY)"; \
		echo "Building $$os/$$arch..."; \
		mkdir -p "$$(dirname "$$output")"; \
		GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -o "$$output" $(CMD); \
	done

dist: build-all
	mkdir -p $(DIST_DIR)
	tar -czf $(DIST_DIR)/cluster-toolkit.tar.gz README.md run.sh on-premises pipelineruns $(foreach platform,$(PLATFORMS),$(BIN_DIR)/$(subst /,-,$(platform))/$(BINARY))

run:
	$(GO) run $(CMD) $(ARGS)

test:
	$(GO) test ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

fmt-check:
	@test -z "$$(gofmt -l $$(find . -name '*.go' -not -path './vendor/*'))" || \
		(echo "Go files need formatting. Run 'make fmt'." >&2; exit 1)

check: fmt-check vet test

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
