import SwiftUI

/// Farben und Maße der Weboberfläche (CSS-Variablen in :root), dazu Liquid-Glass-Bausteine.
enum Theme {
    static let bg = Color(hex: 0x0A0A0C)
    static let bg2 = Color(hex: 0x111114)
    static let surface = Color.white.opacity(0.035)
    static let surface2 = Color.white.opacity(0.06)
    static let surface3 = Color.white.opacity(0.09)
    static let line = Color.white.opacity(0.075)
    static let line2 = Color.white.opacity(0.13)
    static let text = Color(hex: 0xF4F0E8)
    static let muted = Color(hex: 0xA19B90)
    static let faint = Color(hex: 0x6E695F)
    static let accent = Color(hex: 0xE2BC78)
    static let accent2 = Color(hex: 0xC7944F)
    static let accentHi = Color(hex: 0xF6DCA8)
    static let accentSoft = Color(hex: 0xE2BC78).opacity(0.12)
    static let accentGlow = Color(hex: 0xE2BC78).opacity(0.35)
    static let ok = Color(hex: 0x73D79E)
    static let danger = Color(hex: 0xFF6B5D)
    static let onAccent = Color(hex: 0x1C1408)

    static let rLg: CGFloat = 26
    static let r: CGFloat = 18
    static let rSm: CGFloat = 13

    static let accentGradient = LinearGradient(colors: [accentHi, accent, accent2], startPoint: .top, endPoint: .bottom)
}

extension Color {
    init(hex: UInt32, opacity: Double = 1) {
        self.init(.sRGB, red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255,
                  blue: Double(hex & 0xFF) / 255, opacity: opacity)
    }
}

/// Hintergrund mit warmem Schimmer oben (wie body in der Weboberfläche).
struct AppBackground: View {
    var body: some View {
        ZStack {
            Theme.bg
            RadialGradient(colors: [Theme.accent.opacity(0.10), .clear], center: UnitPoint(x: 0.5, y: -0.15),
                           startRadius: 0, endRadius: 620)
            RadialGradient(colors: [Color(red: 120 / 255, green: 140 / 255, blue: 1).opacity(0.035), .clear],
                           center: UnitPoint(x: 1, y: 0), startRadius: 0, endRadius: 500)
        }
        .ignoresSafeArea()
    }
}

// ---- Liquid Glass ----

extension Glass {
    /// Glas, das auf Berührung reagiert. Auf dem Mac (Catalyst) ohne: Das interaktive Glas fängt dort Mausklicks ab,
    /// Knöpfe reagierten dann erst beim zweiten Klick oder gar nicht (iOS-/macOS-App 1.4.1). Rückmeldung gibt dort PressStyle.
    func app() -> Glass {
        #if targetEnvironment(macCatalyst)
        return self
        #else
        return interactive()
        #endif
    }
}

extension View {
    /// Runder Glas-Knopf (Kopfzeile, −/+).
    func glassCircle(tint: Color? = nil) -> some View {
        glassEffect((tint.map { Glass.regular.tint($0) } ?? Glass.regular).app(), in: Circle())
    }

    /// Glas-Fläche mit abgerundeten Ecken.
    func glassRect(_ radius: CGFloat, tint: Color? = nil, interactive: Bool = true) -> some View {
        let g: Glass = tint.map { Glass.regular.tint($0) } ?? Glass.regular
        return glassEffect(interactive ? g.app() : g, in: RoundedRectangle(cornerRadius: radius, style: .continuous))
    }

    func glassCapsule(tint: Color? = nil, interactive: Bool = true) -> some View {
        let g: Glass = tint.map { Glass.regular.tint($0) } ?? Glass.regular
        return glassEffect(interactive ? g.app() : g, in: Capsule())
    }
}

/// Knopf ohne eigenes Aussehen, der beim Drücken leicht kleiner wird (button:active). Die ganze Fläche ist klickbar
/// (auch der Innenabstand, wichtig für die Maus auf dem Mac); mit Maus oder Trackpad hellt sie sich beim Darüberfahren auf.
struct PressStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        PressBody(configuration: configuration)
    }

    private struct PressBody: View {
        let configuration: ButtonStyleConfiguration
        @State private var hover = false
        @Environment(\.isEnabled) private var enabled

        var body: some View {
            configuration.label
                .contentShape(Rectangle())
                .brightness(hover && enabled ? 0.08 : 0)
                .scaleEffect(configuration.isPressed ? 0.96 : 1)
                .animation(.easeOut(duration: 0.12), value: configuration.isPressed)
                .onHover { hover = $0 }
        }
    }
}

/// Hauptknopf in Champagner/Messing (btn-primary), als getöntes Glas.
struct PrimaryButton: View {
    var title: String
    var disabled = false
    var full = false
    var action: () -> Void
    var body: some View {
        Button(action: action) {
            Text(title)
                .font(.system(size: 15, weight: .semibold))
                .foregroundStyle(Theme.onAccent)
                .padding(.vertical, 6) // der Glas-Stil bringt eigenen Innenabstand mit
                .padding(.horizontal, 10)
                .frame(maxWidth: full ? .infinity : nil)
        }
        .buttonStyle(.glassProminent)
        .tint(Theme.accent)
        .shadow(color: Theme.accentGlow, radius: 15, y: 10)
        .opacity(disabled ? 0.35 : 1)
        .disabled(disabled)
    }
}

