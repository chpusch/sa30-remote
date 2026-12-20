# ADR 0001: Wer führt die Warteschlange – SA30 Remote oder der SA30?

- **Status:** Angenommen: **Option A** (Entscheidung des Betreuers, 2.12.6). B wird nicht umgesetzt, C bleibt eine Idee für später.
- **Datum:** 2026-12-04
- **Version zum Zeitpunkt:** 2.12.2, ergänzt bis 2.12.6
- **Betrifft:** `player.go`, `plstest.go` (in 2.14.0 entfernt, Code im Stand fe77c72 auf `main`), eine mögliche iOS-App

## Kontext

SA30 Remote spielt eigene Musik (Jellyfin, Navidrome/Subsonic, UPnP/DLNA) über den UPnP-Renderer des SA30 ab. Heute führt **der Server** die Warteschlange:
Er übergibt jeden Titel einzeln (`SetAVTransportURI`, vorab `SetNextAVTransportURI`), fragt jede Sekunde den Stand ab (`GetTransportInfo`, `GetPositionInfo`)
und schaltet selbst weiter. Das läuft beim Betreuer stabil („absolut perfekt“, 2.6.2).

Die Frage kam über eine iOS-App auf: Kann der SA30 eine Warteschlange **selbst** abspielen, damit kein eigener Server nötig ist?
Musikserver selbst können den SA30 nicht bespielen (Jellyfin „Play To“ im DLNA-Plugin unzuverlässig, Navidrome-Jukebox nur lokaler Ausgang).
Die Schnittstelle der offiziellen App (nSDK) und QPlay wurden bewusst nicht verfolgt (2.11.3).

### Befunde am echten SA30 (Firmware 1.72, Rygel 0.38.3 / GUPnP 1.4.1)

| Befund | Quelle |
|---|---|
| Der Renderer meldet DIDL_S- und M3U-Playlists (`GetProtocolInfo`) und kennt `Next`, `Previous`, `SetPlayMode`, `SetNextAVTransportURI`. | Diagnose 2.11.4 |
| **DIDL_S-Playlist mit 5 Titeln: Der SA30 spielt sie selbst durch**, das Display zeigt den jeweiligen Titel, Vor/Zurück und Pause/Play gehen an der Fernbedienung und per UPnP. `GetPositionInfo` meldet „Track n/5“, TrackURI und Position. | Playlist-Test 2.12.1 |
| **Gemischte Formate** (AAC ↔ MP3) in einer Playlist spielen; FLAC in der Mischung noch unbestätigt. | Playlist-Test 2.12.2 |
| Rygel 0.38.3 verlangt den Content-Type wörtlich `text/xml` (sonst Fehler 714) und setzt bei Playlists den Medientyp des Players nicht neu. Abhilfe: vorher Titel 1 einzeln übergeben. | Quelltext `rygel-av-transport.vala`, `rygel-default-player-controller.vala` (Tag rygel-0.38.3) |
| **1000 Titel** (ca. 1 MB DIDL_S, AAC und MP3 gemischt): angenommen nach **1,8 s**, „Track 1/1000“, Springen zu Titel 900 und 42 (`Seek` `TRACK_NR`) sofort, Next/Previous flüssig. | Playlist-Test 2.12.3 |
| Rygel gibt bei `GetMediaInfo` die beim Abschicken mitgegebenen Metadaten (`CurrentURIMetaData`) **unverändert zurück** (getestet mit 1000 IDs, ca. 32 kB), bei `GetPositionInfo` die Metadaten des aktuellen Titels (mit Titel). Die übrigen Titel der Playlist gibt er **nicht** heraus. | Playlist-Test 2.12.4 |
| **Playlist während der Wiedergabe ersetzen:** Eine neue Liste startet den laufenden Titel immer von vorn. Kleine Liste (5 Titel) lädt in 0,1–0,2 s, 1000 Titel in 1,8–1,9 s. Danach `Seek` `REL_TIME` erst wirksam, wenn der SA30 wieder PLAYING meldet (ca. 1 s); dann springt er an die alte Stelle. Insgesamt **ca. 2,5 s Unterbrechung** mit Neustart und Sprung, **deutlich hörbar** (Nutzer). | Playlist-Test 2.12.5/2.12.6 |
| Ersetzen **am Titelende** (beim Titelwechsel neue Liste schicken): mit 1000 Titeln lief der alte nächste Titel kurz an, bevor die neue Liste spielte; **mit 5 Titeln unauffällig** („da passt alles“). | Playlist-Test 2.12.4/2.12.6 |
| M3U-Playlists spielen nicht (angenommen, aber kein Ton). | Playlist-Test 2.12.0/2.12.1 |
| Das Anhängen einer weiteren Playlist per `SetNextAVTransportURI` sind im Quelltext vorhanden, am Gerät ungetestet. | Quelltext |
| Rygels Standard-Steuerung kennt nur den Abspielmodus `NORMAL` (`is_play_mode_valid`): Wiederholen/Zufall muss weiter der Steuernde übernehmen. | Quelltext |
| Der SA30 muss die Playlist-Datei per HTTP(S) abholen können, und zwar genau beim `SetAVTransportURI`. | Rygel lädt sie vor der Antwort |

