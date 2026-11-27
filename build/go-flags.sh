# Sourced by the platform tasks and the cross-build image.
tags=${EXTRA_TAGS:-}
if [ "${OBFUSCATED:-}" = true ]; then tags="wails_obfuscated${tags:+,$tags}"; fi
if [ "${DEV:-}" = true ]; then
    set -- -buildvcs=false -gcflags=all=-l
else
    tags="production${tags:+,$tags}"
    ldflags="-w -s"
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
