# ADR 0002: Entwicklung von Server- und App-Version

- **Status:** Angenommen: **Option 2** (Entscheidung des Betreuers, 2026-12-10)
- **Datum:** 2026-12-05
- **Version zum Zeitpunkt:** 2.13.0
- **Betrifft:** Aufbau des Repositorys, `player.go`, eine mögliche iOS-App und eine Desktop-App (macOS, Linux, Windows)
- **Baut auf:** [ADR 0001](0001-warteschlange-im-sa30.md) (Option A = Server-Warteschlange angenommen, Option C = App ohne Server mit DIDL_S-Playlist als Bauplan)

## Kontext

SA30 Remote gibt es heute als **Server-Version** (Go, eine Programmdatei; Docker, Raspberry Pi, PC). Sie führt die Warteschlange selbst und übergibt dem SA30 Titel für Titel.
Später soll es zusätzlich eine **App-Version** für iOS und den Desktop geben, die ohne dauerhaft laufenden Server auskommt: Sie übergibt dem SA30 eine DIDL_S-Playlist,
die er selbst abspielt (am Gerät bestätigt, siehe ADR 0001).

Frage: Entwickeln wir beides getrennt (eigene Branches, eigener Code) oder gemeinsam, und wie wird entschieden, ob mit oder ohne Server gespielt wird?

Wert des bestehenden Codes: Die Eigenheiten des SA30 (Steuerprotokoll, Dirac je Eingang, Ein/Aus per RC5, Grenzen der Streaming-Lautstärke, Standby-Werte)
und die Anbindung von Jellyfin, Navidrome/Subsonic und UPnP/DLNA wurden am echten Gerät erarbeitet. Das sind mehrere tausend Zeilen Go mit vielen Sonderfällen.

## Optionen

### 1 – Getrennte Branches bzw. getrennter Swift-Code

- **Pro:** native App ohne Abhängigkeit von Go.
- **Contra:** Protokoll, Dirac-Logik und Musikserver-Anbindung doppelt; jede Korrektur zweimal; Branches laufen auseinander; Eigenheiten des Geräts müssten in Swift neu gefunden werden.

### 2 – Ein Repository, ein gemeinsamer Go-Kern, zwei Wiedergabe-Arten (bevorzugt)

- **Ein Hauptzweig (`main`)**, kurze Feature-Branches, schnell zurückführen (wie bisher). Die Apple-App kommt später als Ordner dazu (z. B. `apple/`), mit eigener CI.
- **Go-Kern wiederverwenden:** per `gomobile bind` als Bibliothek (`.xcframework`) für iOS. Auf dem Desktop ist kein `gomobile` nötig: Dort läuft die normale Go-Programmdatei.
  - Einfachste Variante: Die App zeigt die vorhandene Weboberfläche in einem WebView; der Go-Kern läuft in der App auf `127.0.0.1` (nur im Vordergrund nötig).
    Eine Oberfläche, ein Kern, eine Codebasis.
  - Alternative: eigene SwiftUI-Oberfläche auf demselben Go-Kern (nativer, mehr Arbeit).
- **Zwei Wiedergabe-Arten im selben Kern**, der Player wird eine Schnittstelle mit zwei Umsetzungen:
  - *Server-Warteschlange* (heute, ADR 0001 Option A): Server läuft dauerhaft, mehrere Geräte sehen dasselbe, Wiederholen, beliebige Änderungen.
  - *Playlist im SA30* (ADR 0001 Option C): App übergibt eine DIDL_S-Playlist und darf danach schlafen; Vor/Zurück an der Fernbedienung wirken auf ganze Titel.
  - Welche Art gilt, legt der **Build/die Plattform** fest (Docker/Pi/Heimserver = Server-Warteschlange, iOS-App und Desktop-App = Playlist), kein Schalter für den Nutzer.
    Umsetzung über **Go-Build-Tags** (z. B. `player_queue.go` / `player_playlist.go`), Grundlage für den Playlist-Player ist der Code des Playlist-Tests (Stand `fe77c72`, 2.13.1).
- **Server bevorzugen, wenn vorhanden:** Die App sucht beim Start im Heimnetz eine laufende Server-Version. Gefunden → sie nutzt diese als Fernbedienung
  (volle Funktionen, gemeinsame Warteschlange). Nicht gefunden → eigenständig mit Playlist.
