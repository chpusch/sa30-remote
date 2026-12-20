import Foundation
import Observation

/// Was die App selbst (nativ) speichert: Sprache und Einführung. Sender, Eingangsnamen, Haftungshinweis usw.
/// speichert seit 2.17.0 die Weboberfläche des Kerns (localStorage im WKWebView), genau wie im Browser.
@MainActor
@Observable
final class Prefs {
    static let langKey = "sa30lang"
    static let onboardingKey = "sa30onboarding"
    /// Bei inhaltlichen Änderungen an der Einführung erhöhen -> wird erneut gezeigt.
    static let onboardingVersion = "2" // 2 = Musikserver erwähnt (1.5.0)
    /// Werte der SwiftUI-App (bis 1.5.0) einmal an die Weboberfläche übergeben.
    private static let migratedKey = "sa30webMigrated"
    private static let oldLegalKey = "sa30legal"

    private let defaults = UserDefaults.standard

    /// auto | de | en (nur Einführung; die Weboberfläche hat ihren eigenen Umschalter)
    var langPref: String { didSet { defaults.set(langPref, forKey: Self.langKey) } }
    /// Einführung (wofür lokales Netzwerk und Internet gebraucht werden) gesehen.
    var onboardingDone: Bool { didSet { defaults.set(onboardingDone ? Self.onboardingVersion : nil, forKey: Self.onboardingKey) } }

    init() {
        langPref = defaults.string(forKey: Self.langKey) ?? "auto"
        // Wer den Haftungshinweis der früheren App schon bestätigt hat, sieht die Einführung nicht nachträglich
        onboardingDone = defaults.string(forKey: Self.onboardingKey) == Self.onboardingVersion
            || defaults.string(forKey: Self.oldLegalKey) != nil
    }

    /// Angezeigte Sprache: auto = Gerätesprache beginnt mit „de“ -> Deutsch, sonst Englisch.
    var lang: String {
        if langPref == "de" || langPref == "en" { return langPref }
        let first = Locale.preferredLanguages.first?.lowercased() ?? "de"
        return first.hasPrefix("de") ? "de" : "en"
    }

    /// Werte, die die Weboberfläche beim Laden in localStorage übernimmt, falls dort noch nichts steht:
    /// die in der Einführung gewählte Sprache und einmalig Sender und Eingangsnamen der SwiftUI-App (gleiches Format).
    func webStorageDefaults() -> [String: String] {
        var m: [String: String] = [:]
        if langPref != "auto" { m["sa30lang"] = langPref }
        #if DEBUG
        // Bildschirmfotos in CI: -sa30WebStorage "sa30legal=3,sa30onb=1" (Haftungshinweis und Assistent überspringen)
        for pair in (defaults.string(forKey: "sa30WebStorage") ?? "").split(separator: ",") {
            let kv = pair.split(separator: "=", maxSplits: 1).map(String.init)
            if kv.count == 2 { m[kv[0]] = kv[1] }
        }
        #endif
        guard !defaults.bool(forKey: Self.migratedKey) else { return m }
        for key in ["sa30presets", "sa30cfg"] {
            if let d = defaults.data(forKey: key), let s = String(data: d, encoding: .utf8) { m[key] = s }
        }
        // bestehende Nutzer: Verstärker ist im Kern schon eingetragen, Einrichtungsassistent nicht nötig
        if defaults.string(forKey: Self.oldLegalKey) != nil { m["sa30onb"] = "1" }
        return m
    }

    /// Nach dem ersten erfolgreichen Laden der Weboberfläche: alte Werte nicht noch einmal übergeben.
    func markMigrated() { defaults.set(true, forKey: Self.migratedKey) }
}
