# SA30 Remote – Projektkontext

Inoffizielle Web-Fernbedienung für den **Arcam SA30** Vollverstärker. Eigene Alternative zur Arcam-App und zum eingebauten Webclient (seit 2.17.13 Wunsch des Nutzers: die offizielle App nirgends abwerten, nur „ich wollte eine App, die zu mir passt“).
Ziel: für andere SA30-Besitzer veröffentlichen (seit 2.10.0 „Source Available“ unter PolyForm Noncommercial 1.0.0, siehe „Veröffentlichung“). Jeder Haushalt startet ein kleines lokales Programm, ohne Einrichtung.
Sprache der Kommunikation mit dem Nutzer: **Deutsch**. UI seit 2.2.0 **Deutsch + Englisch** (siehe „Mehrsprachigkeit“).

## Dateien
- **Seit 2.0.0 in Go** (Wunsch des Nutzers: schlanker, eine Programmdatei, läuft auf mehr Systemen). Nur Go-Standardbibliothek, Go 1.23+.
  **Seit 2.15.0 liegt der Kern im Paket `core/`** (alle unten genannten Dateien außer `main.go`, `start.go`, `qr.go`, `console_*.go`, `privdrop_*.go`, also `core/amp.go`, `core/web/index.html` usw.).
  Einstieg `core.New(cfg)` → `Start()`, `Handler()` (`core/app.go`); `core.Version` in `core/version.go` (dort erhöhen), `core.Build` setzt das Hauptprogramm.
  `mobile/` = Einstieg für die iOS-App (gomobile): `Start(dataDir, build)` → Kern auf 127.0.0.1:Zufallsport mit Zufallspasswort (`AuthHeader()`), dieselbe HTTP-API wie die Weboberfläche.
  - `main.go` – Start, Flags (`--host`, `--port`, `--local`, `--no-browser`, `--healthcheck`, `--version`), `Version`, `Build`
  - `start.go` – Startausgabe (im Terminal zweisprachig mit QR-Code, sonst kurz), Browser öffnen (nur im Terminal, nicht im Container,
    Linux nur mit DISPLAY/WAYLAND_DISPLAY), „läuft schon“-Erkennung, `--local` (nur 127.0.0.1). Seit 2.4.0.
  - `qr.go` – eigener QR-Erzeuger (Byte-Modus, Stufe L, Version 1–6), Ausgabe mit Halbblöcken und festen ANSI-Farben;
    `console_windows.go` schaltet VT-Farben im Windows-Konsolenfenster ein. Mit OpenCV gegengeprüft (alle Versionen lesbar).
  - `config.go` – Umgebungsvariablen, Einstellungsdatei (`host`, `device_id`, `music`; Rechte 0600 seit 2.7.0)
  - `protocol.go` – Rahmen bauen/zerlegen, Tabellen (Eingänge, RC5, `powerDependent`, `answerCodes`, …)
  - `state.go` – Zustand + SSE-Abonnenten, `Publish` sendet nur Änderungen
  - `amp.go` – Verbindung, Befehlswarteschlange, Antworten (`handleFrame`), Befehle, Dirac (`setRoomEQ`), Diagnose
  - `radio.go` – UPnP-Webradio, Sendersuche, Playlists; `prepareNet()` (einschalten + NET/USB) auch für die Musik
  - `music.go` – Schnittstelle `MusicSource`, Typen, Formatregeln, Register `musicKinds`/`urlKinds`, `envMusicConfig()`, `classifyNetErr()`; `music_jellyfin.go` – Jellyfin (Probe/Login/Logout);
    `music_subsonic.go` – Navidrome/Subsonic (seit 2.11.0); `music_dlna.go` – UPnP/DLNA-Medienserver (seit 2.11.0);
    `music_setup.go` – Einrichtung in der App (seit 2.7.0); `player.go` – Warteschlange + UPnP-Wiedergabe, Quelle zur Laufzeit austauschbar (`SetSource`)
  - `discovery.go` – Gerätesuche im /24
  - `events.go` – UPnP-Ereignisse mit Weiche (seit 2.13.0); Playlist-Test (`plstest.go`, 2.12.0) und Formattest (`fmttest.go`, 2.13.0) in 2.14.0 entfernt (Wunsch des Nutzers, vor dem Release), Code im Git-Stand fe77c72 (main, 2.13.1)
  - `server.go` – HTTP-Routen, Passwortschutz, CSRF-Schutz, SSE, Proxy; bettet `web/` per `go:embed` ein
  - `privdrop_linux.go` – als root gestartet (Docker): `chown` auf den Einstellungsordner, Wechsel zu `SA30_UID`
  - `web/index.html` (Oberfläche, Platzhalter `__SA30_BUILD__`/`__SA30_VERSION__`), `web/icon.svg`, `web/icon-192.png`
  - `protocol_test.go` – Tests mit echten Antworten des Nutzer-SA30. `go test -race ./...`
  - `build.sh` – Programmdateien für alle Systeme nach `dist/` (Linux amd64/arm64/armv7/armv6, macOS; **seit 2.17.12 kein Windows**, Wunsch des Nutzers: nicht testbar, Code `console_windows.go` bleibt)
- `python/` – **Backup** der Python-Version 1.8.1 (`sa30remote.py` mit eingebetteter Oberfläche, eigenes `Dockerfile` + `docker-entrypoint.sh`).
  Wird nicht mehr weiterentwickelt. Docker damit: `build: ./python`.
- `tools/sa30_probe.py` – nur lesendes Erkundungsskript (Ports, SSDP, UPnP-Dienste, Webclient-JS nach API-Pfaden). Ergebnis `sa30_probe.txt`.
- `tools/sim/fake_amp.py` – Simulator für das Steuerprotokoll (TCP 127.0.0.1:50000), mit den echten Antworten des Nutzergeräts.
  `FAKE_EQ=table|example|rc5` spielt die möglichen Dirac-Verhaltensweisen nach (siehe „Bekannte Eigenheiten“). Lehnt wie das echte Gerät `0x00`-Setzbefehle mit `0x85` ab.
- `tools/sim/fake_upnp.py` – Simulator für UPnP-Renderer (SSDP auf 127.0.0.1:1900, HTTP :8099, AVTransport, `.pls`-Playlist, `/live.mp3`).
  Spielt die Wiedergabe nach (Position, Pause, Seek, Titelende aus DIDL-`duration`, SetNext). `FAKE_SPEED=10`, `FAKE_GAPLESS=0`.
- `tools/sim/fake_subsonic.py` – Navidrome-Simulator (127.0.0.1:4533, API-Schlüssel `testapikey`, Benutzer `musik`/`test`, `FAKE_SS_PLAIN=1` = klassischer Subsonic ohne Erweiterungen).
  `tools/sim/fake_dlna.py` – MinimServer-ähnlicher DLNA-Server (SSDP 127.0.0.2:1900, HTTP 127.0.0.2:8200, IDs mit `$`/`=`). Beide aus `tools/sim/` starten (importieren `fake_library.py`).
- `tools/sim/fake_jellyfin.py` – Jellyfin-Simulator (127.0.0.1:8096, Schlüssel `testkey`), erfundene Bibliothek mit FLAC 24/96–352.8, MP3, OGG, M4A, SVG-Cover.
- Das Arcam-Dokument SH306E (PDF) liegt **nicht** im Repo (Urheberrecht), nur der Link.

Test: `python3 tools/sim/fake_amp.py & python3 tools/sim/fake_upnp.py & go run . --host 127.0.0.1`
Mit Musik: zusätzlich `python3 tools/sim/fake_jellyfin.py &` und `SA30_JELLYFIN_URL=http://127.0.0.1:8096 SA30_JELLYFIN_KEY=testkey`.
Beim Testen Prozesse nicht per `pkill -f <muster>` beenden: das Muster steht auch in der eigenen Shell-Kommandozeile und beendet sie.

## App oder Server (Produktlogik, so auch auf der Produktseite seit 20.12.2026)
- **App** (Mac heute, iPhone/iPad in Arbeit): steuert **direkt von diesem Gerät**, kein Server, kein Terminal. Kern lauscht nur auf 127.0.0.1 (`mobile.Start`), andere Geräte erreichen ihn nicht.
  Musik per Playlist im SA30 (`Config.Playlist`, ADR 0002), läuft weiter, wenn die App schläft.
- **Server** (Linux-Programmdatei, Docker; auch die macOS-Programmdatei im Terminal): einmal auf einem Rechner im Heimnetz starten, **jedes Gerät steuert im Browser** (`:8030` auf allen Schnittstellen, außer `--local`; QR-Code beim Start).
  Dauerbetrieb per systemd (README) oder Container. Musik per Warteschlange auf dem Server.
- Linux-Programmdatei und Docker sind **dasselbe Programm**, Docker verpackt es nur. Nicht als „Desktop-Version“ beschreiben.
- Steht in README/README.de („App or server?“ / „App oder Server?“), auf der Produktseite (Download in Gruppen „App“ und „Server“) und in OpenTodo („📘 Überblick“).

## Versionierung (Wunsch des Nutzers: bei jedem Deployment)
- `Version` in `core/version.go` (seit 2.15.0; vorher `main.go`) **bei jeder Änderung erhöhen** (SemVer). Wird im Footer, unter Einstellungen → Gerät und in der Diagnose angezeigt.
- `Build` = SHA-256 (8 Zeichen) der eigenen Programmdatei, automatisch. Steht im Zustand (`app_version`, `build`; Achtung: `version` ist die Firmware!).
- Der Browser vergleicht beim (Wieder-)Verbinden der Events und beim Zurückkehren in den Tab seinen `BUILD` mit dem des Servers und lädt bei Abweichung einmal neu
  (Schutz gegen Schleifen über `sessionStorage`). Icons/Manifest haben `?v=BUILD`, die Seite selbst `no-store`.

## Deployment (Docker Compose zu Hause, ohne Coolify)
- Der Nutzer hat zu Hause **kein Coolify**: Ziel ist `docker compose up -d --build` auf einem Linux-Rechner im Heimnetz; `.env` (Vorlage `.env.example`), Updates mit `./update.sh`.
- `Dockerfile`: zweistufig (golang:1.24-alpine baut, Image `FROM scratch` mit Programmdatei, CA-Zertifikaten, `/data`, ca. 11 MB),
  Healthcheck `/sa30remote -healthcheck`. Zeitzone per `TZ` (tzdata ist eingebaut); seit 2.7.1 ohne `TZ` die des Servers: Compose bindet `/etc/localtime:ro` ein, `serverZone()` liest sie, weil Compose `TZ=` leer setzt (leer = UTC in Go). `docker-compose.yaml` mit **`network_mode: host`**
  (nötig für Port 50000, /24-Scan und SSDP-Multicast).
