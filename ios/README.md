# SA30 Remote für iOS und macOS

iOS-App (iPhone, iPad) und Mac-App (Mac Catalyst) ohne Server oder Docker.

**Seit 2.17.0 zeigt die App die Weboberfläche des eingebauten Go-Kerns** (WKWebView, `Views/WebShell.swift`), also genau
dieselbe Oberfläche wie die Server-Version, mit allen Funktionen (Mediathek, Player, Einrichtungsassistent …) und derselben
Versionsnummer. Der Kern (Pakete `mobile/` → `core/`, als `SA30Core.xcframework`) spricht mit dem Verstärker, dem Webradio
und dem Musikserver; er lauscht nur auf `127.0.0.1:38030` (fester Port, damit localStorage erhalten bleibt) und lässt nur
die App hinein (Zufallsschlüssel je Start, im WebView als Cookie). Nativ sind nur die Einführung vor der Frage nach dem
lokalen Netzwerk und die Hülle (Links in Safari, Haptik, Hintergrund, kein Zoomen). Bis 1.5.0 war die Oberfläche in SwiftUI
nachgebaut und lief der Weboberfläche hinterher (ADR 0002, Nachtrag 2.17.0).

## In Xcode öffnen und aufs iPhone spielen

1. Auf dem Mac **Xcode 27** installieren (App Store) und **Go** (https://go.dev/dl/).
2. Den Kern bauen: im Terminal im Repository `./ios/build-core.sh` (legt `ios/Frameworks/SA30Core.xcframework` an,
   nach jeder Änderung an `core/` oder `mobile/` wiederholen). Alternativ das Artefakt `SA30Core.xcframework` aus dem
   letzten Lauf des Workflows „iOS“ herunterladen und dorthin entpacken.
3. Den Ordner `ios` öffnen und doppelt auf `SA30Remote.xcodeproj` klicken.
4. Links in der Projektliste ganz oben auf **SA30Remote** (blaues Symbol) klicken, dann in der Mitte das Ziel
   **SA30Remote** auswählen und oben den Reiter **Signing & Capabilities** öffnen.
5. Bei **Team** dein Apple-Konto auswählen (ggf. erst über „Add an Account…“ anmelden).
   Dasselbe beim Ziel **SA30RemoteTests**.
6. iPhone per Kabel anschließen, oben in der Leiste das iPhone als Ziel wählen und auf ▶ (Run) klicken.
7. Beim ersten Start fragt iOS, ob SA30 Remote **Geräte im lokalen Netzwerk** finden darf: **Erlauben**.
   Ohne diese Erlaubnis findet die App den Verstärker nicht (änderbar unter Einstellungen → Apps → SA30 Remote).

Die Tests laufen mit ⌘U (Product → Test).

## Mac-Version (seit 1.4.0)

Dieselbe App läuft per **Mac Catalyst** auf dem Mac (eigenes Fenster, gleicher Kern, gleiche Bundle-ID, später ein gemeinsamer
App-Store-Eintrag). In Xcode oben als Ziel **My Mac (Mac Catalyst)** wählen und ▶ klicken. `build-core.sh` baut den Kern
dafür gleich mit (`maccatalyst`).

- **Sandbox** (`SA30Remote-mac.entitlements`, nur für den Mac): Netzwerk als Client (SA30, Webradio, Musikserver) und
  Server (der Kern lauscht auf 127.0.0.1).
- **Zum Ausprobieren ohne Xcode:** Artefakt `SA30Remote-mac` aus dem letzten Lauf des Workflows „iOS“ (GitHub → Actions)
  herunterladen und entpacken. Die App ist nur ad hoc signiert: beim ersten Öffnen Rechtsklick → **Öffnen** (oder unter
  Systemeinstellungen → Datenschutz & Sicherheit „Trotzdem öffnen“). macOS fragt dann nach dem lokalen Netzwerk: **Erlauben**.
- **Ruhemodus:** Fenster im Hintergrund lässt die Verbindung offen, minimiert oder ausgeblendet trennt sie (wie auf dem iPhone).
- **Noch offen (ADR 0002):** Eigene Musik soll auf dem Mac als Playlist im SA30 laufen, damit sie weiterspielt, wenn der
  Rechner schläft. Bis dahin hat die App (wie auf iOS) noch keine Oberfläche für eigene Musik.

## Erster Start

1. **Einführung** (nativ, 4 Seiten, `Views/Onboarding.swift`): Willkommen · wofür die App das lokale Netzwerk braucht
   (Hinweis, bei der Frage von iOS „Erlauben“ zu tippen) · Internet nur fürs Webradio und einen Musikserver im Internet · keine Datenerhebung.
2. Danach die Weboberfläche: **Haftungshinweis** und **Einrichtungsassistent** (Verstärker, Webradio, Musik) wie im Browser.
   Bei der Gerätesuche fragt iOS nach dem lokalen Netzwerk.

Wer die SwiftUI-App bis 1.5.0 benutzt hat: Sender, Eingangsnamen und Sprache werden einmal übernommen, der Verstärker steht
schon im Kern; der Haftungshinweis (neue Fassung) wird einmal bestätigt.

## Unterschiede zur Server-Version

- **Kein Server:** Der Kern läuft in der App (nur auf 127.0.0.1). Die Gerätesuche durchsucht Port 50000 im WLAN (/24).
- **SSDP:** per Multicast und per Unicast an die Adresse des Verstärkers. Multicast bräuchte unter iOS eine Sonderfreigabe
  (`com.apple.developer.networking.multicast`) und scheitert ohne sie still; Unicast reicht für den SA30.
- **Ruhemodus:** Geht die App in den Hintergrund, meldet sich die Weboberfläche sofort ab (`sa30Pause`), der Kern trennt nach 3 s vom SA30
  (die App bleibt dafür 5 s wach). Beim Zurückkehren verbindet sie neu (`sa30Resume`).
- **Eigene Musik** läuft als Playlist im SA30 und spielt weiter, wenn die App schläft (ADR 0002). Die Server-Version nutzt die Warteschlange im Kern.
- **App-Modus der Weboberfläche** (Kennung `SA30RemoteApp/<Version>` im User-Agent, Klasse `html.app`): kein Zoomen, kein Markieren,
  kein Gummiband; Haptik über `webkit.messageHandlers.sa30`; Wischen vom Rand = eine Ebene zurück (Bibliothek).
- Sender, Eingangsnamen, Sprache und Haftungshinweis speichert die Weboberfläche im WebView (localStorage), je Gerät.

## Startparameter (CI)

`-sa30Intro <1…4>` zeigt eine Seite der Einführung, `-sa30Web 1` überspringt sie. Nur Debug: `-sa30WebStorage "k=v,…"` setzt
localStorage-Werte (z. B. Haftungshinweis bestätigt). Der Workflow „iOS-Bildschirmfotos“ startet dazu die Simulatoren aus `tools/sim`.

## App Store (vor der Einreichung prüfen)

- **Datenschutz-URL** für App Store Connect (App-Informationen → Datenschutzrichtlinie): https://vibedadventures.de/datenschutz/amp-remote
  Impressum: https://vibedadventures.de/impressum. Beide liegen zentral im Repo `chpusch/vibedadventures` (`datenschutz/amp-remote.html`) und sind in der App
  bis 1.5.0 in der App verlinkt gewesen; **seit 2.17.0 in der Weboberfläche noch zu ergänzen** (vor der Einreichung). **Ändert sich, was die App überträgt oder speichert, dort anpassen.**
- **Bundle-ID** `de.christianpusch.sa30remote`, Version in Xcode unter General → Identity (Version = `MARKETING_VERSION`,
  Build = `CURRENT_PROJECT_VERSION`; bei jedem Upload den Build erhöhen).
- **Privacy Manifest** `SA30Remote/PrivacyInfo.xcprivacy`: UserDefaults mit Grund `CA92.1`, keine Datenerhebung, kein Tracking.
- **App-Datenschutz in App Store Connect:** „Keine Daten erfasst“. Die App sendet nichts an den Entwickler.
  Die Sendersuche fragt radio-browser.info, die Senderlogos kommen von den Sendern.
- **App Transport Security:** `NSAllowsArbitraryLoads` ist an, weil Radiosender und Logos oft nur per http erreichbar sind
  (Playlist auflösen, Logo anzeigen). Bei der Prüfung ggf. so begründen.
- **Lokales Netzwerk:** Begründungstext steht in `NSLocalNetworkUsageDescription` (deutsch/englisch in einem Satz).
- **Markenrecht:** Name und Beschreibung müssen deutlich machen, dass die App inoffiziell ist (kein Arcam-Logo, keine Arcam-Grafiken).
  Apple lehnt Apps ab, die wie ein offizielles Herstellerprodukt wirken. Formulierung z. B. „Inoffizielle Fernbedienung für den Arcam SA30“.
- **Prüfung durch Apple:** Die Prüfer haben keinen SA30. In den Prüfhinweisen erklären, dass die App einen Arcam SA30 im
  Heimnetz braucht, und Screenshots bzw. ein kurzes Video anhängen.

## Aufbau

| Datei | Inhalt |
|---|---|
| `Network/Core.swift` | startet den Go-Kern (`MobileStart`), Zustand über `/events`, Befehle über `/api/…` |
| `Network/AmpProtocol.swift` | nur noch Eingangstabellen für die Oberfläche |
| `Model/AmpState.swift` | Zustand (Schlüssel wie in der Server-Version) |
| `Model/AppModel.swift` | Logik der Oberfläche (entspricht dem `<script>` in `core/web/index.html`) |
| `Model/L10n.swift` | Texte Deutsch/Englisch, Haftungshinweis |
| `Model/Prefs.swift` | Presets, Eingänge, Sprache (UserDefaults); die Verstärker-Adresse speichert seit 1.3.0 der Kern |
| `Views/*` | Oberfläche |
| `SA30RemoteTests/` | Übernahme des Zustands, Ansprechen des Kerns (die Geräte-Logik testet `go test ./core`) |
| `build-core.sh` | baut `Frameworks/SA30Core.xcframework` mit gomobile |
