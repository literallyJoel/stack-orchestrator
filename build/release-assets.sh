#!/usr/bin/env bash
set -euo pipefail

: "${APP_RELEASE:?Set APP_RELEASE to the release version without the v prefix}"
. "$(dirname "$0")/release-stamp.sh"
ldflags="-w -s $stamp"

output=${2:-bin/release}
mkdir -p "$output"
output=$(cd "$output" && pwd)
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT

case "${1:-}" in
    linux-client)
        arch=$(go env GOHOSTARCH)
        mkdir -p "$stage/stack-orchestrator"
        # The caller builds the frontend once before compiling the desktop client.
        GOOS=linux GOARCH="$arch" CGO_ENABLED=1 go build -tags production -trimpath \
            -ldflags="$ldflags" -o "$stage/stack-orchestrator/stack-orchestrator" .
        cp README.md build/linux/stack-orchestrator.apparmor "$stage/stack-orchestrator/"
        tar -C "$stage" -czf "$output/stack-orchestrator-client-linux-$arch.tar.gz" stack-orchestrator
        ;;
    server)
        api=$(cat internal/plugin/host/desktop-api.version)
        [[ $api =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid desktop API version" >&2; exit 1; }
        for os in linux darwin; do
            for arch in amd64 arm64; do
                GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags="$ldflags" \
                    -o "$stage/stack-orchestrator-server" ./cmd/stack-orchestrator-server
                tar -C "$stage" -czf "$output/stack-orchestrator-server-$os-$arch.tar.gz" stack-orchestrator-server
            done
        done
        printf '%s %s\n' "$APP_RELEASE" "$api" > "$output/desktop-api.txt"
        ;;
    *)
        printf 'Usage: %s {linux-client|server} [output-dir]\n' "$0" >&2
        exit 2
        ;;
esac
