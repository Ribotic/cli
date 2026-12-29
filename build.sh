#!/bin/sh
# Builds ribotic for every platform into dist/, as version $VERSION.
set -eu
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/arm64 windows/amd64; do
  os="${target%/*}" arch="${target#*/}" ext=""
  if [ "$os" = windows ]; then ext=.exe; fi
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION:-devel}" -o "dist/ribotic-$os-$arch$ext" ./cmd/ribotic
done
