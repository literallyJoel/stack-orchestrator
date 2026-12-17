#!/usr/bin/env bash
# Exercise the workflow's publishing decisions without a token or a live release.
set -euo pipefail

export GITHUB_OUTPUT
GITHUB_OUTPUT=$(mktemp)
trap 'rm -f "$GITHUB_OUTPUT"' EXIT

export GITHUB_EVENT_NAME=workflow_run
RELEASED='{}' bash build/release-plan.sh
grep -Fxq 'tag=' "$GITHUB_OUTPUT"
grep -Fxq 'plugins=[]' "$GITHUB_OUTPUT"

> "$GITHUB_OUTPUT"
RELEASED='{
    "paths_released": "[\".\",\"plugins/git\",\"plugins/ui\"]",
    "tag_name": "v1.2.3",
    "plugins/git--tag_name": "plugin-git/v2.0.0",
    "plugins/ui--tag_name": "plugin-ui/v1.1.0"
}' bash build/release-plan.sh
grep -Fxq 'tag=v1.2.3' "$GITHUB_OUTPUT"
grep -Fxq 'version=1.2.3' "$GITHUB_OUTPUT"
grep -Fxq 'plugins=["plugin-git/v2.0.0"]' "$GITHUB_OUTPUT"

export GITHUB_EVENT_NAME=workflow_dispatch
gh() {
    [[ $1 == release && $2 == view && $3 != v9.9.9 ]]
}
export -f gh
for tag in '' main v9.9.9 plugin-hello/v1.0.0 plugin-ui/v1.0.0 $'v1.2.3\nplugin-git/v2.0.0'; do
    if TAG="$tag" bash build/release-plan.sh 2>/dev/null; then
        printf 'Unexpectedly accepted rebuild of %q\n' "$tag" >&2
        exit 1
    fi
done

> "$GITHUB_OUTPUT"
TAG=plugin-git/v2.0.0 bash build/release-plan.sh
grep -Fxq 'tag=' "$GITHUB_OUTPUT"
grep -Fxq 'plugins=["plugin-git/v2.0.0"]' "$GITHUB_OUTPUT"
