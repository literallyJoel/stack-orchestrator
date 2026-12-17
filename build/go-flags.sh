# Sourced by the platform tasks and the cross-build image.
tags=${EXTRA_TAGS:-}
if [ "${OBFUSCATED:-}" = true ]; then tags="wails_obfuscated${tags:+,$tags}"; fi
. "${SOURCE_DIR:-.}/build/release-stamp.sh"
# A development install can build a matching server from a known checkout.
if [ -z "$stamp" ]; then
    case ${SOURCE_DIR:-} in
        "" | *[!A-Za-z0-9/._+@:-]*) ;;
        *) stamp="-X github.com/literallyJoel/stack-orchestrator/internal/desktop.sourceDir=$SOURCE_DIR" ;;
    esac
fi
if [ "${DEV:-}" = true ]; then
    set -- -buildvcs=false -gcflags=all=-l
    if [ -n "$stamp" ]; then set -- "$@" "-ldflags=$stamp"; fi
else
    tags="production${tags:+,$tags}"
    ldflags="-w -s${stamp:+ $stamp}"
    if [ "$TARGET_OS" = windows ]; then ldflags="$ldflags -H windowsgui"; fi
    set -- -trimpath -buildvcs=false "-ldflags=$ldflags"
fi
if [ -n "$tags" ]; then set -- -tags "$tags" "$@"; fi

print_build_flags() {
    for flag do
        case "$flag" in
            -ldflags=*) printf '%s ' "-ldflags=\"${flag#-ldflags=}\"" ;;
            *) printf '%s ' "$flag" ;;
        esac
    done
}
