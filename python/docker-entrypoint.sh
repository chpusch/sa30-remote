#!/bin/sh
# Startet als root, gibt dem Benutzer sa30 Schreibrechte auf /data und wechselt dann zu ihm.
# Nötig u. a. mit userns_mode: host, wo das Volume einer verschobenen UID gehört.
set -e
if [ "$(id -u)" = "0" ]; then
  mkdir -p /data
  chown -R sa30:sa30 /data 2>/dev/null || echo "[SA30] Warnung: konnte Rechte von /data nicht setzen"
  exec setpriv --reuid=sa30 --regid=sa30 --init-groups "$@"
fi
exec "$@"
