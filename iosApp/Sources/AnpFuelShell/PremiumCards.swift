import StoreKit
import SwiftUI
import AnpFuelCore

/// What a plan card shows: the store's own price and billing period, never a plan identifier.
struct PremiumOffer: Identifiable, Equatable {
    let id: String
    let price: String
    let period: PremiumPlanPeriod
    let trial: Bool

    var name: String {
        switch period {
        case .week: return String(localized: "android.premium_plan_title_week")
        case .month: return String(localized: "android.premium_plan_title_month")
        case .year: return String(localized: "android.premium_plan_title_year")
        case .months(let count): return String(format: String(localized: "android.premium_plan_title_months"), count)
        case .other: return String(localized: "android.premium_plan_title_other")
        }
    }

    /// The whole price in words, also read by VoiceOver.
    var fullPrice: String {
        switch period {
        case .week: return String(format: String(localized: "android.premium_plan_price_week"), price)
        case .month: return String(format: String(localized: "android.premium_plan_price_month"), price)
        case .year: return String(format: String(localized: "android.premium_plan_price_year"), price)
        case .months(let count):
            return String(format: String(localized: "android.premium_plan_price_every_months"), price, count)
        case .other: return String(format: String(localized: "android.premium_plan_price_other"), price)
        }
    }

    var suffix: String {
        switch period {
        case .week: return String(localized: "android.premium_plan_price_suffix_week")
        case .month: return String(localized: "android.premium_plan_price_suffix_month")
        case .year: return String(localized: "android.premium_plan_price_suffix_year")
        case .months(let count): return String(format: String(localized: "android.premium_plan_price_suffix_months"), count)
        case .other: return String(localized: "android.premium_plan_price_suffix_other")
        }
    }

    /// One line for the short offers outside the Premium page.
    var terms: String {
        trial ? String(format: String(localized: "android.premium_store_trial_then"), fullPrice) : fullPrice
    }
}

extension PremiumPlan {
    var offer: PremiumOffer {
        PremiumOffer(id: id, price: product.displayPrice, period: period, trial: trial)
    }

    private var period: PremiumPlanPeriod {
        guard let billing = product.subscription?.subscriptionPeriod else { return .other }
        switch billing.unit {
        case .day: return PremiumPlanPeriod(.day, billing.value)
        case .week: return PremiumPlanPeriod(.week, billing.value)
        case .month: return PremiumPlanPeriod(.month, billing.value)
        case .year: return PremiumPlanPeriod(.year, billing.value)
        @unknown default: return .other
        }
    }
}

/// The plan cards in the order of the catalog. For a guest every action only leads to sign-in.
struct PremiumOfferCards: View {
    let offers: [PremiumOffer]
    var guest = false
    let select: (PremiumOffer) -> Void

    var body: some View {
        let groups = PremiumPlanPeriod.offerGroups(offers, isTrial: \.trial)
        ForEach(Array(groups.enumerated()), id: \.offset) { _, group in
            if group.first?.trial == true {
                PremiumTrialCard(offers: group, guest: guest, select: select)
            } else {
                PremiumPlanCard(offers: group, showsHeader: groups.count == 1, guest: guest, select: select)
            }
        }
    }
}

// MARK: - Plans

private enum PremiumTint {
    static let accent = Color(hex: 0x4EF79C)
    static let tile = Color(hex: 0x07321E)
    static let subtitle = Color(hex: 0xC2CDC7)
    static let suffix = Color(hex: 0xD6E0DA)
    static let note = Color(hex: 0xC0CCC6)
}

/// The emerald card: brand and crown, what Premium brings, and each price with its button.
private struct PremiumPlanCard: View {
    let offers: [PremiumOffer]
    let showsHeader: Bool
    let guest: Bool
    let select: (PremiumOffer) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if showsHeader {
                header
                PremiumBenefitRows()
                line
            }
            ForEach(offers) { offer in
                if offer != offers.first { line }
                PremiumPlanOption(offer: offer, showsName: offers.count > 1, guest: guest) { select(offer) }
            }
            Text(String(localized: "premium.billing_note"))
                .font(.bodySmall)
                .foregroundStyle(PremiumTint.note)
                .multilineTextAlignment(.center)
                .frame(maxWidth: .infinity)
                .padding(.horizontal, 16)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 14)
        .heroSurface(.premiumPage)
    }

    private var header: some View {
        HStack(spacing: 8) {
            PremiumBrandTitle(size: 24)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
            Image(decorative: "ic_premium_crown_3d").resizable().scaledToFit().frame(width: 58, height: 58)
        }
    }

    private var line: some View {
        Rectangle().fill(Color.white.opacity(0.22)).frame(height: 1)
    }
}

