PREFIX  ?= $(HOME)/.local
VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X github.com/orchard-suite/caliper/internal/cli.Version=$(VERSION)

.PHONY: install build plugin test check land

# The systems a release builds for, read from the workflow that builds them.
TARGETS = $(shell sed -n 's/^ *targets: //p' .github/workflows/build.yml)

# The default: build caliper and install it, for work on Caliper itself.
install: build
	mkdir -p "$(PREFIX)/bin"
	install -m 0755 dist/caliper "$(PREFIX)/bin/caliper"

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o dist/caliper ./cmd/caliper

# The plugin as a release ships it, built here: claude --plugin-dir . runs it.
plugin:
	rm -rf dist/release && mkdir -p dist/release
	@$(MAKE) -s -j $(addprefix build-,$(subst /,-,$(TARGETS)))
	cd dist/release && shasum -a 256 caliper-* > SHA256SUMS
	scripts/plugin-programs.sh dist/release

build-%: os = $(word 1,$(subst -, ,$*))
build-%:
	CGO_ENABLED=0 GOOS=$(os) GOARCH=$(word 2,$(subst -, ,$*)) go build -trimpath -ldflags "$(LDFLAGS)" \
	  -o dist/release/caliper-$*$(if $(filter windows,$(os)),.exe) ./cmd/caliper

test:
	go test ./...

# The whole check has one minute and calls no model. The code is vetted for
# every system a release builds for. The gate judges this change by Caliper's
# own laws, against the main branch it lands on.
check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "run gofmt -w ." >&2; exit 1; }
	GOOS=darwin go vet ./...
	GOOS=linux go vet ./...
	GOOS=windows go vet ./...
	go run ./cmd/caliper gate
	go test ./...

# release-damnit runs the config's check on the tree that lands and signs
# its proof. From a worktree: make land BRANCH=<branch>.
land:
	release-damnit land $(BRANCH)
