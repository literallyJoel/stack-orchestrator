#!/bin/sh
# Installs a stack-orchestrator-server in place of the server command, then
# restarts the running server. The desktop app runs this on the server's host,
# through the transport that reaches it, with the running server's program as
# the server command. With NEW_INSTALL set, the server command is where to put
# a server the host does not have yet, and nothing is restarted.
#
# Usage:
#   install-server.sh platform <server command>
#       Checks the server can be installed and prints "platform: <os> <arch>".
#   install-server.sh download <server command> <contract> <release download URL>
#       Installs the release's server archive for this machine. It is for a new
#       install: a server that is there updates itself with "update".
#   install-server.sh upload <server command> <contract>
#       Installs the gzip-compressed server binary read from stdin.
#
# The new server must print <contract> for "contract", the fingerprint of the
# API the app uses, or it is not installed and the script exits with status 3.
set -eu

mode=$1
command=$2
contract=${3:-}
base=${4:-}

case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) echo "Stack Orchestrator has no server for $(uname -s)." >&2; exit 1 ;;
esac
case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) echo "Stack Orchestrator has no server for $(uname -m)." >&2; exit 1 ;;
esac

# The server command is the user's own setting, such as ~/.local/bin/stack-orchestrator-server.
eval "set -- $command"
if [ -n "${NEW_INSTALL:-}" ]; then
    target=$1
else
    target=$(command -v -- "$1" || true)
fi
case $target in
    /*) ;;
    *) echo "Could not find $1 on the server. Set the server command to its full path." >&2; exit 1 ;;
esac
if [ -L "$target" ]; then
    echo "$target is a symbolic link. Update the file it points to by hand." >&2
    exit 1
fi

running=true
status=$("$target" status 2>/dev/null || true)
case $status in
    *" 0 running jobs"*) ;;
    "Not running"* | "") running=false ;;
    *) echo "Jobs are running on the server. Wait for them to finish, then update it." >&2; exit 1 ;;
esac

if [ "$mode" = platform ]; then
    echo "platform: $os $arch"
    exit 0
fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
new=$work/stack-orchestrator-server

case $mode in
    download)
        fetch() {
            if command -v curl >/dev/null 2>&1; then
                curl -fsSL --retry 3 -o "$2" "$1"
            elif command -v wget >/dev/null 2>&1; then
                wget -q -O "$2" "$1"
            else
                echo "Install curl or wget on the server so it can download the update." >&2
                exit 1
            fi
        }
        asset=stack-orchestrator-server-$os-$arch.tar.gz
        fetch "$base/$asset" "$work/$asset"
        fetch "$base/SHA256SUMS" "$work/SHA256SUMS"
        expected=$(awk -v name="$asset" '{ file = $2; sub(/^\*/, "", file); sub(/^\.\//, "", file); if (file == name) print $1 }' "$work/SHA256SUMS")
        if command -v sha256sum >/dev/null 2>&1; then
            actual=$(sha256sum "$work/$asset" | cut -d ' ' -f 1)
        else
            actual=$(shasum -a 256 "$work/$asset" | cut -d ' ' -f 1)
        fi
        if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
            echo "The downloaded $asset does not match the release checksum." >&2
            exit 1
        fi
        tar -xzf "$work/$asset" -C "$work" stack-orchestrator-server
        ;;
    upload)
        gzip -dc > "$new"
        ;;
    *)
        echo "Unknown update mode $mode." >&2
        exit 2
        ;;
esac
chmod 755 "$new"
got=$("$new" contract 2>/dev/null || true)
if [ "$got" != "$contract" ]; then
    echo "The new server does not match the app (its API fingerprint is ${got:-missing}, not $contract), so it was not installed." >&2
    exit 3
fi

# Replace the file in one step, so a client reconnecting now starts either build whole.
mkdir -p -- "$(dirname -- "$target")"
cp "$new" "$target.new"
chmod 755 "$target.new"
mv -f "$target.new" "$target"

if [ "$running" = true ]; then
    pid=${STACK_ORCHESTRATOR_UPDATE_PID:-}
    case "$pid" in ''|0|*[!0-9]*) pid='' ;; esac
    if [ "$os" = linux ] && [ -n "$pid" ] && [ "$(systemctl --user show -p MainPID --value stack-orchestrator.service 2>/dev/null)" = "$pid" ]; then
        systemctl --user restart stack-orchestrator.service
    elif [ "$os" = darwin ] && [ -n "$pid" ] && launchctl print "gui/$(id -u)/com.local.stack-orchestrator.server" 2>/dev/null | grep -Eq "^[[:space:]]*pid = $pid$"; then
        launchctl kickstart -k "gui/$(id -u)/com.local.stack-orchestrator.server"
    elif ! "$target" stop >/dev/null 2>&1; then
        echo "Installed the update, but could not stop the running server. Run \`$target stop\` on the server, then reconnect." >&2
        exit 1
    fi
fi
echo "Installed $("$target" version) at $target"
