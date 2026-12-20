# SA30 Remote

**Deutsch** · [English](README.md)

Inoffizielle Web-Fernbedienung für den **Arcam SA30** Vollverstärker – Lautstärke, Eingänge, Dirac, DAC-Filter, Webradio und mehr, im Browser auf Handy, Tablet und Desktop. Ein kleines Programm im Heimnetz, ohne Cloud, ohne Konto.

> **Inoffizielles Projekt.** Nicht mit Arcam, Harman oder Dirac verbunden. **Nutzung auf eigene Gefahr**, siehe [Haftungsausschluss](#haftungsausschluss).

<p align="center">
  <img src="docs/screenshots/desktop.png" alt="SA30 Remote auf dem Desktop" width="100%">
</p>
<p align="center">
  <img src="docs/screenshots/handy.png" alt="Lautstärke auf dem Handy" width="24%">
  <img src="docs/screenshots/handy-radio.png" alt="Webradio auf dem Handy" width="24%">
  <img src="docs/screenshots/handy-einstellungen.png" alt="Einstellungen auf dem Handy" width="24%">
  <img src="docs/screenshots/handy-hinweis.png" alt="Hinweis beim ersten Start" width="24%">
</p>
<p align="center">
  <img src="docs/screenshots/handy-musik.png" alt="Musikbibliothek auf dem Handy" width="24%">
  <img src="docs/screenshots/handy-album.png" alt="Album und Mini-Player auf dem Handy" width="24%">
</p>

## Funktionen

- Lautstärke-Drehregler mit Schutz: nur am Griff ziehen, kein Mausrad, keine Tasten (siehe [Sicher bei der Lautstärke](#sicher-bei-der-lautstärke)), Stumm, Ein/Aus
- Eingänge wählen, ausblenden und umbenennen (pro Browser gespeichert)
- „Läuft gerade“ inkl. Play/Pause/Weiter bei NET/USB
- Webradio über UPnP: Sendersuche (radio-browser.info), bis zu 6 Favoriten pro Gerät
- Eigene Musikbibliothek aus **Jellyfin**, **Navidrome/Subsonic** oder einem **UPnP/DLNA-Medienserver** (MinimServer, NAS …), eingerichtet in der App: Alben, Interpreten, Playlists, Suche, Warteschlange, lückenlos, wo der SA30 es kann. Der SA30 holt die Dateien selbst (siehe [Eigene Musik](#eigene-musik-jellyfin-navidrome-upnpdlna))
- Balance, Dirac-Raumkorrektur, DAC-Filter, Analog Direct
- Einstellungen: Display, Phono MM/MC, Auto-Standby, Maximallautstärke, Geräteinfo, Diagnose
- Deutsch und Englisch: folgt der Browser-Sprache, umstellbar unter Einstellungen → Sprache
- Als App zum Home-Bildschirm hinzufügbar (iOS/Android)
- Zeigt an, wenn der Verstärker nicht erreichbar ist, und lässt ihn in den Standby gehen, wenn niemand die App offen hat

Getestet mit einem SA30 mit Firmware 1.72. Andere Arcam-Geräte mit ähnlichem Protokoll könnten teilweise funktionieren, sind aber nicht getestet.

## Erster Start

Ein kurzer Assistent führt auf jedem neuen Handy oder Browser durch die Einrichtung: **1** Hinweise und Haftungsausschluss, **2** Verstärker verbinden (wird im Netz gesucht, oder IP eingeben), **3** optional: bis zu 6 Webradio-Sender wählen, **4** optional: Jellyfin-Server verbinden. Unter Einstellungen → Einrichtung lässt er sich erneut starten. Eine Konfigurationsdatei ist nicht nötig.

## App oder Server?

SA30 Remote gibt es in zwei Formen. Beide haben denselben Kern und dieselbe Oberfläche.

| | App (Mac) | Server (Linux, Docker) |
|---|---|---|
| Was es ist | eine App auf einem Gerät | ein kleines Programm auf einem Rechner im Heimnetz |
| Wer steuert den SA30 | dieses Gerät selbst | jedes Handy, Tablet oder jeder Rechner im Heimnetz, im Browser |
| Installation auf Handy/Tablet | keine (App für iPhone/iPad in Arbeit) | keine: `http://<rechner-ip>:8030` öffnen oder den QR-Code beim Start scannen |
| Läuft, solange | die App offen ist | der Rechner an ist (als Systemdienst oder Container: rund um die Uhr) |
| Musikwiedergabe | der SA30 spielt selbst eine Playlist ab, damit die Musik weiterlaufen kann, wenn der Mac schläft | der Server führt die Warteschlange und übergibt dem SA30 Titel für Titel |

Faustregel: Für den eigenen Schreibtisch reicht die Mac-App. Soll die ganze Familie vom Handy aus steuern, läuft der Server auf einem Rechner, der immer an ist (Raspberry Pi, NAS, Heimserver).

Die Mac-App hängt an jedem [Release](https://github.com/chpusch/sa30-remote/releases) als `SA30Remote-mac.zip`. Die Programmdatei für macOS (unten) ist die Server-Version und wird im Terminal gestartet.

## Zwei Wege, den Server zu betreiben

| | Programmdatei (ohne Docker) | Docker Compose |
|---|---|---|
| Voraussetzung | nichts (eine Datei, ca. 7 MB) | Docker + Git |
| Einrichtung | Datei bauen bzw. herunterladen und starten | Repo klonen, Container bauen (Image ca. 11 MB) |
| Dauerbetrieb | per Systemdienst (siehe unten) | automatisch (`restart: unless-stopped`) |
| Läuft auf | Linux, Raspberry Pi (ab ARMv6), Mac (Intel/Apple), NAS | Homeserver mit Docker/Portainer, Traefik |

SA30 Remote ist in **Go** geschrieben und kommt ohne fremde Pakete aus. Die Oberfläche ist in die Programmdatei eingebaut. Der Rechner muss im **selben Heimnetz** wie der SA30 stehen.

## Programmdatei (ohne Docker)

**Download:** fertige Programmdateien gibt es unter [Releases](https://github.com/chpusch/sa30-remote/releases) (mit Prüfsummen in `SHA256SUMS.txt`).

Oder selbst bauen (braucht [Go](https://go.dev/dl/) 1.23 oder neuer, nur zum Bauen):

```bash
git clone https://github.com/chpusch/sa30-remote.git
cd sa30-remote
./build.sh            # Ergebnis in dist/, z. B. sa30remote-linux-arm64 für den Raspberry Pi
```

| Datei | System |
|---|---|
| `sa30remote-linux-amd64` | Linux-PC/Server, viele NAS (Intel/AMD) |
| `sa30remote-linux-arm64` | Raspberry Pi 3/4/5 mit 64-Bit-System, ARM-NAS |
| `sa30remote-linux-armv7` / `-armv6` | ältere Raspberry Pi / 32-Bit-System |
| `sa30remote-darwin-arm64` / `-amd64` | Mac mit Apple-Chip / Intel |

Starten: unter macOS einfach die Datei doppelklicken, oder im Terminal:

```bash
./sa30remote-linux-arm64 --host 192.168.1.50      # IP des SA30, oder ohne --host: in der App suchen
```

**Was man sieht:** Es öffnet sich ein Konsolen- bzw. Terminalfenster, das offen bleibt, solange SA30 Remote läuft. Darin stehen:
- die Adresse auf diesem Rechner (`http://localhost:8030`) und für Handy oder Tablet (z. B. `http://192.168.1.20:8030`),
- ein **QR-Code**: mit der Handy-Kamera scannen, dann öffnet sich die App auf dem Handy,
- Hinweise zu Firewall und Passwort (siehe [Sicherheit](#sicherheit)).

Außerdem **öffnet sich die App automatisch im Standardbrowser**. Ein Symbol in Menüleiste oder Taskleiste gibt es nicht: **Fenster schließen beendet SA30 Remote.** Wer das Programm ein zweites Mal startet, bekommt nur den Browser wieder geöffnet. Die gewählte Verstärker-IP wird in `~/.sa30remote.json` gespeichert.

**Firewall-Frage beim ersten Start:** macOS (falls dessen Firewall an ist) fragt, ob SA30 Remote eingehende Verbindungen annehmen darf. **Nur für private Netzwerke erlauben.** Ohne Erlaubnis läuft die App nur auf diesem Rechner, nicht auf dem Handy.

**Optionen:**
- `--host` (IP des SA30), `--port` (Standard 8030), `--version`
- `--local`: nur auf diesem Rechner erreichbar, nicht vom Handy (wie `SA30_LOCAL=1`)
- `--no-browser`: Browser beim Start nicht öffnen

Alle Umgebungsvariablen aus der Tabelle weiter unten funktionieren genauso, z. B.:

```bash
SA30_PASSWORD=geheim ./sa30remote-linux-arm64
```

**Mac:** Eine aus dem Internet geladene Datei blockiert macOS beim ersten Start („nicht verifizierter Entwickler“). Freigeben mit `xattr -d com.apple.quarantine sa30remote-darwin-arm64` oder per Rechtsklick → Öffnen. Selbst gebaute Dateien sind nicht betroffen.

**Windows:** Eine fertige Datei gibt es nicht (ungetestet). Selbst bauen geht mit `GOOS=windows go build .`, ohne Gewähr.

### Dauerhaft im Hintergrund (Linux / Raspberry Pi mit systemd)

Ohne Systemdienst stoppt der Server, sobald das Terminal geschlossen wird. So läuft er dauerhaft und startet nach einem Neustart automatisch:

```bash
sudo install -m 755 dist/sa30remote-linux-arm64 /usr/local/bin/sa30remote

sudo tee /etc/systemd/system/sa30remote.service >/dev/null <<'UNIT'
[Unit]
Description=SA30 Remote
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/sa30remote
Environment=SA30_HOST=192.168.1.50
Environment=SA30_CONFIG=/var/lib/sa30remote/sa30remote.json
DynamicUser=yes
StateDirectory=sa30remote
Restart=always

[Install]
WantedBy=multi-user.target
UNIT

sudo systemctl daemon-reload
sudo systemctl enable --now sa30remote
```

Status und Protokoll: `systemctl status sa30remote` bzw. `journalctl -u sa30remote -f`.

### Updates (ohne Docker)

Neue Programmdatei bauen bzw. herunterladen, ersetzen und neu starten, z. B. `sudo systemctl restart sa30remote`. Offene Browser laden die neue Version danach automatisch.

## Installation mit Docker Compose (zu Hause)

**Voraussetzung:** ein Linux-Rechner im **selben Heimnetz** wie der SA30 (Homeserver, NAS, Raspberry Pi) mit Docker und Git.
Ein Cloud-Server kann den Verstärker nicht erreichen. Docker Desktop auf Mac/Windows ist ungeeignet (kein echtes Host-Netzwerk).

```bash
git clone https://github.com/chpusch/sa30-remote.git
cd sa30-remote
cp .env.example .env      # optional, nur wenn du etwas ändern willst
docker compose up -d --build
```

Danach im Browser **`http://<rechner-ip>:8030`** öffnen. Auf dem Handy über „Zum Home-Bildschirm“ als App ablegen.

### Einstellungen (`.env`)

**Pflicht ist nichts.** Ohne `.env` läuft SA30 Remote mit sinnvollen Standardwerten: Den Verstärker findest du im Einrichtungsassistenten, den Musikserver richtest du in der App ein. Die Datei brauchst du nur, wenn du etwas ändern willst.

**Häufig genutzt**

| Variable | Wofür | Standard |
|---|---|---|
| `SA30_PASSWORD` | Passwortschutz (Anmeldung im Browser). **Empfohlen**, wenn die Seite von außerhalb des Heimnetzes erreichbar ist. | aus |
| `SA30_USER` | Benutzername dazu | `sa30` |
| `SA30_HOST` | IP des Verstärkers, statt ihn in der App zu suchen | in der App wählen |
| `SA30_PORT` | Port der Web-Oberfläche | `8030` |

**Selten nötig**

| Variable | Wofür | Standard |
|---|---|---|
| `SA30_SCAN_SUBNETS` | Andere Netze für die Gerätesuche, z. B. `192.168.1.0/24` | eigenes Netz |
| `SA30_IDLE_DISCONNECT` | Sekunden ohne offene Seite, bis die Verbindung zum SA30 getrennt wird (damit er in den Standby gehen kann). `0` = immer verbunden. | `60` |
| `TZ` | Zeitzone für die Diagnose, z. B. `Europe/Berlin` | Zeitzone des Servers |

**Musik per Variable statt in der App** (nur Jellyfin; gesetzte Werte sperren die Einrichtung in der App, siehe [Eigene Musik](#eigene-musik-jellyfin-navidrome-upnpdlna))

| Variable | Wofür | Standard |
|---|---|---|
| `SA30_JELLYFIN_URL` | Adresse des Jellyfin-Servers, z. B. `https://jellyfin.example.de` | – |
| `SA30_JELLYFIN_KEY` | API-Schlüssel (Jellyfin: Dashboard → API-Schlüssel). **Pflicht, wenn `SA30_JELLYFIN_URL` gesetzt ist.** | – |
| `SA30_JELLYFIN_USER` | Benutzer, dessen Bibliothek gezeigt wird | erster Administrator |
| `SA30_JELLYFIN_STREAM_URL` | Andere Adresse, unter der der **SA30** Jellyfin erreicht, z. B. `http://192.168.1.10:8096` | wie `SA30_JELLYFIN_URL` |
| `SA30_MUSIC_DIRECT` | Formate, die der SA30 unverändert bekommt (gilt für alle Musikserver) | `flac,mp3,aac,alac,wav,aiff,ogg,opus` |
| `SA30_MUSIC_MAX_RATE` | Höchste Abtastrate, die der SA30 unverändert bekommt | `384000` |

Variablen nur für den Betrieb hinter Traefik stehen [dort](#mit-traefik-eigene-domain-https). Nach Änderungen an `.env`: `docker compose up -d`.

### Updates

```bash
./update.sh     # = git pull + docker compose up -d --build
```

Offene Browser und Home-Bildschirm-Apps laden die neue Version danach automatisch. Die Versionsnummer steht unten auf der Seite und unter Einstellungen → Gerät.

### Nützliche Befehle

```bash
docker compose ps          # Status (inkl. "healthy")
docker compose logs -f     # Protokoll
docker compose down        # stoppen (gespeicherte Einstellungen bleiben im Volume)
```

### Mit Traefik (eigene Domain, HTTPS)

`docker-compose.traefik.yaml` hängt SA30 Remote direkt in das Docker-Netz deines Traefik, wie jeden anderen Container. Es gibt keinen zusätzlichen Proxy und kein Host-Netz.

1. Das Docker-Netz muss existieren und Traefik muss darin hängen (z. B. `docker network create traefik_sa30`).
2. In `.env` (bzw. in Portainer unter „Environment variables“) eintragen:

   | Variable | Pflicht? | Wofür | Standard |
   |---|---|---|---|
   | `COMPOSE_FILE` | **ja** | `docker-compose.traefik.yaml`, damit diese Datei statt der normalen benutzt wird | – |
   | `SA30_DOMAIN` | **ja** | Domain, unter der SA30 Remote erreichbar sein soll, z. B. `sa30.example.de` | – |
   | `SA30_PASSWORD` | empfohlen | Passwortschutz, sobald die Domain von außen erreichbar ist | aus |
   | `TRAEFIK_NETWORK` | nur wenn anders | Docker-Netz, in dem Traefik hängt | `traefik_sa30` |
   | `TRAEFIK_ENTRYPOINT` | nur wenn anders | Name deines HTTPS-Entrypoints in Traefik | `websecure` |
   | `TRAEFIK_CERTRESOLVER` | nur wenn anders | Name deines Zertifikat-Resolvers in Traefik | `letsencrypt` |
   | `SA30_BIND` | nein | `0.0.0.0` = zusätzlich direkt im Heimnetz unter `http://<server-ip>:8030` | `127.0.0.1` (nur über Traefik) |
   | `SA30_DNS` | nein | DNS-Server im Heimnetz, falls der Container Namen nicht auflöst (siehe unten) | Docker-Standard |
   | `SA30_HOST` | nein | IP des Verstärkers, statt ihn in der App zu suchen | in der App wählen |

   Kleinstes Beispiel:
   ```env
   COMPOSE_FILE=docker-compose.traefik.yaml
   SA30_DOMAIN=sa30.example.de
   SA30_PASSWORD=...
   ```
3. `docker compose up -d --build`. `./update.sh` funktioniert dank `COMPOSE_FILE` unverändert.

Die Oberfläche ist dann **nur über die Domain** (HTTPS) erreichbar. Port 8030 ist am Server standardmäßig nur lokal offen (`127.0.0.1`, z. B. für `curl localhost:8030/healthz`).
Mit `SA30_BIND=0.0.0.0` ist sie zusätzlich direkt im Heimnetz unter `http://<server-ip>:8030` erreichbar.
In diesem Bridge-Netz findet die Suche nach UPnP/DLNA-Medienservern oft nichts (viele Server antworten von einem Port, den das NAT von Docker verwirft). Dann die Adresse des Servers von Hand eingeben: IP und Port (z. B. `192.168.1.5:9365`) oder die Adresse seiner Gerätebeschreibung. Die iOS-/Mac-App oder SA30 Remote auf einem PC findet den Server und zeigt diese Adresse an.

Unterschiede zum Host-Netz:
- **IP des Verstärkers:** Beim ersten Start sucht die App den Verstärker. Im Docker-Netz sieht der Container nur seine interne Adresse (172.x), deshalb durchsucht er zusätzlich das Netz des Browsers, der fragt (Traefik reicht es durch). Findet er nichts, im Dialog das Netz (z. B. `192.168.1.x`) oder die IP des SA30 eingeben; die Wahl wird gespeichert. Alternativ `SA30_HOST` setzen.
- Löst der Container Namen aus dem Heimnetz nicht auf (Fehler `no such host`, z. B. bei der Jellyfin-Domain), `SA30_DNS` auf den DNS-Server im Heimnetz setzen (Router, Pi-hole), z. B. `SA30_DNS=192.168.1.1`. Nur eine IP. Leer = Docker-Standard.
- Danach durchsucht die Gerätesuche das /24-Netz des Verstärkers (andere Netze: `SA30_SCAN_SUBNETS=192.168.1.0/24`).
- Die UPnP-Suche fürs Webradio geht direkt an die IP des Verstärkers. Im Test lief das. Falls am echten SA30 das Radio nicht startet: Einstellungen → Diagnose, Abschnitt „UPnP“ prüfen und sonst die normale `docker-compose.yaml` (Host-Netz) nehmen.
- Getestet mit **Traefik 3.6**. Ältere Versionen (z. B. 3.4) können mit **Docker 29** nicht sprechen („client version 1.24 is too old“).

### Warum `network_mode: host`?

Der Container muss sich wie ein normales Gerät im Heimnetz verhalten:
- Steuerung des SA30 über TCP-Port 50000,
- Gerätesuche im lokalen /24-Netz,
- UPnP/SSDP-Multicast für das Webradio.

In einem normalen Docker-Bridge-Netz funktioniert das nicht zuverlässig. Deshalb gibt es keine `ports:`-Zuordnung, der Container lauscht direkt auf `SA30_PORT` des Rechners.

### Optional: Coolify

Wer Coolify im Heimnetz betreibt: Application → GitHub-Repo → Build Pack **Docker Compose**. Die Variablen aus der Tabelle oben unter „Environment Variables“ eintragen.
Wegen des Host-Netzwerks vergibt Coolify keine Domain automatisch, die Oberfläche ist unter `http://<server-ip>:8030` erreichbar.

## Entwicklung & Test ohne Verstärker

```bash
python3 tools/sim/fake_amp.py &      # Verstärker-Simulator (TCP 127.0.0.1:50000)
python3 tools/sim/fake_upnp.py &     # UPnP-Renderer-Simulator für Webradio und Musik
python3 tools/sim/fake_jellyfin.py & # Jellyfin-Simulator (optional; Benutzer musik / test)
(cd tools/sim && python3 fake_subsonic.py &)   # Navidrome-Simulator (optional; API-Schlüssel testapikey)
(cd tools/sim && python3 fake_dlna.py &)       # UPnP/DLNA-Server-Simulator (optional; Adresse 127.0.0.2)
go run . --host 127.0.0.1
# mit Musikbibliothek: SA30_JELLYFIN_URL=http://127.0.0.1:8096 SA30_JELLYFIN_KEY=testkey go run . --host 127.0.0.1
go test ./...                        # Protokoll-Tests mit echten Antworten eines SA30
```

Dann http://localhost:8030 öffnen.

Der Verstärker-Simulator bildet das Verhalten eines echten SA30 (Firmware 1.72) nach und kann verschiedene Dirac-Verhaltensweisen nachspielen: `FAKE_EQ=table`, `example` oder `rc5` (Standard: `table`).

Aufbau des Codes: Der Kern liegt im Paket `core/` (gemeinsam für Programm und iOS-App): `core/app.go` (Einstieg `core.New`), `core/protocol.go` (Rahmen, Tabellen), `core/amp.go` (Verbindung, Warteschlange, Zustand, Befehle), `core/radio.go` (UPnP-Webradio), `core/music*.go`/`core/player.go` (Musikbibliothek: Schnittstelle, Einrichtung, Jellyfin, Subsonic, UPnP/DLNA, Warteschlange und Wiedergabe), `core/discovery.go` (Gerätesuche), `core/server.go` (HTTP, Live-Updates), `core/web/` (Oberfläche, wird eingebaut). Im Hauptverzeichnis nur Start, Konsole und QR-Code (`main.go`, `start.go`, `qr.go`).

## Python-Version (Backup)

Bis Version 1.8.1 war SA30 Remote ein Python-Programm. Es liegt unverändert in `python/` und lässt sich bei Bedarf weiter nutzen. Es wird nicht mehr gepflegt und hat keinen Haftungshinweis beim ersten Start:

```bash
python3 python/sa30remote.py --host 192.168.1.50      # Python 3.8+, keine Abhängigkeiten
```

Mit Docker: in der Compose-Datei `build: .` durch `build: ./python` ersetzen.

## Standby des SA30

Ständige Abfragen halten den SA30 wach, er geht dann nicht in den Standby. Deshalb spricht SA30 Remote nur mit dem Verstärker, solange jemand die Oberfläche offen hat:
- Ist keine Seite mehr offen, wird die Verbindung nach etwa einer Minute getrennt (`SA30_IDLE_DISCONNECT`). Der SA30 hat dann komplett Ruhe.
- Liegt die Seite im Hintergrund (anderer Tab, Handy gesperrt), meldet sie sich nach 30 Sekunden ab und beim Zurückkehren sofort wieder an.
- Befehle aus Skripten (z. B. Home Assistant per `curl`) bauen die Verbindung bei Bedarf kurz auf.

Läuft parallel eine andere Steuerung mit Dauerverbindung (z. B. die Arcam-Integration von Home Assistant), hält diese den SA30 weiterhin wach.

## Woher kommt der Radio-Stream?

Der SA30 holt jeden Sender **selbst direkt beim Radiosender** ab, auch mit https-Adresse. Handy und Server streamen nicht. Am SA30 mit Firmware 1.72 bestätigt.
Die zuletzt an den SA30 übergebene Stream-Adresse steht unter Einstellungen → Diagnose („Radio-Stream“).

## Eigene Musik (Jellyfin, Navidrome, UPnP/DLNA)

Die Karte **Musik** und eine **Bibliothek** im Vollbild zeigen deine eigene Musik: Alben, Interpreten, Playlists, Suche, Warteschlange (als Nächstes, hinten anfügen, wiederholen, Zufall) und ein Mini-Player. Der Server von SA30 Remote liest die Bibliothek und steuert die Wiedergabe, **der SA30 holt jeden Titel selbst direkt beim Musikserver** (per UPnP, wie beim Webradio). Weder das Handy noch der Server von SA30 Remote streamen.

Unterstützt:

| Server | Anmeldung | Hinweise |
|---|---|---|
| **Jellyfin** (ab 10.9) | Benutzername und Passwort (gespeichert wird nur ein Token) oder API-Schlüssel | zuletzt hinzugefügt, Favoriten, Zufällig entdecken |
| **Navidrome** und andere **Subsonic**-Server (gonic, Airsonic, Ampache, LMS …) | **API-Schlüssel** (Navidrome ab 0.65: Spieler → Spieler öffnen → „API-Schlüssel erzeugen“) oder Benutzername und Passwort | Bei Navidrome entscheidet der Server je Titel, ob der SA30 ihn direkt abspielen kann bzw. in welches Format umgewandelt wird (OpenSubsonic „transcoding“). |
| **UPnP/DLNA-Medienserver** (MinimServer, Asset UPnP, Synology-/QNAP-Medienserver, Twonky, Serviio …) | keine | Ordner des Servers durchblättern. Die Reiter Alben, Interpreten und Playlists erscheinen, wenn der Server solche Ordner hat; Suche, wenn der Server sie kann. |

### Einrichten in der App

Auf der Startseite **Musikserver einrichten** antippen (oder Einstellungen → Einrichtung → Musikserver):

1. **Server-Adresse** (Jellyfin, Navidrome & Co.): so, wie du den Server im Browser öffnest (`https://musik.example.de`, `192.168.1.10:4533`; ein kopiertes `…/web/#/home` geht auch). **Prüfen** erkennt die Art des Servers und zeigt Name und Version.
   **UPnP/DLNA:** **Im Heimnetz suchen** listet die gefundenen Medienserver, oder die IP-Adresse des Servers (bzw. die Adresse seiner Gerätebeschreibung) eingeben.
2. **Anmelden** (nicht bei UPnP/DLNA). Die App bietet an, was der Server kann, und wählt die bessere Art vor. Jellyfin: Benutzername und Passwort; das Passwort wird nicht gespeichert, nur ein Zugangs-Token für diesen Benutzer (Tipp: ein eigener Benutzer ohne Administratorrechte). Navidrome: API-Schlüssel. Ohne API-Schlüssel braucht ein Subsonic-Server ein aus dem Passwort gebildetes Token, das SA30 Remote speichern muss und das wie ein Passwort wirkt.
3. **Adresse für den SA30:** meist „Wie oben“. Erreicht der SA30 die Adresse nicht (Domain nur außerhalb des Heimnetzes, selbst signiertes Zertifikat, Server in Docker mit interner Adresse), „Andere Adresse“ wählen und die lokale eintragen. Weicht der Vorschlag von Jellyfin ab, bietet die App ihn an.
4. **Verbinden und speichern.**

Wird die Adresse nicht gefunden (Fehler „nicht gefunden (DNS)“) und läuft SA30 Remote in Docker mit der Traefik-Variante, kennt der Container die Domain aus dem Heimnetz nicht: In der `.env` `SA30_DNS` auf den DNS-Server im Heimnetz setzen (Router, Pi-hole) und den Container neu starten, oder die IP-Adresse des Servers eintragen. Die App zeigt diesen Hinweis selbst an. In der Traefik-Variante (Docker-Netz) sucht SA30 Remote UPnP-Server, indem es jede Adresse im Netz des Verstärkers und des Browsers direkt fragt; wird ein Server nicht gefunden, seine IP-Adresse eingeben.

**Wo wird das gespeichert?** In der Einstellungsdatei von SA30 Remote (Docker: Volume `/data/sa30remote.json`), nur für den Programm-Benutzer lesbar. Gespeichert werden Adresse, Adresse für den SA30, Benutzername und das Zugangs-Token bzw. der API-Schlüssel, nie das Passwort. Sie gehen nie an den Browser und sind in der Diagnose ausgeblendet. Wird die Server-Adresse geändert, ist eine neue Anmeldung nötig. **Trennen** löscht die Anmeldung (und meldet ein Jellyfin-Token ab). API-Schlüssel zieht man im Musikserver selbst zurück. Wer SA30 Remote im Heimnetz öffnen kann, kann die Einstellung ändern (wie bei der Verstärker-IP); bei Bedarf die ganze App mit `SA30_PASSWORD` schützen.

### Alternativ: Umgebungsvariablen (nur Jellyfin)

`SA30_JELLYFIN_URL`, `SA30_JELLYFIN_KEY` (API-Schlüssel), optional `SA30_JELLYFIN_USER` und `SA30_JELLYFIN_STREAM_URL`, siehe [Einstellungen](#einstellungen-env). Sind sie gesetzt, haben sie Vorrang und die Einstellung ist in der App gesperrt.

### So funktioniert es

Getestet mit einem echten SA30 (Firmware 1.72) und Jellyfin über https: Bibliothek, Wiedergabe und Warteschlange funktionieren. Navidrome/Subsonic und UPnP/DLNA wurden mit Simulatoren der Server getestet, noch nicht am echten SA30.

Formate: FLAC, ALAC, WAV/AIFF bis 24 Bit/384 kHz, MP3, AAC, OGG Vorbis und Opus gehen unverändert an den SA30 (am SA30 getestet). Alles andere (z. B. DSD, WMA, über 384 kHz, Mehrkanal, Dolby/DTS) wird beim Abspielen umgewandelt (Mehrkanal auf Stereo heruntergemischt): von Jellyfin und Navidrome in FLAC, von anderen Subsonic-Servern in MP3 320 (umgewandelte Titel lassen sich nicht spulen). UPnP/DLNA-Server lassen sich nicht zum Umwandeln auffordern; SA30 Remote nimmt die passendste Variante, die der Server anbietet (z. B. die umgewandelten Ressourcen von MinimServer). Verlustfreie Dateien über 384 kHz oder 24 Bit, Mehrkanal- und Dolby/DTS-Dateien, die ein UPnP/DLNA-Server nur so anbietet, schickt SA30 Remote nicht an den SA30. Anpassbar mit `SA30_MUSIC_DIRECT` / `SA30_MUSIC_MAX_RATE`.

Die Warteschlange liegt auf dem Server von SA30 Remote, die Musik läuft also weiter, wenn das Handy gesperrt oder die Seite zu ist. Am Titelende startet der Server den nächsten Titel; kann der SA30 es, bekommt er den nächsten Titel schon vorher (lückenlos). Die Steuerung wird abgegeben, sobald am SA30 etwas anderes spielt (Webradio, andere App), ein anderer Eingang gewählt wird oder er in den Standby geht.

Die Stream-Adresse für den SA30 enthält das Token (der SA30 kann keine Kopfzeilen schicken). Sie geht nur an den SA30 im Heimnetz.

Weitere Musikserver (Subsonic/Navidrome, Emby, Plex …) lassen sich über dieselbe Schnittstelle anbinden, siehe [docs/music-sources.md](docs/music-sources.md).

## Sicher bei der Lautstärke

Eine versehentlich hochgedrehte Lautstärke kann Lautsprecher, Kopfhörer und Gehör schädigen. Deshalb lässt sich die Lautstärke in SA30 Remote nur bewusst verstellen:

- **Nur am Griff ziehen.** Die Lautstärke ändert sich, wenn man den Griff (den Punkt am Ende des goldenen Bogens, also bei der aktuellen Lautstärke) anfasst und im Kreis dreht.
- **Antippen der Skala bewirkt nichts.** Ein Tipp oder Klick auf das Rad soll nicht an diese Stelle springen, auch nicht neben dem Griff.
- **Relativ und begrenzt.** Die Lautstärke folgt nur der Strecke, die man wirklich dreht. Bei 0 und bei der Obergrenze bleibt das Rad stehen. Weiterdrehen springt nicht von leise auf laut.
- **Totzone.** In den ersten paar Grad passiert nichts. Ein Finger, der den Griff nur streift oder darüber wischt (z. B. beim Scrollen am Handy), verstellt nichts.
- **Kein Mausrad, keine Tasten.** Scrollen mit Maus oder Trackpad über dem Rad, Pfeiltasten und Tastenkürzel (auch für Stumm) verändern die Lautstärke nicht. Ein Trackpad schickt bei einer Wischbewegung Dutzende Schritte auf einmal, und Pfeiltasten werden oft zum Scrollen benutzt.
- **Knöpfe − und +** ändern die Lautstärke um genau einen Schritt pro Tipp.
- **Die Grenzen des Verstärkers gelten.** Das Rad endet bei der maximalen Lautstärke des SA30, auf NET/USB bei der maximalen Streaming-Lautstärke. Beide lassen sich unter Einstellungen ändern. Wer sie hochsetzt, hebt diesen Schutz auf, also bitte auf einem vernünftigen Wert lassen.

Diese Maßnahmen sollen versehentliche Änderungen verhindern. Fehler in Software, Netzwerk oder Verstärker lassen sich dennoch nicht ganz ausschließen; eine Gewähr oder Haftung wird nicht übernommen (siehe [Haftungsausschluss](#haftungsausschluss)).

## Sicherheit

- **Nur fürs Heimnetz:** SA30 Remote ist für das eigene Heimnetz gedacht. Es lauscht auf Port 8030, damit Handys und Tablets im WLAN es erreichen, **öffnet aber keinen Port am Router**. Aus dem Internet ist es also nicht erreichbar (außer man richtet das selbst ein, z. B. mit Traefik wie oben beschrieben).
  Fragt die Firewall beim ersten Start nach: **nur private Netzwerke erlauben**. Auf einem Laptop im öffentlichen WLAN (Hotel, Café) nicht laufen lassen oder dort mit `--local` starten, dann ist es nur auf dem Rechner selbst erreichbar.
- **Passwort:** Ohne `SA30_PASSWORD` kann jeder im Heimnetz, der die Seite öffnet, den Verstärker steuern (immer nur bis zu dessen Maximallautstärke). Zu Hause ist das meist gewollt, so kann die ganze Familie die App nutzen. Ist die Oberfläche von außen erreichbar (z. B. über eine Domain), unbedingt ein Passwort setzen.
- **Schutz vor fremden Webseiten:** Befehle werden nur angenommen, wenn sie von der SA30-Remote-Oberfläche selbst kommen. Eine präparierte Webseite kann also nicht im Hintergrund z. B. die Lautstärke hochdrehen (seit 1.5.0).
  Eigene Skripte (z. B. Home Assistant) funktionieren weiter, sie müssen Befehle als JSON schicken:
  `curl -X POST http://<server>:8030/api/cmd -H 'Content-Type: application/json' -d '{"action":"mute","value":"toggle"}'`
- **Verschlüsselung:** Der eingebaute Webserver spricht nur HTTP. Für Zugriff von außen gehört ein Reverse Proxy mit HTTPS davor (z. B. Traefik, siehe oben).
- **Keine Fremdpakete:** Die App nutzt nur die Go-Standardbibliothek. Das Docker-Image enthält nur die Programmdatei und Zertifikate. Im Container läuft sie als normaler Benutzer, nicht als root.

## Haftungsausschluss

SA30 Remote ist ein inoffizielles, privates Projekt mit offenem Quellcode. Es wird nicht von Arcam, Harman oder Dirac entwickelt, unterstützt oder geprüft. Alle Marken- und Produktnamen gehören ihren jeweiligen Inhabern.

- **Nutzung auf eigene Gefahr.** Die App steuert den Verstärker über dessen Netzwerk-Steuerschnittstelle. Software- oder Bedienfehler, Netzwerkprobleme oder unerwartetes Verhalten des Geräts lassen sich nicht ausschließen. Zum Schutz von Lautsprechern und Gehör wurde darauf geachtet, dass sich die Lautstärke nur bewusst verstellen lässt (siehe [Sicher bei der Lautstärke](#sicher-bei-der-lautstärke)). Ganz ausschließen lassen sich Fehler dennoch nicht; eine Gewähr oder Haftung dafür wird nicht übernommen.
- **Keine Firmware-Änderungen.** Genutzt werden nur die vom Hersteller dokumentierte Steuerschnittstelle und für das Webradio der Standard UPnP.
- **Keine Gewährleistung, keine Haftung.** Die Software wird kostenlos und „wie besehen“ bereitgestellt. Soweit gesetzlich zulässig, übernehmen die Mitwirkenden keine Haftung für Schäden jeglicher Art, insbesondere an Verstärker, Lautsprechern, Kopfhörern oder anderen Geräten, für Gehörschäden, Datenverlust oder Folgeschäden. Unberührt bleibt die gesetzlich zwingende Haftung, insbesondere bei Vorsatz und grober Fahrlässigkeit sowie bei Verletzung von Leben, Körper oder Gesundheit.
- **Drittanbieter.** Die Sendersuche nutzt [radio-browser.info](https://www.radio-browser.info), die Streams kommen von den jeweiligen Sendern. Für deren Inhalte und Verfügbarkeit wird keine Verantwortung übernommen.
- **Datenschutz.** Die App sendet keine Daten an die Mitwirkenden. Lieblingssender und Anzeige-Einstellungen werden nur im jeweiligen Browser gespeichert, auf dem Server nur die IP des Verstärkers.

Beim ersten Öffnen zeigt die App diesen Hinweis auf jedem Gerät und verbindet sich erst nach der Bestätigung mit dem Verstärker.

## Über das Projekt

Ich liebe den Klang und die Kraft meines SA30. Bei der Bedienung wollte ich aber eine App, die genau zu mir passt. Also habe ich eine simple, schnelle Fernbedienung mit den wichtigsten Funktionen gebaut: Radio ohne Umwege starten und Musik aus der eigenen Bibliothek hören, in einem schlanken, intuitiven Interface. Sie gehört zu [vibedadventures](https://vibedadventures.de): kleine Apps, die ein echtes Problem lösen, und der Versuch, herauszufinden, wie weit man mit KI in Gestaltung und Entwicklung kommt.

Wenn dir SA30 Remote den Alltag mit deinem SA30 schöner macht, freue ich mich über [einen Kaffee](https://buymeacoffee.com/chpusch). Danke!

## Lizenz

[PolyForm Noncommercial License 1.0.0](LICENSE): Nutzen, Ändern und Weitergeben für private und andere nicht kommerzielle Zwecke ist frei, ohne Gewähr und Haftung. Kommerzielle Nutzung (z. B. in einem bezahlten Produkt oder Dienst, oder durch eine Firma) braucht eine eigene Lizenz; Anfrage über [vibedadventures.de](https://vibedadventures.de). Beiträge: siehe [CONTRIBUTING](CONTRIBUTING.md).

Wegen der Einschränkung auf nicht kommerzielle Nutzung ist SA30 Remote „Source Available“, nicht Open Source im strengen Sinn (OSI). Die Programmdateien enthalten die Go-Standardbibliothek ([Lizenz](THIRD_PARTY_LICENSES.md)). Änderungen je Version: [CHANGELOG](CHANGELOG.md).

## Fehlersuche

- **„pull access denied for sa30remote“ (Portainer):** Das Image wird lokal gebaut und gibt es auf keinem Registry. Die Compose-Dateien setzen dafür `pull_policy: build`. Aktuelle Version verwenden. In Portainer den Stack als **Repository-Stack** anlegen (nicht in den Web-Editor kopieren, sonst fehlt der Programmcode zum Bauen).

- **„cannot share the host's network namespace when user namespaces are enabled“:** Docker läuft mit User Namespaces (`userns-remap`, z. B. bei manchen NAS- oder Portainer-Setups). `docker-compose.yaml` (Host-Netz) setzt dafür `userns_mode: host`. Bitte die aktuelle Version verwenden (`git pull`). Die Traefik-Variante nutzt ein normales Docker-Netz und funktioniert mit User Namespaces unverändert. Das Programm wechselt trotzdem gleich nach dem Start zu einem normalen Benutzer (UID 1000).

- **Gerät wird nicht gefunden:** Am SA30 muss Netzwerk-Standby aktiv sein. Sonst die IP manuell eintragen.
- **„Verstärker nicht erreichbar“:** Der SA30 antwortet seit 15 Sekunden nicht (z. B. am Netzschalter ausgeschaltet oder Netzwerk-Standby aus). Die App versucht es automatisch weiter und ist sofort wieder da, sobald er antwortet.
- **Musik: „… wurde nicht gefunden (DNS)“ / „no such host“:** Der Container löst die Domain des Musikservers nicht auf. `SA30_DNS` setzen (Traefik-Variante) oder die IP des Jellyfin-Servers als Adresse eintragen.
- **Musik: Bibliothek erscheint, aber es spielt nichts:** Der SA30 erreicht die Stream-Adresse nicht (Domain nur anderswo auflösbar, selbst signiertes Zertifikat). Unter Einstellungen → Musikserver → Adresse für den SA30 `http://<jellyfin-ip>:8096` eintragen (oder `SA30_JELLYFIN_STREAM_URL`). Einstellungen → Diagnose, Abschnitt „Musikserver“, zeigt die an den SA30 übergebene Adresse (Schlüssel ausgeblendet) und den letzten Fehler.
- **Musik: Alben mit 0 Titeln:** Version 2.6.2 oder neuer verwenden. Die Diagnosezeile „Albumtitel“ zeigt, welche Abfrage Titel geliefert hat.
- **Werte stimmen nicht:** Einstellungen → Diagnose erstellen und den Text kopieren. Er zeigt die Rohantworten des Verstärkers.
- **Healthcheck:** `GET /healthz` liefert `{"ok": true, "connected": …}`.
