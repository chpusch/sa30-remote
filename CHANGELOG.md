# Änderungen

## 2.17.13
- Text unter Einstellungen → Über und in der README neu formuliert: kein Urteil mehr über die offizielle App, stattdessen „Bei der Bedienung wollte ich aber mehr: eine App, die genau zu mir passt.“

## 2.17.12
- **Keine fertige Windows-Datei mehr** im Release (nicht getestet). Selbst bauen geht weiter. Der Release enthält jetzt die Mac-App.
- **Nur Stereo an den SA30:** Mehrkanal-Dateien (mehr als 2 Kanäle) sowie Dolby (AC-3, E-AC-3, TrueHD, auch Atmos) und DTS gehen nicht mehr unverändert an den SA30. Jellyfin und Navidrome mischen sie beim Abspielen auf Stereo herunter (FLAC). Ein UPnP/DLNA-Server kann nicht dazu aufgefordert werden: Bietet er keine Stereo-Fassung an, schickt SA30 Remote den Titel nicht, zeigt einen Hinweis und lässt ihn in der Playlist der Mac-/iOS-App aus.

## 2.17.11
- **Hi-Res bis 384 kHz direkt:** Am SA30 getestet: FLAC 24/352,8 und 24/384 spielen, das Display zeigt die richtige Rate. Die Grenze `SA30_MUSIC_MAX_RATE` steht deshalb jetzt auf `384000` (vorher 192000). Jellyfin und Navidrome wandeln nur noch Dateien darüber um (z. B. 705,6 → 352,8 kHz). DSD im Original lehnt der SA30 ab (kein Ton) und wird weiter in FLAC umgewandelt.
- **UPnP/DLNA: beste Fassung wählen:** Bietet der Medienserver einen Titel in mehreren Fassungen an, nimmt SA30 Remote die beste, die der SA30 direkt abspielt (verlustfrei vor verlustbehaftet, dann die höchste Abtastrate), statt der ersten passenden.
- **UPnP/DLNA: Schutz vor ungetesteten Dateien:** Gibt es einen verlustfreien Titel nur über 384 kHz oder mit mehr als 24 Bit, schickt SA30 Remote ihn nicht an den SA30, sondern zeigt einen Hinweis (im Medienserver umwandeln lassen, z. B. MinimServer).

## 2.17.10
- **Medienserver von Hand eingeben, einfacher:** Bei IP-Adresse ohne Port probiert SA30 Remote die Ports bekannter Server (MiniDLNA, Gerbera, Plex, Universal Media Server, Twonky, Synology, Asset, Jellyfin/Emby, neu: FRITZ!Box) und auf jedem offenen Port alle bekannten Pfade der Gerätebeschreibung. Bei IP und Port werden alle Pfade auf diesem Port probiert. Eine volle Adresse mit Pfad wird unverändert genommen.
- Ports, die nicht per HTTP antworten, werden nach dem ersten Versuch übersprungen (die Prüfung hängt nicht mehr pro Pfad).

## 2.17.9
- **Kein freigegebener Port mehr:** Die Freigabe von UDP-Port 1901 (2.17.5) ist wieder aus `docker-compose.traefik.yaml` entfernt. Im Docker-Bridge-Netz gibt man den Medienserver von Hand ein: IP-Adresse und Port (z. B. `192.168.1.5:9365`, übliche Pfade werden probiert) oder die Adresse der Gerätebeschreibung.
- Die Suche erkennt jetzt, wenn SA30 Remote hinter der Adressübersetzung von Docker läuft, und zeigt dann einen Hinweis, wie man den Server von Hand einträgt. Die iOS- oder Mac-App findet den Server und trägt seine Adresse beim Antippen ins Eingabefeld ein, dort lässt sie sich ablesen.

## 2.17.8
- Diagnose: Abschnitt „nSDK“ wieder entfernt. Ergebnis: Der SA30 führt selbst keine Liste der Medienserver (auch seine Weboberfläche zeigt unter UPnP nichts), die Suche darüber ist also nicht möglich. Für das Docker-Bridge-Netz bleibt der freigegebene UDP-Port 1901.

## 2.17.7
- Diagnose „nSDK“: zeigt das ganze Menü der Weboberfläche des SA30 und öffnet Einträge, die nach Medienservern klingen (nur lesen).

## 2.17.6
- Diagnose: neuer Abschnitt „nSDK“. Er liest die Schnittstelle der Weboberfläche des SA30 aus (nur lesen), um später die Medienserver-Liste des SA30 selbst zu nutzen. Dann wäre für die Suche im Docker-Bridge-Netz kein freigegebener Port mehr nötig.

## 2.17.5
- **Medienserver-Suche im Docker-Bridge-Netz wie im Heimnetz:** Die Suche wartet jetzt auf einem festen Port (UDP 1901) auf Antworten, und `docker-compose.traefik.yaml` gibt diesen Port frei. Damit erreichen die Antworten der Medienserver den Container auch dann, wenn sie von einem anderen Port als 1900 kommen. „Im Heimnetz suchen“ und die Eingabe nur der IP-Adresse sollten dann ohne die vollständige Beschreibungsadresse klappen. **Stack neu bauen nötig** (geänderte Compose-Datei).
- Beschreibungsadresse auch ohne `http://` (z. B. `192.168.1.5:9365/MediaServer/DeviceDescription.xml`); bei IP:Port werden weitere übliche Pfade probiert.

