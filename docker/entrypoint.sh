#!/bin/sh
# Runs savehub as PUID:PGID (linuxserver.io convention) so files written into
# /devices are owned by the same user as the Syncthing container/host user.
set -e

PUID="${PUID:-1000}"
PGID="${PGID:-1000}"

if [ "$(id -u)" = "0" ]; then
  if ! getent group "$PGID" >/dev/null 2>&1; then
    addgroup -g "$PGID" savehub
  fi
  GROUP_NAME="$(getent group "$PGID" | cut -d: -f1)"
  if ! getent passwd "$PUID" >/dev/null 2>&1; then
    adduser -D -H -u "$PUID" -G "$GROUP_NAME" -s /sbin/nologin savehub
  fi
  # Only our own state dirs are chowned; /devices belongs to Syncthing.
  mkdir -p /config /data
  chown "$PUID:$PGID" /config /data
  [ -d /config/covers ] || install -d -o "$PUID" -g "$PGID" /config/covers
  exec su-exec "$PUID:$PGID" savehub "$@"
fi

exec savehub "$@"
