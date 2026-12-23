import SwiftUI

// The dark emerald cards of Android: one deep gradient, thin drawn lines, and one bright green action.
// They look the same in the light and the dark theme.

extension Color {
    /// Opaque color from its 0xRRGGBB value, as the Android sources write it.
    init(hex: UInt32) {
        self.init(
            red: Double((hex >> 16) & 0xFF) / 255, green: Double((hex >> 8) & 0xFF) / 255, blue: Double(hex & 0xFF) / 255
        )
    }
}

/// Colors and drawing of one kind of hero card.
struct HeroLook {
    let start: Color
    let middle: Color
    let end: Color
    var border = Color(hex: 0x1A382A)
    var accent = Color(hex: 0x51F898)
    /// Where the middle color sits, from 0 to 1.
    var middleStop: CGFloat = 0.52
    /// The gradient goes up to the top right corner instead of down from the top left one.
    var rises = false
    let lines: [[CGFloat]]
    var lineOpacity: Double = 0.09
    var trail: [[CGFloat]] = []

    static let savings = HeroLook(
        start: Color(hex: 0x0A0D0C), middle: Color(hex: 0x071711), end: Color(hex: 0x022A19),
        middleStop: 0.48, lines: HeroLines.savings, lineOpacity: 0.08
    )
    static let premiumBanner = HeroLook(
        start: Color(hex: 0x06100D), middle: Color(hex: 0x071A13), end: Color(hex: 0x022A19),
        accent: Color(hex: 0x52F4A1), lines: HeroLines.premiumBanner, lineOpacity: 0.10
    )
    static let premiumPage = HeroLook(
        start: Color(hex: 0x050808), middle: Color(hex: 0x061510), end: Color(hex: 0x032A1B),
        accent: Color(hex: 0x52F4A1), rises: true, lines: HeroLines.premiumPage
    )
    static let contributors = HeroLook(
        start: Color(hex: 0x06100D), middle: Color(hex: 0x071A13), end: Color(hex: 0x022A19),
        rises: true, lines: HeroLines.contributors
    )
    static let contribute = HeroLook(
        start: Color(hex: 0x06100D), middle: Color(hex: 0x071A13), end: Color(hex: 0x022A19),
        middleStop: 0.48, rises: true, lines: HeroLines.contribute, trail: HeroLines.contributeTrail
    )

    /// Result cards of the detour simulator, whose color says whether the detour pays off.
    static func status(start: UInt32, middle: UInt32, end: UInt32, border: UInt32, accent: UInt32) -> HeroLook {
        HeroLook(
            start: Color(hex: start), middle: Color(hex: middle), end: Color(hex: end),
            border: Color(hex: border), accent: Color(hex: accent), middleStop: 0.5, lines: HeroLines.detour
        )
    }
}

/// Text colors on a hero card.
enum HeroText {
    static let main = Color.white
    static let subtitle = Color(hex: 0xC7D1CC)
    /// Quieter line of the savings card.
    static let muted = Color(hex: 0xB3C0BA)
    static let onAccent = Color(hex: 0x071A10)
}

private struct HeroCurves: Shape {
    let curves: [[CGFloat]]

    func path(in rect: CGRect) -> Path {
        var path = Path()
        for curve in curves where curve.count >= 8 {
            func point(_ index: Int) -> CGPoint {
                CGPoint(x: rect.minX + curve[index] * rect.width, y: rect.minY + curve[index + 1] * rect.height)
            }
            path.move(to: point(0))
            for step in stride(from: 2, through: curve.count - 6, by: 6) {
                path.addCurve(to: point(step + 4), control1: point(step), control2: point(step + 2))
            }
        }
        return path
    }
}

struct HeroBackground: View {
    let look: HeroLook

    var body: some View {
        ZStack {
            LinearGradient(
                stops: [
                    Gradient.Stop(color: look.start, location: 0),
                    Gradient.Stop(color: look.middle, location: look.middleStop),
                    Gradient.Stop(color: look.end, location: 1),
                ],
                startPoint: look.rises ? UnitPoint(x: 0, y: 0.85) : UnitPoint.topLeading,
                endPoint: look.rises ? UnitPoint.topTrailing : UnitPoint(x: 1, y: 0.65)
            )
            HeroCurves(curves: look.lines)
                .stroke(look.accent.opacity(look.lineOpacity), style: StrokeStyle(lineWidth: 1, lineCap: .round))
            HeroCurves(curves: look.trail)
                .stroke(look.accent.opacity(0.65), style: StrokeStyle(lineWidth: 1.75, lineCap: .round, dash: [5, 5]))
        }
        .accessibilityHidden(true)
    }
}

extension View {
    /// Puts the view on a hero card. The view brings its own padding.
    func heroSurface(_ look: HeroLook, radius: CGFloat = 20) -> some View {
        let shape = RoundedRectangle(cornerRadius: radius, style: .continuous)
        return frame(maxWidth: .infinity, alignment: .leading)
            .foregroundStyle(HeroText.main)
            .background { HeroBackground(look: look) }
            .clipShape(shape)
            .overlay { shape.strokeBorder(look.border, lineWidth: 1).allowsHitTesting(false) }
    }
}

