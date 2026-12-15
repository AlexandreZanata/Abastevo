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
        return colorScheme == .dark ? Color(white: 0.41) : Color(white: 0.67)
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
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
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
            .background(AbastevoTheme.paper, in: RoundedRectangle(cornerRadius: size / 4, style: .continuous))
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

/// Android's two action buttons: a solid neutral one and a white container with a thin outline.
/// Neither uses a gray fill, and both keep a 44 pt target.
struct AbastevoButtonStyle: ButtonStyle {
    let filled: Bool

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, filled: filled)
    }

    private struct Face: View {
        @Environment(\.colorScheme) private var scheme
        @Environment(\.isEnabled) private var isEnabled
        let configuration: ButtonStyleConfiguration
        let filled: Bool

        private var foreground: AnyShapeStyle {
            if filled { return AnyShapeStyle(scheme == .dark ? AbastevoTheme.ink : AbastevoTheme.paper) }
            return configuration.role == .destructive ? AnyShapeStyle(Color.red) : AnyShapeStyle(.tint)
        }

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
            let solid = scheme == .dark ? AbastevoTheme.mist : AbastevoTheme.ink
            configuration.label
                .foregroundStyle(foreground)
                .multilineTextAlignment(.center)
                .padding(.horizontal, 14)
                .padding(.vertical, 6)
                .frame(minHeight: 44)
                .background(filled ? solid : AbastevoTheme.cardBackground(scheme), in: shape)
                .overlay { if !filled { shape.strokeBorder(AbastevoTheme.cardBorder(scheme)) } }
                .opacity(isEnabled ? (configuration.isPressed ? 0.7 : 1) : 0.45)
                .contentShape(shape)
        }
    }
}

extension ButtonStyle where Self == AbastevoButtonStyle {
    static var abastevoFilled: AbastevoButtonStyle { AbastevoButtonStyle(filled: true) }
    static var abastevoOutlined: AbastevoButtonStyle { AbastevoButtonStyle(filled: false) }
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

/// Keep the main viewport usable when enlarged controls would stack over the content.
private struct ChromeRow<Content: View>: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    let spacing: CGFloat
    let selection: AppTab?
    @ViewBuilder let content: () -> Content

    var body: some View {
        if typeSize.isAccessibilitySize {
            ScrollViewReader { proxy in
                ScrollView(.horizontal) {
                    HStack(spacing: spacing, content: content)
                        .onChange(of: selection, initial: true) { _, tab in
                            if let tab { proxy.scrollTo(tab, anchor: .center) }
                        }
                }
                .fixedSize(horizontal: false, vertical: true)
            }
        } else {
            HStack(spacing: spacing, content: content)
        }
    }
}

public struct AbastevoTopChromeBar: View {
    let locationLabel: String
    @ObservedObject var anp: AnpSurveyModel
    let isOffline: Bool
    let signedInAlias: String?
    let onLocationTap: UnitAction
    let onWeekTap: UnitAction
    let onNotificationsTap: UnitAction
    let onProfileTap: UnitAction

    public typealias UnitAction = () -> Void

