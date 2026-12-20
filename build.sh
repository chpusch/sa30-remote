#!/bin/sh
# Baut SA30 Remote als einzelne Programmdatei für alle unterstützten Systeme (braucht Go 1.23+).
# Kein Windows (seit 2.17.12, Wunsch des Nutzers: nicht testbar); selbst bauen geht weiter: GOOS=windows go build .
# Ergebnis im Ordner dist/.
set -e
cd "$(dirname "$0")"
mkdir -p dist
for target in linux/amd64 linux/arm64 linux/arm/7 linux/arm/6 darwin/amd64 darwin/arm64; do
  os=${target%%/*}; rest=${target#*/}; arch=${rest%%/*}; arm=""
  [ "$arch" = arm ] && arm=${rest#*/}
  name="sa30remote-$os-$arch${arm:+v$arm}"
  [ "$os" = windows ] && name="$name.exe"
  echo "baue $name"
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch GOARM=$arm go build -trimpath -ldflags="-s -w" -o "dist/$name" .
done
ls -la dist
