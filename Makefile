.PHONY: build install test check

build:
	go build -o ./dist/tf ./cmd/tf

install:
	go install ./cmd/tf

test:
	go test ./...

check:
	go test ./...
	go vet ./...
