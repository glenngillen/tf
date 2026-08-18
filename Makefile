.PHONY: build install test check compatibility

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
