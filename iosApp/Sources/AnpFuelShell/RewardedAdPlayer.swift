import AnpFuelCore
import UIKit
#if ABASTEVO_ADS
import GoogleMobileAds
import UserMessagingPlatform
#endif

/// Only the optional ad project links these frameworks. Nothing initializes on app or Premium launch.
@MainActor
final class RewardedAdPlayer: NSObject {
    static var placement: AdRewardPlacement? {
        #if ABASTEVO_ADS
        guard let app = Bundle.main.object(forInfoDictionaryKey: "GADApplicationIdentifier") as? String,
              let unit = Bundle.main.object(forInfoDictionaryKey: "AbastevoRewardedUnit") as? String,
              Bundle.main.object(forInfoDictionaryKey: "GADDelayAppMeasurementInit") as? Bool == true else { return nil }
        return AdRewardPlacement(app: app, unit: unit)
        #else
        return nil
        #endif
    }

    private(set) var privacyRequired = false
    #if ABASTEVO_ADS
    private var retainedAd: RewardedAd?
    private var didEarn = false
    private var pending: CheckedContinuation<AdRewardFlow.Playback, Never>?
    private static var initialized = false
    #endif

    func play(ticket: String, unit: String, allowed: @escaping @MainActor () -> Bool) async -> AdRewardFlow.Playback {
        #if ABASTEVO_ADS
        guard Self.placement?.unit == unit, pending == nil, allowed(),
              UIApplication.shared.applicationState == .active else { return .unavailable }
        do {
            let consent = ConsentInformation.shared
            try await consent.requestConsentInfoUpdate(with: RequestParameters())
            privacyRequired = consent.privacyOptionsRequirementStatus == .required
            guard allowed(), !Task.isCancelled else { return .unavailable }
            try await ConsentForm.loadAndPresentIfRequired(from: nil)
            privacyRequired = consent.privacyOptionsRequirementStatus == .required
            guard consent.canRequestAds, allowed(), !Task.isCancelled else { return .unavailable }
            let ads = MobileAds.shared
            let config = ads.requestConfiguration
            config.coarseLocationCollectionEnabled = false
            config.setPublisherFirstPartyIDEnabled(false)
            config.publisherPrivacyPersonalizationState = .disabled
            config.maxAdContentRating = GADMaxAdContentRating.teen
            if !Self.initialized {
                ads.disableMediationInitialization()
                ads.disableSDKCrashReporting()
                _ = await ads.start()
                Self.initialized = true
            }
            guard allowed(), !Task.isCancelled, consent.canRequestAds else { return .unavailable }
            let ad = try await RewardedAd.load(with: unit, request: Request())
            guard allowed(), !Task.isCancelled, consent.canRequestAds, pending == nil,
                  UIApplication.shared.applicationState == .active else { return .unavailable }
            let verification = ServerSideVerificationOptions()
            verification.customRewardText = ticket
            ad.serverSideVerificationOptions = verification
            ad.fullScreenContentDelegate = self
            retainedAd = ad
            didEarn = false
            return await withCheckedContinuation { continuation in
                pending = continuation
                ad.present(from: nil) { [weak self, weak ad] in
                    if let self, let ad, self.retainedAd === ad { self.didEarn = true }
                }
            }
        } catch { return .unavailable }
        #else
        return .unavailable
        #endif
    }

    func privacyOptions() async throws {
        #if ABASTEVO_ADS
        guard privacyRequired, pending == nil else { return }
        try await ConsentForm.presentPrivacyOptionsForm(from: nil)
        privacyRequired = ConsentInformation.shared.privacyOptionsRequirementStatus == .required
        #endif
    }
}

#if ABASTEVO_ADS
extension RewardedAdPlayer: FullScreenContentDelegate {
    func adDidDismissFullScreenContent(_ ad: FullScreenPresentingAd) {
        finish(ad, result: didEarn ? .earned : .closed)
    }

    func ad(_ ad: FullScreenPresentingAd, didFailToPresentFullScreenContentWithError error: Error) {
        finish(ad, result: .unavailable)
    }

    private func finish(_ ad: FullScreenPresentingAd, result: AdRewardFlow.Playback) {
        guard let pending, let retainedAd, retainedAd === (ad as AnyObject) else { return }
        self.pending = nil
        self.retainedAd = nil
        didEarn = false
        pending.resume(returning: result)
    }
}
#endif
