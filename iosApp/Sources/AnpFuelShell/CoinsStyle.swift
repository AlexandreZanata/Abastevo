import AnpFuelCore
import SwiftUI

// The pieces that the screens of Abastevo Coins share (Android `CoinsUi.kt`).

extension Font {
    static let coinsRowTitle = Font.display(15, .semiBold)
    static let coinsSupport = Font.text(14)
    static let coinsAmount = Font.titleMediumBold
    static let coinsNumber = Font.display(20)
}

extension AbastevoTheme {
    /// Progress to the next exchange.
    static let coinsProgress = Color(hex: 0xE8A622)
    static func coinsPending(_ scheme: ColorScheme) -> Color { scheme == .dark ? warningDark : Color(hex: 0x8A5A00) }
    /// The clock on the black card.
    static let coinsPendingOnBlack = Color(hex: 0xF7C545)
}

extension DynamicTypeSize {
    /// Text this large leaves no room for two things side by side.
    var stacksCoins: Bool { self >= .xxxLarge }
}

/// The coin of the program. Always decorative: the text beside it says the coins.
struct CoinImage: View {
    /// The drawing with fine relief needs room; below this size the simpler one stays sharp.
    private static let detailedFrom: CGFloat = 40
    let size: CGFloat

    var body: some View {
        Image(decorative: size >= Self.detailedFrom ? "ic_abastevo_coin" : "ic_abastevo_coin_small")
            .resizable()
            .scaledToFit()
            .frame(width: size, height: size)
    }
}

/// An amount with its coin or its clock, read as `description` instead of a sign and a number.
struct CoinAmount<Mark: View>: View {
    let text: String
    let description: String
    @ViewBuilder let mark: () -> Mark

    var body: some View {
        HStack(spacing: 6) {
            mark()
            Text(text).font(.coinsAmount).lineLimit(1).fixedSize()
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(description)
    }
}

extension CoinAmount where Mark == CoinImage {
    /// What a visit is worth.
    init(worth coins: Int) {
        self.init(text: "+" + coins.formatted(), description: CoinsText.worth(coins)) { CoinImage(size: 22) }
    }
}

/// White outlined card. `ownRow` is the thick black outline around what belongs to the person or comes next.
struct CoinsCard<Content: View>: View {
    @Environment(\.colorScheme) private var scheme
    var ownRow = false
    @ViewBuilder let content: () -> Content

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 16, style: .continuous)
        VStack(alignment: .leading, spacing: 0, content: content)
            .frame(maxWidth: .infinity, alignment: .leading)
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .background(AbastevoTheme.cardBackground(scheme))
            .clipShape(shape)
            .overlay {
                shape.strokeBorder(ownRow ? AbastevoTheme.primary(scheme) : AbastevoTheme.cardBorder(scheme), lineWidth: ownRow ? 2 : 1)
                    .allowsHitTesting(false)
            }
    }
}

/// Title over one line of explanation.
struct CoinsRowTexts: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    var detail: String?
    var font = Font.coinsRowTitle

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(font)
            if let detail { Text(detail).font(.coinsSupport).foregroundStyle(AbastevoTheme.muted(scheme)) }
        }
        .multilineTextAlignment(.leading)
        .fixedSize(horizontal: false, vertical: true)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// Round badge with an icon; black unless the meaning has its own color.
struct CoinsBadge: View {
    @Environment(\.colorScheme) private var scheme
    let icon: String
    var size: CGFloat = 40
    /// The soft green of the guardian.
    var isTonal = false

    var body: some View {
        AbIcon(icon, size: size * 0.5)
            .foregroundStyle(isTonal ? AbastevoTheme.accent(scheme) : AbastevoTheme.onPrimary(scheme))
            .frame(minWidth: size, minHeight: size)
            .background(isTonal ? AbastevoTheme.accentContainer(scheme) : AbastevoTheme.primary(scheme), in: Circle())
            .accessibilityHidden(true)
    }
}

/// The arrow of a row that opens something.
struct CoinsChevron: View {
    @Environment(\.colorScheme) private var scheme
    var isMuted = false

    var body: some View {
        AbIcon("chevron_right", size: isMuted ? 18 : 22)
            .foregroundStyle(isMuted ? AbastevoTheme.muted(scheme) : AbastevoTheme.primary(scheme))
            .accessibilityHidden(true)
    }
}

