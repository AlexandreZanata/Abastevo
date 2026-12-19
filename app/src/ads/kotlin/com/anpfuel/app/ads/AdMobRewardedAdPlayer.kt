package com.anpfuel.app.ads

import android.app.Activity
import android.content.Context
import com.anpfuel.app.BuildConfig
import com.anpfuel.application.port.AdPlayback
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

/**
 * AdMob rewarded ads through [AdMobRewardedBridge] (docs/android/rewarded-ads.md).
 * Builds without both AdMob IDs report no ads and never touch the SDK.
 */
@Singleton
class AdMobRewardedAdPlayer @Inject constructor(
    @ApplicationContext private val context: Context,
) : RewardedAdPlayer {

    private val bridge by lazy { AdMobRewardedBridge(BuildConfig.ADMOB_REWARDED_UNIT) }

    override val available: Boolean
        get() = BuildConfig.ADMOB_APP_ID.isNotEmpty() && BuildConfig.ADMOB_REWARDED_UNIT.isNotEmpty()

    override val privacyOptionsRequired: Boolean
        get() = available && AdMobRewardedBridge.privacyOptionsRequired(context)

    override suspend fun show(host: RewardedAdHost, customData: String): AdPlayback {
        val activity = host.handle as? Activity
        if (!available || activity == null) return AdPlayback.UNAVAILABLE
        return withContext(Dispatchers.Main) {
            suspendCancellableCoroutine { continuation ->
                bridge.show(activity, customData) { result ->
                    if (continuation.isActive) continuation.resume(playback(result))
                }
            }
        }
    }

    override suspend fun showPrivacyOptions(host: RewardedAdHost) {
        val activity = host.handle as? Activity ?: return
        if (!available) return
        withContext(Dispatchers.Main) {
            suspendCancellableCoroutine { continuation ->
                AdMobRewardedBridge.showPrivacyOptions(activity) {
                    if (continuation.isActive) continuation.resume(Unit)
                }
            }
        }
    }

    private fun playback(result: Int): AdPlayback = when (result) {
        AdMobRewardedBridge.EARNED -> AdPlayback.EARNED
        AdMobRewardedBridge.CLOSED -> AdPlayback.CLOSED
        AdMobRewardedBridge.FAILED -> AdPlayback.FAILED
        else -> AdPlayback.UNAVAILABLE
    }
}