    public var body: some View {
        VStack(spacing: 8) {
            HStack(spacing: 10) {
                ViewThatFits(in: .horizontal) {
                    HStack(spacing: 6) {
                        AbastevoMark(size: 34)
                        Text(String(localized: "brand.name"))
                            .font(.system(.headline, design: .rounded, weight: .bold))
                            .foregroundStyle(.white)
                    }
                    AbastevoMark(size: 34)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(String(localized: "brand.name"))
                Spacer(minLength: 0)
                Button(action: onNotificationsTap) {
                    Image(systemName: "bell.fill")
                        .foregroundStyle(.white)
                        .frame(minWidth: 34, minHeight: 34)
                        .background(AbastevoTheme.chromeControl, in: Circle())
                        .frame(minWidth: 48, minHeight: 48)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel(String(localized: "android.notifications_screen_title"))

                Button(action: onProfileTap) {
                    let icon = Image(systemName: signedInAlias == nil ? "person.crop.circle" : "person.crop.circle.fill")
                        .foregroundStyle(signedInAlias == nil ? .white : AbastevoTheme.accentDark)
                    ViewThatFits(in: .horizontal) {
                        if let alias = signedInAlias {
                            HStack(spacing: 5) {
                                icon
                                Text(alias).font(.caption2.bold()).foregroundStyle(.white)
                            }
                        }
                        icon
                    }
                    .padding(.horizontal, 8)
                    .frame(minHeight: 34)
                    .background(AbastevoTheme.chromeControl, in: Capsule())
                    .frame(minWidth: 48, minHeight: 48)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel(String(localized: "android.nav_profile"))
                .accessibilityValue(Text(signedInAlias ?? ""))
            }

            ChromeRow(spacing: 8, selection: nil) {
                Button(action: onLocationTap) {
                    HStack(spacing: 6) {
                        Image(systemName: "mappin.and.ellipse")
                            .foregroundStyle(AbastevoTheme.accentDark)
                        Text(locationLabel)
                            .font(.subheadline.weight(.semibold))
                            .foregroundStyle(.white)
                            .fixedSize(horizontal: false, vertical: true)
                        Spacer(minLength: 2)
                        Image(systemName: "chevron.down")
                            .font(.caption2)
                            .foregroundStyle(Color(white: 0.75))
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(AbastevoTheme.chromeControl)
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .frame(minWidth: 48, minHeight: 48)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel(Text(locationLabel))

                Button(action: onWeekTap) {
                    HStack(spacing: 4) {
                        Image(systemName: "calendar")
                            .font(.caption)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(anp.weekLabel)
                                .font(.caption.weight(.medium))
                                .fixedSize(horizontal: false, vertical: true)
                            if anp.isLatestAvailable {
                                Text(anp.latestIsStale ? String(localized: "android.survey_week_chip_stale_suffix")
                                     : String(localized: "android.survey_week_chip_latest_suffix"))
                                    .font(.caption2.weight(.semibold))
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                    }
                    .foregroundStyle(.white)
                    .padding(.horizontal, 10)
                    .padding(.vertical, 8)
                    .background(AbastevoTheme.chromeControl)
                    .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
                    .frame(minWidth: 48, minHeight: 48)
                    .contentShape(Rectangle())
                }
                .accessibilityLabel(anp.weekAccessibilityLabel)
            }

            if isOffline {
                HStack(spacing: 6) {
                    Image(systemName: "wifi.slash")
                        .font(.caption2)
                        .accessibilityHidden(true)
                    Text(String(localized: "network.offline_work"))
                        .font(.caption2)
                }
                .foregroundStyle(AbastevoTheme.warningDark)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .padding(.horizontal, 16)
        .padding(.top, 8)
        .padding(.bottom, 12)
        .background(AbastevoTheme.ink)
    }
}

public enum AppTab: String, CaseIterable, Identifiable {
    case explore
    case community
    case map
    case profile

    public var id: String { rawValue }

    public var systemImage: String {
        switch self {
        case .explore: return "safari"
        case .community: return "person.3"
        case .map: return "map"
        case .profile: return "person.crop.circle"
        }
    }

    public var selectedSystemImage: String {
        switch self {
        case .explore: return "safari.fill"
        case .community: return "person.3.fill"
        case .map: return "map.fill"
        case .profile: return "person.crop.circle.fill"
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

public struct AbastevoBottomTabBar: View {
    let selectedTab: AppTab
    let onSelectTab: (AppTab) -> Void

    public var body: some View {
        ChromeRow(spacing: 0, selection: selectedTab) {
            ForEach(AppTab.allCases) { tab in
                let isSelected = tab == selectedTab
                Button {
                    IosHaptics.lightTap()
                    onSelectTab(tab)
                } label: {
                    VStack(spacing: 4) {
                        Image(systemName: isSelected ? tab.selectedSystemImage : tab.systemImage)
                            .font(.headline.weight(isSelected ? .bold : .regular))
                            .foregroundStyle(isSelected ? AbastevoTheme.ink : Color(white: 0.75))
                            .frame(minWidth: 64, minHeight: 32)
                            .background(isSelected ? AbastevoTheme.mist : Color.clear, in: Capsule())
                        Text(tab.title)
                            .font(.caption2.weight(isSelected ? .bold : .medium))
                            .multilineTextAlignment(.center)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    .foregroundStyle(isSelected ? Color.white : Color(white: 0.75))
                    .padding(.horizontal, 4)
                    .frame(minWidth: 48, maxWidth: .infinity, minHeight: 48)
                    .padding(.vertical, 8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(tab.title))
                .accessibilityAddTraits(isSelected ? [.isSelected] : [])
                .id(tab)
            }
        }
        .background(AbastevoTheme.ink)
    }
}

public struct FuelProductChipsBar: View {
    @Environment(\.colorScheme) private var colorScheme
    let selectedFuel: FuelProduct
    let onSelect: (FuelProduct) -> Void

    public var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(FuelProduct.allCases) { product in
                    let isSelected = product == selectedFuel
                    let tint = AbastevoTheme.fuelColor(product, colorScheme: colorScheme)
                    Button {
                        IosHaptics.lightTap()
                        onSelect(product)
                    } label: {
                        HStack(spacing: 6) {
                            Circle()
                                .fill(tint)
                                .frame(width: 8, height: 8)
                            Text(product.localizedName)
                                .font(.subheadline.weight(isSelected ? .bold : .medium))
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .foregroundStyle(isSelected ? (colorScheme == .dark ? AbastevoTheme.ink : .white) : .primary)
                        .background(isSelected ? (colorScheme == .dark ? AbastevoTheme.mist : AbastevoTheme.ink) : AbastevoTheme.cardBackground(colorScheme))
                        .clipShape(Capsule())
                        .overlay(
                            Capsule().strokeBorder(Color(white: 0.54), lineWidth: isSelected ? 0 : 1)
                                .allowsHitTesting(false)
                        )
                        .frame(minWidth: 48, minHeight: 48)
                        .contentShape(Rectangle())
                    }
                    .accessibilityLabel(Text(product.localizedName))
                    .accessibilityAddTraits(isSelected ? [.isSelected] : [])
                }
            }
            .padding(.horizontal, 16)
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
                .font(.caption2)
            Text(label)
                .font(.caption2.bold())
        }
        .padding(.horizontal, 8)
        .padding(.vertical, 4)
        .foregroundStyle(tint)
        .background(tint.opacity(0.12), in: Capsule())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(label))
    }
}
