#!/usr/bin/env bash
# Baut den gemeinsamen Go-Kern (Pakete mobile → core) als ios/Frameworks/SA30Core.xcframework
# (iPhone/iPad, Simulator und Mac per Mac Catalyst).
# Braucht einen Mac mit Xcode und Go (https://go.dev/dl/). gomobile wird bei Bedarf installiert;
# go.mod bleibt unverändert (die Hilfsbibliothek golang.org/x/mobile/bind kommt nur in eine Arbeitskopie).
# Aufruf aus dem Repository: ./ios/build-core.sh
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$ROOT/ios/Frameworks/SA30Core.xcframework"
export PATH="$PATH:$(go env GOPATH)/bin"
command -v gomobile >/dev/null || go install golang.org/x/mobile/cmd/gomobile@latest
command -v gobind >/dev/null || go install golang.org/x/mobile/cmd/gobind@latest
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
# Arbeitskopie ohne .git und ohne iOS-Ordner, damit go.mod im Repository unverändert bleibt
rsync -a --exclude .git --exclude ios --exclude dist "$ROOT/" "$WORK/src/"
cd "$WORK/src"
go get golang.org/x/mobile/bind
gomobile init
rm -rf "$OUT"
gomobile bind -target=ios,iossimulator,maccatalyst -iosversion=17.0 -trimpath -ldflags="-s -w" -o "$OUT" ./mobile
echo "Fertig: $OUT ($(du -sh "$OUT" | cut -f1))"
