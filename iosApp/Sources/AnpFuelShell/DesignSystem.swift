import SwiftUI
import AnpFuelCore
#if canImport(UIKit)
import UIKit
#endif

/// Abastevo "Energia" Light & Dark Design System and iOS native chrome components.
public enum AbastevoTheme {
    public static let ink = Color(red: 0, green: 0, blue: 0)
    public static let paper = Color.white
    public static let mist = Color(red: 0.953, green: 0.953, blue: 0.941) // #F3F3F0
    public static let darkBg = Color(red: 0.043, green: 0.047, blue: 0.051) // #0B0C0D
    public static let darkSurface = Color(red: 0.102, green: 0.106, blue: 0.118) // #1A1B1E
    public static let darkElevated = Color(red: 0.137, green: 0.141, blue: 0.157) // #232428
    public static let chromeControl = Color(red: 0.122, green: 0.122, blue: 0.122) // #1F1F1F
    public static let accentLight = Color(red: 0.039, green: 0.478, blue: 0.275) // #0A7A46
    public static let accentDark = Color(red: 0.290, green: 0.871, blue: 0.502) // #4ADE80
    public static let warningLight = Color(red: 0.478, green: 0.294, blue: 0) // #7A4B00
    public static let warningDark = Color(red: 0.961, green: 0.773, blue: 0.420) // #F5C56B
    public static let errorRed = Color(red: 0.702, green: 0.149, blue: 0.118) // #B3261E

    public static func screenBackground(_ colorScheme: ColorScheme) -> Color {
        return colorScheme == .dark ? darkBg : mist
    }

    public static func cardBackground(_ colorScheme: ColorScheme) -> Color {
        return colorScheme == .dark ? darkSurface : paper
    }

    public static func cardBorder(_ colorScheme: ColorScheme) -> Color {
        return colorScheme == .dark ? Color(hex: 0x4B4C4F) : Color(hex: 0xB7B7B5)
    }

    public static func accent(_ colorScheme: ColorScheme) -> Color {
        return colorScheme == .dark ? accentDark : accentLight
    }

    public static func fuelColor(_ product: FuelProduct, colorScheme: ColorScheme) -> Color {
        let hex = colorScheme == .dark ? product.tintHexDark : product.tintHexLight
        let r = Double((hex >> 16) & 0xFF) / 255.0
        let g = Double((hex >> 8) & 0xFF) / 255.0
        let b = Double(hex & 0xFF) / 255.0
        return Color(red: r, green: g, blue: b)
    }

    public static func formatBrlMilli(_ milli: Int64) -> String {
        guard (PortableMoney.minMilli...PortableMoney.maxMilli).contains(milli) else { return "—" }
        return (Decimal(milli) / 1_000).formatted(.currency(code: "BRL").precision(.fractionLength(3)))
    }

    public static func formatCentavos(_ centavos: Int64) -> String {
        (Decimal(centavos) / 100).formatted(.currency(code: "BRL").precision(.fractionLength(2)))
    }
}

public enum IosHaptics {
    public static func lightTap() {
        #if os(iOS) && canImport(UIKit)
        let generator = UIImpactFeedbackGenerator(style: .light)
        generator.impactOccurred()
        #endif
    }

    public static func success() {
        #if os(iOS) && canImport(UIKit)
        let generator = UINotificationFeedbackGenerator()
        generator.notificationOccurred(.success)
        #endif
    }

    public static func warning() {
        #if os(iOS) && canImport(UIKit)
        let generator = UINotificationFeedbackGenerator()
        generator.notificationOccurred(.warning)
        #endif
    }
}

extension View {
    func abastevoCardOutline(_ color: Color) -> some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        return clipShape(shape)
            .overlay { shape.strokeBorder(color, lineWidth: 1).allowsHitTesting(false) }
    }
}

struct AbastevoMark: View {
    let size: CGFloat

    var body: some View {
        Image(decorative: "AbastevoMark")
            .resizable()
            .scaledToFit()
            .frame(width: size, height: size)
    }
}

public struct EnergiaCard<Content: View>: View {
    @Environment(\.colorScheme) private var colorScheme
    private let content: () -> Content

