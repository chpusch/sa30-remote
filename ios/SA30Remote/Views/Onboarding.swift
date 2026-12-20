import SwiftUI

/// Einführung beim ersten Start: erklärt, wofür die App das lokale Netzwerk und das Internet braucht,
/// bevor iOS nach der Erlaubnis fragt. Danach folgt der Haftungshinweis, erst dann wird verbunden.
struct OnboardingView: View {
    @Environment(AppModel.self) private var app
    /// Aus den Einstellungen aufgerufen: nur lesen, Schließen statt „Los geht’s“.
    var readOnly = false
    var done: () -> Void

    @State private var page = 0

    private struct Point: Hashable {
        var symbol: String
        var text: String
    }

    private struct Page: Hashable {
        var symbol: String
        var title: String
        var text: String
        var points: [Point]
        var footer: String?
    }

    private var pages: [Page] {
        [
            Page(symbol: "music.note.house", title: app.t("ob1Title"), text: app.t("ob1Text"),
                 points: [Point(symbol: "hifispeaker", text: app.t("ob1a")),
                          Point(symbol: "person.crop.circle.badge.xmark", text: app.t("ob1b"))],
                 footer: nil),
            Page(symbol: "wifi", title: app.t("ob2Title"), text: app.t("ob2Text"),
                 points: [Point(symbol: "magnifyingglass", text: app.t("ob2a")),
                          Point(symbol: "slider.horizontal.3", text: app.t("ob2b")),
                          Point(symbol: "radio", text: app.t("ob2c"))],
                 footer: app.t("ob2d")),
            Page(symbol: "globe", title: app.t("ob3Title"), text: app.t("ob3Text"),
                 points: [Point(symbol: "list.bullet", text: app.t("ob3a")),
                          Point(symbol: "antenna.radiowaves.left.and.right", text: app.t("ob3b")),
                          Point(symbol: "house", text: app.t("ob3c"))],
                 footer: nil),
            Page(symbol: "lock.shield", title: app.t("ob4Title"), text: app.t("ob4Text"),
                 points: [Point(symbol: "hand.raised", text: app.t("ob4a")),
                          Point(symbol: "paperplane", text: app.t("ob4b")),
                          Point(symbol: "iphone", text: app.t("ob4c"))],
                 footer: readOnly ? nil : app.t("ob4d")),
        ]
    }

    var body: some View {
        let list = pages
        let last = page == list.count - 1
        VStack(spacing: 0) {
            HStack {
                if readOnly {
                    Button(app.t("close"), action: done)
                        .font(.system(size: 15, weight: .medium))
                        .foregroundStyle(Theme.accent)
                        .buttonStyle(.plain)
                }
                Spacer()
                Seg(options: [SegOption(value: "de", label: "DE"), SegOption(value: "en", label: "EN")], selected: app.lang, compact: true) {
                    app.prefs.langPref = $0
                }
                .fixedSize()
            }
            .padding(.horizontal, 20)
            .padding(.top, 12)

            TabView(selection: $page) {
                ForEach(Array(list.enumerated()), id: \.offset) { i, p in
                    PageView(page: p).tag(i)
                }
            }
            .tabViewStyle(.page(indexDisplayMode: .always))
            .indexViewStyle(.page(backgroundDisplayMode: .interactive))

            PrimaryButton(title: last ? app.t(readOnly ? "close" : "obStart") : app.t("obNext"), full: true) {
                if last {
                    done()
                } else {
                    withAnimation(.easeInOut(duration: 0.3)) { page += 1 }
                }
            }
            .padding(.horizontal, 20)
            .padding(.bottom, 16)
            .padding(.top, 8)
        }
        .frame(maxWidth: 560)
        .frame(maxWidth: .infinity)
        .background(AppBackground())
        .onAppear { if !readOnly { page = app.demoPage } }
        .preferredColorScheme(.dark)
    }

    private struct PageView: View {
        var page: Page

        var body: some View {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    Image(systemName: page.symbol)
                        .font(.system(size: 34, weight: .light))
                        .foregroundStyle(Theme.accent)
                        .frame(width: 84, height: 84)
                        .glassEffect(Glass.regular.tint(Theme.accent.opacity(0.12)), in: Circle())
                        .overlay(Circle().strokeBorder(Theme.accent.opacity(0.3)))
                        .shadow(color: Theme.accentGlow, radius: 20)
                        .frame(maxWidth: .infinity)
                        .padding(.top, 28)
                        .padding(.bottom, 26)
                        .accessibilityHidden(true)
                    Text(page.title)
                        .font(.system(size: 26, weight: .semibold))
                        .foregroundStyle(Theme.text)
                        .padding(.bottom, 10)
                        .accessibilityAddTraits(.isHeader)
                    Text(page.text)
                        .font(.system(size: 16))
                        .foregroundStyle(Theme.muted)
                        .lineSpacing(3)
                        .padding(.bottom, 22)
                    VStack(alignment: .leading, spacing: 16) {
                        ForEach(page.points, id: \.self) { pt in
                            HStack(alignment: .top, spacing: 14) {
                                Image(systemName: pt.symbol)
                                    .font(.system(size: 17))
                                    .foregroundStyle(Theme.accent)
                                    .frame(width: 38, height: 38)
                                    .background(RoundedRectangle(cornerRadius: 11, style: .continuous).fill(Theme.accentSoft))
                                    .accessibilityHidden(true)
                                Text(pt.text)
                                    .font(.system(size: 15))
                                    .foregroundStyle(Theme.text)
                                    .lineSpacing(2)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(.top, 2)
                            }
                        }
                    }
                    .padding(16)
                    .background(RoundedRectangle(cornerRadius: Theme.r, style: .continuous).fill(Theme.surface))
                    .overlay(RoundedRectangle(cornerRadius: Theme.r, style: .continuous).strokeBorder(Theme.line))
                    if let footer = page.footer {
                        Text(footer)
                            .font(.system(size: 13.5))
                            .foregroundStyle(Theme.faint)
                            .padding(.top, 14)
                    }
                }
                .padding(.horizontal, 24)
                .padding(.bottom, 48) // Platz für die Seitenpunkte
            }
            .scrollIndicators(.hidden)
        }
    }
}
