# ADR 0003: Server, iOS- und macOS-App gleich halten

- **Status:** Angenommen (Entscheidung des Betreuers, 2026-12-10)
- **Datum:** 2026-12-10
- **Version zum Zeitpunkt:** Kern 2.15.0, iOS-App 1.3.0
- **Betrifft:** `core/`, `mobile/`, `core/web/`, `ios/`, Bauabläufe (`.github/workflows/`)
- **Baut auf:** [ADR 0002](0002-server-und-app-version.md) (ein Repository, gemeinsamer Go-Kern, Wiedergabe-Art nach Plattform)

## Kontext

Es gibt drei Ausgaben von SA30 Remote:

| | Oberfläche | Kern |
|---|---|---|
| Server (Docker, Raspberry Pi, PC) | Weboberfläche (`core/web/index.html`) | Go, Programmdatei |
| iOS / iPadOS | SwiftUI (`ios/`) | Go, in der App (`SA30Core.xcframework`) |
| macOS | SwiftUI (dieselbe App per Mac Catalyst) | Go, in der App |

Die iOS-App war bis 1.2.5 ein eigener Nachbau in Swift und lag auf dem Stand der Server-Version 2.5.2, während der Server
bis 2.14 weiterwuchs (eigene Musik, Player, viele Geräte-Eigenheiten). Genau das soll nicht wieder passieren.
Seit 2.15.0 / iOS 1.3.0 nutzt die App den gemeinsamen Go-Kern. Doppelt bleibt nur die Oberfläche (HTML und SwiftUI),
weil eine native App mit Liquid Glass gewünscht ist.

## Entscheidung: sieben Regeln

### 1. Logik nur im Go-Kern

Alles, was mit dem SA30, dem Webradio, den Musikservern oder dem Player zu tun hat, steht nur in `core/`.
Swift und die Weboberfläche zeigen an und schicken Befehle. Ein Fehler im Verhalten des Geräts wird im Kern behoben,
nie in einer Oberfläche.

**Prüfung im Bauablauf:** Der Bau schlägt fehl, wenn im Swift-Code eigener Geräte- oder Netzwerkcode auftaucht
(z. B. `NWConnection`, `import Network`, Port 50000, SOAP/UPnP-Aufrufe, radio-browser.info).

### 2. Eine Schnittstelle für alle Oberflächen

Web, iOS und macOS sprechen dieselbe HTTP-Schnittstelle des Kerns (`/api/…`, `/events`). Sie wird in `docs/api.md` beschrieben.
Neue Funktionen bekommen zuerst ihre Schnittstelle im Kern, dann die Oberflächen.

**Prüfung im Bauablauf:** Ein Test im Kern legt die Liste aller Zustandsschlüssel fest (z. B. `docs/state-keys.txt`).
Der Bau prüft, dass die Swift-App jeden Schlüssel verarbeitet. Kommt im Kern ein Schlüssel dazu, ist der Bau rot,
bis die App ihn kennt oder er dort ausdrücklich als „nur Web“ vermerkt ist.

### 3. Funktionsliste pro Plattform

`docs/features.md` führt jede Funktion mit den Spalten Web, iOS und macOS. Eine Funktion gilt erst als fertig, wenn sie
überall vorhanden ist oder ausdrücklich „nur Server“ (bzw. „nur App“) dasteht, mit Grund.

### 4. Unterschiede meldet der Kern

Was eine Ausgabe kann oder nicht kann (z. B. Playlist-Player, Passwortschutz, Gerätesuche per Multicast), meldet der Kern
im Zustand. Die Oberflächen richten sich danach und haben keine eigenen Regeln nach dem Muster „wenn iOS, dann …“.
Unterschiede in der Logik entstehen nur im Kern (Build-Tags oder Einstellungen in `mobile/`).

### 5. Alles wird bei jedem Push gebaut (geändert am 19.12.2026, siehe Nachtrag)

Bei jedem Push laufen: Go-Tests mit Race-Detector, `gofmt`/`vet`, Server-Programmdateien für alle Systeme,
Kern als `SA30Core.xcframework`, iOS- und macOS-App samt Tests. Nach `main` kommt nur, was überall grün ist.