## 2.17.4
- **UPnP/DLNA-Medienserver im Docker-Bridge-Netz nicht gefunden** (auch nicht per IP-Adresse, die iOS-App fand ihn): Viele Medienserver beantworten die SSDP-Suche von einem anderen Port als 1900; das NAT von Docker verwirft solche Antworten. Antwortet niemand per SSDP, fragt der Server jetzt die bekannten Adressen der Gerätebeschreibung direkt per HTTP ab (MiniDLNA/ReadyMedia, Gerbera, Plex, Universal Media Server, Twonky, Synology, Asset UPnP, Jellyfin/Emby mit DLNA-Erweiterung) – bei der Suche im /24, bei Eingabe einer IP (auch mit Port) auf diesem Rechner.
- MinimServer und Serviio haben eine Kennung im Pfad und lassen sich so nicht erraten: dort die Adresse der Gerätebeschreibung eingeben (Hinweis im Dialog ergänzt).

## 2.17.3 (iOS-/macOS-App; Server unverändert)
- **App antwortete nach dem Hintergrund nicht mehr:** macOS/iOS schließen den Port des eingebauten Kerns, wenn die App im Hintergrund ist (in der Startprobe bei GitHub beobachtet: Port geschlossen, Verbindungen abgelehnt). Der Kern prüft das jetzt alle 2 s und beim Zurückkehren in den Vordergrund und lauscht auf demselben Port neu (Adresse und Zugang bleiben, die Oberfläche verbindet sich von selbst wieder). `mobile.Revive()`.

## 2.17.2 (iOS-/macOS-App; Server unverändert)
- In der App (iPhone, iPad, Mac) entfallen unter Einstellungen → Über der Spendenhinweis und der Knopf „Kaffee spendieren“: Der App Store erlaubt keine Zahlungs- oder Spendenlinks außerhalb von Apple (Richtlinie 3.1.1). Im Browser (Server-Version) bleiben beide.

## 2.17.1 (iOS-/macOS-App; Server unverändert)
- **Laufende Playlist wird wieder übernommen:** Spielt der SA30 eine Playlist der App weiter, während die App beendet war, der Mac aus oder im Ruhezustand war oder wenn du mit einem anderen Gerät (z. B. iPhone statt Mac) zurückkommst, zeigt die App wieder die ganze Warteschlange und steuert sie (Weiter, Zurück, Springen, Einreihen, Wiederholen). Bisher war dann nur noch der laufende Titel zu sehen.
- Dafür legt der Kern die Warteschlange in den Metadaten der Playlist im SA30 ab (nur Titel-IDs, bis zu 300 Titel, keine Zugangsdaten). Eine App übernimmt sie, wenn sie denselben Musikserver eingerichtet hat, der SA30 an ist, auf NET/USB steht und die Playlist spielt oder pausiert.
- Mit den Simulatoren geprüft (Kern beendet, zweiter Kern übernimmt und steuert weiter), am echten SA30 noch nicht.

## 2.17.0 (iOS-/macOS-App, Kern; Server: nur Kleinigkeiten)
- **Die App zeigt jetzt die Weboberfläche** des eingebauten Kerns statt einer nachgebauten SwiftUI-Oberfläche. Damit hat sie alle Funktionen der Server-Version: Mediathek (Jellyfin, Navidrome, UPnP/DLNA), Player mit Warteschlange (als Playlist im SA30, spielt weiter, wenn die App schläft), Einrichtungsassistent, alle Einstellungen. Bedienung so flüssig wie im Browser.
- **Eine Version für alles:** Die App trägt ab jetzt die Versionsnummer des Kerns (2.17.0 statt 1.5.0).
- Nativ bleiben die Einführung vor der Frage nach dem lokalen Netzwerk und die Hülle: Links öffnen in Safari, Haptik beim Bedienen, sofortiges Trennen im Hintergrund, kein Zoomen und kein Markieren, Wischen vom Rand = zurück in der Bibliothek.
- Sender, Eingangsnamen und Sprache der bisherigen App werden einmal übernommen. Haftungshinweis und Einrichtungsassistent kommen jetzt aus der Weboberfläche (Hinweis wird einmal neu bestätigt).
- Kern: fester Port 38030 in der App, Zugang per Cookie (`Config.AuthCookie`). Weboberfläche: App-Modus (`html.app`), `sa30Pause`/`sa30Resume`, Haptik-Nachrichten; im Browser unverändert.
- Entfallen: SwiftUI-Bildschirme und Vorführmodus der App (Bildschirmfotos in CI jetzt mit den Simulatoren). Noch offen: Impressum/Datenschutz-Links in der Weboberfläche, Vorführmodus für die App-Prüfung.

