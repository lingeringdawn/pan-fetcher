#!/bin/sh
# Drop root privileges before starting pan-fetcher. The data directory is
# bind-mounted by docker compose, so fix its ownership for the unprivileged
# "app" account (uid/gid 1000) first. Only the top level is adjusted so a
# large jackett-downloads tree is not traversed on every start.
set -eu

if [ "$(id -u)" = "0" ]; then
  if [ -d /app/data ]; then
    chown app:app /app/data 2>/dev/null || true
    find /app/data -maxdepth 1 -type f -exec chown app:app {} + 2>/dev/null || true
  fi
  exec su-exec app "$@"
fi
exec "$@"
