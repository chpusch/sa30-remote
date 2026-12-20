import Foundation
import Testing
@testable import SA30Remote

// Die Geräte-Logik (Protokoll, Dirac, Standby-Werte, Musik …) und die Oberfläche testet der gemeinsame Go-Kern
// selbst (go test ./core). Hier nur, was die App beisteuert: Kern starten, Zugang für den WebView, Texte.

@MainActor @Test func coreServesWebUI() async throws {
    let base = try Core.start(build: "test")
    #expect(base.absoluteString.hasPrefix("http://127.0.0.1:"))
    #expect(Core.version == AppModel.appVersion || AppModel.appVersion == "?") // App trägt die Kernversion
    // ohne Zugang abgelehnt, mit Cookie (wie im WKWebView) Oberfläche und Zustand
    #expect(await Core.status("/", withCookie: false) == 401)
    #expect(await Core.status("/", withCookie: true) == 200)
    #expect(await Core.status("/api/state", withCookie: true) == 200)
    #expect(Core.cookie?.domain == "127.0.0.1")
}

@Test func introTextsInBothLanguages() {
    #expect(Set(L10n.de.keys) == Set(L10n.en.keys))
    #expect(L10n.t("en", "ob1Title") == "Welcome to SA30 Remote")
}

@MainActor @Test func webStorageDefaultsAreJSONStrings() {
    let m = Prefs().webStorageDefaults()
    for (k, v) in m {
        #expect(k.hasPrefix("sa30"))
        if k == "sa30presets" || k == "sa30cfg" {
            #expect((try? JSONSerialization.jsonObject(with: Data(v.utf8))) != nil)
        }
    }
}