## iOS-/macOS-App 1.5.0 (Kern 2.16.0)
- **Knöpfe auf dem Mac:** Viele Knöpfe reagierten mit der Maus unzuverlässig. Das auf Berührung reagierende Liquid Glass fing auf dem Mac Klicks ab; dort jetzt ohne. Die ganze Knopffläche ist klickbar (bisher teils nur Schrift oder Symbol, z. B. beim Schließen der Dialoge), mit Maus oder Trackpad hellen Knöpfe beim Darüberfahren auf. Der Doppeltipp auf Balance (Mitte) hält den Regler nicht mehr auf.
- **Einstellungen in drei Reitern** wie in der Weboberfläche: Einstellungen (Verstärker, Eingänge, Sprache), Einrichtung (Musikserver, Gerät, Diagnose), Über (Abschnitt „Über“ mit vibedadventures und „Kaffee spendieren“, Rechtliches).
- **Musikserver einrichten** (Jellyfin, Navidrome/Subsonic oder UPnP/DLNA, mit Suche im Heimnetz), ändern und trennen, über den gemeinsamen Kern. Die Bibliothek zum Abspielen folgt in einer späteren Version.
- Haftungshinweis wie in der Weboberfläche (Lizenz PolyForm Noncommercial 1.0.0 statt MIT, Absatz zum Musikserver); er wird deshalb einmal neu bestätigt. Einführung erwähnt den Musikserver.
- Vorführmodus: neue Zustände `settingsSetup`, `settingsAbout`, `musicSetup` (Bildschirmfotos und Startprobe der Mac-App).

## iOS-App 1.4.1 (Kern 2.16.0)
- **Mac-Version stürzte beim ersten Dialog ab** (z. B. Gerätesuche kurz nach dem Start): Unter Mac Catalyst bekamen Dialoge das App-Modell nicht mit. Es wird jetzt jedem Dialog ausdrücklich übergeben.
- Der Workflow „iOS“ startet die fertige Mac-App jetzt im Vorführmodus mit Dialogen (Gerätesuche, Webradio, Einstellungen) und prüft, dass sie läuft.

## 2.16.0 (Kern für iOS/macOS; Server unverändert)
- **Playlist-Player für die App** (ADR 0002): In der iOS- und Mac-App spielt der SA30 eigene Musik als Playlist (bis 100 Titel) selbst weiter, auch wenn die App im Hintergrund ist, das iPhone gesperrt ist oder der Mac schläft. Solange die App läuft, folgt sie dem laufenden Titel, und Änderungen an der Warteschlange (Einreihen, Entfernen, Wiederholen) gehen beim nächsten Titelwechsel als neue Playlist an den SA30. Weiter, Zurück und Springen wirken sofort.
- Gleiche Schnittstelle wie bisher; der Zustand `player` meldet zusätzlich `mode` (`queue` oder `playlist`). Die Server-Version bleibt bei der Warteschlange im Kern.
- Mit den Simulatoren geprüft, am echten SA30 noch nicht. In der App wird er genutzt, sobald es dort die Oberfläche für eigene Musik gibt.

## 2.15.1 (alle Ausgaben; nur Bauablauf und Doku)
- **Prüfungen aus ADR 0003 im Bauablauf:** `core/statekeys.txt` listet alle Zustandsschlüssel mit den Oberflächen, die sie verarbeiten. Die Go-Tests brechen ab, wenn der Kern einen Schlüssel setzt, der dort fehlt. `tools/check-platforms.py` (Workflow „Test“) prüft, dass die Swift-App keinen eigenen Geräte-/Netzwerkcode enthält und jeden Schlüssel mit „alle“ verarbeitet.
- Neu: `docs/api.md` (HTTP-Schnittstelle für Web, App und Skripte) und `docs/features.md` (Funktionen je Ausgabe).
- Workflow „Test“ läuft jetzt bei jedem Push, nicht nur auf `main`. Workflow „iOS-Bildschirmfotos“: Speichern scheiterte an der geänderten Projektdatei, behoben.

## iOS-App 1.4.0 (Kern 2.15.0)
- **Mac-Version:** Die App läuft jetzt auch auf dem Mac (Mac Catalyst), mit demselben Go-Kern und derselben Oberfläche. Fenster mindestens 420 × 640. Sandbox mit Netzwerkzugriff (`ios/SA30Remote-mac.entitlements`).
- Der Kern (`ios/build-core.sh`) wird zusätzlich für Mac Catalyst gebaut. Der Workflow „iOS“ baut und testet die Mac-Version bei jedem Push und legt sie als Artefakt `SA30Remote-mac` ab (ad hoc signiert, zum Ausprobieren).

## 2.15.0
- **Gemeinsamer Kern für Server und iOS-App:** Der Go-Code liegt jetzt im Paket `core/` (Steuerung, Webradio, Musik, Player, HTTP-Schnittstelle und Weboberfläche). Das Hauptprogramm enthält nur noch Start, Konsole und QR-Code. Für Nutzer ändert sich nichts.
- Neues Paket `mobile/`: startet den Kern in der iOS-App auf 127.0.0.1 mit zufälligem Zugangsschlüssel. Die App nutzt dieselbe HTTP-Schnittstelle wie die Weboberfläche, damit Geräte-Eigenheiten und Musik nur einmal gebaut werden (ADR 0002).
- Die iOS-App (Ordner `ios/`, bisher Branch `ios-app`) liegt jetzt im Hauptzweig. Der Workflow „iOS“ baut zusätzlich den Kern als `SA30Core.xcframework` (gomobile).
- **iOS-App 1.3.0:** nutzt den gemeinsamen Go-Kern statt eigenem Swift-Netzwerkcode. Damit hat sie alle Geräte-Erkenntnisse seit 2.5.2 (u. a. Dirac je Eingang, Analog Direct nur an analogen Eingängen, Streaming-Lautstärke, Ein/Aus per RC5), und Korrekturen am Kern gelten künftig für Server und App. Kern bauen: `ios/build-core.sh`.

