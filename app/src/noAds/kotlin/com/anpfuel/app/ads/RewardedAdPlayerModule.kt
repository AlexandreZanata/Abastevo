package com.anpfuel.app.ads

import com.anpfuel.application.port.AdPlayback
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

/**
 * The GitHub release APK ships no ads SDK and shows no ad offer
 * (B-BR-ADS-11, docs/android/rewarded-ads.md).
 */
@Module
@InstallIn(SingletonComponent::class)
object RewardedAdPlayerModule {
    @Provides
    fun rewardedAdPlayer(): RewardedAdPlayer = NoRewardedAds
}

private object NoRewardedAds : RewardedAdPlayer {
    override val available: Boolean = false

    override suspend fun show(host: RewardedAdHost, customData: String): AdPlayback = AdPlayback.UNAVAILABLE
}
