#!/bin/bash
# Build the agent for the image: hack/build-agent.sh ARCH
set -euo pipefail
cd "$(dirname "$0")/.."
case $1 in
arm64) goarch=arm64 ;;
x86-64) goarch=amd64 ;;
*) echo "unsupported architecture: $1" >&2; exit 1 ;;
esac
mkdir -p "out/bin/$1"
CGO_ENABLED=0 GOOS=linux GOARCH=$goarch go build -trimpath -ldflags='-s -w' -o "out/bin/$1/rebonogo" ./cmd/rebonogo
