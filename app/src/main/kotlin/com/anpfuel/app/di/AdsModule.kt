package com.anpfuel.app.di

import com.anpfuel.app.ads.AdMobRewardedAdPlayer
import com.anpfuel.application.port.RewardedAdPlayer
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.EarnPremiumWithAdUseCase
import com.anpfuel.domain.repository.AdRewardGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

/** Rewarded ads that earn Premium time (docs/android/rewarded-ads.md). */
@Module
@InstallIn(SingletonComponent::class)
object AdsModule {

    @Provides
    fun rewardedAdPlayer(player: AdMobRewardedAdPlayer): RewardedAdPlayer = player

    /** One per process: it keeps the open ticket of an ad that did not play (BUC-ADS-02). */
    @Provides
    @Singleton
    fun earnPremiumWithAd(
        gateway: AdRewardGateway,
        player: RewardedAdPlayer,
        sessions: AuthSessionStore,
    ): EarnPremiumWithAdUseCase = EarnPremiumWithAdUseCase(gateway, player, sessions)
}
