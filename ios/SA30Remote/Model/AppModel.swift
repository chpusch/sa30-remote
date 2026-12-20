import Observation
import SwiftUI
import UIKit
import WebKit

/// Zustand der App-Hülle: Kern starten, Einführung, Hintergrund. Alles andere (Bedienung, Musik, Einstellungen)
/// ist die Weboberfläche des Kerns, dieselbe wie in der Server-Version (ADR 0002, Nachtrag 2.17.0).
@MainActor
@Observable
final class AppModel {
    let prefs = Prefs()
    private(set) var baseURL: URL?
    private(set) var coreFailed = false
    /// Weboberfläche fertig geladen (vorher Ladeanzeige statt leerer Fläche).
    var webReady = false

    @ObservationIgnored weak var webView: WKWebView?
    @ObservationIgnored private var bgTask: UIBackgroundTaskIdentifier = .invalid

    /// Startparameter für Bildschirmfotos und die Startprobe in CI:
    /// -sa30Intro <1…4> zeigt diese Seite der Einführung, -sa30Web überspringt die Einführung.
    let demoPage: Int
    let forceIntro: Bool

    static var appVersion: String { Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "?" }
    static var buildNumber: String { Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "?" }
    static var platformName: String {
        #if targetEnvironment(macCatalyst)
        return "macOS"
        #else
        return "iOS"
        #endif
    }

    init() {
        let d = UserDefaults.standard
        let intro = d.integer(forKey: "sa30Intro")
        demoPage = max(0, min(3, intro - 1))
        forceIntro = intro > 0
        if d.bool(forKey: "sa30Web") { prefs.onboardingDone = true }
        startCore()
    }

    var lang: String { prefs.lang }
    func t(_ key: String, _ vars: [String: String] = [:]) -> String { L10n.t(lang, key, vars) }

    var showIntro: Bool { forceIntro || !prefs.onboardingDone }

    func startCore() {
        do {
            baseURL = try Core.start(build: "\(Self.platformName.lowercased())-\(Self.appVersion) (\(Self.buildNumber))")
            coreFailed = false
        } catch {
            print("[SA30] Kern startet nicht:", error)
            coreFailed = true
        }
    }

    /// Hintergrund: Ereignisverbindung der Weboberfläche sofort schließen und 5 s wach bleiben, damit der Kern die
    /// Verbindung zum SA30 trennt (Ruhemodus, sonst geht der Verstärker nicht in den Standby).
    func scenePhase(_ phase: ScenePhase) {
        switch phase {
        case .background:
            webView?.evaluateJavaScript("window.sa30Pause&&sa30Pause()")
            guard bgTask == .invalid else { return }
            bgTask = UIApplication.shared.beginBackgroundTask(withName: "sa30-idle") { [weak self] in
                Task { @MainActor in self?.endBackgroundTask() }
            }
            Task { [weak self] in
                try? await Task.sleep(for: .seconds(5))
                self?.endBackgroundTask()
            }
        case .active:
            endBackgroundTask()
            if baseURL != nil { Core.revive() }
            webView?.evaluateJavaScript("window.sa30Resume&&sa30Resume()")
        default:
            break
        }
    }

    private func endBackgroundTask() {
        guard bgTask != .invalid else { return }
        UIApplication.shared.endBackgroundTask(bgTask)
        bgTask = .invalid
    }
}