## Optionen

### A – Warteschlange bleibt auf dem Server (heutiger Stand)

- **Pro:** läuft und ist am Gerät bestätigt; volle Kontrolle (Einfügen, Entfernen, Wiederholen, Zufall, 2000 Titel); keine neue Erreichbarkeitsanforderung (der SA30 holt nur Streams vom Musikserver).
- **Beobachtet (2.12.6):** „Weiter“ an der Fernbedienung klappt auch hier, weil der nächste Titel per `SetNextAVTransportURI` vorab beim SA30 liegt; der Server erkennt den Wechsel an der `TrackURI`. „Zurück“ springt nur an den Titelanfang (am Gerät bestätigt), weil der SA30 keinen vorherigen Titel kennt.
- **Contra:** Server muss laufen, sonst endet die Musik nach dem aktuellen Titel; Abfrage jede Sekunde; Vor/Zurück an der Fernbedienung wirken nur auf den einen übergebenen Titel; ob `SetNextAVTransportURI` lückenlos klappt, ist noch offen.

### B – Mischform: Server hält die Warteschlange, der SA30 spielt sie als DIDL_S-Playlist

Der Server bleibt die Quelle der Warteschlange für alle Geräte (wie heute, live per Events). Er übergibt sie dem SA30 aber als eine Playlist statt Titel für Titel,
beobachtet nur noch („Track n/N“ → aktueller Titel für alle Geräte, auch nach Tastendruck an der Fernbedienung) und schickt bei Änderungen die neue Liste.
Zusätzlich kann er die Warteschlange kompakt (IDs des Musikservers) in die Metadaten schreiben, damit auch eine App ohne Server sie aus dem SA30 lesen kann.
Rückfallebene: der heutige Weg (A), wenn der SA30 SA30 Remote nicht erreicht.


- **Pro:** Der SA30 spielt selbstständig weiter (auch bei Neustart des Containers); Fernbedienung (Vor/Zurück) wirkt auf die ganze Warteschlange; weniger Abfragen (nur noch für die Anzeige); gleiche Technik wie eine spätere iOS-App.
- **Contra / offen:**
  - **Erreichbarkeit:** Der SA30 muss SA30 Remote erreichen. Beim Traefik-Aufbau des Betreuers klappt das über die Domain (getestet). Mit `127.0.0.1:8030` ohne Domain nicht. Eine feste „Adresse für den SA30“ wurde in 2.3.0 bewusst entfernt (`SA30_ADVERTISE_HOST`) und soll nicht zurückkommen; tragfähig ist nur die Browser-Adresse wie im Test.
  - **Änderungen während der Wiedergabe** („als Nächstes“, Entfernen, Zufall): Playlist neu schicken. Sofort ersetzen geht, kostet aber ca. 2,5 s (Titel startet neu, dann Sprung an die alte Stelle, 2.12.6). Besser: Änderungen erst beim Titelwechsel übergeben (betreffen nur künftige Titel) und ein kleines Fenster statt der ganzen Liste schicken. `SetNextAVTransportURI` mit Playlist greift laut Quelltext erst nach dem Ende der aktuellen Liste und taugt nicht zum Ändern.
  - **Große Warteschlangen:** 1000 Titel klappen (1,8 s). Für die 2000 des Players notfalls ein Fenster von 1000 Titeln.
  - **Wiederholen/Zufall** bleibt Aufgabe des Servers.
  - Passwortschutz: Die Playlist-Datei muss ohne Anmeldung abrufbar sein (zufälliges Token, nur kurz gültig, wie im Test).
  - Größerer Umbau von `player.go`, Risiko für einen Teil, der heute gut läuft.

