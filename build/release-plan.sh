#!/usr/bin/env bash
# Turn release-please component outputs or a single rebuild request into
# the app tag and the matrix of independently released plugin tags.
set -euo pipefail

app=
plugins=()
add_tag() {
    local tag=$1
    if [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && -z $app ]]; then
        app=$tag
    elif [[ $tag =~ ^plugin-([a-z0-9-]+)/v[0-9]+\.[0-9]+\.[0-9]+$ ]] &&
        jq -e --arg id "${BASH_REMATCH[1]}" '$id != "ui" and (.packages | has("plugins/" + $id))' release-please-config.json >/dev/null; then
        plugins+=("$tag")
    else
        printf 'Expected an app or published plugin release tag, got %s\n' "$tag" >&2
        exit 1
    fi
}

if [[ $GITHUB_EVENT_NAME == workflow_dispatch ]]; then
    add_tag "${TAG:?An existing release tag is required}"
    gh release view "$TAG" --json tagName --jq .tagName
else
    tags=$(jq -r '. as $o | .paths_released // "[]" | fromjson
        | .[] | select(. != "plugins/ui")
        | $o[if . == "." then "tag_name" else . + "--tag_name" end]' <<<"$RELEASED")
    if [[ -n $tags ]]; then
        while IFS= read -r tag; do add_tag "$tag"; done <<<"$tags"
    fi
fi

{
    printf 'tag=%s\nversion=%s\n' "$app" "${app#v}"
    printf 'plugins=%s\n' "$(jq -nc --args '$ARGS.positional' "${plugins[@]}")"
} >> "$GITHUB_OUTPUT"
