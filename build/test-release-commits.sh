#!/usr/bin/env bash
set -euo pipefail

check=$PWD/build/check-release-commits.mjs
dir=$(mktemp -d)
trap 'rm -rf -- "$dir"' EXIT
cp release-please-config.json "$dir"
cd "$dir"
git init -q
git config user.email test@example.invalid
git config user.name Test

commit() {
    local message=$1
    shift
    for path; do
        mkdir -p "$(dirname "$path")"
        echo change >> "$path"
    done
    git add .
    git commit -qm "$message"
}

reject() {
    local expected=$1
    shift
    if node "$check" "$@" > "$dir/result" 2>&1; then
        echo "Expected a mixed release note for $expected" >&2
        exit 1
    fi
    grep -Fq "$expected" "$dir/result" || { cat "$dir/result"; exit 1; }
    rm "$dir/result"
}

commit "chore: initialise" README.md
base=$(git rev-parse HEAD)
git switch -qc feature
commit "feat(git): show changes" plugins/git/a plugins/git/b
commit "fix(dashboard): align charts" plugins/web/a
commit "chore: update fixtures" plugins/git/b plugins/web/b
node "$check" "$base" HEAD "Improve the workspace"
reject "plugins/git, plugins/web" "$base" HEAD "feat(git): improve the workspace"

export GITHUB_EVENT_PATH="$dir/event.json"
cat > "$GITHUB_EVENT_PATH" <<JSON
{"pull_request":{"base":{"sha":"$base"},"head":{"sha":"$(git rev-parse HEAD)"},
 "title":"Update the workspace","body":"BEGIN_COMMIT_OVERRIDE\\nfeat: shared entry\\nEND_COMMIT_OVERRIDE"}}
JSON
reject "plugins/git, plugins/web"
rm "$GITHUB_EVENT_PATH"

git switch -qc integration "$base"
git merge -q --no-ff feature -m "Merge pull request #1" -m "fix: update the workspace"
reject "plugins/git, plugins/web" "$base"

commit "feat(git): integrate deployments" plugins/git/a plugins/deploy/a
reject "plugins/deploy, plugins/git" HEAD^
commit "refactor(api)!: change the contract" api.go plugins/git/b
reject "app, plugins/git" HEAD^
commit "fix(git):missing space" plugins/git/a plugins/web/a
reject "plugins/git, plugins/web" HEAD^
commit $'chore: changes\n\nBEGIN_NESTED_COMMIT feat: shared END_NESTED_COMMIT' plugins/git/a plugins/web/a
reject "plugins/git, plugins/web" HEAD^
commit "fix: only ship the migration plugin" plugins/deploy-migrations/a plugins/hello/example
node "$check" HEAD^