/// The one bright green action of a hero card, or of the page that belongs to it.
struct HeroActionStyle: ButtonStyle {
    var accent = Color(hex: 0x51F898)
    var minHeight: CGFloat = 48

    func makeBody(configuration: Configuration) -> some View {
        Face(configuration: configuration, accent: accent, minHeight: minHeight)
    }

    private struct Face: View {
        @Environment(\.isEnabled) private var isEnabled
        let configuration: ButtonStyleConfiguration
        let accent: Color
        let minHeight: CGFloat

        var body: some View {
            let shape = RoundedRectangle(cornerRadius: 14, style: .continuous)
            configuration.label
                .font(.titleMediumBold)
                .multilineTextAlignment(.center)
                .foregroundStyle(isEnabled ? HeroText.onAccent : Color(hex: 0x8CA095))
                .padding(.horizontal, 24)
                .padding(.vertical, 8)
                .frame(maxWidth: .infinity, minHeight: minHeight)
                .background(isEnabled ? accent : Color(hex: 0x23382E), in: shape)
                .opacity(configuration.isPressed ? 0.8 : 1)
                .contentShape(shape)
        }
    }
}

extension ButtonStyle where Self == HeroActionStyle {
    static var heroAction: HeroActionStyle { HeroActionStyle() }
}

/// Icon and text side by side, for the label of a button.
struct IconLabel: View {
    let title: String
    let icon: String
    var size: CGFloat = 20
    var spacing: CGFloat = 8

    var body: some View {
        HStack(spacing: spacing) {
            AbIcon(icon, size: size)
            Text(title)
        }
    }
}

/// Round translucent button on a hero card, such as the one that shares the savings.
struct HeroIconButton: View {
    let icon: String
    let label: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            AbIcon(icon, size: 20)
                .foregroundStyle(.white)
                .frame(width: 48, height: 48)
                .background(Color.white.opacity(0.17), in: Circle())
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

// MARK: - Cards used by more than one page

/// Tappable emerald row: artwork, title, one line of help and a chevron.
struct HeroBanner<Artwork: View>: View {
    let look: HeroLook
    let title: Text
    let subtitle: String
    var chevron = Color.white
    var spacing: CGFloat = 14
    var inset: CGFloat = 16
    let action: () -> Void
    @ViewBuilder let artwork: () -> Artwork

    var body: some View {
        Button(action: action) {
            HStack(spacing: spacing) {
                artwork().accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    title
                    Text(subtitle).font(.bodySmall).foregroundStyle(HeroText.subtitle)
                }
                .multilineTextAlignment(.leading)
                .frame(maxWidth: .infinity, alignment: .leading)
                AbIcon("chevron_right", size: 22).foregroundStyle(chevron)
            }
            .padding(.horizontal, inset)
            .padding(.vertical, 14)
            .heroSurface(look, radius: 18)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
    }
}

/// "Abastevo Premium" with the second word in green, as every Premium title of Android.
struct PremiumBrandTitle: View {
    var size: CGFloat = 24
    var accent = Color(hex: 0x52F4A1)

    var body: some View { Self.text(accent: accent).font(.display(size)) }

    static func text(accent: Color) -> Text {
        Text(String(localized: "brand.name").capitalized) + Text(verbatim: " ")
            + Text(String(localized: "android.premium_section_title")).foregroundStyle(accent)
    }
}

/// Premium entry of the profile. It shows the 3D crown, or the verified mark once Premium is active.
struct PremiumBanner: View {
    let subtitle: String
    var isPremium = false
    let action: () -> Void

    var body: some View {
        HeroBanner(
            look: .premiumBanner,
            title: PremiumBrandTitle.text(accent: HeroLook.premiumBanner.accent).font(.display(19)),
            subtitle: subtitle, action: action
        ) {
            if isPremium {
                AbIcon("verified_outlined", size: 34).foregroundStyle(HeroLook.premiumBanner.accent)
            } else {
                Image(decorative: "ic_premium_crown_3d").resizable().scaledToFit().frame(width: 40, height: 40)
            }
        }
    }
}

/// Last entry of the profile: the people who build the project.
struct ContributorsBanner: View {
    let action: () -> Void