    public init(@ViewBuilder content: @escaping () -> Content) {
        self.content = content
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            content()
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(AbastevoTheme.cardBackground(colorScheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(colorScheme))
    }
}

/// Android's three action buttons: solid, black outline, and a light outline around an accent label.
/// None uses a gray fill, and all share the 12 pt radius and the 48 pt target.
struct AbastevoButtonStyle: ButtonStyle {
    enum Kind { case filled, outlined, text, onHero, outlinedOnHero, accentOnHero }
    let kind: Kind
    /// Takes the whole row, as most of Android's page buttons do.
    var wide = false
    var radius: CGFloat = 12
    var minHeight: CGFloat = 48

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, kind: kind, wide: wide, radius: radius, minHeight: minHeight)
    }

    private struct Face: View {
        @Environment(\.colorScheme) private var scheme
        @Environment(\.isEnabled) private var isEnabled
        let configuration: ButtonStyleConfiguration
        let kind: Kind
        let wide: Bool
        let radius: CGFloat
        let minHeight: CGFloat

        private var label: Color {
            if configuration.role == .destructive, kind != .filled { return AbastevoTheme.error(scheme) }
            switch kind {
            case .filled: return isEnabled ? AbastevoTheme.onPrimary(scheme) : AbastevoTheme.primary(scheme).opacity(0.45)
            case .outlined: return AbastevoTheme.primary(scheme)
            case .text: return AbastevoTheme.accent(scheme)
            case .onHero: return AbastevoTheme.ink
            case .outlinedOnHero: return AbastevoTheme.paper
            case .accentOnHero: return HeroText.onAccent
            }
        }

        private var fill: Color {
            switch kind {
            case .filled: return AbastevoTheme.primary(scheme).opacity(isEnabled ? 1 : 0.12)
            case .onHero: return AbastevoTheme.mist
            case .outlinedOnHero: return Color(hex: 0x151C1A)
            case .accentOnHero: return HeroLook.savings.accent
            case .outlined, .text: return .clear
            }
        }

        private var border: (color: Color, width: CGFloat) {
            switch kind {
            case .outlined: return (configuration.role == .destructive ? label : AbastevoTheme.primary(scheme), 1.5)
            case .text: return (AbastevoTheme.outline(scheme), 1)
            case .outlinedOnHero: return (Color.white.opacity(0.26), 1)
            case .filled, .onHero, .accentOnHero: return (.clear, 0)
            }
        }

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
            configuration.label
                .font(.labelLarge)
                .foregroundStyle(label)
                // A text of two lines starts at the left, as in Compose. The few that Android centers say so themselves.
                .multilineTextAlignment(.leading)
                .padding(.horizontal, kind == .outlinedOnHero || kind == .accentOnHero ? 8 : 16)
                .padding(.vertical, 8)
                .frame(maxWidth: wide ? .infinity : nil, minHeight: 48)
                .frame(minHeight: minHeight)
                .background(fill, in: shape)
                .overlay { shape.strokeBorder(border.color, lineWidth: border.width) }
                .opacity(configuration.isPressed ? 0.7 : (isEnabled || kind == .filled ? 1 : 0.45))
                .contentShape(shape)
        }
    }
}

extension ButtonStyle where Self == AbastevoButtonStyle {
    static var abastevoFilled: AbastevoButtonStyle { AbastevoButtonStyle(kind: .filled) }
    static var abastevoOutlined: AbastevoButtonStyle { AbastevoButtonStyle(kind: .outlined) }
    static var abastevoText: AbastevoButtonStyle { AbastevoButtonStyle(kind: .text) }
    static var abastevoWideFilled: AbastevoButtonStyle { AbastevoButtonStyle(kind: .filled, wide: true) }
    static var abastevoWideOutlined: AbastevoButtonStyle { AbastevoButtonStyle(kind: .outlined, wide: true) }
    static var abastevoWideText: AbastevoButtonStyle { AbastevoButtonStyle(kind: .text, wide: true) }
    /// Light action on a black card.
    static var abastevoOnHero: AbastevoButtonStyle { AbastevoButtonStyle(kind: .onHero) }
    /// Bright green action next to a dark outlined one on an emerald card. Alone on a card, use `.heroAction`.
    static var abastevoAccentOnHero: AbastevoButtonStyle { AbastevoButtonStyle(kind: .accentOnHero, wide: true) }
    static var abastevoOutlinedOnHero: AbastevoButtonStyle {
        AbastevoButtonStyle(kind: .outlinedOnHero, wide: true)
    }
}

private struct AbastevoScreen: ViewModifier {
    @Environment(\.colorScheme) private var scheme

    func body(content: Content) -> some View {
        content.background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
    }
}

extension View {
    /// The neutral page behind white containers, as on Android.
    func abastevoScreen() -> some View { modifier(AbastevoScreen()) }
}

/// Cells of one width, so the longest name decides whether a size fits.
private struct EqualCells: Layout {
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        let needed = (sizes.map(\.width).max() ?? 0) * CGFloat(subviews.count)
        let width = proposal.width.flatMap { $0.isFinite && $0 > 0 ? $0 : nil } ?? needed
        return CGSize(width: width, height: sizes.map(\.height).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let cell = bounds.width / CGFloat(max(subviews.count, 1))
        for (index, view) in subviews.enumerated() {
            view.place(
                at: CGPoint(x: bounds.minX + cell * (CGFloat(index) + 0.5), y: bounds.midY), anchor: .center,
                proposal: ProposedViewSize(width: cell, height: bounds.height)
            )
        }
    }
}

