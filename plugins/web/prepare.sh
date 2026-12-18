#!/usr/bin/env bash
# Builds the app for the browser and puts it where the plugin embeds it. The
# release (build/plugin-release.sh) runs it before `go build`; run it from the
# repository root after `npm ci`.
set -euo pipefail

npm run build:web -w frontend
# Keep .gitkeep, which lets the plugin build before the app has been built.
find plugins/web/app -mindepth 1 ! -name .gitkeep -delete
cp -R frontend/dist-web/. plugins/web/app/
