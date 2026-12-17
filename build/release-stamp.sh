# Both the desktop installer and its server must report the same release.
stamp=
if [ -n "${APP_RELEASE:-}" ]; then
    if [ "${DEV:-}" = true ] || ! printf '%s\n' "$APP_RELEASE" | awk '
        NR != 1 || !/^[0-9]+\.[0-9]+\.[0-9]+$/ { exit 1 }
    '; then
        echo "APP_RELEASE requires a production build and an X.Y.Z version" >&2
        exit 1
    fi
    stamp="-X github.com/literallyJoel/stack-orchestrator/internal/server.releaseVersion=$APP_RELEASE"
fi