/// Brand header. The city field, with the survey week inside it, appears on Explore and Community.
public struct AbastevoTopChromeBar: View {
    let locationLabel: String
    @ObservedObject var anp: AnpSurveyModel
    let isOffline: Bool
    let signedInAlias: String?
    let showsCity: Bool
    /// Android hides the week while community prices are shown, because they belong to no survey week.
    var showsWeek = true
    var showsProfile = true
    var coins: HeaderCoins?
    let onLocationTap: UnitAction
    let onWeekTap: UnitAction
    let onNotificationsTap: UnitAction
    let onProfileTap: UnitAction

    public typealias UnitAction = () -> Void

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                HStack(spacing: 8) {
                    AbastevoMark(size: 32)
                    Text(String(localized: "brand.name").capitalized)
                        .font(.brandTitle)
                        .foregroundStyle(.white)
                        .lineLimit(1)
                        .minimumScaleFactor(0.6)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(String(localized: "brand.name"))
                Spacer(minLength: 0)
                roundButton("notifications_outlined", action: onNotificationsTap)
                    .accessibilityLabel(String(localized: "android.notifications_screen_title"))
                if let coins {
                    CoinsPill(balance: coins.balance, action: coins.open)
                } else if showsProfile {
                    roundButton("person_outlined", action: onProfileTap)
                        .accessibilityLabel(String(localized: "android.nav_profile"))
                        .accessibilityValue(Text(signedInAlias ?? ""))
                }
            }
            .padding(.trailing, -8)

