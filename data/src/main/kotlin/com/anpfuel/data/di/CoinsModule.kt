package com.anpfuel.data.di

import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.port.PresenceFixSource
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.application.usecase.coins.CommunityMissions
import com.anpfuel.application.usecase.coins.JoinedPresenceEvidence
import com.anpfuel.data.coins.CoinsExchangePreferences
import com.anpfuel.data.coins.CoinsInstallationStore
import com.anpfuel.data.coins.CoinsSnapshotPreferences
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.data.remote.coins.CoinsClosedMemory
import com.anpfuel.domain.coins.CoinsExchangeStore
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.coins.CommunityMissionsGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Named
import javax.inject.Singleton

/** Abastevo Coins (docs/product/community/coins.md). */
@Module
@InstallIn(SingletonComponent::class)
object CoinsModule {
    /** One instance, so that every caller shares the memory of a program that is off. */
    @Provides
    @Singleton
    fun provideCoinsClients(
        @Named("apiOrigin") environment: ApiEnvironment,
        proof: PhotoProofTransport,
        auth: AuthFlow,
    ): CoinsClosedMemory =
        CoinsClosedMemory.create(OkHttpClientFactory.create(maxRetries = 0), environment.origin, proof, auth)

    @Provides
    fun provideCoinsGateway(clients: CoinsClosedMemory): CoinsGateway = clients

    @Provides
    fun provideCommunityMissionsGateway(clients: CoinsClosedMemory): CommunityMissionsGateway = clients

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