/// One white row card that opens something: badge, title, one line and an arrow.
struct CoinsEntryRow: View {
    let icon: String
    let title: String
    let detail: String
    var isTonal = false
    var hint: String?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            CoinsCard {
                HStack(spacing: 12) {
                    CoinsBadge(icon: icon, isTonal: isTonal)
                    CoinsRowTexts(title: title, detail: detail)
                    CoinsChevron()
                }
                .padding(14)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(hint ?? "")
    }
}

/// Badge, title and explanation for lists that only inform.
struct CoinsInfoRow: View {
    let icon: String
    let title: String
    let detail: String

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            CoinsBadge(icon: icon, size: 36)
            CoinsRowTexts(title: title, detail: detail)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .accessibilityElement(children: .combine)
    }
}

/// Progress to the next exchange. The text beside it carries the meaning.
struct CoinsProgressBar: View {
    @Environment(\.colorScheme) private var scheme
    let fraction: Double

    var body: some View {
        GeometryReader { proxy in
            Capsule().fill(AbastevoTheme.divider(scheme))
                .overlay(alignment: .leading) {
                    Capsule().fill(AbastevoTheme.coinsProgress).frame(width: proxy.size.width * min(1, max(0, fraction)))
                }
        }
        .frame(height: 8)
        .accessibilityHidden(true)
    }
}

/// The black card of the program: text on the left, the big coin on the right.
struct BlackCoinCard<Texts: View, Below: View>: View {
    @Environment(\.dynamicTypeSize) private var typeSize
    @ViewBuilder let texts: () -> Texts
    @ViewBuilder let below: () -> Below

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 14) {
                VStack(alignment: .leading, spacing: 4, content: texts).frame(maxWidth: .infinity, alignment: .leading)
                CoinImage(size: typeSize.stacksCoins ? 64 : 92)
            }
            below()
        }
        .foregroundStyle(.white)
        .padding(.horizontal, 16)
        .padding(.vertical, 18)
        .background(AbastevoTheme.ink, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
    }
}

/// Something the person must know now, in words, with an icon and sometimes the way out.
struct CoinsNotice<Action: View>: View {
    @Environment(\.colorScheme) private var scheme
    let text: String
    @ViewBuilder let action: () -> Action

    var body: some View {
        CoinsCard {
            VStack(alignment: .leading, spacing: 12) {
                HStack(spacing: 12) {
                    AbIcon("error_outline").foregroundStyle(scheme == .dark ? AbastevoTheme.warningDark : AbastevoTheme.warningLight)
                    Text(text).font(.coinsSupport).frame(maxWidth: .infinity, alignment: .leading)
                }
                action()
            }
            .padding(14)
        }
        .accessibilityElement(children: .contain)
    }
}

extension CoinsNotice where Action == EmptyView {
    init(text: String) { self.init(text: text) { EmptyView() } }
}

/// A heading between two cards of a page.
struct CoinsSectionTitle: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.titleMediumBold)
            .frame(maxWidth: .infinity, alignment: .leading)
            .accessibilityAddTraits(.isHeader)
    }
}

/// What the header of the tabs says about the coins.
struct HeaderCoins {
    /// Nil invites to join.
    let balance: Int?
    let open: () -> Void
}

/// Balance or invitation in the black header of a page or of the tabs.
struct CoinsPill: View {
    /// Nil invites to join.
    let balance: Int?
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 6) {
                CoinImage(size: 24)
                Text(balance.map { $0.formatted() } ?? String(localized: "android.coins_pill_join"))
                    .font(.labelLarge)
                    .lineLimit(1)
                    .fixedSize()
            }
            .foregroundStyle(.white)
            .padding(.leading, 8)
            .padding(.trailing, 14)
            .frame(minHeight: 40)
            .background(AbastevoTheme.chromeControl, in: Capsule())
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        // The app name shares this line; with very large text the pill stops growing, as the bottom bar does.
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
        .accessibilityLabel(
            balance.map { String(format: String(localized: "android.coins_pill_open"), CoinsText.balance($0)) }
                ?? String(localized: "android.coins_pill_join_description")
        )
        .accessibilityIdentifier("coins.pill")
    }
}

/// A black action that waits for an answer keeps its place and shows that it works.
struct CoinsBusyLabel: View {
    @Environment(\.colorScheme) private var scheme
    let title: String
    let isBusy: Bool

    var body: some View {
        if isBusy {
            ProgressView().tint(AbastevoTheme.primary(scheme)).accessibilityLabel(title)
        } else {
            Text(title).multilineTextAlignment(.center)
        }
    }
}