## 2.14.0
- **Playlist-Test und Formattest entfernt** (Einstellungen → Einrichtung). Beide waren experimentelle Werkzeuge, um das Verhalten des SA30 zu klären; die Ergebnisse stehen in `docs/adr/0001-warteschlange-im-sa30.md` bzw. sind in die Formatregeln eingeflossen (Standard von `SA30_MUSIC_DIRECT`). Für normale Nutzer wären sie nur verwirrend.
- Entfallen sind damit auch die Routen `/api/music/plstest`, `/plstest/<Token>` (war ohne Passwortschutz erreichbar, solange ein Test lief) und `/api/music/fmttest` sowie die Abschnitte in der Diagnose.

## 2.13.1
- **OGG Vorbis und Opus gehen jetzt direkt an den SA30** (Standard von `SA30_MUSIC_DIRECT` = `flac,mp3,aac,alac,wav,aiff,ogg,opus`). Ergebnis des Formattests am echten SA30: Ton, laufende Position und Spulen klappen. Vorher wandelte der Musikserver sie in FLAC um, dann ging kein Spulen.
- WMA bleibt umgewandelt: Der SA30 lehnt WMA-Dateien ab (Fehler 714), obwohl er WMA meldet. Anzeige jetzt „WMA“ statt „WMAV2“.
- Am SA30 ebenfalls bestätigt: AAC, MP3, ALAC 16/44,1 bis 24/192, WAV 16/44,1 und 24/96, AIFF 16/44,1.

## 2.13.0
- **UPnP-Ereignisse mit Weiche:** Beim Abspielen eigener Musik abonniert der Server die Ereignisse des SA30 (`SUBSCRIBE` an den AVTransport). Kommt die erste Meldung an, reagiert der Player sofort auf Änderungen (Pause/Play, Titelwechsel, auch an der Fernbedienung) und fragt nur noch alle 5 s nach. Kommt keine Meldung, bleibt es bei der Abfrage jede Sekunde. Der SA30 (GUPnP 1.4.1) schickt Ereignisse nur an eine IP-Adresse in seinem Netz, nicht an einen Domainnamen: Mit Host-Netz oder als Programm auf dem PC klappt es, im Bridge-Netz hinter Traefik meist nicht (dann gilt der bisherige Weg). Die Diagnose zeigt unter „UPnP-Ereignisse“, welcher Weg genutzt wird.
- Titelende: Der Player schätzt die Position zwischen zwei Abfragen weiter, damit ein Titelende nicht für einen Stopp mitten im Titel gehalten wird.
- **Formattest** (Einstellungen → Einrichtung, experimentell): durchsucht die Bibliothek (bis 2000 Titel), zeigt je Format (z. B. OGG, FLAC 24/352,8, DSF) einen Titel und spielt ihn ohne Umwandlung an. Geprüft werden Annahme, laufende Position und Spulen; ob Ton kam, gibst du an. Das Ergebnis lässt sich kopieren und steht in der Diagnose.
- Simulator `fake_upnp.py`: UPnP-Ereignisse (`FAKE_EVENTS=1|0|deaf`).

## 2.12.6
- Playlist-Test „Jetzt ersetzen“: Am SA30 begann der Titel trotz angenommenem `Seek` von vorn, weil das Spulen kam, während er den Titel noch neu lud (TRANSITIONING). Jetzt wartet der Test, bis der SA30 wieder spielt, spult dann und prüft, ob die Position stimmt.

## 2.12.5
- Playlist-Test „Jetzt ersetzen“: Der SA30 antwortet auf `Play` mit 701, wenn er die neue Liste schon spielt. Das galt bisher als Fehler, deshalb wurde nicht zur alten Position gespult und der Titel begann von vorn. Jetzt wird 701 hier als „spielt schon“ gewertet und danach gespult.

## 2.12.4
- Playlist-Test: **Liste während der Wiedergabe ersetzen**, zwei Wege zum Vergleich: „Jetzt ersetzen“ (neue Liste beginnt mit dem laufenden Titel, dann Spulen zur alten Position) und „Am Titelende ersetzen“ (der Server wartet auf den Titelwechsel und schickt dann die neue Liste). Zum Hören werden die folgenden Titel umgekehrt eingereiht.
- Playlist-Test: **Metadaten-Test**. Die Warteschlange (Art des Musikservers + IDs) wird beim Abschicken in die Metadaten geschrieben und per `GetMediaInfo` zurückgelesen; das Protokoll zeigt, ob sie unverändert zurückkommt, und was ein anderes Gerät per `GetPositionInfo` vom laufenden Titel sieht. Lehnt der SA30 die langen Metadaten ab, wird ohne sie gesendet.
- Simulator `fake_upnp.py`: gibt `CurrentURIMetaData` und `TrackMetaData` zurück.

## 2.12.3
- Playlist-Test: Variante **„1000 Titel“** (bis zu 1000 Titel aus den Alben, zuletzt hinzugefügt zuerst). Das Protokoll zeigt Größe der Playlist, Dauer der Auswahl und wie lange der SA30 zum Laden braucht (bis 120 s Wartezeit).
- Playlist-Test: **Springen zu Titel n** (UPnP `Seek` mit Einheit `TRACK_NR`).
- Simulator `fake_upnp.py`: `Seek` mit `TRACK_NR`.

