package com.anpfuel.app.ads;

import android.app.Activity;
import android.content.Context;
import android.os.Handler;
import android.os.Looper;
import com.google.android.gms.ads.AdError;
import com.google.android.gms.ads.AdRequest;
import com.google.android.gms.ads.FullScreenContentCallback;
import com.google.android.gms.ads.LoadAdError;
import com.google.android.gms.ads.MobileAds;
import com.google.android.gms.ads.RequestConfiguration;
import com.google.android.gms.ads.rewarded.RewardedAd;
import com.google.android.gms.ads.rewarded.RewardedAdLoadCallback;
import com.google.android.gms.ads.rewarded.ServerSideVerificationOptions;
import com.google.android.ump.ConsentInformation;
import com.google.android.ump.ConsentRequestParameters;
import com.google.android.ump.UserMessagingPlatform;
import java.util.concurrent.atomic.AtomicBoolean;

/**
 * One rewarded ad behind a Java boundary (docs/android/rewarded-ads.md).
 *
 * <p>Its public API uses only Android and JDK types, so Mobile Ads and UMP
 * types never reach the app's Kotlin compiler. Nothing here runs before
 * {@link #show}: the consent step comes first, the SDK initializes once and
 * only when consent allows ad requests, and the ticket travels only as SSV
 * custom data. Call every method on the main thread.
 */
public final class AdMobRewardedBridge {
    public static final int EARNED = 0;
    public static final int CLOSED = 1;
    public static final int UNAVAILABLE = 2;
    public static final int FAILED = 3;

    /** Receives exactly one result per {@link #show} call, on the main thread. */
    public interface Listener {
        void onResult(int result);
    }

    private static final long LOAD_TIMEOUT_MILLIS = 30_000L;
    private static boolean initialized;
    private static boolean consentChecked;

    private final String unitId;
    private final Handler main = new Handler(Looper.getMainLooper());

    public AdMobRewardedBridge(String unitId) {
        this.unitId = unitId;
    }

    /**
     * Runs consent, then loads and shows one rewarded ad. {@code customData}
     * is the server's one-time ticket ID; no account identifier is sent.
     */
    public void show(Activity activity, String customData, Listener listener) {
        Delivery delivery = new Delivery(listener);
        if (unitId == null || unitId.isEmpty() || activity == null || activity.isFinishing() || activity.isDestroyed()
                || customData == null || !customData.matches("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")) {
            delivery.send(UNAVAILABLE);
            return;
        }
        ConsentInformation consent = UserMessagingPlatform.getConsentInformation(activity);
        ConsentRequestParameters parameters = new ConsentRequestParameters.Builder().build();
        consent.requestConsentInfoUpdate(
                activity,
                parameters,
                () -> UserMessagingPlatform.loadAndShowConsentFormIfRequired(
                        activity, formError -> afterConsent(activity, consent, customData, delivery)),
                requestError -> afterConsent(activity, consent, customData, delivery));
    }

    /** True once consent ran in this process and the user must be offered privacy options. */
    public static boolean privacyOptionsRequired(Context context) {
        return consentChecked
                && UserMessagingPlatform.getConsentInformation(context).getPrivacyOptionsRequirementStatus()
                        == ConsentInformation.PrivacyOptionsRequirementStatus.REQUIRED;
    }

    /** Opens the consent privacy options form; {@code done} runs when it closes. */
    public static void showPrivacyOptions(Activity activity, Runnable done) {
        if (!consentChecked || activity == null || activity.isFinishing() || activity.isDestroyed()) {
            done.run();
            return;
        }
        UserMessagingPlatform.showPrivacyOptionsForm(activity, formError -> done.run());
    }

    private void afterConsent(Activity activity, ConsentInformation consent, String customData, Delivery delivery) {
        consentChecked = true;
        // Consent from an earlier session may still allow ads after a failed update.
        if (!consent.canRequestAds() || activity.isFinishing() || activity.isDestroyed()) {
            delivery.send(UNAVAILABLE);
            return;
        }
        if (!initialized) {
            initialized = true;
            MobileAds.setRequestConfiguration(new RequestConfiguration.Builder()
                    .setMaxAdContentRating(RequestConfiguration.MAX_AD_CONTENT_RATING_T)
                    .setPublisherPrivacyPersonalizationState(
                            RequestConfiguration.PublisherPrivacyPersonalizationState.DISABLED)
                    .build());
            MobileAds.initialize(activity.getApplicationContext(), status -> load(activity, consent, customData, delivery));
        } else {
            load(activity, consent, customData, delivery);
        }
    }

    private void load(Activity activity, ConsentInformation consent, String customData, Delivery delivery) {
        // Consent or the host can change during either asynchronous step.
        if (!consent.canRequestAds() || activity.isFinishing() || activity.isDestroyed()) {
            delivery.send(UNAVAILABLE);
            return;
        }
        AtomicBoolean pending = new AtomicBoolean(true);
        Runnable timeout = () -> {
            if (pending.compareAndSet(true, false)) {
                delivery.send(UNAVAILABLE);
            }
        };
        main.postDelayed(timeout, LOAD_TIMEOUT_MILLIS);
        RewardedAd.load(activity, unitId, new AdRequest.Builder().build(), new RewardedAdLoadCallback() {
            @Override
            public void onAdLoaded(RewardedAd ad) {
                if (!pending.compareAndSet(true, false)) return;
                main.removeCallbacks(timeout);
                if (!consent.canRequestAds() || activity.isFinishing() || activity.isDestroyed()) {
                    delivery.send(UNAVAILABLE);
                    return;
                }
                present(activity, ad, customData, delivery);
            }

            @Override
            public void onAdFailedToLoad(LoadAdError error) {
                if (!pending.compareAndSet(true, false)) return;
                main.removeCallbacks(timeout);
                delivery.send(UNAVAILABLE);
            }
        });
    }

    private void present(Activity activity, RewardedAd ad, String customData, Delivery delivery) {
        AtomicBoolean earned = new AtomicBoolean(false);
        ad.setServerSideVerificationOptions(
                new ServerSideVerificationOptions.Builder().setCustomData(customData).build());
        ad.setFullScreenContentCallback(new FullScreenContentCallback() {
            @Override
            public void onAdDismissedFullScreenContent() {
                delivery.send(earned.get() ? EARNED : CLOSED);
            }

            @Override
            public void onAdFailedToShowFullScreenContent(AdError error) {
                delivery.send(FAILED);
            }
        });
        // Only a reward reported before the dismissal counts as watched.
        ad.show(activity, reward -> earned.set(true));
    }

    private static final class Delivery {
        private final AtomicBoolean sent = new AtomicBoolean(false);
        private final Listener listener;

        Delivery(Listener listener) {
            this.listener = listener;
        }

        void send(int result) {
            if (sent.compareAndSet(false, true)) {
                listener.onResult(result);
            }
        }
    }
}
