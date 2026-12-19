package com.anpfuel.application.port

/** Opaque presentation host for a full-screen ad (an Android Activity). */
class RewardedAdHost(val handle: Any)

/** What the ad SDK reported for one rewarded ad. It grants nothing by itself (B-BR-ADS-02). */
enum class AdPlayback {
    /** Watched to the reward point, then closed. Only the server's credit counts. */
    EARNED,

    /** Closed before the reward. */
    CLOSED,

    /** No consent to request ads, no ad loaded, or no host. */
    UNAVAILABLE,

    /** The loaded ad could not be shown. */
    FAILED,
}

/**
 * The rewarded-ad network (AdMob on Android, B-BR-ADS-01/08). Nothing of it
 * starts before [show], which runs the consent step first. [customData] is
 * the server's one-time ticket ID, passed as SSV custom data; no account
 * identifier ever reaches the network.
 */
interface RewardedAdPlayer {
    /** False when this build carries no AdMob IDs (B-BR-ADS-11): no offer is shown. */
    val available: Boolean

    suspend fun show(host: RewardedAdHost, customData: String): AdPlayback

    /** True when the consent rules require a way to change ad privacy choices. */
    val privacyOptionsRequired: Boolean get() = false

    /** Opens the consent privacy options; returns when they close. */
    suspend fun showPrivacyOptions(host: RewardedAdHost) = Unit
}
