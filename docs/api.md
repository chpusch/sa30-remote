# HTTP-Schnittstelle des Kerns

Eine Schnittstelle für alle Oberflächen (ADR 0003, Regel 2): Die Weboberfläche (`core/web/index.html`), die iOS-App und
die Mac-App (`ios/SA30Remote/Network/Core.swift`) und Skripte (curl, Home Assistant) sprechen dieselben Routen.
Neue Funktionen bekommen zuerst hier ihre Route, dann die Oberflächen.

- **Server-Version:** `http://<Rechner>:8030`, optional Basic Auth (`SA30_USER`/`SA30_PASSWORD`).
- **App:** Der Kern läuft in der App auf `127.0.0.1:<Zufallsport>` mit Zufallspasswort (`mobile.Start`, `mobile.AuthHeader`).

## Allgemeines

- **POST** nur mit `Content-Type: application/json` (CSRF-Schutz). `Sec-Fetch-Site` muss, falls gesendet, `same-origin`
  oder `none` sein, `Origin` muss, falls gesendet, zum `Host` passen. Sonst 403. Kein CORS/OPTIONS.
- **Erfolg:** `{"ok": true}` (Befehle) oder das jeweilige JSON.
- **Fehler:** `{"error": "<deutscher Text>", "code": "<Code>", "detail": "<Einzelheiten>"}`, Status 400 (`bad_request`,
  `invalid_url`) oder 502 (Gerät/Netz, z. B. `not_connected`, `music_dns`, `music_tls`, `music_timeout`, `music_login`).
  Die Oberflächen übersetzen den `code`, der Text ist für Skripte.
- **Nutzung:** `/api/*`, `/events` und POST zählen als Nutzung (Ruhemodus: ohne Nutzung trennt der Kern nach
  `SA30_IDLE_DISCONNECT`, in der App nach 3 s). `GET /`, `/healthz` und Icons zählen nicht.

## Zustand

| Route | |
|---|---|
| `GET /api/state` | ganzer Zustand als JSON-Objekt |
| `GET /events` | Server-Sent Events: zuerst der ganze Zustand, danach nur geänderte Schlüssel (`data: {…}`), Ping alle 5 s |

Alle Schlüssel mit Bedeutung stehen in [`core/statekeys.txt`](../core/statekeys.txt). Die Go-Tests brechen ab, wenn
der Kern einen Schlüssel setzt, der dort fehlt; `tools/check-platforms.py` prüft, dass die App jeden Schlüssel mit
„alle“ verarbeitet. Achtung: `version` ist die Firmware des SA30, die Version des Kerns heißt `app_version`.

## Verstärker

| Route | Inhalt |
|---|---|
| `GET /api/scan?net=192.168.1.0` | Geräte mit offenem Port 50000 im /24 von Verstärker, Browser und `net` (nur privat, bis /22); Header `X-SA30-Scanned` |
| `POST /api/connect` | `{"ip": "192.168.1.20"}` – Verstärker wählen (wird gespeichert) |
| `POST /api/cmd` | `{"action": "…", "value": …}`, siehe unten |
| `GET /api/diag?lang=de\|en` | Diagnose als Text (Rohbytes je Befehl, Ereignisse, UPnP, Musikserver) |

Aktionen für `/api/cmd`:

| `action` | `value` | |
|---|---|---|
| `power` | `"on"`, `"off"`, sonst Umschalten | |
| `volume` | 0–99 | begrenzt auf Max.-Lautstärke (auf NET/USB zusätzlich Streaming-Grenze) |
| `volup`, `voldown` | – | ein Schritt |
| `mute` | `"on"`, `"off"`, sonst Umschalten | |
| `input` | Eingangscode | siehe `inputs` in `core/protocol.go` |
| `balance` | −12…12 | |
| `brightness` 0–2, `dac` 0–6, `phono` 0–1, `autoshutdown` 0–5, `maxvol` 0–99, `maxvol_stream` 0–99 | Zahl | danach wird der Wert neu abgefragt |
| `roomeq` | 0 = aus, 1–6 = Profil | Dirac, mit Ausweichwegen (`setRoomEQ`) |
| `eq_read` | – | Dirac auslesen (DIRAC-Taste, dann abfragen) |
| `direct` | `"on"`, `"off"` | nur an analogen Eingängen, sonst 400 |
| `transport` | `play`, `pause`, `stop`, `next`, `prev` | RC5 an den SA30 (NET/USB) |
| `refresh` | – | alles neu abfragen |

## Webradio

| Route | Inhalt |
|---|---|
| `GET /api/radio/search?q=…&country=DE` | Sender von radio-browser.info (ohne `q`: beliebteste im Land) |
| `POST /api/radio/play` | `{"station": {"name", "url", "favicon"}}` – einschalten, NET/USB, per UPnP abspielen |
| `POST /api/radio/stop` | Wiedergabe beenden |

## Eigene Musik

| Route | Inhalt |
|---|---|
| `GET /api/music/setup` | eingerichteter Musikserver (ohne Zugangsdaten) |
| `POST /api/music/setup/check` | `{"url", "kind"}` – Server erkennen (Jellyfin, Navidrome/Subsonic) |
| `POST /api/music/setup/discover` | `{"ip"}` – UPnP/DLNA-Medienserver suchen |
| `POST /api/music/setup` | einrichten (Anmeldung, Adresse für den SA30), prüft mit einer Bibliotheksabfrage |
| `POST /api/music/setup/remove` | abmelden und entfernen |
| `GET /api/music/browse?view=home\|albums\|artists\|playlists\|folder\|search\|album\|artist\|playlist&id=&q=&sort=&start=&limit=` | Bibliothek |
| `GET /api/music/cover/<id>?s=<Größe>` | Cover (der Kern holt es mit Zugangsdaten) |
| `GET /api/music/queue` | Warteschlange (bei Änderung von `player.rev` neu holen) |
| `POST /api/music/play` | `{"kind": "album\|playlist\|artist\|track", "id", "start"\|"start_id", "shuffle", "mode": "now\|next\|append"}` |
| `POST /api/music/control` | `{"action": "toggle\|play\|pause\|next\|prev\|seek\|jump\|remove\|clear\|stop\|repeat", "value"}` |

Der Zustand `player` meldet mit `mode`, wie gespielt wird: `queue` (Server: Warteschlange im Kern, Titel einzeln an den SA30) oder
`playlist` (App: der SA30 bekommt eine Playlist und spielt allein weiter, ADR 0002). Die Routen sind in beiden Fällen gleich.

## Nur Server

| Route | |
|---|---|
| `GET /` | Weboberfläche (`no-store`, Platzhalter `__SA30_BUILD__`) |
| `GET /healthz` | Docker-Healthcheck, ohne Passwortschutz |
| `/manifest.webmanifest`, `/icon.svg`, `/icon-192.png` (= `/apple-touch-icon.png`) | App-Symbol für den Browser |
| `NOTIFY /upnp/event/<Token>` | UPnP-Ereignisse des SA30 (ohne Passwortschutz, Token + SID geprüft) |