private struct PremiumBenefitRows: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            row("directions_car_outlined", String(localized: "android.premium_vehicle_benefit"),
                String(localized: "android.premium_vehicle_benefit_short"))
            row("trending_down", String(localized: "android.premium_benefit_radar_title"),
                String(localized: "android.premium_benefit_radar_detail"))
            row("notifications_outlined", String(localized: "android.premium_benefit_alerts_title"),
                String(localized: "android.premium_benefit_alerts_detail"))
            row("assessment_outlined", String(localized: "android.premium_benefit_report_title"),
                String(localized: "android.premium_benefit_report_detail"))
            row("calculate_outlined", String(localized: "android.road_open_calculator"),
                String(localized: "android.road_calculator_summary"))
        }
    }

    private func row(_ icon: String, _ title: String, _ subtitle: String) -> some View {
        HStack(spacing: 12) {
            AbIcon(icon, size: 22)
                .foregroundStyle(PremiumTint.accent)
                .frame(width: 40, height: 40)
                .background(PremiumTint.tile, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
            VStack(alignment: .leading, spacing: 1) {
                Text(title).font(.titleMediumBold).foregroundStyle(HeroText.main)
                Text(subtitle).font(.text(12.5)).foregroundStyle(PremiumTint.subtitle)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .combine)
    }
}

private struct PremiumPlanOption: View {
    let offer: PremiumOffer
    let showsName: Bool
    let guest: Bool
    let action: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            VStack(alignment: .leading, spacing: 2) {
                if showsName {
                    Text(offer.name)
                        .font(.titleSmall)
                        .foregroundStyle(PremiumTint.accent)
                        .accessibilityAddTraits(.isHeader)
                }
                price.accessibilityLabel(offer.fullPrice)
            }
            Button(action: action) {
                Text(guest ? String(localized: "android.premium_guest_subscribe") : String(localized: "android.premium_store_subscribe"))
            }
            .buttonStyle(HeroActionStyle(accent: PremiumTint.accent, minHeight: 52))
            .accessibilityHint(offer.fullPrice)
        }
    }

    private var price: Text {
        Text(verbatim: offer.price).font(.display(32)).foregroundStyle(HeroText.main)
            + Text(verbatim: " " + offer.suffix).font(.text(16)).foregroundStyle(PremiumTint.suffix)
    }
}

/// The free first month, its renewal price and how to avoid the charge.
private struct PremiumTrialCard: View {
    @Environment(\.colorScheme) private var scheme
    let offers: [PremiumOffer]
    let guest: Bool
    let select: (PremiumOffer) -> Void

    private var single: PremiumOffer? { offers.count == 1 ? offers.first : nil }

    var body: some View {
        let gold = AbastevoTheme.goldAccent(.dark)
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 8) {
                AbIcon("premium_crown", size: 24)
                Text(single?.name ?? String(localized: "android.premium_section_title")).font(.titleMedium)
            }
            .foregroundStyle(gold)
            Text(String(localized: "android.premium_trial_title"))
                .font(.displaySmall)
                .foregroundStyle(AbastevoTheme.accentDark)
                .accessibilityAddTraits(.isHeader)
            HStack(spacing: 8) {
                AbIcon("directions_car_outlined", size: 20)
                Text(String(localized: "android.premium_vehicle_benefit"))
            }
            PremiumBenefitNames()
            ForEach(offers) { offer in
                Rectangle().fill(Color.white.opacity(0.24)).frame(height: 1)
                PremiumTrialOption(offer: offer, showsName: single == nil, guest: guest) { select(offer) }
            }
        }
        .font(.bodyLarge)
        .foregroundStyle(HeroText.main)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(16)
        .background {
            LinearGradient(
                colors: [AbastevoTheme.accentDark.opacity(0.12), Color.clear], startPoint: .topLeading, endPoint: .bottomTrailing
            )
        }
        .background(AbastevoTheme.hero(scheme))
        .abastevoCardOutline(AbastevoTheme.cardBorder(.dark))
    }
}

private struct PremiumTrialOption: View {
    let offer: PremiumOffer
    let showsName: Bool
    let guest: Bool
    let action: () -> Void