/// Drehender Ladering (.spin / .loader).
struct Spinner: View {
    var size: CGFloat = 15
    var line: CGFloat = 2
    @State private var spin = false
    var body: some View {
        ZStack {
            Circle().stroke(Theme.line2, lineWidth: line)
            Circle().trim(from: 0, to: 0.25).stroke(Theme.accent, style: StrokeStyle(lineWidth: line, lineCap: .round))
                .rotationEffect(.degrees(spin ? 360 : 0))
        }
        .frame(width: size, height: size)
        .onAppear {
            withAnimation(.linear(duration: 0.9).repeatForever(autoreverses: false)) { spin = true }
        }
    }
}

// ---- Segment-Auswahl (.seg) ----

struct SegOption<V: Hashable>: Identifiable {
    var value: V
    var label: String
    var id: V { value }
}

/// Segmentierte Auswahl wie .seg der Weboberfläche: dunkle Leiste, gewählter Eintrag als getöntes Glas.
struct Seg<V: Hashable>: View {
    var options: [SegOption<V>]
    var selected: V?
    var disabled = false
    var loading = false
    var compact = false
    var action: (V) -> Void

    @State private var shimmer = false

    var body: some View {
        GlassEffectContainer(spacing: 4) {
            FlowRow(spacing: 4) {
                ForEach(options) { o in
                    let on = o.value == selected
                    Button {
                        action(o.value)
                    } label: {
                        Text(o.label)
                            .font(.system(size: compact ? 12 : 13.5, weight: .medium))
                            .tracking(compact ? 0.7 : 0)
                            .lineLimit(1)
                            .foregroundStyle(on ? Theme.accentHi : Theme.muted)
                            .padding(.vertical, compact ? 6 : 9)
                            .padding(.horizontal, compact ? 10 : 12)
                            .frame(maxWidth: .infinity)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(PressStyle())
                    .background {
                        if on {
                            RoundedRectangle(cornerRadius: compact ? 9 : 11, style: .continuous)
                                .fill(LinearGradient(colors: [Theme.accent.opacity(0.2), Theme.accent.opacity(0.08)], startPoint: .top, endPoint: .bottom))
                                .overlay(RoundedRectangle(cornerRadius: compact ? 9 : 11, style: .continuous).strokeBorder(Theme.accent.opacity(0.55)))
                                .shadow(color: Theme.accentGlow, radius: 12)
                        }
                    }
                    .glassEffect(on ? Glass.regular.tint(Theme.accent.opacity(0.18)).app() : Glass.identity,
                                 in: RoundedRectangle(cornerRadius: compact ? 9 : 11, style: .continuous))
                    .opacity(loading ? 0.4 : 1)
                }
            }
        }
        .padding(compact ? 3 : 4)
        .background(RoundedRectangle(cornerRadius: compact ? 12 : 15, style: .continuous).fill(Color.black.opacity(0.28)))
        .overlay(RoundedRectangle(cornerRadius: compact ? 12 : 15, style: .continuous).strokeBorder(Theme.line))
        .overlay {
            if loading {
                GeometryReader { geo in
                    LinearGradient(colors: [.clear, Theme.accent.opacity(0.14), .clear], startPoint: .leading, endPoint: .trailing)
                        .frame(width: geo.size.width)
                        .offset(x: shimmer ? geo.size.width : -geo.size.width)
                }
                .clipShape(RoundedRectangle(cornerRadius: 15, style: .continuous))
                .allowsHitTesting(false)
                .onAppear {
                    shimmer = false
                    withAnimation(.easeInOut(duration: 1.1).repeatForever(autoreverses: false)) { shimmer = true }
                }
            }
        }
        .opacity(disabled ? 0.35 : 1)
        .saturation(disabled ? 0 : 1)
        .allowsHitTesting(!disabled && !loading)
    }
}

/// Reihe, die bei Platzmangel umbricht; jede Zeile füllt die Breite (wie flex-wrap mit flex:1 1 auto).
struct FlowRow: Layout {
    var spacing: CGFloat = 4

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let width = proposal.width ?? .infinity
        let rows = arrange(width: width, subviews: subviews)
        let height = rows.reduce(0) { $0 + $1.height } + spacing * CGFloat(max(0, rows.count - 1))
        let used = proposal.width ?? rows.map(\.natural).max() ?? 0
        return CGSize(width: used, height: height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let rows = arrange(width: bounds.width, subviews: subviews)
        var y = bounds.minY
        for row in rows {
            let extra = max(0, bounds.width - row.natural) / CGFloat(max(1, row.items.count))
            var x = bounds.minX
            for i in row.items {
                let size = subviews[i].sizeThatFits(.unspecified)
                let w = size.width + extra
                subviews[i].place(at: CGPoint(x: x, y: y), proposal: ProposedViewSize(width: w, height: row.height))
                x += w + spacing
            }
            y += row.height + spacing
        }
    }

    private struct Row {
        var items: [Int] = []
        var natural: CGFloat = 0 // Breite inkl. Abstände
        var height: CGFloat = 0
    }

    private func arrange(width: CGFloat, subviews: Subviews) -> [Row] {
        var rows: [Row] = []
        var cur = Row()
        for i in subviews.indices {
            let s = subviews[i].sizeThatFits(.unspecified)
            let add = cur.items.isEmpty ? s.width : cur.natural + spacing + s.width
            if !cur.items.isEmpty && add > width {
                rows.append(cur)
                cur = Row()
            }
            cur.natural = cur.items.isEmpty ? s.width : cur.natural + spacing + s.width
            cur.items.append(i)
            cur.height = max(cur.height, s.height)
        }
        if !cur.items.isEmpty { rows.append(cur) }
        return rows
    }
}
