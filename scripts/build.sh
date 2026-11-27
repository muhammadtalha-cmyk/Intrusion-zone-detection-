#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
CGO_ENABLED=0 go build -buildvcs=false -mod=vendor -trimpath -o bin/intrusionguard ./cmd/intrusionguard