### C – iOS- oder macOS-App ohne eigenen Server

- **Pro:** größter Nutzen für SA30-Besitzer ohne Docker/Heimserver; technisch durch B belegt (App stellt die Playlist-Datei nur beim Start kurz bereit, danach darf sie schlafen).
- **Mehrere Geräte:** Pause/Play, Vor/Zurück, Springen und „was läuft“ (Titel, Cover) gehen von jedem Gerät direkt über den SA30. Die ganze Warteschlange sehen/ändern nur mit dem Metadaten-Trick (Liste der IDs in `CurrentURIMetaData`, bei 1000 Titeln ca. 40 kB); es gilt die zuletzt geschickte Liste.
- **Ohne Server schwieriger:** Wiederholen (Rygel kennt nur `NORMAL`, die App schläft am Listenende), nach dem letzten Titel ist Schluss; Zufall geht (Reihenfolge vor dem Senden mischen).
- **Contra / offen:** eigenständiges Produkt (Swift, App Store, Apple-Entwicklerkonto vorhanden); iOS-Berechtigung „Lokales Netzwerk“; ein kleiner HTTP-Server in der App im Vordergrund; Steuerprotokoll (Port 50000) und Musikserver-Anbindung neu bauen.
- **Vorteil gegenüber A:** Vor/Zurück an der Fernbedienung wirken auf ganze Titel (bei A springt „Zurück“ nur an den Titelanfang).

#### Bauplan: Playlist von iPhone/Mac an den SA30 übergeben

Rygel lädt die Playlist-Datei **einmal, während** `SetAVTransportURI` läuft, und antwortet erst danach (5 Titel 0,1 s, 1000 Titel 1,9 s).
Danach braucht er das Gerät nicht mehr; die Titel holt der SA30 selbst vom Musikserver. Die App muss also nur **ein bis zwei Sekunden** eine Datei anbieten.

1. Mini-HTTP-Server in der App auf einem freien Port, Datei unter einem Zufallsnamen (`http://<eigene WLAN-IP>:<port>/<token>.xml`), nur während des Übergebens.
2. Antwort auf **HEAD und GET** genau so, wie Rygel 0.38.3 es verlangt: `Content-Type: text/xml` (wörtlich, ohne `charset`, sonst Fehler 714) und
   `contentFeatures.dlna.org: DLNA.ORG_PN=DIDL_S`. Inhalt: DIDL-Lite mit einem `<item>` je Titel (Titel, Interpret, Album, Cover, Dauer, `<res protocolInfo=…>` mit Stream-Adresse).
3. Vorab **Titel 1 einzeln** per `SetAVTransportURI` übergeben (ohne `Play`), weil Rygel bei Playlists den Medientyp des Players nicht neu setzt.
4. `SetAVTransportURI` mit der Playlist-Adresse und Metadaten (`<res protocolInfo="http-get:*:text/xml:DLNA.ORG_PN=DIDL_S">`), optional mit der Warteschlange als
   `<desc nameSpace="urn:sa30remote:queue:1">kind:id,id,…</desc>` (Metadaten-Trick), dann `Play`.