- `userns_mode: host` **nur in `docker-compose.yaml`** (Host-Netz): sonst scheitert `network_mode: host`, wenn der Docker-Daemon `userns-remap` nutzt.
  `docker-compose.traefik.yaml` (Bridge-Netz) braucht das nicht und hat es nicht; dort bleibt der User-Namespace aktiv.
  **Erprobt mit:** Portainer-Stack mit `docker-compose.traefik.yaml`, Netz `traefik_sa30`, Daemon mit `userns-remap` (also kein Host-Netz).
  Der Container startet als root (bei userns-remap auf dem Host kein echtes root); das Programm macht `chown` auf `/data` und wechselt zu `SA30_UID` (1000), siehe `privdrop_linux.go`.
- Kein `image:` in den Compose-Dateien, dafür `pull_policy: build`: Portainer macht vorher `compose pull` und scheiterte sonst an „pull access denied for sa30remote“.
- Traefik: `docker-compose.traefik.yaml` = **Bridge-Netz**, Container direkt im externen Netz `TRAEFIK_NETWORK` (Standard `traefik_sa30`), Labels am Container,
  zusätzlich `ports: ${SA30_BIND:-127.0.0.1}:8030:8030`: standardmäßig nur lokal am Server, mit `SA30_BIND=0.0.0.0` zusätzlich direkt im LAN. Pflicht: `SA30_DOMAIN` (`SA30_HOST` seit 2.7.2 optional).
  Der Nutzer will ausdrücklich **keinen zusätzlichen Proxy**. Der frühere socat-Proxy (`sa30proxy`) wurde deshalb entfernt.
  `SA30_DNS` (seit 2.6.1, nur Traefik-Datei; mit Host-Netz verbietet Docker `dns`): eigener DNS-Server, leer → Compose lässt `dns` weg (geprüft).
  Nötig, wenn der Container die Domain des Musikservers über Dockers DNS nicht auflöst („no such host“): dann den DNS-Server des Heimnetzes eintragen.
  Im Bridge-Netz: Scan über `SA30_SCAN_SUBNETS` bzw. /24 von SA30_HOST, seit 2.7.2 zusätzlich /24 des Browsers (`clientNets`: RemoteAddr, `X-Forwarded-For`, `X-Real-Ip`, nur private IPv4)
  und `?net=192.168.1.x` aus dem Dialog (`parseScanNet`, nur RFC 1918, höchstens /22); durchsuchte Netze im Header `X-SA30-Scanned`. Wunsch des Nutzers: IP im Onboarding statt Env; SSDP nur Unicast an die Verstärker-IP (über NAT, am echten Gerät ungetestet).
  Labels an einem Container im Host-Netz → Traefik-Ziel `127.0.0.1` → Bad Gateway. Traefik 3.4 scheitert an Docker 29.
- Umgebungsvariablen: `SA30_HOST`, `SA30_PORT`, `SA30_LOCAL`, `SA30_CONFIG` (im Container `/data/sa30remote.json`, Volume),
  `SA30_SCAN_SUBNETS`, `SA30_IDLE_DISCONNECT`, `TZ`,
  `SA30_UID` (nur Docker), `SA30_USER`/`SA30_PASSWORD` (optional Basic Auth;
  `/healthz` bleibt offen für den Docker-Healthcheck).
  **Seit 2.3.0 entfernt (Wunsch des Nutzers):** `SA30_STREAM_PROXY`, `SA30_ADVERTISE_HOST`, Route `/radio/stream/<n>` (https-Weiterleitung),
  Abschnitt „Traefik auf einem anderen Rechner“ in der README. Nicht wieder einbauen.
- Weitere Routen: `/manifest.webmanifest`, `/icon.svg`, `/icon-192.png` (= `/apple-touch-icon.png`), alle aus `web/` eingebettet.
- **Go-Portierung (2.0.0)** gegen alle früheren Tests geprüft: Simulatoren, Dirac (3 Varianten), Ein/Aus, Standby-Ausgrauen, „nicht erreichbar“,
  Ruhemodus + Hintergrund-Tab, CSRF (präparierte Seite), Passwortschutz, https direkt/Proxy, Auto-Reload, Docker (auch userns-remap + Traefik-Netz).
  Unterschied: Geschlossene Seiten werden über den Request-Context sofort bemerkt (Python: erst beim nächsten Ping).

## Veröffentlichung (seit 2.1.0)
- **Haftungshinweis** (`#legal` in `web/index.html`): beim ersten Öffnen auf jedem Gerät/Browser, nicht wegklickbar (kein Escape, kein Klick daneben),
  Häkchen + „Zustimmen und verbinden“. Gespeichert in `localStorage` `sa30legal` = `LEGAL_V` (bei inhaltlichen Änderungen erhöhen → erneut bestätigen).
  Vorher keine einzige Anfrage an `/api` oder `/events`, Rest der Seite `inert`, `cmd()` gesperrt. Nachlesbar unter Einstellungen → Rechtliches (nur lesen).
  Seit 2.3.1 (Wunsch des Nutzers): keine Aufforderung „selbst auf die Lautstärke aufpassen“ mehr, stattdessen Hinweis auf die Schutzfunktionen.
  Seit 2.4.1 (Wunsch des Nutzers): **keine Versprechen** im Hinweis/README („springt nie“, „hält immer ein“ o. ä.), nur „es wurde darauf geachtet …,
  Fehler lassen sich nicht ganz ausschließen, keine Gewähr/Haftung“. Haftungsausschluss (auch für Schäden an Lautsprechern/Gehör) bleibt. Release-Texte in `docs/release-notes/<tag>.md`.
- **Server verbindet erst bei Nutzung:** `lastDemand` startet bei 0, `GET /` zählt nicht als Nutzung (nur `/api/*`, `/events`, POST).
  Ausnahme `SA30_IDLE_DISCONNECT=0`. Startmeldung enthält den Hinweis „inoffiziell, eigene Gefahr“.
- **Lizenz seit 2.10.0: PolyForm Noncommercial License 1.0.0** (Entscheidung des Nutzers: keine kommerzielle Nutzung durch andere; vorher MIT, nie öffentlich veröffentlicht).
  `LICENSE` = Originaltext (polyformproject/polyform-licenses, Tag 1.0.0) + `Required Notice: Copyright (c) 2026 chpusch (https://vibedadventures.de)` + Hinweis auf kommerzielle Lizenz auf Anfrage.
  Der Nutzer will selbst kommerziell nutzen dürfen (Dual Licensing): `CONTRIBUTING.md` + `.github/pull_request_template.md` mit Lizenz an den Betreuer für Beiträge (CLA light).
  Nicht mehr „Open Source“ nennen, sondern „offener Quellcode“ / „source available“. `LEGAL_V` = 3. Hinweis an den Nutzer: Schutz KI-generierten Codes rechtlich ungeklärt.
  `THIRD_PARTY_LICENSES.md` (Go-Standardbibliothek, BSD), `CHANGELOG.md`.
- **Produktseite** (seit 2026-12-19): https://vibedadventures.de/amp-remote, im Repo `chpusch/vibedadventures` (Ordner `amp-remote/`, DE/EN, Stil der App, Downloads → GitHub-Releases). Neue Funktionen/Plattformen dort nachtragen.
- Screenshots in `docs/screenshots/` mit neutralen Daten aus dem Simulator (Dirac-Profil „Wohnzimmer“, keine echten Daten des Nutzers).
- GitHub Actions (seit 2.17.12, Wunsch des Nutzers: Kosten, privates Repo, macOS-Minuten zählen zehnfach): `test.yml` (gofmt, vet, race-Tests, alle Systeme bauen) **seit 19.12.2026 nur von Hand** (Kosten, Wunsch des Nutzers; vorher bei Push auf `main` und Pull Requests), daher vor jedem Push lokal prüfen;
  `ios.yml` und `ios-screenshots.yml` **nur von Hand** (Run workflow); `release.yml` bei veröffentlichtem Release: `build.sh` + `SHA256SUMS.txt` (Linux-Rechner) und Job `mac` = Mac-App `SA30Remote-mac.zip` + `SHA256SUMS-mac.txt` (macOS-Rechner, mit Startprobe).
  **Seit 20.12.2026 signiert (Developer ID) und notarisiert**, wenn die Secrets `MAC_CERT_P12`, `MAC_CERT_PASSWORD`, `MAC_TEAM_ID`, `ASC_KEY_ID`, `ASC_ISSUER_ID`, `ASC_KEY_P8` gesetzt sind (Erklärung oben in `release.yml`), sonst ad hoc mit Warnung.
  Release anlegen: Actions → Release → „Run workflow“ mit Tag (legt Tag + Release an, Text aus `docs/release-notes/<tag>.md`), ohne Tag = nur bauen (Artefakte, gut zum Testen).
  **Release nur über diesen Workflow** (Entscheidung des Nutzers 20.12.2026): kein Release von Hand anlegen, keine Dateien von Hand hochladen.
  **Nach jedem Release die Produktseite aktualisieren** (`chpusch/vibedadventures`, `amp-remote/index.html`, DE + EN): Version im Download-Bereich, „Was ist neu“ aus dem CHANGELOG, Links auf `chpusch/sa30-remote` prüfen, neue Funktionen/Plattformen. Danach OpenTodo „📘 Überblick“ nachziehen.
  Docker braucht keine eigene Datei (Compose baut aus dem Quellcode). Im Dezember 2026 starteten die Jobs im privaten Repo nicht (Ausgabenlimit); im öffentlichen Repo sind die Standard-Runner von GitHub kostenlos.
- **Öffentliches Repo `chpusch/sa30-remote` seit 2026-12-20** mit neuer Historie (erster Commit = Stand 2.17.13). Die frühere Entwicklung liegt im privaten Archiv-Repo des Betreuers.
  **Keine persönlichen Daten** in Code, Tests, Doku oder Commits (keine echten IPs aus dem Heimnetz, Namen, E-Mail-Adressen, Domains); Commits mit der noreply-Adresse von GitHub; Beispieladressen 192.168.1.x / 192.168.20.x.

