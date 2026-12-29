VERSION := $(shell jq -r .version .claude-plugin/plugin.json)
ZIP := dist/cman-$(VERSION).zip
GOBUILD := go build -trimpath -ldflags "-s -w"

.PHONY: build test package

build:
	$(GOBUILD) -o bin/cman ./cmd/cman

test:
	go vet ./...
	go test ./...

# The installable plugin, with a binary for both Apple silicon and Intel.
package:
	rm -rf dist
	mkdir -p dist/plugin/bin dist/plugin/.claude-plugin
	GOOS=darwin GOARCH=arm64 $(GOBUILD) -o dist/arm64 ./cmd/cman
	GOOS=darwin GOARCH=amd64 $(GOBUILD) -o dist/amd64 ./cmd/cman
	lipo -create -output dist/plugin/bin/cman dist/arm64 dist/amd64
	cp .claude-plugin/plugin.json dist/plugin/.claude-plugin/
	cp -R skills README.md dist/plugin/
	cd dist/plugin && zip -qrX ../cman-$(VERSION).zip .