5. Kontrolle: Antwort ohne Fehler = Datei gelesen; `GetMediaInfo` meldet `NrTracks = N`. Danach Server beenden, die App darf schlafen.
6. Steuern: `Next`, `Previous`, `Pause`, `Play`, `Seek` mit `TRACK_NR` (springen) bzw. `REL_TIME` (spulen, erst wenn PLAYING gemeldet wird). `Next` am Listenende → 711 (normal).

**Erreichbarkeit sicherstellen:**
- Eigene **IP-Adresse** eintragen, keinen Namen (`*.local` kann der SA30 vermutlich nicht auflösen). Eine https-Domain ging in der Server-Version (Test 2.12.x), ist für die App aber unnötig.
- iPhone/Mac müssen im **selben Netz** wie der SA30 sein: kein Gäste-WLAN, keine Client-Isolation, kein anderes VLAN. Erkennbar daran, dass keine Anfrage ankommt bzw. `SetAVTransportURI` fehlschlägt → klarer Hinweis in der App.
- iOS: Berechtigung „Lokales Netzwerk“ (`NSLocalNetworkUsageDescription`), Übergeben nur im Vordergrund (ist es beim Antippen ohnehin). macOS: Firewall-Abfrage für eingehende Verbindungen.
- Die **Musik** muss vom SA30 erreichbar sein (Jellyfin/Navidrome im Heimnetz oder per https, bestätigt). Musik nur auf dem iPhone oder Apple Music geht nicht (das Gerät müsste dauernd streamen; Apple Music ist kopiergeschützt).

**Grenzen ohne Server:**
- Warteschlange ändern (als Nächstes, Entfernen) nur, solange die App offen ist: neue Liste **am Titelende** schicken (unauffällig, Test 2.12.6); sofort ersetzen ist deutlich hörbar (Neustart des Titels + Sprung, ca. 2,5 s).
  Ist die App zu, spielt der SA30 die zuletzt geschickte Liste zu Ende.
- Wiederholen geht nicht (Rygel kennt nur `NORMAL`), am Listenende ist Schluss. Zufall: Reihenfolge vor dem Senden mischen.
- Weitere Geräte lesen den laufenden Titel direkt vom SA30 (`GetPositionInfo`), die ganze Warteschlange nur über den Metadaten-Trick (`GetMediaInfo`).

## Vorschlag

1. **A bleibt vorerst der Standard.** Kein Umbau, solange die offenen Punkte nicht geklärt sind.
2. ~~B als nächster Schritt~~: verworfen (Entscheidung, siehe unten). Offen bleiben nur Hörtests für C: Lückenlosigkeit beim automatischen Titelwechsel, FLAC in gemischter Playlist.
3. **C (iOS/macOS ohne Server) nach der Veröffentlichung** von SA30 Remote, auf demselben Go-Kern (siehe [ADR 0002](0002-server-und-app-version.md)).
4. ~~Playlist-Test als Diagnosewerkzeug behalten~~: vor dem ersten Release entfernt (2.14.0). Der Code (DIDL_S bauen, Playlist ausliefern, beobachten) liegt im Git-Stand fe77c72 (2.13.1) und dient als Vorlage für C.

## Folgen

- Keine Änderung für Nutzer; die Wiedergabe bleibt wie sie ist.
- Die Befunde sind in `CLAUDE.md` („UPnP-Dienste des echten SA30“) und hier festgehalten, damit spätere Arbeit nicht von vorn beginnt.
- Wird B oder C beschlossen, bekommt dieses ADR den Status „Ersetzt durch ADR 000x“ bzw. „Angenommen“ mit der gewählten Option.

## Entscheidung

Option A bleibt (Betreuer, nach Playlist-Test 2.12.6): Die Server-Warteschlange läuft stabil, „Weiter“ an der Fernbedienung klappt über `SetNextAVTransportURI`, „Zurück“ springt an den Titelanfang. Das genügt. Sofortiges Ersetzen einer Playlist ist deutlich hörbar, deshalb kein Umbau auf B. Die Befunde bleiben die Grundlage, falls C (iOS/macOS ohne Server) später angegangen wird.