            if showsCity {
                Group {
                    // Without a survey on the device there is no week to show.
                    if showsWeek && anp.displayWeek != nil {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 0) {
                                cityButton
                                weekButton(showDate: true)
                            }
                            HStack(spacing: 0) {
                                cityButton
                                weekButton(showDate: false)
                            }
                        }
                    } else {
                        cityButton
                    }
                }
                .background(AbastevoTheme.chromeControl, in: Capsule())
                .clipShape(Capsule())
            }

            if isOffline {
                HStack(spacing: 6) {
                    AbIcon("cloud_off_outlined", size: 16)
                    Text(String(localized: "network.offline_work")).font(.bodySmall)
                }
                .foregroundStyle(AbastevoTheme.warningDark)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 4)
        .padding(.bottom, 12)
        .background(AbastevoTheme.ink)
    }

    private func roundButton(_ icon: String, action: @escaping UnitAction) -> some View {
        Button(action: action) {
            AbIcon(icon, size: 22)
                .foregroundStyle(.white)
                .padding(9)
                .background(AbastevoTheme.chromeControl, in: Circle())
                .frame(minWidth: 48, minHeight: 48)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private var cityButton: some View {
        Button(action: onLocationTap) {
            HStack(spacing: 8) {
                AbIcon("location_on", size: 20).foregroundStyle(AbastevoTheme.accentDark)
                Text(locationLabel)
                    .font(.titleMediumBold)
                    .foregroundStyle(.white)
                    .lineLimit(1)
                AbIcon("keyboard_arrow_down", size: 20).foregroundStyle(AbastevoTheme.chromeMuted)
                Spacer(minLength: 0)
            }
            .padding(.leading, 16)
            .padding(.trailing, 8)
            .frame(minHeight: 52)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(locationLabel))
    }

    private func weekButton(showDate: Bool) -> some View {
        Button(action: onWeekTap) {
            HStack(spacing: 6) {
                AbIcon("calendar_month_outlined", size: 18)
                if showDate { Text(anp.weekLabel).font(.labelLarge).lineLimit(1) }
            }
            .foregroundStyle(AbastevoTheme.ink)
            .padding(.horizontal, 12)
            .frame(minHeight: 40)
            .background(AbastevoTheme.mist, in: Capsule())
            .padding(.horizontal, 6)
            .frame(minHeight: 52)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize(horizontal: true, vertical: false)
        .accessibilityLabel(anp.displayWeek.map(anp.accessibilityLabel(week:)) ?? anp.weekLabel)
        .accessibilityIdentifier("explore.surveyWeek")
    }
}

public enum AppTab: String, CaseIterable, Identifiable {
    case explore
    case community
    case map
    case profile

    public var id: String { rawValue }

    public var icon: String {
        switch self {
        case .explore: return "explore_outlined"
        case .community: return "groups_outlined"
        case .map: return "map_outlined"
        case .profile: return "account_circle_outlined"
        }
    }

    public var selectedIcon: String {
        switch self {
        case .explore: return "explore"
        case .community: return "groups"
        case .map: return "map"
        case .profile: return "account_circle"
        }
    }

    public var title: String {
        switch self {
        case .explore: return String(localized: "android.nav_explore")
        case .community: return String(localized: "android.nav_community")
        case .map: return String(localized: "android.nav_map")
        case .profile: return String(localized: "android.nav_profile")
        }
    }
}

#if os(iOS) && canImport(UIKit)
/// Finds the screen that holds a view, to tell its own keyboard from the one of a sheet above it.
@MainActor
private final class HostScreen {
    weak var view: UIView?

    var isCovered: Bool {
        var responder: UIResponder? = view
        while let current = responder {
            if let screen = current as? UIViewController { return screen.presentedViewController != nil }
            responder = current.next
        }
        return false
    }
}

private struct HostScreenReader: UIViewRepresentable {
    let host: HostScreen

    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        view.isUserInteractionEnabled = false
        host.view = view
        return view
    }

    func updateUIView(_ uiView: UIView, context: Context) { host.view = uiView }
}
#endif

/// Bottom bar on every screen. It steps aside for the keyboard of its own page only: a sheet's keyboard must not
/// resize the page below, which would still be moving when the sheet has left.
public struct AbastevoBottomTabBar: View {
    let selectedTab: AppTab?
    let onSelectTab: (AppTab) -> Void
    @State private var typing = false
    #if os(iOS) && canImport(UIKit)
    @State private var host = HostScreen()
    #endif

    public var body: some View {
        Group {
            if !typing {
                // On a narrow phone the pill gives up its side padding first, then all four names get smaller.
                ViewThatFits(in: .horizontal) {
                    row(text: 12, padding: 10)
                    row(text: 12, padding: 4)
                    row(text: 11, padding: 4)
                    row(text: 10, padding: 3)
                    row(text: 9, padding: 2)
                }
                .padding(.horizontal, 4)
                // As the native bar: four names always fit, and a long press shows one large.
                .dynamicTypeSize(...DynamicTypeSize.xLarge)
            }
        }
        .frame(maxWidth: .infinity)
        .background(AbastevoTheme.ink.ignoresSafeArea(edges: .bottom))
        #if os(iOS) && canImport(UIKit)
        .background { HostScreenReader(host: host).accessibilityHidden(true) }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillShowNotification)) { _ in typing = !host.isCovered }
        .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardWillHideNotification)) { _ in typing = false }
        #endif
    }

    private func row(text: CGFloat, padding: CGFloat) -> some View {
        EqualCells {
            ForEach(AppTab.allCases) { tab in item(tab, text: text, padding: padding) }
        }
    }

    private func item(_ tab: AppTab, text: CGFloat, padding: CGFloat) -> some View {
        let isSelected = tab == selectedTab
        return Button {
            IosHaptics.lightTap()
            onSelectTab(tab)
        } label: {
            VStack(spacing: 2) {
                AbIcon(isSelected ? tab.selectedIcon : tab.icon)
                Text(tab.title)
                    .font(.display(text, isSelected ? .bold : .medium))
                    .lineLimit(1)
                    .fixedSize()
            }
            .foregroundStyle(isSelected ? AbastevoTheme.ink : AbastevoTheme.chromeMuted)
            .padding(.horizontal, padding)
            .padding(.vertical, 6)
            .background(isSelected ? AbastevoTheme.mist : .clear, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .frame(minWidth: 48, maxWidth: .infinity, minHeight: 48)
            .padding(.vertical, 8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(tab.title))
        .accessibilityAddTraits(isSelected ? [.isSelected] : [])
        .accessibilityShowsLargeContentViewer {
            AbIcon(tab.selectedIcon)
            Text(tab.title)
        }
    }
}

public struct SourceTrustBadge: View {
    @Environment(\.colorScheme) private var scheme
    let isOfficial: Bool
    let label: String

    private var tint: Color {
        if isOfficial {
            return scheme == .dark ? Color(red: 0.59, green: 0.79, blue: 1)
                                   : Color(red: 0.086, green: 0.302, blue: 0.541)
        }
        return scheme == .dark ? AbastevoTheme.accentDark : Color(red: 0.03, green: 0.405, blue: 0.23)
    }

    public var body: some View {
        HStack(spacing: 4) {
            Image(systemName: isOfficial ? "checkmark.seal.fill" : "camera.viewfinder")
                .font(.bodySmall)
            Text(label)
                .font(.labelSmall)
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .foregroundStyle(tint)
        .background(tint.opacity(0.12), in: Capsule())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(label))
    }
}
