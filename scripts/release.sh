#!/usr/bin/env bash
# Both the local installer and the tag workflow use the same release metadata.
set -euo pipefail
export LC_ALL=C CGO_ENABLED=0

number='(0|[1-9][0-9]*)'
version=${2:-}
case ${1:-} in
  tag)
    [[ $version == v* ]] || exit 1
    version=${version#v}
    ;;
  release|packages) ;;
  *) echo 'Expected release, packages or tag' >&2; exit 1 ;;
esac
if [[ ! $version =~ ^$number\.$number\.$number$ ]]; then
  echo 'Expected a numeric MAJOR.MINOR.PATCH without leading zeroes' >&2
  exit 1
fi
if [[ $1 == tag ]]; then
  echo "$version"
  exit
fi

commit=$(git rev-parse --verify HEAD 2>/dev/null || echo unknown)
sources=$({
  sha256sum go.mod go.sum Makefile scripts/release.sh
  find cmd internal -type f -name '*.go' -print0 | sort -z | xargs -0 sha256sum
  go list -mod=readonly -f '{{range .EmbedFiles}}{{printf "internal/web/%s\n" .}}{{end}}' ./internal/web |
    xargs -d '\n' sha256sum
} | sha256sum | cut -d' ' -f1)

build() {
  mkdir -p "$1"
  go build -mod=readonly -trimpath -buildvcs=false \
    -ldflags="-s -w -X projmo/internal/release.Version=$version -X projmo/internal/release.commit=$commit -X projmo/internal/release.sourceDigest=$sources" \
    -o "$1/projmo" ./cmd/projmo
  (cd "$1" && sha256sum projmo > SHA256SUMS)
}

dir="dist/$version"
if [[ $1 == release ]]; then
  build "$dir"
  "$dir/projmo" version
  exit
fi

# Reproducible archive headers let retries reuse already uploaded assets.
mkdir -p "$dir/archives"
archives=()
for target in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
  GOOS=${target%-*} GOARCH=${target#*-} build "$dir/$target"
  name="projmo-$version-$target.tar.gz"
  tar --owner=0 --group=0 --numeric-owner --mtime=@0 -czf "$dir/archives/$name" \
    -C "$dir/$target" projmo SHA256SUMS
  archives+=("$name")
done
(cd "$dir/archives" && sha256sum "${archives[@]}" > SHA256SUMS && sha256sum -c SHA256SUMS)
printf '%s\n' "$sources" > "$dir/source.sha256"