### 6. Versionen

- Eine Versionsnummer für den Kern (`core.Version`, SemVer), bei jeder Änderung erhöht.
- Die Apps haben eigene App-Store-Nummern (`MARKETING_VERSION`), zeigen aber immer die Kernversion mit an (Diagnose, Einstellungen → Gerät).
- Ein gemeinsames `CHANGELOG.md`; jeder Eintrag nennt, welche Ausgabe betroffen ist (Server, iOS, macOS oder alle).

### 7. Texte

Heute gibt es zwei Wörterbücher (`const L` in `core/web/index.html`, `L10n.swift` in der App). Sie werden ins gemeinsame
Wörterbuch des Kerns überführt (JSON in `core/`), aus dem beide Oberflächen lesen. Zuerst Fehlermeldungen und Hinweise,
also Texte, die mit dem Gerät zu tun haben; reine Oberflächentexte nach und nach. Neue Texte immer in Deutsch und Englisch.

## Folgen

- Doppelt bleibt nur die Oberfläche (HTML und SwiftUI). Regel 2 und 3 machen sichtbar, wenn dort etwas fehlt.
- Jede neue Funktion braucht etwas mehr Disziplin (Schnittstelle zuerst, Funktionsliste pflegen), dafür laufen die Ausgaben nicht auseinander.
- Linux und Windows haben keine eigene App (SwiftUI gibt es nur bei Apple); dort bleibt die Server-Programmdatei mit Browser.

## Umsetzung

1. ✓ macOS-Ausgabe (Mac Catalyst, `gomobile -target=…,maccatalyst`): iOS-App 1.4.0. ✓ Prüfungen aus Regel 1 und 2
   (2.15.1): `tools/check-platforms.py` im Workflow „Test“, Schlüsselliste `core/statekeys.txt` (statt `docs/state-keys.txt`,
   weil der Kern sie in den Tests einbettet), Prüfung in `core/statekeys_test.go`.
2. ✓ `docs/api.md` und `docs/features.md` (2.15.1).
3. Fähigkeiten im Zustand (Regel 4), sobald es die erste echte Abweichung gibt (Playlist-Player).
4. Gemeinsames Wörterbuch (Regel 7), beginnend mit den Fehlercodes.

## Nachtrag 2.17.0

Die App zeigt die Weboberfläche des Kerns (ADR 0002, Nachtrag 2.17.0). Regel 2 (Zustandsschlüssel in Swift) entfällt:
`core/statekeys.txt` bleibt als Liste mit Bedeutung (Go-Tests prüfen sie weiter), die Spalte „alle | web“ ist ohne Wirkung.
`tools/check-platforms.py` prüft stattdessen, dass App und Kern dieselbe Version tragen. Regel 6 (eigene App-Nummern) entfällt ebenso.

## Nachtrag 19.12.2026: Regel 5 aus Kostengründen geändert

Die GitHub-Actions-Läufe haben im Dezember 2026 das Freikontingent aufgebraucht, vor allem die macOS-Läufe für iOS/Mac
bei jedem Push, auch auf Arbeitszweigen (macOS-Minuten zählen zehnfach). Entscheidung des Nutzers: **Kein Workflow startet mehr
automatisch.** „Test“, „iOS“ und „iOS-Bildschirmfotos“ laufen nur noch von Hand (Run workflow). „Release“ läuft weiter, wenn ein
Release veröffentlicht wird.

Neue Regel 5: Vor jedem Push nach `main` wird lokal geprüft: `gofmt`, `go vet`, `go test -race ./...`,
`python3 tools/check-platforms.py` und `./build.sh` (alle Systeme). Kern und Apps (xcframework, iOS, macOS) werden von Hand
gebaut: per Workflow „iOS“ vor einem Release oder nach Änderungen an `ios/`/`mobile/`, sonst lokal in Xcode.
Die Regeln 1–4 und 7 gelten unverändert. Ihre Prüfungen laufen jetzt aber nur noch, wenn jemand sie startet.
