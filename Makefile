BINARY_NAME := kind-fragments
BUILD_DIR := build
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
# Where `make install` puts the binary. Set explicitly: under asdf, `go` runs with GOBIN pointing at
# the Go version's own folder, which is not on PATH and disappears on the next Go upgrade.
INSTALL_DIR ?= $(shell go env GOPATH)/bin
LDFLAGS := -ldflags "-X github.com/blairham/kind-fragments/command.Version=$(VERSION)"

.PHONY: all build install test fmt vet tidy docs clean check

all: build

build:
	@mkdir -p $(BUILD_DIR)
	go build $(LDFLAGS) -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/kind-fragments

# For `check` and `pack`. kind-compose runs the plugin from its own plugin
# directory, fetched through its registry; `kind-compose dev link` runs a
# local build in its place.
install:
	GOBIN=$(INSTALL_DIR) go install $(LDFLAGS) ./cmd/kind-fragments
	@echo "installed $(INSTALL_DIR)/$(BINARY_NAME)"

test:
	go test -race ./...

fmt:
	go tool gofumpt -w . 2>/dev/null || gofmt -w .

vet:
	go vet ./...

tidy:
	go mod tidy

docs:
	UPDATE_CLI_REFERENCE=1 go test ./command/ -run TestCLIReferenceIsCurrent -count=1

clean:
	rm -rf $(BUILD_DIR)

check: vet test
