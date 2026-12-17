#!/usr/bin/env bash
# Run only on a disposable desktop. The macOS check installs the real login
# agent and the Linux check captures its private Xvfb display.
set -euo pipefail

if [[ ${RUNNER_ENVIRONMENT:-} != github-hosted ]]; then
    echo "This check requires a GitHub-hosted runner." >&2
    exit 1
fi

output="$PWD/bin/desktop-check"
mkdir -p "$output"
# The Unix socket has a short path limit on macOS.
stage=$(mktemp -d /tmp/stack-desktop.XXXXXXXX)
export STACK_ORCHESTRATOR_DIR="$stage/profile"
mkdir -p "$STACK_ORCHESTRATOR_DIR"

server() { "$client" server "$@"; }
cleanup() {
    stop_client
    if [[ -n ${agent:-} ]]; then
        server uninstall-service
        if launchctl print "$agent" >/dev/null 2>&1; then
            echo "The login agent is still loaded" >&2
            exit 1
        fi
    fi
    if [[ -n ${client:-} ]] && server status >/dev/null 2>&1; then
        server stop
    fi
    if [[ -n ${mounted:-} ]]; then
        hdiutil detach "$stage/disk"
    fi
    rm -rf -- "$stage"
}
stop_client() {
    if [[ -n ${pid:-} ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" || true
        unset pid
    fi
}
trap cleanup EXIT

if [[ $(uname -s) == Darwin ]]; then
    archive=bin/release/stack-orchestrator-client-darwin-universal
    ditto -x -k "$archive.zip" "$stage"
    app="Stack Orchestrator.app"
    client="$stage/$app/Contents/MacOS/stack-orchestrator"
    lipo "$client" -verify_arch x86_64 arm64
    codesign --verify --deep --strict "$stage/$app"
    hdiutil attach -readonly -nobrowse -mountpoint "$stage/disk" "$archive.dmg"
    mounted=true
    cmp "$client" "$stage/disk/$app/Contents/MacOS/stack-orchestrator"
    hdiutil detach "$stage/disk"
    unset mounted

    label=com.local.stack-orchestrator.server
    target="gui/$(id -u)/$label"
    if [[ -e "$HOME/Library/LaunchAgents/$label.plist" ]] || launchctl print "$target" >/dev/null 2>&1; then
        echo "A login agent is already installed" >&2
        exit 1
    fi
    agent=$target
    server install-service
    launchctl print "$agent" | grep -F 'program ='
    for attempt in {1..30}; do
        if server status >/dev/null 2>&1; then break; fi
        sleep 1
    done
    server status
else
    export GDK_BACKEND=x11 LIBGL_ALWAYS_SOFTWARE=1 WEBKIT_DISABLE_DMABUF_RENDERER=1
    tar -xzf "bin/release/stack-orchestrator-client-linux-$(go env GOHOSTARCH).tar.gz" -C "$stage"
    client=/opt/stack-orchestrator/stack-orchestrator
    test ! -e "$client"
    sudo install -Dm755 "$stage/stack-orchestrator/stack-orchestrator" "$client"
    sudo apparmor_parser -r "$stage/stack-orchestrator/stack-orchestrator.apparmor"
fi

start_client() {
    "$@" &
    pid=$!
    # The CLI itself counts as one connection. The other must be the desktop.
    for attempt in {1..60}; do
        kill -0 "$pid"
        if server status 2>/dev/null | grep -Eq ', ([2-9]|[1-9][0-9]+) clients,'; then
            break
        fi
        sleep 1
    done
    server status
    server call ServerService.Info | jq -e --arg dir "$STACK_ORCHESTRATOR_DIR" '.appDir == $dir and .clients >= 2'
}

capture() {
    local image="$output/$1.png"
    if [[ $(uname -s) == Darwin ]]; then
        # A cold Rosetta launch can connect to the server several seconds
        # before the window is on screen.
        local window
        window=$(swift - "$pid" <<'SWIFT'
import Foundation
import CoreGraphics
let pid = Int(CommandLine.arguments[1])!
for _ in 0..<60 {
    let windows = CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID) as! [[String: Any]]
    for w in windows where w[kCGWindowOwnerPID as String] as? Int == pid && w[kCGWindowLayer as String] as? Int == 0 {
        print(w[kCGWindowNumber as String]!)
        exit(0)
    }
    Thread.sleep(forTimeInterval: 0.5)
}
SWIFT
        )
        if [[ -z "$window" ]]; then
            echo "No visible window for $1 (PID $pid) after 30 seconds" >&2
            return 1
        fi
        # The web view still has to paint inside the native window.
        sleep 3
        kill -0 "$pid"
        screencapture -x -l "$window" "$image"
        echo "Captured $1 from window $window"
    else
        # The app can still show "Connecting" after the server sees the
        # client. Wait for text specific to each step on the Xvfb display.
        local attempt text expected="Choose folder"
        if [[ $1 == workspace ]]; then
            expected="Compose"
        fi
        for attempt in {1..30}; do
            sleep 1
            kill -0 "$pid"
            import -window root "$image"
            text=$(tesseract "$image" stdout)
            if grep -qiF "$expected" <<< "$text"; then
                echo "Captured $1 after $attempt checks (found '$expected')"
                return
            fi
        done
        echo "The desktop did not show '$expected' at $1" >&2
        return 1
    fi
}

file "$client"
test "$(server version)" = "v${APP_RELEASE:?}"
start_client "$client"
server plugins list | jq -e '. == []'
capture first-run
workspace="$stage/Test workspace"
git init -q -b main "$workspace/store"
git -C "$workspace/store" -c user.name=Test -c user.email=test@example.invalid commit -qm initial --allow-empty
server call SettingsService.SetWorkspaceRoot "$workspace"
server call WorkspaceService.RepoNames | jq -e '. == ["store"]'
capture workspace
server call ServerService.Info | jq -e '.clients >= 2 and .runningJobs == 0'

if [[ $(uname -s) == Darwin ]]; then
    stop_client
    start_client "$client" --menu-bar
    swift - "$pid" <<'SWIFT'
import AppKit
let pid = pid_t(CommandLine.arguments[1])!
guard let app = NSRunningApplication(processIdentifier: pid), app.activationPolicy == .accessory else {
    fatalError("Menu bar launch did not start an accessory app")
}
let windows = CGWindowListCopyWindowInfo(.optionOnScreenOnly, kCGNullWindowID) as! [[String: Any]]
if windows.contains(where: { $0[kCGWindowOwnerPID as String] as? Int == Int(pid) && $0[kCGWindowLayer as String] as? Int == 0 }) {
    fatalError("Menu bar launch opened a normal window")
}
print("Menu bar launch connected with the main window hidden")
SWIFT
    if [[ $(uname -m) == arm64 ]] && arch -x86_64 /usr/bin/true 2>/dev/null; then
        stop_client
        start_client arch -x86_64 "$client"
        capture workspace-x86_64
    fi
fi
