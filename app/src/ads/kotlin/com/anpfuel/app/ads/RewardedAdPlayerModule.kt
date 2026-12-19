package com.anpfuel.app.ads

import com.anpfuel.application.port.RewardedAdPlayer
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

/** Builds that carry the AdMob SDK: debug and mapProbe (sample IDs) and the Play release. */
@Module
@InstallIn(SingletonComponent::class)
object RewardedAdPlayerModule {
    @Provides
    fun rewardedAdPlayer(player: AdMobRewardedAdPlayer): RewardedAdPlayer = player
}