## 2.12.2
- Playlist-Test: neue Variante **„Gemischt“**. Sucht in den zuletzt hinzugefügten Alben Titel in verschiedenen Formaten (z. B. FLAC, AAC, MP3) und stellt sie abwechselnd in eine DIDL_S-Playlist. Prüft, ob der SA30 innerhalb einer Playlist das Format wechseln kann.
- Protokoll: Format je Titel, Hinweis „hängt seit 15 s in TRANSITIONING“, wenn ein Titel nicht startet.
- Simulator `fake_upnp.py`: `FAKE_MIME_STRICT=1` bildet den Medientyp-Fehler von Rygel 0.38.3 nach.

## 2.12.1
- Playlist-Test, nach dem ersten Versuch am echten SA30 (Rygel 0.38.3):
  - DIDL_S wurde mit Fehler 714 („Illegal MIME-type“) abgelehnt: Rygel 0.38.3 vergleicht den Content-Type wörtlich mit `text/xml`, wir schickten `text/xml; charset=utf-8`.
  - M3U wurde angenommen, aber ohne Ton (Status blieb TRANSITIONING): Rygel setzt beim Wechsel auf eine Playlist den Medientyp des Players nicht neu. Jetzt wird zuerst Titel 1 einzeln übergeben (setzt den Typ), dann die Playlist.

## 2.12.0
- **Playlist-Test (experimentell)** unter Einstellungen → Einrichtung: schickt dem SA30 5 Titel aus der Bibliothek als **eine** Playlist (DIDL_S oder M3U) statt Titel für Titel. Danach wird nur beobachtet: Spielt der SA30 die Liste selbst durch? Wirken Vor/Zurück am Gerät und in der App (UPnP `Next`/`Previous`)? Was zeigt das Display? Übernimmt die normale Wiedergabe der App sauber? Protokoll im Abschnitt und in der Diagnose.
- Die Playlist-Datei liefert SA30 Remote unter der Adresse aus, mit der die App im Browser geöffnet ist (`/plstest/<zufälliges Token>`, ohne Passwortschutz, weil der SA30 sich nicht anmelden kann; nur solange der Test läuft).
- Simulator `fake_upnp.py` spielt DIDL_S-Playlists (Prüfung per HEAD und `contentFeatures.dlna.org` wie Rygel) und M3U selbst durch, mit `Next`/`Previous`.

## 2.11.4
- Diagnose, Abschnitt „UPnP-Dienste des SA30“: zusätzlich die Formatliste des Renderers (`GetProtocolInfo`, zusammengefasst) und die Befehle von AVTransport. Prüft, ob der SA30 Playlists im Format DIDL_S meldet (dann könnte er eine Warteschlange selbst abspielen, ohne dass jemand nach jedem Titel weiterschaltet). Nur lesend.
- Simulator `fake_upnp.py`: ConnectionManager mit Formatliste, Dienstbeschreibung für AVTransport, `FAKE_DIDLS=0` ohne DIDL_S.

## 2.11.3
- Diagnose: neuer Abschnitt „UPnP-Dienste des SA30“ (alle per SSDP gemeldeten Geräte und Dienste, nur lesend). Klärt, ob der SA30 eine Warteschlange im Gerät anbietet (OpenHome „Playlist“).

## 2.11.2
- Bibliothek: Interpretenbilder waren oval statt rund (Namensgleichheit mit den runden Lautstärkeknöpfen, die eine feste Höhe haben).
- „1 Album“ statt „1 Alben“ (und „1 track“ statt „1 tracks“).

## 2.11.1
- Bibliothek: Die Seite ließ sich seitlich verschieben (Cover-Reihen ragten 4 px, der Hintergrund auf Album- und Playlist-Seiten 40 px über den Rand). Jetzt scrollt nur noch die Cover-Reihe selbst seitlich.

## 2.11.0 – Navidrome/Subsonic und UPnP/DLNA
- Neue Musikquellen neben Jellyfin: **Navidrome und andere Subsonic-Server** (gonic, Airsonic, Ampache, LMS …) sowie **UPnP/DLNA-Medienserver** (MinimServer, Asset UPnP, Synology/QNAP, Twonky …).
- Einrichtung: „Server-Adresse“ erkennt Jellyfin oder Subsonic automatisch; „UPnP/DLNA“ sucht Medienserver im Heimnetz (auch im Docker-Netz, per Unicast an das Netz von Verstärker und Browser) oder nimmt eine IP-Adresse. Die Anmeldung bietet an, was der Server kann, und wählt die bessere Art vor.
- Navidrome: Anmeldung mit API-Schlüssel (ab 0.65, OpenSubsonic `apiKeyAuthentication`), sonst Token und Salz aus dem Passwort (Passwort wird nicht gespeichert). Formatentscheidung durch den Server anhand des SA30-Profils (OpenSubsonic `transcoding`, z. B. 352,8 kHz → FLAC 176,4); andere Subsonic-Server wandeln nach MP3 320.
- UPnP/DLNA: Ordneransicht mit „Alle abspielen“, Reiter Alben/Interpreten/Playlists, wenn der Server solche Ordner hat, Suche, wenn er sie kann; die passendste Ressource wird gewählt; Cover nur vom Server selbst.
- Bibliothek: Reiter und Suche je nach Quelle, Listen ohne bekannte Gesamtzahl laden weiter, solange volle Seiten kommen.
- Simulatoren `tools/sim/fake_subsonic.py` (Navidrome, `FAKE_SS_PLAIN=1` klassisch) und `tools/sim/fake_dlna.py` (MinimServer-ähnlich), gemeinsame Bibliothek `fake_library.py`.

