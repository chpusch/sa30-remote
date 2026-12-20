import SwiftUI

/// SA30 Remote für iPhone, iPad und Mac (Mac Catalyst): inoffizielle Fernbedienung für den Arcam SA30.
/// Die App startet den eingebauten Go-Kern (`core/`, wie in der Server-Version) und zeigt dessen Weboberfläche
/// (Views/WebShell.swift). Nativ sind nur die Einführung vor der Frage nach dem lokalen Netzwerk und die Hülle.
@main
struct SA30RemoteApp: App {
    @State private var model = AppModel()

    var body: some Scene {
        WindowGroup {
            RootView()
                .environment(model)
                #if targetEnvironment(macCatalyst)
                .onAppear(perform: Self.limitMacWindow)
                #endif
        }
    }

    #if targetEnvironment(macCatalyst)
    /// Mac: Fenster nicht schmaler als ein Handy und nicht unnötig breit (Layout hat höchstens drei Spalten).
    private static func limitMacWindow() {
        for case let scene as UIWindowScene in UIApplication.shared.connectedScenes {
            scene.sizeRestrictions?.minimumSize = CGSize(width: 420, height: 640)
            scene.sizeRestrictions?.maximumSize = CGSize(width: 1600, height: 1400)
        }
    }
    #endif
}

struct RootView: View {
    @Environment(AppModel.self) private var app
    @Environment(\.scenePhase) private var phase

    var body: some View {
        ZStack {
            AppBackground()
            if app.showIntro {
                OnboardingView { app.prefs.onboardingDone = true }
            } else if let url = app.baseURL {
                WebShell(model: app, url: url)
                    .ignoresSafeArea()
                    .opacity(app.webReady ? 1 : 0)
                if !app.webReady { Spinner(size: 26, line: 2.5) }
            } else if app.coreFailed {
                CoreFailedView()
            }
        }
        .preferredColorScheme(.dark)
        .onChange(of: phase) { _, p in app.scenePhase(p) }
    }
}
