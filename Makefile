.PHONY: build install test check compatibility release-licenses-verify release-package release-predecessor

# Release tooling (nonpublishing). RELEASE_GO must be the official Go toolchain
# recorded in third_party/inventory.json; see docs/release/RUNBOOK.md.
RELEASE_GO ?= $(shell go env GOMODCACHE)/golang.org/toolchain@v0.0.1-go1.25.13.darwin-arm64/bin/go
REVISION ?= $(shell git rev-parse HEAD)

build:
	go build -o ./dist/tf ./cmd/tf

install:
	go install ./cmd/tf

test:
	go test ./...

check:
	go test ./...
	go vet ./...

compatibility: build
	./scripts/compatibility.sh terraform
	./scripts/compatibility.sh tofu

release-licenses-verify:
	go run ./cmd/tf-release licenses verify --go $(RELEASE_GO)

release-package:
	go run ./cmd/tf-release package --kind production --revision $(REVISION) --go $(RELEASE_GO) \
		--out $(CURDIR)/dist/release/$(REVISION)/production --work $(CURDIR)/.tmp/release/$(REVISION)/production

release-predecessor:
	go run ./cmd/tf-release package --kind synthetic-predecessor --revision $(REVISION) --go $(RELEASE_GO) \
		--out $(CURDIR)/dist/release/$(REVISION)/predecessor --work $(CURDIR)/.tmp/release/$(REVISION)/predecessor