    var body: some View {
        let renewal = String(format: String(localized: "android.premium_trial_renewal"), offer.fullPrice)
        VStack(alignment: .leading, spacing: 4) {
            if showsName {
                Text(offer.name)
                    .font(.titleMedium)
                    .foregroundStyle(AbastevoTheme.goldAccent(.dark))
                    .accessibilityAddTraits(.isHeader)
            }
            Text(renewal).font(.titleLarge)
            Text(String(localized: "premium.trial_terms")).font(.bodyMedium).foregroundStyle(AbastevoTheme.chromeMuted)
        }
        Button(action: action) {
            HStack(spacing: 8) {
                Text(guest ? String(localized: "android.premium_guest_trial_start") : String(localized: "android.premium_trial_start"))
                AbIcon("arrow_forward", size: 20)
            }
        }
        .buttonStyle(HeroActionStyle(accent: AbastevoTheme.accentDark))
        .accessibilityHint(renewal)
    }
}

// MARK: - Status and account

/// State of the plan, with the dates that still give access.
struct PremiumStatusCard: View {
    @Environment(\.colorScheme) private var scheme
    let status: PremiumStatusWire?

    private var inactive: Bool { status == nil || status?.state == "NONE" }

    var body: some View {
        RowsCard {
            HStack(spacing: 12) {
                mark
                    .frame(width: 40, height: 40)
                    .background(scheme == .dark ? Color(hex: 0x2B2E30) : Color(hex: 0xE7E5E6), in: Circle())
                VStack(alignment: .leading, spacing: 2) { lines }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
            .accessibilityElement(children: .combine)
        }
    }

    @ViewBuilder
    private var mark: some View {
        if inactive {
            AbIcon("person_outlined", size: 22)
                .foregroundStyle(scheme == .dark ? Color(hex: 0xD4D7D5) : Color(hex: 0x434544))
        } else {
            Image(decorative: "ic_premium_crown_3d").resizable().scaledToFit().frame(width: 26, height: 26)
        }
    }

    @ViewBuilder
    private var lines: some View {
        Text(PremiumLabels.state(status)).font(.titleMedium).foregroundStyle(AbastevoTheme.primary(scheme))
        Group {
            if let end = status?.shownAccessEnd, let date = PremiumLabels.day(end) {
                Text(String(format: String(localized: "android.premium_valid_until"), date))
            }
            if let end = status?.adEarnedUntil, let date = PremiumLabels.moment(end) {
                Text(String(format: String(localized: "android.premium_ads_earned_until"), date))
            }
            // The same account may hold a plan bought elsewhere, and only that store can cancel it.
            ForEach(PremiumLabels.sources(status), id: \.self) { source in
                Text(String(localized: "premium.source") + ": " + source)
            }
        }
        .font(.bodyMedium)
        .foregroundStyle(AbastevoTheme.muted(scheme))
        if status?.explainsKeptRecords == true {
            Text(String(localized: "android.premium_retained")).font(.bodySmall).foregroundStyle(AbastevoTheme.muted(scheme))
        }
    }
}

/// Premium for someone without an account, when the store lists no plan.
struct PremiumSignedOutCard: View {
    @Environment(\.colorScheme) private var scheme
    let signIn: () -> Void

    var body: some View {
        RowsCard {
            VStack(alignment: .leading, spacing: 12) {
                AbIcon("premium_crown", size: 32).foregroundStyle(AbastevoTheme.goldAccent(scheme))
                Text(String(localized: "android.premium_signed_out_title"))
                    .font(.titleLarge)
                    .accessibilityAddTraits(.isHeader)
                PremiumVehicleBenefit()
                Text(String(localized: "android.premium_signed_out_message"))
                    .font(.bodyMedium)
                    .foregroundStyle(AbastevoTheme.muted(scheme))
                Button(String(localized: "android.profile_action_sign_in"), action: signIn)
                    .buttonStyle(.abastevoWideFilled)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(24)
        }
    }
}

/// What Premium adds, in words.
struct PremiumVehicleBenefit: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(String(localized: "android.premium_vehicle_benefit"))
                .font(.titleMedium)
                .accessibilityAddTraits(.isHeader)
            Text(String(localized: "android.premium_vehicle_benefit_detail"))
                .font(.bodyMedium)
                .foregroundStyle(AbastevoTheme.muted(scheme))
            PremiumBenefitNames().font(.titleSmall)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
    }
}

/// What comes after the vehicles, in the order of `PremiumBenefit`.
private struct PremiumBenefitNames: View {
    var body: some View {
        Text(String(localized: "android.premium_benefit_radar_title"))
        Text(String(localized: "android.watch_title"))
        Text(String(localized: "android.garage_name"))
        Text(String(localized: "android.road_open_calculator"))
    }
}

