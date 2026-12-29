PREFIX  ?= $(HOME)/.local
VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X github.com/orchard-suite/caliper/internal/cli.Version=$(VERSION)

.PHONY: install build test check land

# The default: build caliper and install it, for work on Caliper itself.
install: build
	mkdir -p "$(PREFIX)/bin"
	install -m 0755 dist/caliper "$(PREFIX)/bin/caliper"

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/caliper ./cmd/caliper

test:
	go test ./...

# The whole check has one minute and calls no model. The code is vetted for
# every system a release builds for.
check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "run gofmt -w ." >&2; exit 1; }
	GOOS=darwin go vet ./...
	GOOS=linux go vet ./...
	GOOS=windows go vet ./...
	go test ./...

# release-damnit runs the config's check on the tree that lands and signs
# its proof. From a worktree: make land BRANCH=<branch>.
land:
	release-damnit land $(BRANCH)
