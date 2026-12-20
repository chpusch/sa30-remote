import Foundation
import SA30Core

/// Der gemeinsame Go-Kern (Pakete mobile und core, eingebunden als SA30Core.xcframework). Er spricht mit dem SA30
/// (Steuerprotokoll, Dirac, Webradio und eigene Musik per UPnP, Gerätesuche) und liefert die Weboberfläche aus,
/// genau wie die Server-Version. Die App zeigt diese Oberfläche im WKWebView (Views/WebShell.swift).
/// Der Kern lauscht nur auf 127.0.0.1; Zugang per Zufallsschlüssel je Start, im WebView als Cookie.
@MainActor
enum Core {
    private(set) static var baseURL: URL?

    /// Version des Kerns (= Version der App und der Server-Version).
    static var version: String { MobileVersion() }

    /// Kern starten (einmal je Prozess). Verbindet noch nicht mit dem Verstärker: das passiert erst bei Nutzung.
    @discardableResult
    static func start(build: String) throws -> URL {
        if let baseURL { return baseURL }
        let dir = (try? FileManager.default.url(for: .applicationSupportDirectory, in: .userDomainMask,
                                                 appropriateFor: nil, create: true))?.path ?? NSTemporaryDirectory()
        var err: NSError?
        let u = MobileStart(dir, build, &err)
        if let err { throw err }
        guard let url = URL(string: u) else { throw URLError(.badURL) }
        baseURL = url
        return url
    }

    /// macOS/iOS schließen den lauschenden Socket, wenn die App im Hintergrund war. Der Kern prüft das selbst alle 2 s;
    /// beim Zurückkehren in den Vordergrund sofort prüfen und auf demselben Port neu lauschen.
    static func revive() { _ = MobileRevive() }

    /// Zugangs-Cookie für den WKWebView (gilt nur für diesen Start des Kerns).
    static var cookie: HTTPCookie? {
        guard let host = baseURL?.host() else { return nil }
        return HTTPCookie(properties: [.domain: host, .path: "/", .name: MobileCookieName(), .value: MobileCookieValue()])
    }

    /// Anfrage für die Startseite der Weboberfläche im WKWebView.
    static func pageRequest(_ url: URL) -> URLRequest {
        URLRequest(url: url, cachePolicy: .reloadIgnoringLocalCacheData)
    }

    /// Für Tests: Statuscode einer GET-Anfrage an den Kern, mit oder ohne Zugangs-Cookie.
    static func status(_ path: String, withCookie: Bool) async -> Int {
        guard let base = baseURL, let url = URL(string: path, relativeTo: base) else { return -1 }
        var req = URLRequest(url: url)
        req.httpShouldHandleCookies = false
        if withCookie { req.setValue("\(MobileCookieName())=\(MobileCookieValue())", forHTTPHeaderField: "Cookie") }
        guard let (_, resp) = try? await URLSession(configuration: .ephemeral).data(for: req) else { return -1 }
        return (resp as? HTTPURLResponse)?.statusCode ?? -1
    }
}