/// Benefits the active plan includes, only the ones this app delivers.
struct PremiumBenefitsCard: View {
    @Environment(\.colorScheme) private var scheme
    let benefits: [PremiumBenefit]

    var body: some View {
        FormCard(spacing: 8) {
            ForEach(benefits, id: \.self) { benefit in
                HStack(alignment: .top, spacing: 10) {
                    AbIcon("check").foregroundStyle(AbastevoTheme.goldAccent(scheme))
                    Text(label(benefit)).font(.bodyMedium).padding(.top, 2)
                }
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func label(_ benefit: PremiumBenefit) -> String {
        switch benefit {
        case .vehicles: return String(localized: "android.premium_vehicle_benefit")
        case .radar: return String(localized: "android.premium_benefit_radar_title")
        case .targets: return String(localized: "android.watch_title")
        case .reports: return String(localized: "android.garage_name")
        case .calculator: return String(localized: "android.road_open_calculator")
        }
    }
}

struct PremiumStatusSkeleton: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        FormCard {
            HStack(alignment: .top, spacing: 12) {
                AbIcon("premium_crown", size: 24).foregroundStyle(AbastevoTheme.goldAccent(scheme))
                VStack(alignment: .leading, spacing: 8) {
                    SkeletonBlock(width: 150, height: 20)
                    Text(String(format: String(localized: "android.premium_valid_until"), "—")).font(.bodyMedium)
                    Text(String(localized: "android.premium_retained")).font(.bodySmall)
                }
                .foregroundStyle(AbastevoTheme.muted(scheme))
            }
        }
        .accessibilityHidden(true)
    }
}

struct PremiumBenefitsSkeleton: View {
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        FormCard(spacing: 10) {
            ForEach(PremiumBenefit.allCases.indices, id: \.self) { index in
                HStack(spacing: 10) {
                    AbIcon("check").foregroundStyle(AbastevoTheme.outline(scheme))
                    SkeletonBlock(width: index.isMultiple(of: 2) ? 190 : 150, height: 16)
                }
            }
        }
        .accessibilityHidden(true)
    }
}

// MARK: - Labels

enum PremiumLabels {
    static func state(_ status: PremiumStatusWire?) -> String {
        guard let status else { return String(localized: "android.premium_status_unknown") }
        if ["ACTIVE", "CANCELED", "GRACE"].contains(status.state) && !status.isPremiumActive {
            return String(localized: "android.premium_status_unknown")
        }
        switch status.state {
        case "ACTIVE": return String(localized: "android.premium_status_active")
        case "CANCELED": return String(localized: "android.premium_status_canceled")
        case "GRACE": return String(localized: "android.premium_status_grace")
        case "HOLD": return String(localized: "android.premium_status_hold")
        case "PAUSED": return String(localized: "android.premium_status_paused")
        case "PENDING": return String(localized: "android.premium_status_pending")
        case "EXPIRED": return String(localized: "android.premium_status_expired")
        case "REVOKED": return String(localized: "android.premium_status_revoked")
        case "NONE": return String(localized: "android.premium_status_none")
        default: return String(localized: "android.premium_status_unknown")
        }
    }

    /// Where the access came from. The ad reward has its own line with the time.
    static func sources(_ status: PremiumStatusWire?) -> [String] {
        guard let status, status.isPremiumActive else { return [] }
        var seen: [String] = []
        for tier in status.tiers where tier.source != "ads" {
            let label = source(tier.source)
            if !seen.contains(label) { seen.append(label) }
        }
        return seen
    }

    private static func source(_ source: String) -> String {
        switch source {
        case "app_store": return String(localized: "premium.source_app_store")
        case "play": return String(localized: "premium.source_play")
        case "web": return String(localized: "premium.source_web")
        case "admin": return String(localized: "premium.source_admin")
        case "coins": return String(localized: "premium.source_coins")
        default: return String(localized: "premium.source_unknown")
        }
    }

    static func day(_ iso: String) -> String? { date(iso)?.formatted(date: .abbreviated, time: .omitted) }

    static func moment(_ iso: String) -> String? { date(iso)?.formatted(date: .abbreviated, time: .shortened) }

    private static func date(_ iso: String) -> Date? {
        let precise = ISO8601DateFormatter()
        precise.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        plain.formatOptions = [.withInternetDateTime]
        return precise.date(from: iso) ?? plain.date(from: iso)
    }
}
