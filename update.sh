#!/bin/sh
# Holt die neueste Version und startet den Container neu.
# Offene Browser laden die neue Version danach automatisch.
set -e
cd "$(dirname "$0")"
git pull --ff-only
docker compose up -d --build
docker image prune -f >/dev/null
docker compose ps
