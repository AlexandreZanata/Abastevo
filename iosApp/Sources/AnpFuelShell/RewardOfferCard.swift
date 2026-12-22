import SwiftUI
import AnpFuelCore

struct RewardOfferCard: View {
    @ObservedObject var model: PremiumStoreModel

    @ViewBuilder var body: some View {
        if let offer = model.adOffer, model.status?.allowsAdOffer == true, model.approval == nil, !model.needsVerification {
            PageSection(String(localized: "android.premium_ads_section_title")) {
                Text(Self.duration(offer.minutes)).font(.titleMedium)
                Text(String(localized: "android.premium_vehicle_benefit"))
                Text(String(format: String(localized: "android.premium_ads_left_today"), offer.remaining, offer.dailyLimit))
                if let until = offer.earnedUntil, let label = PremiumStoreSheetView.dateLabel(until) {
                    Text(String(format: String(localized: "android.premium_ads_earned_until"), label))
                }
                if !offer.mayRequest { Text(Self.limit(offer)).font(.bodyMedium) }
                Button(String(localized: "android.premium_ads_watch")) {
                    Task { await model.watchAd() }
                }
                .buttonStyle(.abastevoWideOutlined)
                .disabled(model.isWorking || model.watching || !offer.mayRequest)
                Text(String(localized: "android.premium_ads_privacy_note"))
                    .font(.bodySmall).foregroundStyle(.secondary)
            }
        }
        if let message = model.adMessage {
            Text(message).font(.bodyMedium).accessibilityAddTraits(.updatesFrequently)
        }
        if model.needsAdPrivacy {
            Button(String(localized: "android.premium_ads_privacy_options")) {
                Task { await model.openAdPrivacy() }
            }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(model.isWorking || model.watching)
        }
    }

    private static func duration(_ minutes: Int) -> String {
        let duration = DateComponentsFormatter()
        duration.unitsStyle = .full
        duration.allowedUnits = minutes.isMultiple(of: 60) ? .hour : .minute
        let value = duration.string(from: TimeInterval(minutes * 60)) ?? Duration.seconds(minutes * 60).formatted()
        return String(format: String(localized: "premium.reward_duration"), value)
    }

    private static func limit(_ offer: AdRewardOffer) -> String {
        switch offer.reason {
        case "daily-limit":
            if let reset = offer.resetsAt, let date = PremiumStoreSheetView.dateLabel(reset) {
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
            if let end, let label = PremiumStoreSheetView.dateLabel(end) {
                return String(format: String(localized: "android.premium_ads_credited"), label)
            }
            return String(localized: "android.premium_ads_credited_no_date")
        }
    }
}
