import SwiftUI
import AnpFuelCore

/// The rewarded ad of the Premium page. It says what one ad earns before any ad starts.
struct RewardOfferCard: View {
    @ObservedObject var model: PremiumStoreModel

    private var offer: AdRewardOffer? {
        guard model.status?.allowsAdOffer == true, model.approval == nil, !model.needsVerification else { return nil }
        return model.adOffer
    }

    @ViewBuilder var body: some View {
        if let offer {
            GroupTitle(text: String(localized: "android.premium_ads_section_title"))
            FormCard { details(offer) }
        } else {
            // The offer can end while the server still confirms the last ad.
            if let message = model.adMessage {
                FormCard { Text(message).font(.bodyMedium).accessibilityAddTraits(.updatesFrequently) }
            }
            if model.needsAdPrivacy { privacyOptions }
        }
    }

    @ViewBuilder
    private func details(_ offer: AdRewardOffer) -> some View {
        Text(Self.duration(offer.minutes)).font(.titleMedium)
        PremiumVehicleBenefit()
        RowDivider()
        Text(String(format: String(localized: "android.premium_ads_left_today"), offer.remaining, offer.dailyLimit))
            .font(.bodyMedium)
        if let until = offer.earnedUntil, let label = PremiumLabels.moment(until) {
            Text(String(format: String(localized: "android.premium_ads_earned_until"), label)).font(.bodyMedium)
        }
        progress(offer)
        Button(String(localized: "android.premium_ads_watch")) { Task { await model.watchAd() } }
            .buttonStyle(.abastevoWideFilled)
            .disabled(model.isWorking || model.watching || !offer.mayRequest)
        if model.needsAdPrivacy { privacyOptions }
        Text(String(localized: "android.premium_ads_privacy_note")).font(.bodySmall).foregroundStyle(.secondary)
    }

    @ViewBuilder
    private func progress(_ offer: AdRewardOffer) -> some View {
        if model.watching { DownloadBar(fraction: nil) }
        if let message = model.adMessage {
            Text(message).font(.bodyMedium).accessibilityAddTraits(.updatesFrequently)
        }
        if !model.watching, !offer.mayRequest {
            Text(Self.limit(offer)).font(.bodyMedium).foregroundStyle(.secondary)
        }
    }

    private var privacyOptions: some View {
        Button(String(localized: "android.premium_ads_privacy_options")) { Task { await model.openAdPrivacy() } }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(model.isWorking || model.watching)
    }

    /// Whole hours when the time is a whole number of hours.
    private static func duration(_ minutes: Int) -> String {
        if minutes >= 60, minutes.isMultiple(of: 60) {
            let count = minutes / 60
            return String(localized: "android.premium_ads_offer_hours", defaultValue: "\(count) hours")
        }
        return String(localized: "android.premium_ads_offer_minutes", defaultValue: "\(minutes) minutes")
    }

    private static func limit(_ offer: AdRewardOffer) -> String {
        switch offer.reason {
        case "daily-limit":
            if let reset = offer.resetsAt, let date = PremiumLabels.moment(reset) {
                return String(format: String(localized: "android.premium_ads_daily_limit"), date)
            }
            return String(localized: "android.premium_ads_daily_limit_tomorrow")
        case "bank-full": return String(localized: "android.premium_ads_bank_full")
        case "busy": return String(localized: "android.premium_ads_busy")
        default: return String(localized: "android.premium_ads_off")
        }
    }

    static func message(_ result: AdRewardFlow.Result) -> String? {
        switch result {
        case .discard, .limit: return nil
        case .closed: return String(localized: "android.premium_ads_closed_early")
        case .noAd: return String(localized: "android.premium_ads_no_ad")
        case .refused: return String(localized: "android.premium_ads_not_credited")
        case .confirming: return String(localized: "android.premium_ads_confirming_later")
        case .signIn: return String(localized: "android.premium_ads_sign_in")
        case .unavailable: return String(localized: "android.premium_ads_error")
        case .credited(let end):
            if let end, let label = PremiumLabels.moment(end) {
                return String(format: String(localized: "android.premium_ads_credited"), label)
            }
            return String(localized: "android.premium_ads_credited_no_date")
        }
    }
}