## 2.10.0 – neue Lizenz
- Lizenz: PolyForm Noncommercial License 1.0.0 statt MIT. Private und andere nicht kommerzielle Nutzung bleibt frei, kommerzielle Nutzung nur nach Absprache. Weiterhin ohne Gewähr und Haftung.
- `CONTRIBUTING.md` und Vorlage für Pull Requests: Beiträge nur mit Zustimmung zu einer Lizenz an den Betreuer.
- Haftungshinweis an die neue Lizenz angepasst (muss einmal neu bestätigt werden).

## 2.9.0
- Einstellungen in drei Bereichen: **Einstellungen** (Verstärker, Eingänge, Sprache), **Einrichtung** (Musikserver, Gerät, Assistent, Diagnose) und **Über**.
- Neuer Bereich „Über“: warum es SA30 Remote gibt, vibedadventures und die Möglichkeit, einen Kaffee zu spendieren.

## 2.8.0 – Einrichtungsassistent
- Beim ersten Öffnen auf einem Gerät führt ein Assistent in vier Schritten durch die Einrichtung: Hinweise, Verstärker verbinden, optional Webradio-Sender (bis zu 6), optional Musikserver (Jellyfin). Fortschrittsanzeige, Zurück, „Später“, am Ende eine Zusammenfassung. Erneut startbar unter Einstellungen → Einrichtung.
- Die Schritte verwenden die vorhandenen Dialoge (Gerätesuche, Sendersuche, Musikserver), es gibt nur eine Stelle für jede Einstellung.
- Nach dem Verbinden mit einem anderen Verstärker lädt die Seite den vollständigen Zustand neu (vorher fehlten z. B. Musik-Angaben bis zum Neuladen).

## 2.7.2
- `SA30_HOST` ist auch in der Traefik-Variante nicht mehr nötig: Die Gerätesuche durchsucht zusätzlich das Netz des Browsers (im Docker-Netz kennt der Container das Heimnetz sonst nicht). Findet sie nichts, lässt sich im Dialog ein Netz angeben (z. B. `192.168.1.x`); angezeigt wird, welche Netze durchsucht wurden. Die gewählte IP wird gespeichert.

## 2.7.1
- Docker: Die Zeitzone des Servers wird übernommen (`/etc/localtime` wird eingebunden), `TZ` in der `.env` ist nicht mehr nötig.

## 2.7.0 – Musikserver in der App einrichten
- Neu: Einrichtung des Musikservers direkt in der App (Karte „Eigene Musik“ auf der Startseite, Einstellungen → Musikserver): Adresse prüfen, mit Benutzername und Passwort anmelden (oder API-Schlüssel), Adresse für den SA30 (Vorschlag von Jellyfin). Umgebungsvariablen sind nicht mehr nötig.
- Gespeichert wird nur ein Zugangs-Token für den Benutzer, nie das Passwort, in der Einstellungsdatei (jetzt nur für den Programm-Benutzer lesbar). Das Token geht nie an den Browser. Neue Server-Adresse = neue Anmeldung. „Trennen“ meldet das Token bei Jellyfin ab.
- Verständliche Fehler beim Einrichten: Name nicht gefunden (mit Hinweis auf `SA30_DNS` bzw. die IP-Adresse), Zertifikat nicht akzeptiert, keine Antwort, kein Jellyfin, falsches Passwort.
- Umgebungsvariablen funktionieren weiter, haben Vorrang und sperren die Einstellung in der App.

## 2.6.2
- Jellyfin: Alben zeigten 0 Titel. Die Titel werden jetzt wie in der Jellyfin-Weboberfläche abgefragt (direkte Einträge des Albums), mit Rückfallweg über die rekursive Suche und `AlbumIds`. Der verwendete Weg steht in der Diagnose unter „Musikserver“.

## 2.6.1
- Traefik-Variante: optional `SA30_DNS` (DNS-Server im Heimnetz), damit der Container Namen wie die Domain des Jellyfin-Servers auflöst. Leer = keine Änderung.

