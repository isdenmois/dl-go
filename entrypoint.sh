#!/bin/sh
# Runs dl-go, dropping privileges to PUID:PGID when both are provided as
# numeric ids. Otherwise runs as root. setpriv accepts numeric uid:gid
# directly, so no /etc/passwd entry is required. --clear-groups drops any
# inherited supplementary groups (e.g. root's) on the drop.

# Default PGID to PUID when only PUID is provided.
if [ -n "${PUID:-}" ] && [ -z "${PGID:-}" ]; then
  PGID="$PUID"
fi

# Only drop privileges when both PUID and PGID are set.
if [ -n "${PUID:-}" ] && [ -n "${PGID:-}" ]; then
  exec setpriv --reuid "${PUID}" --regid "${PGID}" --clear-groups "$@"
fi

exec "$@"
