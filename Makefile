.PHONY: build test

build:
	go build -trimpath -ldflags "-s -w" -o bin/cman ./cmd/cman

test:
	go vet ./...
	go test ./...