## 2.6.0 – Eigene Musik aus Jellyfin
- Neue Musikbibliothek: Mit `SA30_JELLYFIN_URL` und `SA30_JELLYFIN_KEY` zeigt die App die Karte „Musik“ und eine Bibliothek im Vollbild (Start mit zuletzt hinzugefügt, Favoriten, Zufällig entdecken, Playlists; Alben mit Sortierung, Interpreten, Playlists, Suche). Album-, Interpreten- und Playlist-Seiten mit Abspielen, Zufall, „Als Nächstes“ und „Zur Warteschlange“.
- Der SA30 holt jeden Titel selbst direkt bei Jellyfin (UPnP, wie beim Webradio). FLAC/ALAC/WAV/AIFF bis 192 kHz, MP3 und AAC unverändert, alles andere (z. B. OGG, FLAC über 192 kHz) wandelt Jellyfin in FLAC um. Einstellbar mit `SA30_MUSIC_DIRECT` und `SA30_MUSIC_MAX_RATE`; `SA30_JELLYFIN_STREAM_URL` für eine andere Adresse, unter der der SA30 Jellyfin erreicht.
- Warteschlange auf dem Server: Die Musik läuft weiter, wenn das Handy gesperrt ist. Titelwechsel am Titelende, lückenlos per `SetNextAVTransportURI`, wenn der SA30 es kann. Wiederholen, Spulen, Titel entfernen, Leeren.
- „Läuft gerade“ zeigt bei eigener Musik Cover, Fortschritt und Format; in der Bibliothek ein Mini-Player (ab 600 px mit Lautstärke −/+).
- Die Wiedergabe gibt die Steuerung ab, sobald Webradio oder eine andere App spielt, ein anderer Eingang gewählt wird oder der SA30 in den Standby geht.
- Diagnose: Abschnitt „Musikserver“ (Server, Benutzer, Formate, Player-Zustand), API-Schlüssel wird ausgeblendet.
- Haftungshinweis um den Musikserver ergänzt (muss einmal neu bestätigt werden).
- Schnittstelle für weitere Musikserver (`MusicSource`, siehe `docs/music-sources.md`), Simulatoren `tools/sim/fake_jellyfin.py` und erweiterter `fake_upnp.py` (Wiedergabe, Titelende, `FAKE_GAPLESS`, `FAKE_SPEED`).

## 2.5.2
- Analog Direct ist nur noch an den analogen Eingängen wählbar, die das Arcam-Dokument dafür nennt (PHONO, AUX, PVR, STB, CD). Bisher hing das an der Antwort des SA30, der die Abfrage aber auch an digitalen Eingängen wie ARC beantwortet. Antworten, die noch zum vorherigen Eingang gehören, werden verworfen.

## 2.5.1
- Wird „Klang“ kurz nach einem Tastendruck auf einem anderen Eingang aufgeklappt, wartet die App, bis das Dirac-Menü wieder zu ist, und drückt dann erneut (statt einen veralteten Wert zu lesen).
- Beim Eingangswechsel klappt „Klang“ zu. Beim nächsten Aufklappen wird Dirac für den neuen Eingang ausgelesen (bei offenem „Klang“ klappte das Auslesen direkt nach dem Wechsel am echten SA30 nicht).

## 2.5.0 – Dirac je Eingang
- Der SA30 speichert Dirac je Eingang, verrät den Zustand über die Schnittstelle aber erst nach einem Druck auf die DIRAC-Taste. Die App liest Dirac deshalb beim Aufklappen von „Klang“ aus (dabei erscheint am SA30 kurz das Dirac-Menü) und nach einem Eingangswechsel erneut, solange „Klang“ offen ist. Während des Auslesens zeigt die Auswahl einen Ladezustand.
- Nach Eingangswechsel, Einschalten oder neuer Verbindung zeigt die App keinen veralteten Dirac-Wert mehr an; die zugeklappte Kopfzeile zeigt Dirac nur, wenn der Wert sicher ist.
- Umschalten: zuerst DIRAC-Taste (falls nicht gerade gedrückt), dann das Profil direkt wählen.

## 2.4.5
- Nach einem Eingangswechsel werden Dirac, DAC-Filter und Balance sofort und nach 2 Sekunden noch einmal neu gelesen (beim SA30 je Eingang gespeichert), zusätzlich zu Direct, Samplerate und Signal.

## 2.4.4
- Dirac: feste Reihenfolge wie am echten SA30 beobachtet. Erst die DIRAC-Taste (öffnet das Dirac-Menü im Display), dann das Profil direkt wählen. Nur falls das nicht greift, wird mit der Taste durchgeschaltet. Gleich schnell mit beliebig vielen Profilen, das Diagnoseprotokoll beschreibt die Schritte richtig.

## 2.4.3
- Dirac wird jetzt in erster Linie über die DIRAC-Taste (Fernbedienungscode) umgeschaltet, wie mit der echten Taste. Der direkte Befehl dient nur noch als Rückfallweg. Grund: Der SA30 nahm den direkten Befehl an und meldete den neuen Wert, die Raumkorrektur selbst (Display „D“) blieb aber unverändert, bis einmal die echte Taste gedrückt wurde.

## 2.4.2
- Diagnose: neuer Abschnitt „Ereignisse“ mit Bedienbefehlen (inkl. Antwort des SA30), Dirac-Versuchen und Fehlern. Er bleibt erhalten, auch wenn beim Streaming die laufenden Abfragen den Verlauf füllen.

## 2.4.1
- Haftungshinweis und README: Die Schutzfunktionen bei der Lautstärke werden beschrieben, aber nicht mehr zugesichert. Fehler lassen sich nicht ganz ausschließen, keine Gewähr oder Haftung.

## 2.4.0 – Start per Doppelklick
- Beim Start im Konsolenfenster (Doppelklick unter Windows/macOS, Terminal) öffnet sich die App automatisch im Browser.
- Klarere, zweisprachige Startausgabe mit den Adressen für diesen Rechner und für Handy/Tablet, dazu ein QR-Code zum Scannen mit dem Handy.
- Hinweise beim Start: nur fürs Heimnetz, bei der Firewall-Frage nur private Netzwerke erlauben, Passwortschutz.
- Neu: `--local` bzw. `SA30_LOCAL=1` (nur auf diesem Rechner erreichbar) und `--no-browser`.
- Läuft SA30 Remote schon, öffnet ein zweiter Start nur den Browser. Ist der Port belegt, gibt es eine verständliche Meldung.
- README: Start, Firewall und Heimnetz beschrieben.