- **Pro:** eine Codebasis; Erkenntnisse über das Gerät gelten überall; Simulatoren (`tools/sim/`) und Tests für beide nutzbar; jeder Haushalt bekommt automatisch das Beste, was er hat.
- **Contra / offen:**
  - `gomobile` mit unserem Code (Netzwerk, `go:embed`, Hintergrund-Goroutinen) ist **ungeprüft** → kleiner Probebau nötig.
  - App-Größe (Go-Laufzeit, grob 10–20 MB) und Speicher auf iOS.
  - App-Store-Prüfung: Weboberfläche in einer App wird teils kritisch gesehen; bei einer echten Fernbedienung mit eigener Funktion meist unproblematisch, ohne Garantie.
  - Erkennen einer Server-Version im Netz (z. B. per mDNS/Bonjour-Anzeige des Servers) muss neu gebaut werden.
  - iOS-Berechtigung „Lokales Netzwerk“, Mini-HTTP-Server nur beim Übergeben (Bauplan in ADR 0001).

## Vorschlag

1. **Option 2:** ein Repository, ein Hauptzweig, gemeinsamer Go-Kern, Wiedergabe-Art nach Plattform, App nutzt eine vorhandene Server-Version.
2. **Reihenfolge:** zuerst die Server-Version veröffentlichen (erster Release), dann die App.
3. **Vorbereitung im Server, ohne Verhaltensänderung:** Player hinter eine Schnittstelle legen, sobald die App konkret wird (nicht vorher, um den gut laufenden Player nicht ohne Not umzubauen).
4. **Erster Schritt für die App:** Probebau mit `gomobile` (Kern + WebView auf iOS), Ergebnis als Nachtrag hier.

## Folgen

- Keine Änderung für heutige Nutzer.
- Neue Funktionen werden so gebaut, dass sie nicht vom dauerhaft laufenden Server abhängen, wo das ohne Mehraufwand geht (z. B. keine Zustände nur im Server, die eine App nicht nachbilden könnte, ohne Not).
- Wird Option 2 angenommen, bekommt dieses ADR den Status „Angenommen“; Ergebnisse des Probebaus werden hier ergänzt.

## Entscheidung

Option 2 angenommen (Betreuer, 2026-12-10): ein Repository, ein Hauptzweig, gemeinsamer Go-Kern; der Player entscheidet nach Plattform
(Server-Version = Server-Warteschlange, iOS-App und Desktop-App = DIDL_S-Playlist im SA30); eine gefundene Server-Version hat in der App Vorrang.
Vorerst wird nichts umgebaut. Reihenfolge: erster Release der Server-Version, danach Probebau mit `gomobile`; die Player-Schnittstelle erst, wenn die App konkret wird.

### Nachtrag 2026-12-10: Desktop-App spielt per Playlist

Kurz erwogen war „Desktop = Server-Warteschlange“. **Verworfen** (Entscheidung des Betreuers): Schläft der Rechner (Laptop zugeklappt) oder wird das Programm beendet,
endet die Musik nach dem aktuellen (bzw. dem schon vorab übergebenen) Titel. Ziel ist: **am Rechner starten und einfach weiterhören.**

- **Desktop-App (macOS, Linux, Windows) nutzt den Playlist-Player wie die iOS-App.** Beim Start einer Wiedergabe bekommt der SA30 die ganze Liste als DIDL_S-Playlist
  (bis 1000 Titel am Gerät bestätigt) und spielt sie selbst zu Ende, auch wenn der Rechner danach schläft.
- **Solange die App läuft, ergänzt sie,** was der SA30 allein nicht kann: Änderungen der Warteschlange (als Nächstes, Entfernen) als neue Liste **am Titelende** (unauffällig, Test 2.12.6);
  Wiederholen, indem sie am Listenende die Liste erneut übergibt; Anzeige auf allen Geräten aus `GetPositionInfo`.
- **Schläft die App:** Der SA30 spielt die zuletzt übergebene Liste zu Ende. Beim Aufwachen liest die App den Stand („Track n/N“, Metadaten-Trick) und macht weiter.
- **Erreichbarkeit:** Der SA30 holt die Playlist-Datei beim Übergeben von der IP des Rechners (eigener HTTP-Server, wie im Playlist-Test). Auf dem Desktop im selben Heimnetz unkritisch
  (IP aus der Verbindung zum SA30, wie `LocalAddr` bei den UPnP-Ereignissen); Firewall-Abfrage beim ersten Start (macOS/Windows).
- **Nicht gewählt:** Server-Warteschlange und erst beim Einschlafen eine Playlist übergeben. Die Meldung „Rechner schläft gleich“ ist knapp und nicht verlässlich
  (zugeklappt, Akku leer, Absturz), braucht je System eigenen Code (macOS AppKit, Linux D-Bus) und der SA30 muss die Datei in genau diesem Moment noch abholen.
