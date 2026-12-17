#!/bin/sh
# Local CLI double. Record data, never interpret the submitted source.
set -eu
dir=$(dirname "$0")
[ "$1" = "--host=unix:///var/run/docker.sock" ] || exit 11
[ -z "${DOCKER_HOST-}${DOCKER_CONTEXT-}${DOCKER_TLS_VERIFY-}${HTTP_PROXY-}${APP_SECRET-}" ] || exit 12
[ "$HOME" = "$DOCKER_CONFIG" ] && [ ! -e "$HOME/config.json" ] || exit 13
shift
printf '%s\n' "$1" >> "$dir/events"
mode=$(cat "$dir/mode")
case "$1" in
    info)
        case "$mode" in
            no-runsc) echo "linux runc 0" ;;
            runtime-args) echo "linux /usr/local/bin/runsc 1" ;;
            *) echo "linux /usr/local/bin/runsc 0" ;;
        esac
        ;;
    create)
        printf '%s\n' "$@" > "$dir/options"
        printf '%s\n' "${2#--name=}" > "$dir/name"
        case "$mode" in
            create-failure|create-and-cleanup-failure) exit 15 ;;
        esac
        ;;
    inspect)
        [ "$4" = "$(cat "$dir/name")" ] || exit 16
        cat "$dir/spec"
        ;;
    start)
        [ "$2" = "--attach" ] && [ "$3" = "--interactive" ] && [ "$4" = "$(cat "$dir/name")" ] || exit 17
        cat > "$dir/input"
        case "$mode" in
            wait) exec sleep 10 ;;
            error) echo "private error" >&2; exit 18 ;;
            incomplete) echo '{"stdout":"partial"}' ;;
            flood) head -c 600000 /dev/zero >&2; head -c 600000 /dev/zero ;;
            *) echo '{"result_json":{"answer":42},"stdout":"captured","stderr":"warning"}' ;;
        esac
        ;;
    rm)
        [ "$2" = "--force" ] && [ "$3" = "--volumes" ] && [ "$4" = "$(cat "$dir/name")" ] || exit 19
        case "$mode" in
            cleanup-failure|create-and-cleanup-failure) exit 20 ;;
        esac
        ;;
    *) exit 21 ;;
esac
