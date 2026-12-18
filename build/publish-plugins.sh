#!/usr/bin/env bash
# One writer per release run. Each plugin-<id> directory is a build artifact.
set -euo pipefail

packages=${1:?Expected the directory of plugin artifacts}
plan=$(jq -er 'select(type == "array" and length > 0) | .[]' <<< "$PLUGINS")
mapfile -t tags <<< "$plan"
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT

# A failed listing or download must never turn into an empty catalogue.
gh api --paginate 'repos/{owner}/{repo}/releases?per_page=100' --jq '.[].tag_name' > "$work/releases"
if grep -Fxq plugins "$work/releases"; then
    gh release download plugins --pattern catalogue.json --dir "$work"
else
    echo '{"plugins":{}}' > "$work/catalogue.json"
fi
jq -e '.plugins | type == "object"' "$work/catalogue.json" >/dev/null

# Check the whole plan before replacing any published files. A download
# pattern can succeed even when one of the expected artifacts is missing.
for tag in "${tags[@]}"; do
    plugin=${tag%/*}
    id=${plugin#plugin-}
    version=${tag#*/v}
    dir=$packages/$plugin
    jq -er --arg id "$id" --arg version "$version" '
        .plugins[$id] | select(length == 1) | .[0] | select(.version == $version)
        | .archives | to_entries[]
        | "\(.value.sha256)  plugin-\($id)-\($version)-\(.key).zip"
    ' "$dir/catalogue.json" | sort > "$work/expected"
    (cd "$dir" && sha256sum -- *.zip) | sort > "$work/actual"
    diff -u "$work/expected" "$work/actual"

    jq -e -L "$(dirname "$0")" --arg id "$id" --slurpfile part "$dir/catalogue.json" '
        include "plugin-catalogue";
        add_release($id; $part[0].plugins[$id][0])
    ' "$work/catalogue.json" > "$work/next.json"
    mv "$work/next.json" "$work/catalogue.json"
done

for tag in "${tags[@]}"; do
    gh release upload "$tag" "$packages/${tag%/*}"/*.zip --clobber
done
if grep -Fxq plugins "$work/releases"; then
    gh release upload plugins "$work/catalogue.json" --clobber
else
    gh release create plugins "$work/catalogue.json" --title plugins --notes "Plugin catalogue" --latest=false
fi
