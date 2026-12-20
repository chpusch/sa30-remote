import Foundation

/// Texte der nativen Teile (Einführung, Startfehler). Alles andere übersetzt die Weboberfläche des Kerns
/// (core/web/index.html). Neue Texte immer in beiden Sprachen anlegen.
enum L10n {
    static let de: [String: String] = [
        "obNext": "Weiter", "obStart": "Los geht’s", "obShow": "Einführung anzeigen", "close": "Schließen",
        "ob1Title": "Willkommen bei SA30 Remote",
        "ob1Text": "Die Fernbedienung für deinen Arcam SA30. Die App spricht direkt mit dem Verstärker in deinem Heimnetz.",
        "ob1a": "Lautstärke, Eingänge, Klang, Dirac, Webradio, eigene Musik und Einstellungen in einer App.",
        "ob1b": "Kein Server, kein Konto, keine Anmeldung nötig.",
        "ob2Title": "Zugriff auf dein Heimnetz",
        "ob2Text": "Damit die App deinen SA30 findet und steuern kann, braucht sie Zugriff auf das lokale Netzwerk. iOS fragt dich gleich danach – bitte tippe dann auf „Erlauben“.",
        "ob2a": "Gerätesuche: Die App sucht im WLAN nach Geräten mit der Steuerschnittstelle des SA30 (Port 50000).",
        "ob2b": "Steuerung: Lautstärke, Eingang, Klang und Einstellungen gehen direkt an den Verstärker.",
        "ob2c": "Webradio: Den gewählten Sender übergibt die App per UPnP an den SA30.",
        "ob2d": "Ohne diese Erlaubnis kann die App den Verstärker nicht erreichen. Du kannst sie jederzeit unter iOS-Einstellungen → Apps → SA30 Remote → Lokales Netzwerk ändern.",
        "ob3Title": "Internet nur fürs Webradio",
        "ob3Text": "Für alles andere bleibt die App in deinem Heimnetz – außer du richtest einen eigenen Musikserver mit Adresse im Internet ein.",
        "ob3a": "Sendersuche: Die App fragt das freie Verzeichnis radio-browser.info nach Sendern.",
        "ob3b": "Abspielen: Die App ermittelt die Adresse des Streams, den Stream selbst holt der SA30. Dein iPhone streamt die Musik nicht.",
        "ob3c": "Senderlogos werden von den Seiten der Sender geladen.",
        "ob4Title": "Deine Daten bleiben bei dir",
        "ob4Text": "SA30 Remote ist ein privates Projekt mit offenem Quellcode, ohne Geschäftsmodell.",
        "ob4a": "Keine Werbung, kein Tracking, keine Analyse.",
        "ob4b": "Die App sendet keine Daten an die Mitwirkenden des Projekts.",
        "ob4c": "Lieblingssender, Eingangsnamen, Sprache und der Zugang zu einem eigenen Musikserver (ein Token, nie das Passwort) werden nur in der App auf diesem Gerät gespeichert.",
        "ob4d": "Als Nächstes folgen die rechtlichen Hinweise. Erst nach deiner Zustimmung verbindet sich die App mit dem Verstärker.",
        "coreFail": "SA30 Remote konnte nicht starten. Bitte die App neu öffnen.", "retry": "Erneut versuchen",
    ]

    static let en: [String: String] = [
        "obNext": "Next", "obStart": "Get started", "obShow": "Show introduction", "close": "Close",
        "ob1Title": "Welcome to SA30 Remote",
        "ob1Text": "The remote control for your Arcam SA30. The app talks directly to the amplifier on your home network.",
        "ob1a": "Volume, inputs, sound, Dirac, web radio, your own music and settings in one app.",
        "ob1b": "No server, no account, no sign-in needed.",
        "ob2Title": "Access to your home network",
        "ob2Text": "To find and control your SA30, the app needs access to the local network. iOS will ask you in a moment – please tap “Allow”.",
        "ob2a": "Device search: the app looks for devices on your Wi-Fi that offer the SA30 control interface (port 50000).",
        "ob2b": "Control: volume, input, sound and settings go directly to the amplifier.",
        "ob2c": "Web radio: the app hands the selected station to the SA30 via UPnP.",
        "ob2d": "Without this permission the app cannot reach the amplifier. You can change it at any time under iOS Settings → Apps → SA30 Remote → Local Network.",
        "ob3Title": "Internet only for web radio",
        "ob3Text": "For everything else the app stays on your home network – unless you set up your own music server with an internet address.",
        "ob3a": "Station search: the app asks the free directory radio-browser.info for stations.",
        "ob3b": "Playback: the app looks up the stream address, the SA30 fetches the stream itself. Your iPhone does not stream the music.",
        "ob3c": "Station logos are loaded from the stations' websites.",
        "ob4Title": "Your data stays with you",
        "ob4Text": "SA30 Remote is a private project with public source code and no business model.",
        "ob4a": "No ads, no tracking, no analytics.",
        "ob4b": "The app does not send any data to the project's contributors.",
        "ob4c": "Favourite stations, input names, language and the access to your own music server (a token, never the password) are stored in this app on this device only.",
        "ob4d": "Next you will see the legal notice. The app only connects to the amplifier after you agree.",
        "coreFail": "SA30 Remote could not start. Please reopen the app.", "retry": "Try again",
    ]

    static func t(_ lang: String, _ key: String, _ vars: [String: String] = [:]) -> String {
        var s = (lang == "en" ? en[key] : de[key]) ?? de[key] ?? key
        for (k, v) in vars { s = s.replacingOccurrences(of: "{\(k)}", with: v) }
        return s
    }
}
