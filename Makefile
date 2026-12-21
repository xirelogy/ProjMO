SHELL := /bin/bash
export VERSION
.PHONY: build test release packages install

build:
	go build -buildvcs=false -o bin/projmo ./cmd/projmo

test:
	go test ./...
	go test -buildvcs=false -race ./...
	go vet -buildvcs=false ./...

release:
	bash scripts/release.sh release "$$VERSION"

packages:
	bash scripts/release.sh packages "$$VERSION"

install: release
	cd "dist/$$VERSION" && sha256sum -c SHA256SUMS && ./projmo install