## Einrichtungsassistent (seit 2.8.0, Wunsch des Nutzers)
- Schritt 1 = Haftungshinweis `#legal` (mit Fortschrittsbalken `#legalSteps`, nur wenn `sa30onb` fehlt), danach `#onb`: `ONB_STEPS` = amp, radio, music, done.
  Einmal pro Gerät (`localStorage` `sa30onb=1`), erneut unter Einstellungen → Einrichtung (`#restartOnb`). Bestehende Nutzer (Hinweis schon bestätigt) sehen ihn nicht automatisch.
- Die Schritte verschieben den Inhalt der vorhandenen Dialoge (`#devModal`, `#radioModal`, `#setupModal`, ohne `.sheet-h`) per `park()` in den Assistenten, `unpark()` legt ihn zurück
  (IDs und Handler bleiben). Verstärker: „Weiter“ erst nach Verbindung, „Später“ möglich; Webradio optional; Musik: „Später“ blendet die Karte „Eigene Musik“ aus.
  Während der Assistent offen ist: Hintergrund `inert`, kein Escape, `firstRender` öffnet nicht den Gerätedialog, Hinweise (Toast) oben (`html.onb-open`).

## Einstellungen und „Über“ (seit 2.9.0)
- `#setModal` mit Reitern `#setTabs` (`setTab()`, `data-tab` an den Gruppen): set = Verstärker-Einstellungen, Eingänge, Sprache; setup = Musikserver, Gerät, Assistent, Diagnose;
  about = Abschnitt „Über“ (Text des Nutzers: SA30-Klang, „wollte eine App, die genau zu mir passt“ (seit 2.17.13, vorher „Katastrophe“), Radio und eigene Musik ohne Umwege, schlankes Interface;
  Claim von vibedadventures „Kleine Apps, die ein echtes Problem lösen.“; Links https://vibedadventures.de und https://buymeacoffee.com/chpusch, `target=_blank`) + Rechtliches.
  Links laden nichts vorab (keine externen Bilder), erst beim Antippen.

## Navidrome/Subsonic und UPnP/DLNA (seit 2.11.0, Wunsch des Nutzers; nur mit Simulatoren getestet)
- Einrichtung: Reiter „Server-Adresse“ (`kind: auto` → `urlKinds` = jellyfin, subsonic; Fehler mit `music_not_*` = nächste Art probieren) und „UPnP/DLNA“
  (`POST /api/music/setup/discover`: SSDP Multicast + Unicast an jedes /24 von Verstärker/Browser/`ip`, `dlnaTargets`; oder IP/Beschreibungs-URL).
  `ServerInfo.Auth` = mögliche Anmeldungen, erste = vorgewählt (Subsonic mit API-Schlüssel: apikey zuerst). `MusicConfig.Product` = Anzeigename (Navidrome, MinimServer), `Salt` für Subsonic-Token.
- Subsonic: `ping` ohne Anmeldung erkennt den Server; `getOpenSubsonicExtensions` (bei Navidrome öffentlich) → `apiKeyAuthentication` (Navidrome ab v0.65.0, im Quellcode geprüft),
  `transcoding` (`getTranscodeDecision` POST mit SA30-Profil aus `SA30_MUSIC_DIRECT`/`MAX_RATE`, Namen aus Navidromes `core/stream/types.go`; Direktwiedergabe dann über `stream?format=raw`,
  sonst `getTranscodeStream` mit `transcodeParams`, JWT 48 h, braucht weiter Anmeldung). Ohne Erweiterung: eigene Regel, Umwandlung nach MP3 320. `apiKey` nie mit u/t/s (Fehler 43).
  Gesamtzahl der Albenliste unbekannt → `Total = -1`. IDs `encID`/`decID`.
- DLNA: `Features()` aus Ordnernamen der obersten Ebene (`tabNames`, auch unter Music/Musik/Audio), Suche aus `GetSearchCapabilities`. Ansicht `folder`, `Tracks("folder")` zwei Ebenen tief.
  `Stream` liest das Objekt neu (`BrowseMetadata`) und nimmt `bestRes` (SA30-taugliches Format/Abtastrate zuerst). Cover nur vom Host der Beschreibung. `StreamURL` schreibt Host der Ressourcen um.
  IDs base64url (`b64id`, `validMusicID` bis 600 Zeichen).
  **Docker-Bridge-Netz (2.17.4, Meldung des Nutzers: kein DLNA-Server gefunden, auch nicht per IP; iOS-App findet ihn):** SSDP-Antworten kommen bei vielen Servern
  von einem anderen Quellport als 1900 und werden vom NAT verworfen (beim SA30/GUPnP klappt es). Deshalb ohne SSDP-Antwort HTTP: `dlnaKnownDescs` (MiniDLNA 8200, Gerbera 49152,
  Plex 32469, UMS 5001, Twonky 9000, Synology 50001, Asset 26125) + Jellyfin/Emby 8096 (`/System/Info/Public` → `/dlna/<Id>/description.xml`); Suche: TCP-Scan dieser Ports im /24
  (`dlnaHTTPScan`, nur wenn SSDP nichts fand), Eingabe IP(:Port) → `dlnaHTTPProbe`. MinimServer/Serviio (UUID im Pfad) nur über die Beschreibungsadresse. Simulator antwortet von 1900 (zeigt das Problem nicht).
  **2.17.5 (Nutzer: Server unter `http://<IP>:9365/MediaServer/DeviceDescription.xml` nur mit voller Adresse gefunden):** SSDP-Suche lauscht auf festem Port `ssdpReplyPort` 1901 (belegt → Zufallsport),
  `docker-compose.traefik.yaml` gibt `1901:1901/udp` frei → Antworten von beliebigen Quellports kommen per DNAT in den Container (Suche und IP-Eingabe wie im LAN; am echten Netz ungetestet).
  Eingabe ohne `http://` mit Pfad, IP:Port probiert zusätzlich `dlnaCommonPaths` (u. a. `/MediaServer/DeviceDescription.xml`).
  **2.17.6 – nSDK doch nutzen (neue Entscheidung des Nutzers, ersetzt die von 2.11.3 für diesen Zweck):** „Arcam ändert die Firmware nicht mehr.“ Ziel: Liste der Medienserver, die der SA30
  selbst gefunden hat, über die Schnittstelle der Weboberfläche lesen (kein Port 1901, kein macvlan nötig). Erkundung (2.17.6/2.17.7, **in 2.17.8 wieder entfernt**, Code in Commit 683e429): `core/nsdk.go` `nsdkSurvey` in der Diagnose
  (Abschnitt „nSDK“: Pfade/Methoden/Stellen aus `/jsapi/nsdk-api.js`, Lese-Abfragen `getRows`/`getData`, Aufbau geraten nach StreamUnlimited-Art). Nur lesen.
  **Diagnose 2.17.6 (Nutzer):** `nsdk-api.js` 16 kB, Endpunkte `/api/getData`, `/api/getRows`, `/api/setData`, `/api/event` (`modifyQueue`/`pollQueue`), Methoden `NSDK_GetRows`, `NSDK_Activate` …
  `GET /api/getRows?path=ui:&roles=@all&from=0&to=N` → `{"rowsVersion","rows":[{title,icon,containerType,type:"container",path:"ui:/presets"}, …]}` (Presets, Radio=airable, Podcasts, Amazon Music, Qobuz, … abgeschnitten).
  `upnp:` = leerer Container, `mediaServers:`/`media:` → 500. **2.17.7:** Diagnose zeigt das ganze `ui:`-Menü und öffnet Ordner, die nach Medienserver klingen, zwei Ebenen tief.
  **Ergebnis (Diagnose 2.17.7 + Nutzer):** Menü `ui:` = Presets, Radio (`ui:/airableradios`), Podcasts, Amazon Music, Qobuz, **UPnP → `ui:/upnp`**, USB → `ui:/storage`.
  `ui:/upnp` liefert 0 Zeilen, auch mit laufendem Stream, und **die Weboberfläche des SA30 zeigt unter UPnP ebenfalls nichts** (Nutzer). Der SA30 kennt den Medienserver also nicht
  (MusicLife sucht offenbar selbst auf dem Handy). **Variante 3 verworfen.**
  **2.17.9 (Entscheidung des Nutzers: kein offener Port):** Port 1901 wieder entfernt (Compose, README, `ssdpReplyPort`; Suche wieder auf Zufallsport). Im Bridge-Netz bleibt die Eingabe von Hand
  (IP:Port mit `dlnaCommonPaths` oder Beschreibungsadresse). `behindNAT()` (eigene Adresse zum Verstärker nicht in dessen /24) → Header `X-SA30-NAT: 1` bei `/api/music/setup/discover`,
  Oberfläche zeigt `suNatHint` (Eingabe von Hand, iOS-/Mac-App findet den Server und trägt die Adresse beim Antippen ins Feld ein). Browser können kein SSDP (kein UDP). macvlan nicht gebaut.
  **2.17.10 (Wunsch des Nutzers: Eingabe von Hand soll für viele Server klappen):** Nur IP → bekannte Ports (`dlnaKnownDescs` + 8096, neu FRITZ!Box 49000 `/MediaServerDevDesc.xml`), auf jedem offenen Port alle Pfade (Pfad des Ports zuerst);
  IP:Port → alle Pfade auf diesem Port; mit Pfad → genau diese Adresse. Port ohne HTTP-Antwort wird übersprungen (3 s je Abruf). Kein Scan aller Ports (unbekannte Ports nur mit IP:Port).
- Player: `Stream()` außerhalb der Sperre (Netzwerkanfrage), vorab übergebener Titel merkt sich seinen Stream (`nextStream`). Zustand `music` mit `tabs`/`search`; Oberfläche `applyLibFeatures()`, `pager()`.
- Formate des SA30: keine offizielle Liste gefunden (Websuche 2.11.0). **Formattest am Gerät (Nutzer, 2.13.0):** OGG Vorbis (44,1/96), Opus, AAC, MP3, ALAC 16/44,1–24/192, WAV 16/44,1 + 24/96, AIFF 16/44,1:
  Ton ✓, Position ✓, Spulen ✓. **WMA (wmav2): Fehler 714** bei SetAVTransportURI → bleibt umgewandelt. **FLAC 16/44,1, 24/48, 24/96, 24/176,4, 24/192** (Testdateien, Nutzer 2.13.1): Ton ✓, Position ✓, Spulen ✓. Opus zeigt am Gerät immer 48 kHz (Opus dekodiert grundsätzlich mit 48 kHz, normal). FLAC 24/352,8 über die normale Wiedergabe → Umwandlung auf 176,4 klappt (Nutzer). Opus Ton ✓. **Hi-Res-Test (Nutzer, 2.17.11):** FLAC 24/352,8 und 24/384 spielen direkt (über UPnP-Server und über Jellyfin mit `SA30_MUSIC_MAX_RATE=384000`), Display zeigt die richtige Rate.
  **DSD im Original** (DSD64/128/256, Jellyfin mit dsd-Codecs in DIRECT): abgelehnt, kein Ton. Der UPnP-Server des Nutzers hatte DSD in MP3 umgewandelt (daher 48 kHz im Display). Jellyfin meldet DSD64 als `DSD_LSBF_PLANAR` 352,8 kHz.
  **Seit 2.17.11:** Standard `SA30_MUSIC_MAX_RATE` = 384000; DSD wird weiter umgewandelt (nicht in DIRECT). DLNA `bestRes` wählt nach `resScore` (verlustfrei vor verlustbehaftet, dann Rate/Bits);
  `blockedRes` (verlustfreies PCM, das `needsTranscode` braucht, also > 384 kHz oder > 24 Bit, ungetestet) → `Stream` ohne URL, Player bricht mit `music_format` ab, `sendNext` überspringt. DSD/WMA gehen bei DLNA weiter an den SA30 (lehnt selbst ab).
  **Seit 2.17.12 (Wunsch des Nutzers): nur Stereo.** `needsTranscode` auch bei `Channels > 2`; `surroundFamily` (ac3, eac3, truehd, mlp, dts) ist nicht in DIRECT. Jellyfin-Umwandlung mit `audioChannels=2`/`maxAudioChannels=2`
  (Navidrome-Profil hat schon `maxAudioChannels: 2`, klassischer Subsonic MP3 = Stereo). DLNA: `mediaOfMime` erkennt Dolby/DTS, `blockedRes` sperrt auch Mehrkanal und Dolby/DTS (unbekannte Kanalzahl = Stereo).
  Playlist-Modus: gesperrter erster Titel → `music_format`, gesperrte weitere Titel fehlen in der Playlist.
  **Vom Nutzer bestätigt (2.17.12, 19.12.2026):** UPnP/DLNA, Navidrome und Jellyfin klappen; Mehrkanal-FLAC wird auf Stereo heruntergemischt. Jellyfin und Navidrome zeigen 6-Kanal-Dolby-Dateien gar nicht als Musik an
  (Sperre für Dolby/DTS greift also vor allem bei UPnP/DLNA; Dolby/DTS am SA30 selbst ungetestet). Formattests damit abgeschlossen.
  Seit 2.13.1 OGG/Opus direkt. Testdateien (ffmpeg, Dreiklänge, −16 dBFS, 96 s) wurden dem Nutzer als ZIP geschickt, nicht im Repo.

## UI-Design
- Dunkles Hi-Fi-Design mit Champagner/Messing-Akzent (`--accent`), alle Farben als CSS-Variablen in `:root`.
- Layout: eine Spalte auf dem Handy; ab 760 px zwei Spalten (Lautstärke + Now Playing links, sticky); ab 1240 px rechte Spalte zweispaltig.
- Lautstärke-Regler: SVG-Skala (41 Striche) + gedrehter CSS-Knopf (`--rot`) + Griff `#thumb` am Ende des Bogens.
  **Seit 2.2.1 (Wunsch des Nutzers, Schutz vor versehentlich laut):** kein Springen per Tipp/Klick. Ziehen startet nur am Griff
  (Ring-Bereich, ±24° um die aktuelle Lautstärke, `onHandle`) und wirkt relativ (Drehwinkel → Schritte, an den Enden begrenzt).
  **Seit 2.2.3 (Entscheidung des Nutzers, Sicherheitsmaßnahme, steht in der README):** nur Ziehen am Griff und Knöpfe −/+.
  **Kein Mausrad, keine Pfeiltasten, kein „m“** (nicht wieder einbauen). Totzone `DEAD` = 6° vor dem ersten Schritt; quer gewischt (>24 px ohne Drehung) bricht ab.
- „Klang“ ist einklappbar und startet immer zugeklappt; zugeklappt zeigt die Kopfzeile eine Kurzfassung (Dirac, Balance, Direct).
- Dialoge: Bottom-Sheet auf dem Handy, zentriert ab 700 px. Escape schließt.

## Architektur
- **Steuerung:** Arcam-Protokoll „SH306E – IP/Serial programming interface for the SA30“, TCP-Port 50000.
  PDF: https://www.arcam.co.uk/ugc/tor/SA30/Custom%20Installation%20Notes/SH306E_RS232_SA30_4.pdf
  Befehl `21 Zn Cc Dl Data 0D`, Antwort `21 Zn Cc Ac Dl Data 0D`. `0xF0` heißt „abfragen“.
- **Befehle laufen seriell:** Eine Warteschlange schickt immer nur einen Befehl und wartet auf die Antwort (Timeout 1,2 s, ein Wiederholversuch bei Abfragen).
  Bedienbefehle haben Priorität 0, Abfragen Priorität 1. Gleiche Abfragen werden zusammengefasst. Nach jeder Einstellung wird der Wert neu abgefragt.
  Grund: Bei vielen gleichzeitigen Befehlen gingen Antworten verloren.
- **Neu lesen:** alle 10 s Power/Volume/Mute/Input/Heartbeat, alle 60 s alles, beim Öffnen der Einstellungen alles.
  Bei NET-Eingang alle 3 s Now-Playing (0x1C, 0x64 F0–F5).
- **Live-Status:** Server-Sent Events `/events`. Es werden nur Änderungen gesendet (`publish`).
- **Erreichbarkeit (seit 1.4.0):** Ein am Netzschalter ausgeschalteter SA30 meldet die TCP-Verbindung nicht ab. Deshalb gilt:
  `connected` erst nach der ersten Antwort; kommt `ALIVE_TIMEOUT` (15 s) lang keine Antwort, wird die Verbindung getrennt, `conn_error` gesetzt
  und `power` auf `null`. Danach Neuversuch alle 3 s. Zusätzlich TCP-Keepalive. Die UI zeigt dann „Verstärker nicht erreichbar“.
- **Ruhemodus (seit 1.7.0, in Go `wanted()`/`touch()`/`ensureConnected()`):** Ständige Abfragen verhindern den Standby des SA30 (beim Nutzer beobachtet, auch mit Home Assistant).
  Verbindung nur, solange `wanted()`: SSE-Abonnenten vorhanden oder letzte Nachfrage (`touch()`: `/`, `/api/*`, `/events`, POST) jünger als
  `IDLE_DISCONNECT` (Env `SA30_IDLE_DISCONNECT`, Standard 60 s, 0 = nie trennen). `/healthz` und Icons zählen nicht.
  Sonst trennen, `idle=True`. POST-Befehle rufen `ensure_connected()` (bis 6 s warten). SSE-Ping alle 5 s, `unsubscribe` → `touch()`.
  Browser: Seite im Hintergrund schließt den EventSource nach 30 s (`paused`), beim Zurückkehren neu verbinden.
- **API:** `GET /api/state`, `GET /api/scan` (Port 50000 im /24 durchsuchen), `POST /api/connect {ip}`, `POST /api/cmd {action,value}`,
  `GET /api/diag` (Klartext-Diagnose mit Rohbytes je Befehl, UPnP-Info, Webclient-Probe),
  `GET /api/radio/search?q=` (radio-browser.info, ohne q: Top DE), `POST /api/radio/play {station}`, `POST /api/radio/stop`,
- **CSRF-Schutz (seit 1.5.0):** `POST` nur mit `Content-Type: application/json`; `Sec-Fetch-Site` muss (falls gesendet) `same-origin`/`none` sein,
  `Origin` (falls gesendet) zum `Host` passen. Sonst 403. Grund: Eine fremde Webseite konnte per `fetch(..., {mode:"no-cors"})` Befehle schicken (getestet).
  Es gibt bewusst kein `do_OPTIONS`/CORS. Skripte (curl, Home Assistant) gehen weiter, wenn sie JSON schicken.
- **Ablehnungen (seit 1.6.0):** Antwortet der SA30 auf einen Bedienbefehl mit Answer Code ≠ 0 (0x82–0x86, siehe `ANSWER_CODES`),
  setzt der Server `cmd_error {msg, t}` und die UI zeigt einen Hinweis. Ausnahme: Codes in `quiet` (z. B. 0x37 während `setRoomEQ`; Python: `_set_roomeq`).
- **Server-Konfiguration** `~/.sa30remote.json` (Docker `/data/sa30remote.json`, 0600): `host`, `device_id`, `music` (in der App eingerichteter Musikserver mit Token, nie Passwort).
  **Keine Sender auf dem Server** (bewusste Entscheidung des Nutzers).

## Mehrsprachigkeit (seit 2.2.0)
- Wörterbuch `const L={de:{…},en:{…}}` in `web/index.html`, `t(key,{var})`. Statische Texte per `data-i18n` (Text), `data-i18n-html`, `data-i18n-attr="title=key,aria-label=key"`; `applyI18n()`.
  Neue Texte **immer in beiden Sprachen** anlegen. Haftungstext steht als `legalBody` im Wörterbuch.
- Sprache: `localStorage` `sa30lang` = `auto|de|en`; auto = Browser-Sprache beginnt mit `de` → Deutsch, sonst Englisch. Umschalter in Einstellungen und auf dem Haftungshinweis.
- Server bleibt deutsch (Log, `error`-Text für Skripte), schickt aber Codes: Fehler-JSON `{error, code, detail}` (`ampError{Code,Msg,Detail}`, `writeError`),
  `cmd_error {code: rejected|eq_failed, cc, ac, msg, t}`. Die Oberfläche übersetzt (`errText`, `cmdErrText`, `L.*.e/cc/ac`).
- `/api/diag?lang=en` (Überschriften, Befehlsnamen `queryNamesEN`; Verlaufseinträge bleiben deutsch). `/api/radio/search?country=XX` (Region der Browser-Sprache).
- README.md englisch, README.de.md deutsch. CHANGELOG und Code-Kommentare deutsch.

## Webradio (Entscheidung: über UPnP)
- Das Steuerprotokoll kennt kein Radio. Die Favoriten aus Arcam MusicLife/Airable sind nicht dokumentiert. Reverse Engineering des Webclients wurde **verworfen**.
- Stattdessen: Der Streaming-Teil des SA30 ist ein UPnP-MediaRenderer. Ablauf: SSDP-Suche (Unicast an Geräte-IP + Multicast) → AVTransport-controlURL
  → `Stop`, `SetAVTransportURI` (DIDL `object.item.audioItem.audioBroadcast`), `Play`.
  Vorher bei Bedarf einschalten und Eingang auf NET/USB (0x0B) stellen.
- `.m3u`/`.pls` werden serverseitig aufgelöst. Seit 1.3.0 holt der SA30 **alle Streams selbst, auch https** (Wunsch des Nutzers, am echten Gerät bestätigt).
  Das Handy und der Server streamen nie. Die Diagnose zeigt unter „Radio-Stream“ die zuletzt übergebene Adresse.
- **Presets:** max. **6 pro Gerät/Browser** in `localStorage` (`sa30presets`). Jedes Familienmitglied hat so eigene Sender.

## Eigene Musik (seit 2.6.0, Wunsch des Nutzers: Jellyfin mit https, API-Schlüssel, ein Benutzer, FLAC Hi-Res/OGG/MP3/MP4, ca. 100 GB)
- **Erweiterbar** (Wunsch des Nutzers): `MusicSource`-Schnittstelle, Oberfläche kennt nur generisches JSON. Anleitung `docs/music-sources.md` (Subsonic/Navidrome, Emby, Plex).
- Env: `SA30_JELLYFIN_URL`, `SA30_JELLYFIN_KEY`, `SA30_JELLYFIN_USER` (sonst erster Admin), `SA30_JELLYFIN_STREAM_URL` (Adresse für den SA30), `SA30_MUSIC_DIRECT`
  (Standard seit 2.13.1 `flac,mp3,aac,alac,wav,aiff,ogg,opus`), `SA30_MUSIC_MAX_RATE` (192000). Sonst FLAC-Umwandlung durch Jellyfin (`stream.flac?static=false&audioCodec=flac`), über
  Max.-Rate auf das höchste Vielfache derselben Familie (352,8 → 176,4). Umgewandelt = kein Spulen.
- **Einrichtung in der App (seit 2.7.0, Wunsch des Nutzers: Env zu kompliziert):** Karte „Eigene Musik“ (wenn `S.music===null`, „Nicht jetzt“ → `localStorage` `sa30musicHint=off`),
  Einstellungen → Musikserver, Dialog `#setupModal`: Adresse prüfen (`POST /api/music/setup/check`, ohne Schema https dann http, `…/web/#/…` wird abgeschnitten, `LocalAddress` als Vorschlag),
  Anmeldung Benutzer+Passwort (`/Users/AuthenticateByName`, DeviceId = `device_id` der Installation) oder API-Schlüssel, Adresse für den SA30, `POST /api/music/setup` (prüft mit einer Bibliotheksabfrage),
  `POST /api/music/setup/remove` (`/Sessions/Logout`), `GET /api/music/setup` (ohne Token). Gleiche Adresse + leeres Passwort = Anmeldung behalten; neue Adresse = neue Anmeldung (Token nicht an fremden Server).
  Env hat Vorrang und sperrt (`music_env_locked`). Fehlercodes `music_dns` (Hinweis `SA30_DNS`/IP, Wunsch des Nutzers), `music_tls`, `music_timeout`, `music_not_jellyfin`, `music_login`, `music_login_needed`.
  Simulator: Benutzer `musik`/`test`, `admin`/`admin`; Benutzer-Token dürfen `/Users` nicht lesen.
- Jellyfin-API ab 10.9 (`/Items?userId=`, `/Artists/AlbumArtists`, `/Playlists/{id}/Items`). `Fields` nur gültige ItemFields (`ChildCount,ItemCounts,MediaSources,ParentId`).
  Stream-URL mit `ApiKey` und `api_key` (SA30 kann keine Header). `Redact()` blendet den Schlüssel in Diagnose/Ereignissen aus. Cover für die Oberfläche über `/api/music/cover/<id>` (Server holt mit Schlüssel).
- **Player** (`player.go`): Warteschlange auf dem Server (max. 2000), `gen` verwirft alte Abfragen. Jede Sekunde `GetTransportInfo` + `GetPositionInfo` (pausiert 3 s, nach 1 h Pause Steuerung abgeben).
  Titelende = STOPPED, nachdem PLAYING gesehen wurde und Position ≥ Dauer − 6 s; STOPPED mitten im Titel = am Gerät gestoppt → abgeben. Startet nach 20 s nicht → überspringen, 3× → aufgeben.
  Lückenlos: `SetNextAVTransportURI`, sobald der Titel läuft; abgelehnt → `gapless=-1`, dann Wechsel per Abfrage. Andere `TrackURI` (nach 6 s) = jemand anderes spielt → abgeben.
  Vor automatischem Weiterschalten `checkAmp()` (verbunden, an, NET/USB), sonst abgeben (UPnP soll den SA30 nicht wecken). Webradio-Start ruft `player.takenOver()`.
  Zustand `player` {active,status,idx,len,rev,pos,pos_t,dur,repeat,seekable,note,source,track,error}; Position nur bei Abweichung > 1,5 s, Browser rechnet weiter. Warteschlange per `GET /api/music/queue` (bei `rev`-Änderung).
- API: `GET /api/music/browse?view=home|albums|artists|playlists|search|album|artist|playlist&id=&q=&sort=&start=&limit=`, `GET /api/music/queue`, `GET /api/music/cover/<id>?s=`,
  `POST /api/music/play {kind: album|playlist|artist|track, id, start|start_id, shuffle, mode: now|next|append}`, `POST /api/music/control {action: toggle|play|pause|next|prev|seek|jump|remove|clear|stop|repeat, value}`.
- UI: Karte „Musik“ (zuletzt hinzugefügt), Bibliothek `#lib` im Vollbild mit eigenem Verlauf (`history.pushState`, Zurück-Geste schließt Ebene für Ebene), Mini-Player (ab 600 px Lautstärke −/+, nur Knöpfe),
  Warteschlange `#queueModal`, Menü `#menuModal`. „Läuft gerade“ zeigt eigene Musik, wenn `musicActive()`. Haftungshinweis ergänzt, `LEGAL_V` = 2 (seit 2.10.0: 3, Lizenz).
- **Albumtitel (2.6.2):** Beim Nutzer zeigten Alben 0 Titel mit `ParentId`+`Recursive`. `albumTracks()`: erst direkte Kinder (wie Jellyfin-Web, ohne Recursive), dann rekursiv, dann `AlbumIds`; Weg in der Diagnose („Albumtitel“). Simulator: `FAKE_JF_PARENT=direct|none`.
- **Vom Nutzer bestätigt (2.6.2):** Bibliothek und Wiedergabe über den SA30 klappen („absolut perfekt“), mit `SA30_DNS` (DNS-Server des Heimnetzes) und Jellyfin-Domain (https).
- **Am echten Gerät noch ungetestet:** (Details nicht einzeln rückgemeldet) ob der SA30 die https-Adresse von Jellyfin annimmt, `SetNextAVTransportURI`, `GetPositionInfo`-Werte, Seek, Anzeige der DIDL-Metadaten.

## Bekannte Eigenheiten des echten Geräts (Entwickler-SA30, Firmware 1.72)
- Firmware 0x04 antwortet **ohne Echo-Byte**: `04 00 02 01 48` → 1.72. Wird behandelt.
- Direct 0x0F antwortet mit 2 Bytes `[Eingang, Status]`. Ausgewertet wird das letzte Byte.
- Dirac 0x37 → `01` = Profil 1 aktiv. 0x34 liefert 120 Bytes (6 × 20 Zeichen, mit 0x00 aufgefüllt), z. B. ein Profilname.
- **Dirac umschalten funktionierte am echten Gerät nicht** mit `0x37` + `0x00`–`0x06` (Tabelle im SH306E). Das Dokument widerspricht sich:
  Das Beispiel daneben schaltet EQ 1 mit `0xF1` ein. Außerdem gibt es RC5 16-30 „Audio (Room EQ on/off)“ = DIRAC-Taste.
  Seit 1.6.0 probiert `setRoomEQ` (Python: `_set_roomeq`) nacheinander Tabelle → Beispiel (`0xF0+n`) → DIRAC-Taste (bis zu 8×, nach jedem Druck abfragen)
  und merkt sich je „aus“/„Profil“ den erfolgreichen Weg (nur im Speicher). Jeder Versuch steht in der Diagnose („Dirac → …“).
  **Diagnose vom Nutzer (1.7.0):** „Dirac aus“ per Tabelle klappt: `→ 37 01 00`, `← 37 00 01 00`, danach Abfrage = 0.
  Danach zeigte das Display aber weiter „D“ (Dirac aktiv), obwohl die Abfrage `0` meldete: Gerät und Schnittstelle waren nicht synchron.
  Nachdem der Nutzer Dirac einmal **am Gerät** (DIRAC-Taste) ausgeschaltet hatte, zeigte die App das korrekt an, und Ein/Aus aus der App
  funktionierte danach zuverlässig in beide Richtungen. Ursache des Versatzes unklar (Firmware-Eigenheit?).
  **Wieder aufgetreten (2.4.2, Diagnose vom Nutzer, Eingang NET/USB):** 11× umgeschaltet, jeder `37`-Befehl mit `0x00` angenommen, Abfrage danach korrekt,
  Display zeigte weiter „D“. Nach einmal DIRAC-Taste am Gerät klappte die App wieder (Nutzer hat nur 1 Profil).
  **Diagnose 2.4.3:** Der erste DIRAC-Tastendruck (RC5 16-30) öffnet nur das Dirac-Menü im Display, danach wirkt der direkte Befehl `37 0n`
  (Display folgt). Bei offenem Menü schaltet ein weiterer Druck selbst weiter. Vom Nutzer bestätigt: klappt.
  **Seit 2.4.4** `setRoomEQ`: abfragen → (Ziel erreicht? fertig) → DIRAC-Taste (Menü öffnen) → abfragen (Menü war offen und schon umgeschaltet? fertig)
  → Tabelle, dann Beispiel → Rückfallweg Taste durchschalten (Profile+1, max. 7). Kein Merken des Wegs (`eqMethod` entfernt).
  Simulator bildet das Menü nach (erster Druck nur Menü, 5 s offen); `FAKE_DIRAC_KEY=0` schaltet die Taste ab.
  **Dirac ist je Eingang gespeichert** (Nutzer, 2.4.4): GAME aus, auf ARC gewechselt → Display „D“ (aktiv), aber Abfrage `37` liefert auf ARC
  weiter `00`, auch bei den Komplettabfragen 15 s später. Die Abfrage spiegelt also offenbar den zuletzt gesetzten Wert, nicht den des Eingangs.
  Diagnose 2.4.5 bestätigt: Abfrage nach Eingangswechsel liefert immer den zuletzt gesetzten Wert. Ein DIRAC-Tastendruck brachte sie auf den echten Stand.
  **Seit 2.5.0 (UX mit dem Nutzer abgestimmt, kein „unbekannt“ anzeigen):** `eqTrust` – `roomeq` wird nur veröffentlicht, wenn nach einem Tastendruck
  gelesen (`syncEQ`); Eingangswechsel, Einschalten, neue Verbindung → `forgetEQ()` (roomeq = null), Komplettabfragen überschreiben dann nicht.
  Aktion `eq_read` (`readRoomEQ`): Taste, dann abfragen; `eq_reading`. `syncEQ` (seit 2.5.1): letzter Druck < 6 s her und gleicher Eingang → nicht drücken
  (Menü offen, sonst würde es umschalten; Abfrage ist schon aktuell); anderer Eingang → bis 6 s warten, dann drücken (`keyIn`).
  UI: beim Aufklappen von „Klang“ `requestEQ()`. **Seit 2.5.1:** Eingangswechsel klappt „Klang“ zu (`setSound(false)`, Nutzer: Auslesen direkt
  nach dem Wechsel bei offenem „Klang“ klappte am echten Gerät nicht, Aufklappen danach schon); Auswahl mit Schimmer (`.seg.loading`) + Hinweis
  „Am SA30 erscheint dabei kurz das Dirac-Menü“; Kopfzeile zeigt Dirac nur bei sicherem Wert. `setRoomEQ`: `syncEQ` → abfragen → Tabelle/Beispiel → Taste durchschalten.
  Simulator: Dirac je Eingang, Abfrage = zuletzt gesetzter Wert, Taste synchronisiert, direkter Befehl wirkt erst nach Tastendruck.
  Falls es wieder auftritt: Diagnose holen (seit 2.4.2 Abschnitt „Ereignisse“: Bedienung mit Eingang, Befehl + Antwort, Dirac-Versuche, Fehler;
  vorher schob das Now-Playing-Polling auf NET den Dirac-Versuch aus den 120 Verlaufszeilen, Diagnose des Nutzers 2.4.0 war deshalb leer). Ein Test-Knopf „DIRAC-Taste senden“ (RC5 16-30 + Abfrage) wurde gebaut, aber nicht übernommen.
- **Ein/Aus:** `0x00` mit `0x01` lehnt der SA30 (FW 1.72) mit `0x85` ab (laut Dokument eigentlich gültig). RC5 16-123 (Power On) schaltet ein.
  Seit 1.8.1: Ein = `0x00/0x01` (quiet) + RC5 16-123, Aus = `0x00/0x00` (quiet) + RC5 16-124, danach Power sofort und nach 1,5 s abfragen,
  weil RC5 keine Zustandsantwort liefert. `send(..., quiet=True)` unterdrückt die Ablehnungsmeldung. Der Simulator bildet das nach.
- **Im Standby** meldet der SA30 Einstellungen nicht oder mit Platzhalterwerten (z. B. Auto-Standby `0` → wurde als „Aus“ angezeigt).
  Seit 1.8.0 ignoriert der Server Werte aus `powerDependent` (Python: `POWER_DEPENDENT`) (Helligkeit, Phono, Auto-Standby, Max.-Lautstärke, DAC, Dirac, Balance, Direct,
  Temperaturen, Signal, Kopfhörer, Samplerate), solange `power` nicht `True` ist, und setzt sie beim Ausschalten auf `null`.
  Die UI graut den Einstellungsblock (`#ampSettings`) dann aus, sperrt ihn (`inert`) und zeigt einen Hinweis.
- **Auf NET/USB** lehnt der SA30 Abfragen von Samplerate (`44 85 01 f0`) und Analog Direct (`0f 85 02 0b 00`) mit `0x85` ab (Diagnose 2.0.0).
  Seit 2.0.1: bei `0x85` (nur eingeschaltet) `samplerate = null` bzw. `direct = null`, `direct_available = false`; die UI graut „Analog Direct“
  aus („Nur bei analogen Eingängen verfügbar“). Beim Eingangswechsel werden `0x0F`, `0x44`, `0x5A` sofort neu abgefragt. Simulator bildet das nach.
  **Seit 2.5.2:** `direct_available` aus fester Liste `analogDirect` (SH306E, Befehl 0x0F: PHONO 1, AUX 2, PVR 3, STB 5, CD 6), weil der SA30 die
  Direct-Abfrage auch auf ARC normal beantwortet (`0f 00 02 0d 00`). 0x0F-Antworten mit anderem Eingangsbyte (vor dem Umschalten) werden verworfen;
  `direct`-Befehl an nicht-analogem Eingang → 400. Nutzer sah Analog Direct auf NET wählbar (Screenshot 2.5.1).
  **Vom Nutzer bestätigt (2.5.2):** Dirac je Eingang (Auslesen beim Aufklappen, Zuklappen beim Eingangswechsel) und Analog Direct funktionieren.
- Manche Antworten kommen doppelt (z. B. 0x59). Das ist harmlos.
- Mute: `0x00` = stumm, `0x01` = nicht stumm.
- **Maximale Lautstärke** (vom Nutzer beobachtet, 2.2.1): Max. 75, auf NET aber Schluss bei 50 → das ist **0x67 „Maximum Streaming Volume“** (SH306E Issue 2.0).
  Seit 2.2.2: `maxvol_stream` im Zustand (powerDependent), Einstellung in der UI, Grenze = min(0x66, 0x67 auf NET/USB) in `maxVolume()` (Server) und `maxv()` (Browser).
  Nach jedem `volume`-Befehl wird 0x0D neu abgefragt. Simulator: `0x67 = 50`, begrenzt wie das Gerät.

## UPnP-Dienste des echten SA30 (Diagnose 2.11.3, Firmware 1.72)
- Renderer: **Rygel/GUPnP 1.4.1** (`SERVER: Linux/4.9.68 UPnP/1.0 GUPnP/1.4.1`), `MediaRenderer:2` mit `AVTransport:2`, `RenderingControl:2`, `ConnectionManager:2`
  (Control-Pfade `/Control/LibRygelRenderer/…`, Port 16500), dazu `urn:schemas-tencent-com:service:QPlay:1`. **Kein OpenHome.**
- Weboberfläche `/index.fcgi` mit `/jsapi/nsdk-api.js` (Schnittstelle des Streaming-Moduls; darüber führt die offizielle App MusicLife vermutlich ihre Warteschlange im Gerät).
- **Entscheidung des Nutzers (2.11.3):** Beim heutigen Weg bleiben (Warteschlange auf dem Server, UPnP). nSDK nicht auslesen/nachbauen, QPlay nicht verfolgen
  („Wer einen Medienserver hat, kann auch unseren Dienst installieren“). Offen: ob der SA30 `SetNextAVTransportURI` annimmt (Diagnose „lückenlos: ja/nein“ nach einem Titelwechsel).
- **DIDL_S-Spur (2.11.4, Idee für eine iOS-App ohne eigenen Server):** Rygel kann seit 2012 DIDL_S-Playlists per `SetAVTransportURI` selbst abspielen
  (Next/Previous über AVTransport), Unterstützung in Firmwares aber teils nicht „verdrahtet“. Stufe 1 (gebaut): Diagnose zeigt `GetProtocolInfo` (Sink) und die AVTransport-Befehle,
  Ergebnis „→ DIDL_S-Playlists gemeldet“ oder nicht. Stufe 2 (nur nach Rücksprache): Test-Playlist mit 2–3 Titeln senden und prüfen, ob der SA30 selbst weiterspielt.
  **Ergebnis am echten SA30 (Diagnose 2.11.4):** Sink meldet `text/xml:DLNA.ORG_PN=DIDL_S` und `audio/mpegurl`/`audio/x-mpegurl` (M3U); AVTransport:2 kennt
  `Next`, `Previous`, `SetPlayMode`, `SetNextAVTransportURI`, `GetMediaInfo_Ext`, `GetDeviceCapabilities`. Formatliste (80 Einträge) nennt auch OGG/Vorbis, DSF/DFF, AIFF, WMA
  (gemeldet heißt nicht sicher abspielbar; Standard `SA30_MUSIC_DIRECT` bleibt vorerst).
  **Stufe 2 (2.12.0, `plstest.go`, in 2.14.0 entfernt, Code in fe77c72):** Knopf „Playlist-Test“ (Einstellungen → Einrichtung), 5 Titel (zuletzt hinzugefügt), Format DIDL_S oder M3U, Datei unter `/plstest/<Token>.xml|.m3u`
  (Basis = Adresse des Browsers, `baseURL()`, localhost abgelehnt `plstest_local`; Ausnahme vom Passwortschutz, Token gilt nur während des Tests). Antwort mit `contentFeatures.dlna.org: DLNA.ORG_PN=DIDL_S`
  (Rygel prüft per HEAD Typ + Features). Beobachtung alle 2 s (GetMediaInfo NrTracks/CurrentURI, GetPositionInfo Track/TrackURI, Now Playing), Ende bei App-Musik/Webradio/fremder URI, Stopp, 45 min.
  `POST /api/music/plstest {action: start|status|next|prev|stop, format}`.
  **Erster Versuch am Gerät (2.12.0):** Rygel **0.38.3** (User-Agent). DIDL_S → 714, weil 0.38.3 `Content-Type` wörtlich mit `text/xml` vergleicht (Quelltext `rygel-av-transport.vala`, Tag rygel-0.38.3) → seit 2.12.1 genau `text/xml`.
  M3U angenommen, Playlist geholt, Display zeigte kurz den Titel, aber kein Ton, TRANSITIONING: `set_playlist_uri` (rygel-default-player-controller.vala) setzt `player.mime_type` nicht,
  der Typ bleibt von der letzten Einzeladresse → seit 2.12.1 vorher Titel 1 einzeln per SetAVTransportURI (ohne Play). Gemischte Formate in einer Playlist wären damit weiter heikel.
  **Vom Nutzer bestätigt (2.12.1, DIDL_S, 5 × AAC von Jellyfin über https):** Der SA30 spielt die Playlist selbst durch (Titel 1 → 2 von allein), Display zeigt den jeweiligen Titel,
  Vor/Zurück und Pause/Play an der Fernbedienung und per UPnP `Next`/`Previous` aus der App funktionieren, `GetPositionInfo` meldet Track n/5 + TrackURI + Position.
  Beim Wechsel kurz TRANSITIONING (ca. 2 s bei Next; ob der automatische Wechsel hörbar lückenlos ist, noch offen). M3U klappt auch mit 2.12.1 nicht (Nutzer); nicht weiter verfolgt, DIDL_S trägt Metadaten und protocolInfo je Titel.
  Folge: Eine iOS-App könnte den SA30 ohne eigenen Server bespielen (Playlist-Datei nur beim SetAVTransportURI kurz bereitstellen).
  **Gemischte Formate (2.12.2):** Variante `mixed` (`pickMixed`: Titel nach Stream-Medientyp gruppiert, abwechselnd A,B,C,A,B), Protokoll meldet „hängt seit 15 s in TRANSITIONING“.
  Simulator `FAKE_MIME_STRICT=1`. **Am Gerät (Nutzer, 2.12.2): klappt** – AAC → MP3 → AAC und zurück per Next/Previous, jeder Titel spielt, Display folgt.
  Der Player erkennt das Format also selbst, sobald der Medientyp ein Audiotyp ist (Vorab-Trick mit Titel 1 bleibt sinnvoll). FLAC in der Mischung noch unbestätigt.
  `Next` auf dem letzten Titel → Fehler 711 (Ende der Playlist, normal).
  **2.12.3:** Variante `big` (`pickMany`, bis 1000 Titel, Album für Album), `SetAVTransportURI` mit 120 s (`soapT`), Aktion `jump` (`Seek` `TRACK_NR`). **Am Gerät (Nutzer):** 1000 Titel (~1 MB) angenommen nach 1,8 s, Track 1/1000, Seek TRACK_NR 900/42 sofort, Next flüssig.
  **2.12.4:** `replace_now` (SetAVTransportURI mit [laufender Titel + Rest umgekehrt], dann Seek REL_TIME) und `replace_end` (`pending`, Abfrage alle 0,3 s, bei Titelwechsel neue Liste);
  laut Rygel-Quelltext greift eine per SetNextAVTransportURI angehängte Playlist erst nach dem Ende der aktuellen Liste (`next()`), taugt also nicht zum Ändern.
  Metadaten-Test: `<desc nameSpace="urn:sa30remote:queue:1">kind:id,id,…</desc>` im Item der Metadaten, Rücklesen per GetMediaInfo (`checkMeta`), abgelehnt → ohne.
  **Am Gerät (Nutzer, 2.12.4, 1000 Titel):** Metadaten mit 1000 IDs (32 kB) kommen **unverändert zurück** ✓, TrackMetaData (1060 Bytes) mit Titel ✓. Ersetzen einer 1000er-Liste:
  SetAVTransportURI 1,8–1,9 s (Rygel lädt + liest), danach `Play` → 701 (spielt schon), Titel beginnt von vorn (Seek wurde wegen des 701 nicht gesendet → 2.12.5).
  „Am Titelende“: Wechsel bemerkt, neue Liste spielt ca. 2 s später (alter nächster Titel lief kurz an?).
  **2.12.5 (5 Titel):** kleine Liste lädt in 0,1–0,2 s. Ersetzen startet den laufenden Titel immer neu; Seek 0,2 s danach angenommen, aber wirkungslos (SA30 noch TRANSITIONING)
  → 2.12.6 wartet auf PLAYING, spult dann, prüft die Position. **Am Gerät (Nutzer, 2.12.6, 5 Titel):** SetAVTransportURI 0,1 s, PLAYING nach ca. 1 s, Seek wirkt („Spulen hat gewirkt ✓“), fertig nach 2,5–2,7 s.
  Ersetzen sofort = deutlich hörbar (Anfang, dann Sprung); „Am Titelende ersetzen“ mit 5 Titeln unauffällig. Offen: Lückenlosigkeit beim automatischen Wechsel.
  **Normale Wiedergabe (Server-Warteschlange):** „Weiter“ an der Fernbedienung klappt (Nutzer, 2.12.6): Rygel springt zur per SetNext vorab übergebenen Adresse, `player.go` erkennt `TrackURI == nextURI` → `advancedLocked()`. „Zurück“ springt nur an den Titelanfang (Nutzer). Fernbedienungstasten selbst sieht der Server nicht. Folgerung: Änderungen der Warteschlange am Titelende übergeben (betreffen nur künftige Titel), kleines Fenster statt 1000.
  **Entscheidungsvorlage:** `docs/adr/0001-warteschlange-im-sa30.md` (A Server-Warteschlange bleibt vorerst Standard, B Mischform Server hält Liste + SA30 spielt DIDL_S = bevorzugter nächster Schritt, C iOS/macOS ohne Server mit Metadaten-Trick; seit 2.12.6 **angenommen: A bleibt**, Entscheidung des Nutzers; B nicht umsetzen).
  **ADR 0002** (`docs/adr/0002-server-und-app-version.md`, **angenommen: Option 2**, Entscheidung des Nutzers 2026-12-10; vorerst kein Umbau): ein Repository/ein `main`, gemeinsamer Go-Kern (gomobile, WebView), Wiedergabe-Art nach Plattform per Build-Tags (Heimserver Docker/Pi = A; iOS-App **und Desktop-App** macOS/Linux/Windows = Playlist C, damit nach dem Zuklappen weiterläuft; App ergänzt Änderungen am Titelende und Wiederholen, solange sie läuft; Nachtrag 2026-12-10, Entscheidung des Nutzers), App nutzt vorhandene Server-Version; erst Release der Server-Version.
  **Playlist-Player (2.16.0, `core/player_playlist.go`):** `Config.Playlist` (setzt `mobile`, statt Build-Tags), gleiche API, `player.mode`. Playlist bis `plWindow`=100 Titel ab dem gewählten (Wiederholen: von vorn weiter),
  `plServer` = eigener HTTP-Dienst auf der IP zum SA30 (`localIPFor`), `/pl/<Token>.xml`, nur aktuelle + vorige Liste. Titel 1 vorher einzeln (Medientyp), Play 701 = ok.
  Weiter/Zurück/Springen in der Liste per `Seek TRACK_NR` (`plJump`), sonst neue Liste. Warteschlange geändert (`queueChangedLocked` → `pl.dirty`) oder Listenende naht → neue Liste beim nächsten Titelwechsel (Abfrage dann 0,4 s).
  `plTick`: `Track n` → `plTrackLocked` (Index per Titel-ID), fremde `CurrentURI` → abgeben, STOPPED am letzten Track ohne gesehenes PLAYING = lief im Schlaf zu Ende. Streams parallel und gemerkt (`p.streams`).
  Simulator-Test: eigenes kleines `main` mit `cfg.Playlist = true` (nicht im Repo), `kill -STOP` simuliert die schlafende App. Am echten SA30 ungetestet.
  **Wiederaufnahme (2.17.1, Wunsch des Nutzers, `core/player_resume.go`):** `plSaveLocked` legt die Warteschlange (bis `plSavedMax`=300 IDs, Index, Track→ID-Zuordnung `w`, Wiederholen; JSON+gzip+base64)
  als `<desc nameSpace="urn:sa30remote:queue:1">` im CurrentURIMetaData der Playlist ab. `resumeWatch` (nur Playlist-Modus, ab `App.Start`) prüft alle 4 s, wenn Player ruht, Oberfläche offen, SA30 an + NET/USB:
  GetMediaInfo → `parsePlSaved` → gleiche Quellenart → Titel per `Tracks("track", ids)` in 50er-Stücken vom eigenen Musikserver → Track n aus GetPositionInfo → Player aktiv (alte Playlist-URL, Streams unbekannt).
  `resumeTried` verhindert Wiederholversuche je URL und die Übernahme nach Abgabe wegen 1 h Pause. Mit Simulatoren geprüft (Kern beendet → zweiter Kern übernimmt, Weiter/Zurück/Springen/Einreihen).
  **ADR 0003** (`docs/adr/0003-plattformen-gleich-halten.md`, angenommen 2026-12-10): Server, iOS und macOS gleich halten. Logik nur in `core/` (CI prüft: kein Netzwerkcode in Swift),
  eine HTTP-Schnittstelle (`docs/api.md`, Zustandsschlüssel-Liste, CI prüft Swift), Funktionsliste `docs/features.md`, Unterschiede meldet der Kern, alles bei jedem Push bauen (seit 19.12.2026: lokal prüfen, Workflows nur von Hand, Nachtrag in der ADR),
  eine Kernversion + App-Nummern, gemeinsames Wörterbuch geplant.
  **Umgesetzt (2.15.1, angepasst 2.17.0):** `core/statekeys.txt` (Schlüssel + Bedeutung; per `go:embed`, `checkStateKeys` in `TestMain` → Publish bricht bei unbekanntem Schlüssel ab; Spalte `alle|web` seit 2.17.0 ohne Wirkung),
  `tools/check-platforms.py` (Workflow „Test“, nur von Hand; lokal vor jedem Push): kein `import Network`/`NW…`/Sockets/Port 50000/UPnP/radio-browser in Swift, `URLSession`/`URLRequest` nur in `Core.swift`, `MARKETING_VERSION` = `core.Version`.
  **Neuer Zustandsschlüssel = in `statekeys.txt` eintragen.** Neue Route → `docs/api.md`, neue Funktion → `docs/features.md`.
  Musikserver selbst können den SA30 nicht bespielen (Jellyfin „Play To“ im DLNA-Plugin unzuverlässig, Navidrome-Jukebox nur lokaler Ausgang).

## UPnP-Ereignisse und Formattest (seit 2.13.0, Wunsch des Nutzers; Formattest seit 2.14.0 entfernt)
- **Weiche** (`events.go`): `Player.run()` ruft `ev.start()`: `SUBSCRIBE` an die eventSubURL des AVTransport (`Radio.eventURL()`), CALLBACK `http://<IP:Port>/upnp/event/<Token>`.
  Kommt binnen 5 s die erste NOTIFY (Rygel schickt sofort den ganzen Zustand), gilt `usable()`: Abfrage nur alle 5 s (Pause 10 s), jede NOTIFY weckt `tick` sofort (`wakeC`); sonst UNSUBSCRIBE und Abfrage jede Sekunde wie bisher.
  Verlängern nach halber Laufzeit, Fehler → zurück zur Abfrage. `ev.stop()` beim Ende von `run()`. Nach lückenlosem Wechsel `ev.poke()` (nächsten Titel gleich vorab übergeben).
  Route: Methode `NOTIFY` auf `/upnp/event/` ohne Passwortschutz, Token + SID geprüft, sonst 412. Titelende über `estPosLocked()` (Position weitergeschätzt).
- **GUPnP 1.4.1 (Quelltext `gupnp-service.c`, CVE-2020-12695):** Rückmeldeadresse muss eine **IP im Netz des SA30** sein (Domain wird ignoriert, keine Rückmeldung → 412).
  Kandidaten: `LocalAddr` der Verbindung zum SA30 (Host-Netz/PC; nicht mit `--local`) und die im Browser benutzte LAN-IP (`noteHost`, nur ohne X-Forwarded-Host). Loopback nur, wenn der Verstärker auf 127.0.0.1 läuft (Simulator).
  **Beim Nutzer (Bridge-Netz + Traefik) bestätigt nicht nutzbar** (Diagnose 2.13.0: „Abonnieren abgelehnt (HTTP 412 …)“, Wiedergabe lief normal mit Abfrage weiter), außer er öffnet die App über `http://<LAN-IP>:8030` (`SA30_BIND=0.0.0.0`). Keine neue Env (Wunsch: kein `SA30_ADVERTISE_HOST`).
- **Formattest (bis 2.13.1, in 2.14.0 entfernt; Ergebnisse oben unter „Formate des SA30“)** (`fmttest.go`, Einstellungen → Einrichtung): `POST /api/music/fmttest {action: status|scan|play|stop|heard, key, value}`. Scan im Hintergrund (`pickMany` bis 2000 Titel),
  Klassen `fmtKey` (Codec + Bittiefe/Abtastrate, DSF/DFF), `today` nach `needsTranscode`. Abspielen ohne Umwandlung (`directStreamer`: Jellyfin `static=true`, Subsonic `format=raw`; DLNA wie immer),
  prüft Annahme, Position ≥ 2 s, Spulen auf 1:00 (bei Titeln ≥ 90 s); Ton gibt der Nutzer an. Ergebnis in der Diagnose („Formattest“). Danach `SA30_MUSIC_DIRECT`-Standard anpassen.

## iOS-/macOS-App (Ordner `ios/`; seit 2.15.0 im Hauptzweig)
- **Seit 2.17.0 (Entscheidung des Nutzers, ADR 0002 Nachtrag): Die App zeigt die Weboberfläche des Kerns** im WKWebView (`Views/WebShell.swift`),
  dieselbe wie die Server-Version, mit allen Funktionen. Grund: Die SwiftUI-Oberfläche (bis 1.5.0) lief weit hinterher (keine Mediathek/Player/Assistent,
  eigene Version) und war träge. **Keine SwiftUI-Bildschirme mehr nachbauen** – neue Funktionen nur in `core/web/index.html`; Native nur, wo eine Webseite es nicht kann.
  Spätere Veröffentlichung im **App Store** (Richtlinie 4.2: Hybrid ok, Risiko mittel → Vorführmodus für die Prüfung im Kern geplant, Prüfnotizen mit Video),
  iPhone, iPad und Mac, Bundle-ID `de.christianpusch.sa30remote`, Name „SA30 Remote“.
- **Kern:** `mobile.Start` (gomobile, `SA30Core.xcframework`, `ios/build-core.sh` bzw. Workflow `ios.yml` Job `core`; `go.mod` bleibt ohne Abhängigkeiten)
  lauscht auf **`127.0.0.1:38030`** (`mobile.AppPort`, fest wegen gleicher Origin → localStorage bleibt; belegt → Zufallsport), Zugang per Cookie `sa30app`
  (= Zufallspasswort je Start, `Config.AuthCookie`, weil EventSource keinen Header kann; Basic Auth geht weiter). `IdleDisconnect` 3 s, `Playlist: true`.
  Einstellungsdatei `sa30remote.json` in Application Support.
  **Seit 2.17.3:** macOS/iOS schließen den lauschenden Socket im Hintergrund (CI: Port CLOSED, Verbindung abgelehnt) → Wache in `mobile` alle 2 s + `Core.revive()` bei `.active` lauscht auf demselben Port neu (`mobile.Revive`). **Geräte-Eigenheiten, Musik usw. nur in `core/`.**
- **Swift (9 Dateien):** `App/SA30RemoteApp.swift` (RootView: Einführung → WebShell, Ladering bis `didFinish`), `Model/AppModel.swift` (Kern starten, Hintergrund),
  `Model/Prefs.swift` (Sprache, Einführung, einmalige Übernahme von `sa30presets`/`sa30cfg`/Sprache der alten App in localStorage, gleiches Format; `sa30onb=1` für bestehende Nutzer),
  `Model/L10n.swift` (nur Einführung/Startfehler), `Network/Core.swift` (Start, Cookie, `pageRequest`; einzige Datei mit URLRequest/URLSession),
  `Views/Onboarding.swift`, `Views/Theme.swift` (Farben, Glas, Seg, PrimaryButton, Spinner), `Views/WebShell.swift`.
  WebShell: Kennung `SA30RemoteApp/<Version>` im User-Agent, fremde Links/`target=_blank` → Safari, `confirm()`/`alert()` als UIAlert, Haptik („tap“, „tick“ je Lautstärkeschritt),
  kein Zoom/Gummiband, `allowsBackForwardNavigationGestures` (Bibliothek nutzt pushState), WebContent-Absturz → neu laden, `isInspectable` nur Debug.
- **Weboberfläche im App-Modus** (`APP` aus dem User-Agent, `html.app`): Viewport ohne Zoom, kein Markieren (außer Eingabefeldern), `overscroll-behavior:none`,
  Klasse `no-app` = in der App ausgeblendet (seit 2.17.2: Spendenhinweis + „Kaffee spendieren“, App Store 3.1.1, Wunsch des Nutzers).
  `haptic()` in `cmd()`, `window.sa30Pause`/`sa30Resume` (App ruft sie bei Hintergrund/Vordergrund; Kern trennt nach 3 s, App bleibt 5 s wach). Im Browser unverändert.
- **Einführung (nativ, seit iOS 1.1.0):** 4 Seiten vor der Frage nach dem lokalen Netzwerk; `UserDefaults` `sa30onboarding` = `Prefs.onboardingVersion` (bei inhaltlichen Änderungen erhöhen).
  Keine Versprechen in den Texten. Danach Haftungshinweis und Assistent der Weboberfläche.
- **Startparameter:** `-sa30Intro <1…4>`, `-sa30Web 1` (Einführung überspringen), nur Debug `-sa30WebStorage "k=v,…"` (localStorage vorbelegen).
  Workflow `ios-screenshots.yml`: startet `tools/sim` (Verstärker, UPnP, Jellyfin; iOS-Simulator teilt 127.0.0.1), schreibt `sa30remote.json` in den App-Container,
  fotografiert Einführung, Haftungshinweis, Hauptseite (iPhone + iPad) nach `docs/ios-screenshots/`. `ios.yml` Job `mac`: Startprobe mit `-sa30Intro 2` und `-sa30Web 1`
  (läuft nach 8 s, Kern antwortet auf 38030 mit 401). Der alte Vorführmodus (`-sa30Demo`, `Demo.swift`) ist entfallen.
- **Versionierung:** `MARKETING_VERSION` = `core.Version` (prüft `tools/check-platforms.py`), `CURRENT_PROJECT_VERSION` bei jeder Änderung +1. Stand: 2.17.13 (26).
- **Mac (Mac Catalyst, seit 1.4.0):** gleiche Bundle-ID, Sandbox `ios/SA30Remote-mac.entitlements` (network.client + network.server), Fenster min. 420 × 640.
  Plattform-Sonderfälle nur mit `#if targetEnvironment(macCatalyst)`. Unter Catalyst: jedem `.sheet` `.environment(app)` mitgeben (1.4.1), kein `.interactive()`-Glas (`Glass.app()`).
  Artefakt `SA30Remote-mac` (ad hoc signiert). GitHub-macOS-Runner waren 12/2026 oft ohne Kapazität (Läufe abgebrochen): dann lokal bauen (`ios/build-core.sh`, Xcode, Team wählen).
- Swift-5-Sprachmodus, alles `@MainActor`. Xcode-Projekt von Hand (`objectVersion 77`, synchronisierte Ordner), `Info.plist` außerhalb (`ios/SA30Remote-Info.plist`).
  **Hier gibt es keinen Swift-Compiler:** Bauen per GitHub Actions (Runner `macos-26`, Xcode 26 mit Mindestsystem iOS 26 in der Arbeitskopie) oder beim Nutzer in Xcode. Kein `git push --force`.
- **Impressum/Datenschutz:** https://vibedadventures.de/impressum, https://vibedadventures.de/datenschutz/amp-remote (Datenschutz-URL für App Store Connect).
  **Seit 2.17.0 fehlen die Links** (waren in der SwiftUI-App): in der Weboberfläche ergänzen (mindestens in der App), vor der Einreichung. Datenschutzseite muss den Musikserver nennen (Repo `chpusch/vibedadventures`, hier kein Zugriff).
- Offen: Vorführmodus im Kern für die App-Prüfung; „Kein Zugriff aufs lokale Netzwerk“ eigens erkennen; Einführung erneut anzeigen aus der Weboberfläche; Playlist-Player am echten SA30 testen.

## Offene Punkte / Ideen
- Webradio über UPnP läuft beim Nutzer (Bridge-Netz, Traefik). **Bestätigt (1.3.0):** Der SA30 (Firmware 1.72) spielt https-Sender direkt ab,
  ohne Weiterleitung über den Server. Die frühere https-Weiterleitung wurde in 2.3.0 entfernt.
- Dirac-Anzeige: vom Nutzer am echten Gerät bestätigt (zeigt aktiv + Profilname korrekt).
- Veröffentlichung: öffentliches Repo `chpusch/sa30-remote` (2026-12-20), erster Release v2.17.13.
  Keinen Arcam-Code und kein Logo übernehmen.
- Playlist-Test und Formattest vor dem Release entfernt (2.14.0). `pickMany`, `didlItem`, `baseURL` usw. für eine spätere App aus fe77c72 holen.
