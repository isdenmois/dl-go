#!/bin/sh
# Runs dl-go, dropping privileges to PUID:PGID when both are provided as
# numeric ids. Otherwise runs as root. su-exec accepts numeric uid:gid
# directly, so no /etc/passwd entry is required.

is_num() {
  case "$1" in
    ''|*[!0-9]*) return 1 ;;
    *) return 0 ;;
  esac
}

# Default PGID to PUID when only PUID is provided.
if [ -n "${PUID:-}" ] && [ -z "${PGID:-}" ]; then
  PGID="$PUID"
fi

# Only drop privileges when both PUID and PGID are set and numeric.
if is_num "${PUID:-}" && is_num "${PGID:-}"; then
  exec su-exec "${PUID}:${PGID}" "$@"
fi

exec "$@"
