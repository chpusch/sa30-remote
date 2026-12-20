import SwiftUI
import UIKit
import WebKit

/// Zeigt die Weboberfläche des eingebauten Kerns (http://127.0.0.1:38030/), dieselbe wie in der Server-Version.
/// Nativ bleibt nur, was eine Webseite nicht kann oder nicht soll: Zugang per Cookie, Links in Safari,
/// Haptik, Hintergrund (AppModel.scenePhase), kein Zoomen/Gummiband, Zurück-Wischgeste für die Bibliothek.
struct WebShell: UIViewRepresentable {
    let model: AppModel
    let url: URL

    func makeCoordinator() -> Coordinator { Coordinator(model: model) }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .default() // localStorage (Sender, Eingangsnamen …) bleibt erhalten
        config.applicationNameForUserAgent = "SA30RemoteApp/\(AppModel.appVersion)"
        config.allowsInlineMediaPlayback = true
        config.mediaTypesRequiringUserActionForPlayback = .all
        let ucc = config.userContentController
        ucc.add(WeakMessageHandler(context.coordinator), name: "sa30")
        if let json = try? JSONSerialization.data(withJSONObject: model.prefs.webStorageDefaults()),
           let s = String(data: json, encoding: .utf8) {
            let js = "(function(m){try{for(var k in m){if(localStorage.getItem(k)===null)localStorage.setItem(k,m[k])}}catch(e){}})(\(s));"
            ucc.addUserScript(WKUserScript(source: js, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        }

        let web = WKWebView(frame: .zero, configuration: config)
        let bg = UIColor(Theme.bg)
        web.isOpaque = false // kein weißes Aufblitzen beim Start
        web.backgroundColor = bg
        web.scrollView.backgroundColor = bg
        web.underPageBackgroundColor = bg
        web.scrollView.contentInsetAdjustmentBehavior = .never // Ränder (Notch, Home-Leiste) regelt die Seite per env(safe-area-inset-*)
        web.scrollView.bounces = false
        web.scrollView.pinchGestureRecognizer?.isEnabled = false
        web.allowsBackForwardNavigationGestures = true // Bibliothek nutzt history.pushState: Wischen = eine Ebene zurück
        web.allowsLinkPreview = false
        #if DEBUG
        web.isInspectable = true // Safari → Entwickler
        #endif
        web.navigationDelegate = context.coordinator
        web.uiDelegate = context.coordinator
        model.webView = web

        let load = { _ = web.load(Core.pageRequest(url)) }
        if let cookie = Core.cookie {
            config.websiteDataStore.httpCookieStore.setCookie(cookie, completionHandler: load)
        } else {
            load()
        }
        return web
    }

    func updateUIView(_ web: WKWebView, context: Context) {}

    @MainActor
    final class Coordinator: NSObject, WKNavigationDelegate, WKUIDelegate, WKScriptMessageHandler {
        let model: AppModel
        private let tap = UIImpactFeedbackGenerator(style: .light)
        private let tick = UISelectionFeedbackGenerator()

        init(model: AppModel) { self.model = model }

        /// Nur die eigene Oberfläche im WebView, alle anderen Adressen (Kaffee, vibedadventures, Impressum) in Safari.
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
            guard let url = action.request.url else { return .cancel }
            if url.host() == Core.baseURL?.host() || ["about", "blob", "data"].contains(url.scheme ?? "") {
                return .allow
            }
            if ["http", "https", "mailto"].contains(url.scheme ?? "") { _ = await UIApplication.shared.open(url) }
            return .cancel
        }

        /// target="_blank": in Safari öffnen statt eines neuen Fensters.
        func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                     for action: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
            if let url = action.request.url, ["http", "https", "mailto"].contains(url.scheme ?? "") {
                UIApplication.shared.open(url)
            }
            return nil
        }

        func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
            model.webReady = true
            model.prefs.markMigrated()
        }

        /// WebContent-Prozess beendet (Speicherdruck im Hintergrund): neu laden statt weißer Fläche.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            webView.reload()
        }

        // JavaScript-Dialoge (confirm() z. B. beim Trennen des Musikservers) als System-Dialoge
        func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                     initiatedByFrame frame: WKFrameInfo) async {
            await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
                present(message, cancel: false) { _ in c.resume() }
            }
        }

        func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                     initiatedByFrame frame: WKFrameInfo) async -> Bool {
            await withCheckedContinuation { c in present(message, cancel: true) { c.resume(returning: $0) } }
        }

        private func present(_ message: String, cancel: Bool, done: @escaping (Bool) -> Void) {
            guard let top = model.webView?.window?.rootViewController.map(Self.topmost) else { done(false); return }
            let a = UIAlertController(title: nil, message: message, preferredStyle: .alert)
            if cancel {
                a.addAction(UIAlertAction(title: model.lang == "en" ? "Cancel" : "Abbrechen", style: .cancel) { _ in done(false) })
            }
            a.addAction(UIAlertAction(title: "OK", style: .default) { _ in done(true) })
            top.present(a, animated: true)
        }

        private static func topmost(_ vc: UIViewController) -> UIViewController {
            var v = vc
            while let p = v.presentedViewController { v = p }
            return v
        }

        /// Haptik von der Oberfläche: "tap" bei Bedienung, "tick" je Lautstärkeschritt (auf dem Mac ohne Wirkung).
        func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
            switch message.body as? String {
            case "tick": tick.selectionChanged()
            default: tap.impactOccurred()
            }
        }
    }
}

/// WKUserContentController hält seine Empfänger fest; der Umweg verhindert einen Speicherkreis mit dem Coordinator.
@MainActor
private final class WeakMessageHandler: NSObject, WKScriptMessageHandler {
    weak var target: WKScriptMessageHandler?
    init(_ target: WKScriptMessageHandler) { self.target = target }
    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        target?.userContentController(ucc, didReceive: message)
    }
}

/// Startfehler des Kerns (sollte nicht vorkommen): Hinweis und erneuter Versuch.
struct CoreFailedView: View {
    @Environment(AppModel.self) private var app
    var body: some View {
        VStack(spacing: 18) {
            Image(systemName: "exclamationmark.triangle")
                .font(.system(size: 34, weight: .light))
                .foregroundStyle(Theme.accent)
            Text(app.t("coreFail"))
                .font(.system(size: 16))
                .foregroundStyle(Theme.text)
                .multilineTextAlignment(.center)
            PrimaryButton(title: app.t("retry")) { app.startCore() }
        }
        .padding(32)
    }
}
