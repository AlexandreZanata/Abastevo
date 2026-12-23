package com.anpfuel.data.di

import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.port.PresenceFixSource
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.coins.JoinedPresenceEvidence
import com.anpfuel.data.coins.CoinsExchangePreferences
import com.anpfuel.data.coins.CoinsInstallationStore
import com.anpfuel.data.coins.CoinsOffGateway
import com.anpfuel.data.coins.CoinsSnapshotPreferences
import com.anpfuel.domain.coins.CoinsExchangeStore
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.coins.CommunityMissionsGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

/** Abastevo Coins. Both gateways answer "off" until their HTTP client exists. */
@Module
@InstallIn(SingletonComponent::class)
object CoinsModule {
    @Provides
    fun provideCoinsGateway(off: CoinsOffGateway): CoinsGateway = off

    @Provides
    fun provideCommunityMissionsGateway(off: CoinsOffGateway): CommunityMissionsGateway = off

    @Provides
    fun provideCoinsInstallation(store: CoinsInstallationStore): CoinsInstallation = store

    @Provides
    fun provideCoinsSnapshots(store: CoinsSnapshotPreferences): CoinsSnapshotStore = store

    @Provides
    fun provideCoinsExchanges(store: CoinsExchangePreferences): CoinsExchangeStore = store

    @Provides
    @Singleton
    fun provideCoinsAccount(
        gateway: CoinsGateway,
        snapshots: CoinsSnapshotStore,
        exchanges: CoinsExchangeStore,
        installation: CoinsInstallation,
        sessions: AuthSessionStore,
    ): CoinsAccount = CoinsAccount(gateway, snapshots, exchanges, installation, sessions)

    @Provides
    @Singleton
    fun provideCommunityMissions(gateway: CommunityMissionsGateway, sessions: AuthSessionStore): CommunityMissions =
        CommunityMissions(gateway, sessions)

    @Provides
    fun providePresenceEvidence(
        snapshots: CoinsSnapshotStore,
        sessions: AuthSessionStore,
        location: PresenceFixSource,
    ): PresenceEvidence = JoinedPresenceEvidence(snapshots, sessions, location)
}
