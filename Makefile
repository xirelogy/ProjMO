SHELL := /bin/bash
export VERSION
.PHONY: build test release install

build:
	go build -buildvcs=false -o bin/projmo ./cmd/projmo

test:
	go test ./...
	go test -buildvcs=false -race ./...
	go vet -buildvcs=false ./...

release:
	@set -euo pipefail; \
	if [[ ! "$${VERSION:-}" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$$ ]]; then \
	    echo 'Expected VERSION=MAJOR.MINOR.PATCH' >&2; exit 1; \
	fi; \
	commit=$$(git rev-parse --verify HEAD 2>/dev/null || echo unknown); \
	sources=$$({ sha256sum go.mod go.sum Makefile; \
	    find cmd internal -type f -name '*.go' -print0 | LC_ALL=C sort -z | xargs -0 sha256sum; \
	    CGO_ENABLED=0 go list -mod=readonly -f '{{range .EmbedFiles}}{{printf "internal/web/%s\n" .}}{{end}}' ./internal/web \
	        | xargs -d '\n' sha256sum; } | sha256sum | cut -d' ' -f1); \
	dir="dist/$$VERSION"; \
	CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false \
	    -ldflags="-s -w -X projmo/internal/release.Version=$$VERSION -X projmo/internal/release.commit=$$commit -X projmo/internal/release.sourceDigest=$$sources" \
	    -o "$$dir/projmo" ./cmd/projmo; \
	cd "$$dir"; sha256sum projmo > SHA256SUMS; ./projmo version

install: release
	cd "dist/$$VERSION" && sha256sum -c SHA256SUMS && ./projmo install
