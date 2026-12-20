# Funktionen je Ausgabe

ADR 0003, Regel 3: Eine Funktion gilt erst als fertig, wenn sie in allen Ausgaben vorhanden ist oder hier mit Grund
„nur Server“ bzw. „nur App“ steht. ✓ = vorhanden, – = fehlt noch, n. a. = nicht anwendbar (Grund in der letzten Spalte).

Stand: 2.17.10 (Kern, Server und iOS/macOS-App tragen seitdem dieselbe Version). iOS und macOS sind dieselbe App (Mac Catalyst).

**Seit 2.17.0 zeigt die App die Weboberfläche des eingebauten Kerns** (WKWebView). Jede Funktion der Weboberfläche ist
damit automatisch auch in der App; die Spalte „iOS / macOS“ folgt der Spalte „Web“. Nur in der App: Einführung vor der
Frage nach dem lokalen Netzwerk, Haptik, sofortiges Trennen im Hintergrund, Wischgeste „Zurück“ in der Bibliothek.

## Verstärker

| Funktion | Web | iOS / macOS | Hinweis |
|---|---|---|---|
| Gerätesuche (/24) und IP von Hand | ✓ | ✓ | |
| Ein/Aus | ✓ | ✓ | |
| Lautstärke nur per Griff (±24°, Totzone 6°) und −/+ | ✓ | ✓ | kein Mausrad, keine Tasten (Sicherheitsentscheidung) |
| Stumm | ✓ | ✓ | |
| Eingänge, eigene Eingangsnamen | ✓ | ✓ | Namen je Gerät/Browser gespeichert |
| Klang: Dirac (Auslesen beim Aufklappen), Balance, Analog Direct | ✓ | ✓ | |
| Einstellungen: Helligkeit, DAC-Filter, Phono, Auto-Standby, Max.- und Streaming-Lautstärke | ✓ | ✓ | |
| Status: Temperaturen, Schutzschaltungen, Signal, Abtastrate, Kopfhörer | ✓ | ✓ | |
| Restzeit bis Auto-Standby (`timeout_min`) | – | – | Weboberfläche zeigt sie nicht an (die frühere SwiftUI-App bis 1.5.0 tat es) |
| Now Playing (NET/USB) und Transport | ✓ | ✓ | |
| „Verstärker nicht erreichbar“, Standby-Ausgrauen | ✓ | ✓ | |
| Ruhemodus (Trennen ohne Nutzung) | ✓ | ✓ | App: Hintergrund/minimiert → sofort abmelden, Kern trennt nach 3 s |
| Diagnose, kopieren/teilen | ✓ | ✓ | App ergänzt App- und Kernversion |

## Webradio

| Funktion | Web | iOS / macOS | Hinweis |
|---|---|---|---|
| Sendersuche (radio-browser.info) | ✓ | ✓ | |
| Abspielen über UPnP, Stopp | ✓ | ✓ | |
| 6 Presets je Gerät | ✓ | ✓ | |

## Eigene Musik

| Funktion | Web | iOS / macOS | Hinweis |
|---|---|---|---|
| Musikserver einrichten (Jellyfin, Navidrome/Subsonic, UPnP/DLNA) | ✓ | ✓ | Einstellungen → Einrichtung |
| Bibliothek, Suche, Cover | ✓ | ✓ | App seit 2.17.0 |
| Player mit Warteschlange, Mini-Player | ✓ | ✓ | App seit 2.17.0 |
| Wiedergabe als Playlist im SA30 (läuft weiter, wenn die App schläft) | n. a. | ✓ | ADR 0002: Server nutzt die Warteschlange auf dem Server, die App die Playlist im SA30 |
| Laufende Playlist übernehmen (nach Neustart, vom anderen Gerät) | n. a. | ✓ | seit 2.17.1; gleicher Musikserver nötig |

## Rahmen

| Funktion | Web | iOS / macOS | Hinweis |
|---|---|---|---|
| Haftungshinweis vor der ersten Verbindung | ✓ | ✓ | |
| Einrichtungsassistent | ✓ | ✓ | App: davor die native Einführung |
| Einführung zu lokalem Netzwerk/Internet | n. a. | ✓ | nur App (nativ): Erklärung vor der Systemabfrage (App Store) |
| Deutsch/Englisch, Umschalter | ✓ | ✓ | |
| Einstellungen in drei Reitern (Einstellungen, Einrichtung, Über) | ✓ | ✓ | |
| Einstellungen → Über (vibedadventures, Buy me a coffee) | ✓ | ✓ | App: ohne „Kaffee spendieren“ (App Store 3.1.1), Links öffnen in Safari |
| Impressum/Datenschutz-Links | – | – | für den App Store nötig: seit 2.17.0 in der Weboberfläche zu ergänzen (in der App anzeigen) |
| Passwortschutz, CSRF-Schutz | ✓ | ✓ | App: Kern nur auf 127.0.0.1 (Port 38030) mit Zufallsschlüssel als Cookie; vom System geschlossenen Port öffnet der Kern selbst neu (2.17.3) |
| Automatisches Neuladen bei neuer Version | ✓ | n. a. | nur Server |
| Startausgabe mit QR-Code, Browser öffnen | ✓ | n. a. | nur Server-Programm |
| Docker, Healthcheck | ✓ | n. a. | nur Server |
| Vorführmodus für Bildschirmfotos und App-Prüfung | – | – | geplant im Kern (Beispieldaten ohne SA30); Bildschirmfotos in CI derzeit mit den Simulatoren |
