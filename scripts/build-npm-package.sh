#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
version=$(node -p "require('$root/package.json').version")
output="$root/npm/bin"

mkdir -p "$output"

build() {
  os=$1
  arch=$2
  suffix=$3
  target="$output/nodus-desktop-$os-$arch$suffix"
  echo "building $os/$arch"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build \
    -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "$target" "$root/cmd/nodus-desktop"
  chmod 755 "$target"
}

build darwin arm64 ""
build darwin amd64 ""
build linux arm64 ""
build linux amd64 ""
build windows amd64 ".exe"