## 2.3.1
- Haftungshinweis: Statt der Aufforderung, selbst auf die Lautstärke aufzupassen, beschreibt er jetzt die eingebauten Schutzfunktionen. Der Haftungsausschluss selbst ist unverändert und muss nicht neu bestätigt werden.

## 2.3.0
- https-Weiterleitung entfernt (`SA30_STREAM_PROXY`, `SA30_ADVERTISE_HOST`, `/radio/stream/…`). Der SA30 spielt alle Sender selbst ab, auch https; der Server streamt nie.
- Die Gerätesuche im Docker-Bridge-Netz nimmt das /24-Netz von `SA30_HOST` (oder `SA30_SCAN_SUBNETS`).
- README: Abschnitt „Traefik auf einem anderen Rechner“ entfernt.

## 2.2.3 – Sicherheit bei der Lautstärke
- Lautstärke nur noch per Ziehen am Griff oder mit den Knöpfen − / +. Mausrad, Trackpad-Scrollen, Pfeiltasten und die Taste „m“ (Stumm) sind entfernt.
- Totzone am Griff: Erst nach einigen Grad Drehung ändert sich etwas. Wer nur quer über den Griff wischt, verstellt nichts.
- README: neuer Abschnitt „Sicher bei der Lautstärke“ bzw. „Volume safety“.

## 2.2.2
- Auf NET/USB gilt beim SA30 zusätzlich die „maximale Streaming-Lautstärke“. Der Regler endet dort jetzt an dieser Grenze statt an der allgemeinen Maximallautstärke. Neue Einstellung „Maximale Lautstärke bei Streaming“.
- Nach dem Einstellen der Lautstärke wird der echte Wert beim Verstärker nachgefragt.

## 2.2.1
- Sicherer Lautstärkeregler: Ein Tipp auf die Skala ändert die Lautstärke nicht mehr. Gedreht wird nur am Griff (Punkt bei der aktuellen Lautstärke), und zwar relativ zur Bewegung.

## 2.2.0 – Englisch
- Oberfläche auf Deutsch und Englisch. Die Sprache folgt dem Browser und lässt sich unter Einstellungen → Sprache umstellen, beim Haftungshinweis direkt oben (DE | EN).
- Meldungen des Servers kommen mit Code und erscheinen in der Sprache des jeweiligen Geräts. Die Diagnose gibt es auch auf Englisch.
- „Beliebt in …“ bei der Sendersuche zeigt die Sender aus dem Land des Browsers statt fest aus Deutschland.
- README auf Englisch (README.md), deutsche Fassung in README.de.md.

## 2.1.0 – erste öffentliche Version
- Haftungshinweis beim ersten Start auf jedem Gerät. Erst nach der Bestätigung verbindet sich die App mit dem Verstärker. Jederzeit unter Einstellungen → Rechtliches nachlesbar.
- Der Server verbindet sich nicht mehr beim Start oder beim reinen Aufruf der Seite, sondern erst bei echter Nutzung.
- MIT-Lizenz, Lizenzhinweise, Changelog, README mit Screenshots.
- Fertige Programmdateien für alle Systeme werden bei jedem Release automatisch gebaut.

## 2.0.1
- Funktionen, die am aktuellen Eingang nicht verfügbar sind (z. B. Analog Direct und Samplerate auf NET/USB), zeigen keine veralteten Werte mehr. Analog Direct wird dann ausgegraut.
- Beim Eingangswechsel werden Direct, Samplerate und Signal sofort neu gelesen.

## 2.0.0
- Umstellung von Python auf Go: eine einzelne Programmdatei (ca. 7 MB) für Linux, Raspberry Pi, macOS und Windows, Docker-Image ca. 11 MB.
- Zeitzone per `TZ`.
- Die Python-Version liegt als Backup in `python/`.

## 1.8.1
- Ein/Aus ohne Fehlmeldung (der SA30 lehnt den Power-Befehl ab, schaltet aber per Fernbedienungscode). Zustand ist nach etwa einer Sekunde aktuell.

## 1.8.0
- Im Standby werden die Geräteeinstellungen ausgegraut statt falsche Werte anzuzeigen.

## 1.7.0
- Ruhemodus: Ohne offene Oberfläche wird die Verbindung zum Verstärker getrennt, damit er in den Standby gehen kann.

## 1.6.0
- Dirac-Umschaltung mit Ausweichwegen. Lehnt der SA30 einen Befehl ab, zeigt die App den Grund an.

## 1.5.0
- Befehle werden nur von der eigenen Oberfläche angenommen (Schutz vor fremden Webseiten). Port 8030 hinter Traefik standardmäßig nur lokal.

## 1.4.0
- Erkennt einen am Netzschalter ausgeschalteten Verstärker („nicht erreichbar“).

## 1.3.0
- Der SA30 spielt auch https-Radiosender direkt ab. Weiterleitung über den Server optional (`SA30_STREAM_PROXY=1`).

## 1.2.0
- Betrieb hinter Traefik im normalen Docker-Netz, ohne zusätzlichen Proxy.

## 1.1.0
- Versionsnummer mit automatischem Neuladen offener Browser, Klang-Bereich einklappbar.

## 1.0.0
- Neues Hi-Fi-Design, Docker- und Compose-Unterstützung.
