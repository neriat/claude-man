VERSION := $(shell jq -r .version .claude-plugin/plugin.json)
ZIP := dist/cman-$(VERSION).zip
GOBUILD := go build -trimpath -ldflags "-s -w"

.PHONY: build test package

build:
	$(GOBUILD) -o bin/cman ./cmd/cman

test:
	go vet ./...
	go test ./...
	claude plugin test .

# The installable plugin: every committed file except those marked export-ignore
# in .gitattributes, plus a binary for both Apple silicon and Intel.
package:
	rm -rf dist
	mkdir -p dist/plugin/bin
	git archive --output dist/plugin.tar HEAD
	tar -xf dist/plugin.tar -C dist/plugin
	GOOS=darwin GOARCH=arm64 $(GOBUILD) -o dist/arm64 ./cmd/cman
	GOOS=darwin GOARCH=amd64 $(GOBUILD) -o dist/amd64 ./cmd/cman
	lipo -create -output dist/plugin/bin/cman dist/arm64 dist/amd64
	cd dist/plugin && zip -qrX ../cman-$(VERSION).zip .
