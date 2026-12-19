#!/usr/bin/env bash
# Builds one plugin release and adds it to the plugin catalogue.
#
#   plugin-release.sh plugin-<id>/vX.Y.Z <output-dir>
#
# Run from the repository root. It writes one zip per platform
# (plugin-<id>-<version>-<os>-<arch>.zip, with plugin.json at its root) and
# <output-dir>/catalogue.json. If catalogue.json is already in the output
# directory, the new version is merged into it. CI uses a fresh directory
# per tag so builds can run independently.
#
# A plugin lives in plugins/<id>: plugin.json, a Go main package in server/ when the
# manifest has a server part, another in desktop/ when it has a desktop part,
# optionally prepare.sh (run before the Go builds), and optionally a
# package.json, an npm workspace whose build writes ui/dist (it ships as ui/ in
# the archive and holds chunks.json, the list of chunk hashes the catalogue
# records). Both parts' programs go in the same archive, built at the paths
# their commands name.
#
# The tag must name the version in the plugin's plugin.json, which
# release-please bumps in its release pull request.
#
# PLUGIN_TARGETS overrides the platforms (os/arch, space separated) for tests.
set -euo pipefail

tag=${1:?usage: plugin-release.sh plugin-<id>/vX.Y.Z <output-dir>}
output=${2:?usage: plugin-release.sh plugin-<id>/vX.Y.Z <output-dir>}
repo=${GITHUB_REPOSITORY:?GITHUB_REPOSITORY is required}
targets=${PLUGIN_TARGETS:-"linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"}

if [[ ! "$tag" =~ ^plugin-([a-z0-9]+(-[a-z0-9]+)*)/v([0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
    printf 'Expected a tag such as plugin-hello/v0.1.0: %s\n' "$tag" >&2
    exit 1
fi
id=${BASH_REMATCH[1]}
version=${BASH_REMATCH[3]}
dir=plugins/$id
manifest=$dir/plugin.json

if [[ $(jq -r .id "$manifest") != "$id" ]]; then
    printf 'The plugin id in %s must match %s.\n' "$manifest" "$id" >&2
    exit 1
fi
manifest_version=$(jq -r .version "$manifest")
if [[ $manifest_version != "$version" ]]; then
    printf '%s says %s, but the tag is %s.\n' "$manifest" "$manifest_version" "$tag" >&2
    exit 1
fi

mkdir -p "$output"
output=$(cd "$output" && pwd)
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT

chunks=
if jq -e '.ui != null' "$manifest" > /dev/null; then
    if [[ -f $dir/package.json ]]; then
        npm ci --no-audit --no-fund
        npm run build -w "$dir"
    fi
    chunks=$(sha256sum "$dir/ui/dist/chunks.json" | cut -d' ' -f1)
fi

# A plugin that embeds files in its program builds them first.
if [[ -x $dir/prepare.sh ]]; then
    "$dir/prepare.sh"
fi

server=$(jq -r '.server.command[0] // empty' "$manifest")
desktop=$(jq -r '.desktop.command[0] // empty' "$manifest")

# build <command> <package> builds a part's Go package for $os/$arch at the
# path its command names in $root, if the plugin has that part.
build() {
    local command=$1
    [[ -n $command ]] || return 0
    mkdir -p "$root/$(dirname "$command")"
    GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags="-w -s" \
        -o "$root/$command" "$2"
}

archives='{}'
for target in $targets; do
    os=${target%/*}
    arch=${target#*/}
    root=$stage/$os-$arch
    mkdir -p "$root"
    cp "$manifest" "$root/plugin.json"
    build "$server" "./$dir/server"
    build "$desktop" "./$dir/desktop"
    if [[ -n $chunks ]]; then
        cp -R "$dir/ui/dist" "$root/ui"
    fi
    name=plugin-$id-$version-$os-$arch.zip
    (cd "$root" && python3 -m zipfile -c "$output/$name" ./*)
    # GitHub encodes the slash in a tag name when it builds download URLs.
    url=https://github.com/$repo/releases/download/plugin-$id%2Fv$version/$name
    sum=$(sha256sum "$output/$name" | cut -d' ' -f1)
    archives=$(jq -c --arg k "$os-$arch" --arg url "$url" --arg sum "$sum" \
        '.[$k] = {url: $url, sha256: $sum}' <<<"$archives")
done

[[ -f $output/catalogue.json ]] || echo '{"plugins":{}}' >"$output/catalogue.json"
# A re-run of a release replaces its own entry.
jq -L "$(dirname "$0")" --arg id "$id" --arg version "$version" --arg chunks "$chunks" --argjson archives "$archives" \
    --slurpfile m "$manifest" '
    include "plugin-catalogue";
    add_release($id; {
        version: $version,
        name: $m[0].name,
        description: ($m[0].description // ""),
        contracts: $m[0].contracts,
        chunks: $chunks,
        desktop: ($m[0].desktop != null),
        transport: ($m[0].transport != null),
        required: ($m[0].dependencies.required // []),
        archives: $archives
    })' "$output/catalogue.json" >"$stage/catalogue.json"
mv "$stage/catalogue.json" "$output/catalogue.json"