    var body: some View {
        HeroBanner(
            look: .contributors,
            title: Text(String(localized: "android.contributors_entry_title")).font(.display(15.5)),
            subtitle: String(localized: "android.contributors_entry_subtitle"),
            chevron: HeroLook.contributors.accent, spacing: 12, inset: 14, action: action
        ) {
            Image(decorative: "ic_contributors_group_3d").resizable().scaledToFit().frame(width: 46, height: 34)
        }
    }
}

/// Main action of Community: share a price.
struct ContributePriceCard: View {
    let contribute: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 10) {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(String(localized: "android.community_hero_title_line1"))
                        Text(String(localized: "android.community_hero_title_accent"))
                            .foregroundStyle(HeroLook.contribute.accent)
                    }
                    .font(.display(24))
                    .accessibilityElement(children: .combine)
                    .accessibilityAddTraits(.isHeader)
                    Text(String(localized: "android.community_hero_subtitle"))
                        .font(.text(13.5))
                        .foregroundStyle(HeroText.subtitle)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                Image(decorative: "ic_community_fuel_pump_3d")
                    .resizable()
                    .scaledToFit()
                    .frame(width: 110, height: 110)
            }
            Button(action: contribute) {
                IconLabel(title: String(localized: "android.community_hero_cta"), icon: "add")
            }
            .buttonStyle(.heroAction)
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
        .heroSurface(.contribute)
    }
}

/// Curves drawn behind the hero cards, in fractions of the card: a start point, then two control points and an end for each curve.
enum HeroLines {
    static let savings: [[CGFloat]] = [
        [0.67, -0.1, 0.59, 0.16, 0.77, 0.34, 0.71, 0.6, 0.65, 0.84, 0.75, 0.96, 0.77, 1.1],
        [0.75, -0.08, 0.68, 0.14, 0.84, 0.3, 0.79, 0.54, 0.74, 0.76, 0.86, 0.9, 0.95, 1.08],
        [0.83, -0.08, 0.76, 0.12, 0.9, 0.27, 0.87, 0.46, 0.84, 0.62, 0.96, 0.72, 1.06, 0.8],
        [0.91, -0.08, 0.85, 0.12, 0.95, 0.24, 1.06, 0.34],
        [0.81, 1.08, 0.79, 0.8, 0.9, 0.66, 1.06, 0.68],
        [0.87, 1.08, 0.86, 0.86, 0.94, 0.76, 1.06, 0.78],
    ]
    static let detour: [[CGFloat]] = [
        [0.67, -0.1, 0.59, 0.16, 0.77, 0.34, 0.71, 0.6, 0.65, 0.84, 0.75, 0.96, 0.77, 1.1],
        [0.76, -0.08, 0.69, 0.14, 0.85, 0.3, 0.8, 0.54, 0.75, 0.76, 0.86, 0.9, 0.95, 1.08],
        [0.85, -0.08, 0.78, 0.12, 0.92, 0.27, 0.89, 0.46, 0.86, 0.62, 0.96, 0.72, 1.06, 0.8],
        [0.81, 1.08, 0.79, 0.8, 0.9, 0.66, 1.06, 0.68],
    ]
    static let premiumBanner: [[CGFloat]] = [
        [0.68, -0.12, 0.62, 0.3, 0.78, 0.56, 0.74, 1.12],
        [0.78, -0.1, 0.73, 0.28, 0.89, 0.52, 0.87, 1.12],
        [0.88, -0.1, 0.83, 0.24, 0.96, 0.48, 1.06, 0.82],
    ]
    static let premiumPage: [[CGFloat]] = [
        [0.65, -0.04, 0.64, 0.11, 0.79, 0.18, 0.88, 0.25, 0.96, 0.31, 1.01, 0.32, 1.06, 0.3],
        [0.72, -0.04, 0.71, 0.09, 0.84, 0.15, 0.92, 0.22, 0.98, 0.26, 1.02, 0.27, 1.06, 0.25],
        [0.8, -0.04, 0.79, 0.07, 0.9, 0.13, 0.97, 0.18, 1.01, 0.21, 1.04, 0.22, 1.06, 0.2],
        [0.88, -0.04, 0.88, 0.05, 0.95, 0.09, 1.06, 0.14],
        [0.76, 0.04, 0.75, 0.14, 0.89, 0.2, 1.06, 0.19],
    ]
    static let contributors: [[CGFloat]] = [
        [0.64, -0.08, 0.6, 0.28, 0.78, 0.56, 0.74, 1.08],
        [0.76, -0.08, 0.72, 0.26, 0.89, 0.52, 0.87, 1.08],
        [0.88, -0.08, 0.84, 0.22, 0.96, 0.44, 1.06, 0.72],
    ]
    static let contribute: [[CGFloat]] = [
        [0.56, -0.04, 0.58, 0.24, 0.72, 0.36, 0.84, 0.44, 0.94, 0.51, 1, 0.53, 1.06, 0.5],
        [0.65, -0.04, 0.66, 0.19, 0.78, 0.29, 0.89, 0.36, 0.96, 0.41, 1.01, 0.43, 1.06, 0.41],
        [0.75, -0.04, 0.76, 0.14, 0.86, 0.23, 0.94, 0.29, 0.99, 0.32, 1.03, 0.33, 1.06, 0.32],
        [0.86, -0.04, 0.87, 0.09, 0.95, 0.16, 1.06, 0.21],
    ]
    /// Dashed way from the pump to its pin.
    static let contributeTrail: [[CGFloat]] = [
        [0.66, 0.62, 0.56, 0.63, 0.51, 0.56, 0.55, 0.49, 0.57, 0.45, 0.61, 0.44, 0.65, 0.44],
    ]
}