- **Heute:** `build.sh` baut schon Programmdateien für macOS, Linux und Windows. Das ist die Server-Version (im Terminal gestartet, Browser öffnet sich) und bleibt bei der Server-Warteschlange.
  Die Desktop-App wird ein eigener Build (Build-Tag) mit Playlist-Player, Symbol in Menüleiste/Infobereich, Autostart, ohne Terminal, unter macOS als `.app`.

Damit gibt es genau **zwei Wiedergabe-Arten:** Server-Warteschlange (Heimserver: Docker, Pi) und Playlist im SA30 (iOS-App und Desktop-App). Eine gefundene Server-Version hat in beiden Apps Vorrang.

## Umsetzung (2.16.0, 2026-12-10)

- **Playlist-Player im Kern** (`core/player_playlist.go`): gleiche Schnittstelle und gleicher Zustand wie die Server-Warteschlange (`/api/music/*`,
  Zustand `player`, zusätzlich `player.mode` = `queue` | `playlist`, ADR 0003 Regel 4). Die Oberflächen brauchen keinen eigenen Code.
- **Statt Build-Tags eine Einstellung** `Config.Playlist`, die `mobile.Start` setzt. Grund: Beide Wiedergabe-Arten werden im selben Testlauf geprüft,
  und die Server-Programmdatei könnte sie später per Schalter anbieten (Desktop ohne App). Der Nutzer wählt weiterhin nichts.
- Ablauf: Playlist mit bis zu 100 Titeln ab dem gewählten Titel (mit Wiederholen von vorn weiter), Datei über einen kleinen eigenen HTTP-Dienst auf der IP
  zum SA30 (Zufallstoken, nur aktuelle und vorige Liste abrufbar), Titel 1 vorher einzeln (Medientyp), `Play` mit 701 = spielt schon.
  Weiter/Zurück/Springen innerhalb der Liste per `Seek TRACK_NR`, Spulen per `REL_TIME`. Änderungen an der Warteschlange und das nahende Listenende
  → neue Liste beim nächsten Titelwechsel (Abfrage dann alle 0,4 s). Nach dem Aufwachen: `Track n` → Titel der Warteschlange (per ID).
- Mit den Simulatoren geprüft (Start, Weiter, Springen, Zurück, Einreihen, Wiederholen, Schlafen über das Listenende hinaus, Stopp am Gerät).
  **Am echten SA30 noch ungetestet** in dieser Form (die Bausteine sind aus dem Playlist-Test 2.12.x bestätigt).
- **Offen:** Oberfläche für eigene Musik in der SwiftUI-App (Backlog); Server-Version im Heimnetz bevorzugen; Desktop-App für Linux/Windows.

## Nachtrag 2.17.0 (2026-12-10, Entscheidung des Nutzers): App zeigt die Weboberfläche

- **Anlass:** Die SwiftUI-Oberfläche (bis App 1.5.0) lief der Weboberfläche weit hinterher (keine Mediathek, kein Player,
  kein Assistent, eigene Versionsnummer) und war in der Bedienung spürbar träger als die Weboberfläche im Browser.
- **Entscheidung:** „Mittelweg“. Die App startet den Kern wie bisher und zeigt dessen Weboberfläche im WKWebView
  (die in Abschnitt 1 genannte „einfachste Variante“). Nativ bleiben: Einführung vor der Systemabfrage zum lokalen Netzwerk,
  Hülle (Links in Safari, Haptik, Hintergrund, kein Zoomen/Gummiband, Zurück-Wischgeste). Eine Oberfläche, eine Version:
  `MARKETING_VERSION` = `core.Version` (geprüft von `tools/check-platforms.py`).
- **Technik:** Kern auf festem Port `127.0.0.1:38030` (gleiche Origin → localStorage bleibt), sonst Zufallsport; Zugang per Cookie
  `sa30app` (= Zufallspasswort, `Config.AuthCookie`), weil EventSource keinen Header schicken kann.
- **App Store (Richtlinie 4.2):** Hybrid-Apps werden angenommen, reine Webseiten-Hüllen nicht. Hier läuft ein eigener Steuerkern im Gerät,
  der im Browser nicht möglich wäre. Risiko mittel; Gegenmittel: Vorführmodus für die Prüfung (geplant im Kern), Prüfnotizen mit Video,
  keine Webseiten-Merkmale. Bei Ablehnung einzelne Bildschirme gezielt nativ nachrüsten.
