package com.anpfuel.data.di

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.usecase.mapsaved.SavedOwnerResolver
import com.anpfuel.application.usecase.notification.CheckPriceRadarsUseCase
import com.anpfuel.application.usecase.notification.PriceRadarAccount
import com.anpfuel.application.usecase.notification.PriceRadars
import com.anpfuel.application.usecase.notification.ReadRadarCoverageUseCase
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.data.radar.PriceRadarPreferences
import com.anpfuel.data.radar.RankingCitySurveyReader
import com.anpfuel.data.worker.PriceRadarScheduler
import com.anpfuel.domain.community.CityCommunityFeedReader
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.radar.CitySurveyReader
import com.anpfuel.domain.radar.PriceRadarStore
import com.anpfuel.domain.radar.PriceRadarWork
import com.anpfuel.domain.radar.RadarAccount
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

/** B-BR-NOTIF-11 city price radar: device storage, the anonymous readings and the background check. */
@Module
@InstallIn(SingletonComponent::class)
object PriceRadarModule {

    @Provides
    fun store(preferences: PriceRadarPreferences): PriceRadarStore = preferences

    @Provides
    fun work(scheduler: PriceRadarScheduler): PriceRadarWork = scheduler

    @Provides
    fun surveys(reader: RankingCitySurveyReader): CitySurveyReader = reader

    @Provides
    fun account(owners: SavedOwnerResolver, premium: GetPremiumStatusUseCase, auth: AuthFlow): RadarAccount =
        PriceRadarAccount(owners, premium, { auth.refreshSession() })

    /** One instance, so two saves never read and write the list at the same time. */
    @Provides
    @Singleton
    fun radars(
        store: PriceRadarStore,
        account: RadarAccount,
        work: PriceRadarWork,
        inbox: LocalNotificationInbox,
        poster: SystemNotificationPoster,
    ): PriceRadars = PriceRadars(store, account, work, inbox, poster)

    @Provides
    fun coverage(surveys: CitySurveyReader): ReadRadarCoverageUseCase = ReadRadarCoverageUseCase(surveys)

    /** One instance, so two checks never announce the same price. */
    @Provides
    @Singleton
    fun check(
        store: PriceRadarStore,
        account: RadarAccount,
        surveys: CitySurveyReader,
        feed: CityCommunityFeedReader,
        inbox: LocalNotificationInbox,
        poster: SystemNotificationPoster,
    ): CheckPriceRadarsUseCase = CheckPriceRadarsUseCase(store, account, surveys, feed, inbox, poster)
}
