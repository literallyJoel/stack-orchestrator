#!/usr/bin/env bash
# The release builds the browser app in this workspace. A standalone Web
# checkout can supply the matching prebuilt browser bundle instead.
set -euo pipefail

bundle=${1:-}
if [[ -z $bundle ]]; then
    npm run build:web -w frontend
    bundle=frontend/dist-web
fi
if [[ ! -f $bundle/index.html ]]; then
    echo "Missing browser bundle at $bundle" >&2
    exit 1
fi

app=$(dirname "$0")/server/app
find "$app" -mindepth 1 ! -name .gitkeep -delete
cp -R "$bundle"/. "$app"/
