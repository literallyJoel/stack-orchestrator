#!/usr/bin/env bash
set -euo pipefail

export fixture PLUGINS
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
PLUGINS='["plugin-git/v1.0.0","plugin-web/v1.0.0"]'

gh() {
    case "$1 $2" in
        'api --paginate') echo plugins ;;
        'release download') cp "$fixture/current" "$7/catalogue.json" ;;
        'release upload')
            [[ -f $4 ]] || return 1
            [[ $3 != "${fail:-}" ]] || return 1
            echo "$3" >> "$fixture/uploads"
            if [[ $3 == plugins ]]; then cp "$4" "$fixture/published"; fi ;;
        *) return 1 ;;
    esac
}
export -f gh

echo '{"plugins":{"git":[{"version":"0.9.0"},{"version":"1.0.0"}],"ssh":[{"version":"0.8.0"}]}}' > "$fixture/current"
for id in git web; do
    dir="$fixture/plugin-$id"
    mkdir "$dir"
    archive="$dir/plugin-$id-1.0.0-linux-amd64.zip"
    echo "$id" > "$archive"
    sum=$(sha256sum "$archive" | cut -d' ' -f1)
    jq -n --arg id "$id" --arg sum "$sum" \
        '{plugins:{($id):[{version:"1.0.0",archives:{"linux-amd64":{sha256:$sum}}}]}}' > "$dir/catalogue.json"
done

# A single matching artifact extracts directly into the download directory.
PLUGINS='["plugin-web/v1.0.0"]' bash build/publish-plugins.sh "$fixture/plugin-web"
diff -u <(printf '%s\n' plugin-web/v1.0.0 plugins) "$fixture/uploads"
jq -e --slurpfile current "$fixture/current" --slurpfile web "$fixture/plugin-web/catalogue.json" \
    '.plugins == ($current[0].plugins + $web[0].plugins)' "$fixture/published" >/dev/null

# A single match for a two-plugin plan means a build is missing.
: > "$fixture/uploads"
if bash build/publish-plugins.sh "$fixture/plugin-git" >/dev/null 2>&1; then exit 1; fi
[[ ! -s $fixture/uploads ]]

bash build/publish-plugins.sh "$fixture"
diff -u <(printf '%s\n' plugin-git/v1.0.0 plugin-web/v1.0.0 plugins) "$fixture/uploads"
jq -e '.plugins | (.git | map(.version)) == ["0.9.0", "1.0.0"]
    and .git[1].archives != null and .web[0].version == "1.0.0" and .ssh[0].version == "0.8.0"' "$fixture/published" >/dev/null

# An upload failure must leave the shared catalogue untouched.
if fail=plugin-web/v1.0.0 bash build/publish-plugins.sh "$fixture"; then exit 1; fi
[[ $(tail -1 "$fixture/uploads") == plugin-git/v1.0.0 ]]

# Even the first upload must wait until the last artifact passes verification.
: > "$fixture/uploads"
echo damage >> "$fixture/plugin-web/plugin-web-1.0.0-linux-amd64.zip"
if bash build/publish-plugins.sh "$fixture" >/dev/null; then exit 1; fi
[[ ! -s $fixture/uploads ]]
