package com.anpfuel.data.di

import android.content.Context
import com.anpfuel.application.port.FeedbackFlagProvider
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.local.feedback.StationFeedbackVault
import com.anpfuel.data.local.media.AndroidPhotoKeystoreKeys
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.FeedbackHttpClient
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.repository.DurableStationFeedback
import com.anpfuel.data.repository.FeedbackCacheMemory
import com.anpfuel.data.worker.StationFeedbackWorker
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.security.KeyStore
import javax.inject.Named
import javax.inject.Singleton

/**
 * P17-T02 feedback transport bindings (origin shared in P34-T02).
 *
 * DI uses the shared [ApiEnvironment] staging selection; writes stay
 * queued/offline and reads stay cache-gated until flags enable them,
 * mirroring the P10/P13 precedent.
 */
@Module
@InstallIn(SingletonComponent::class)
object FeedbackModule {

    @Provides
    @Singleton
    fun provideFeedbackHttpClient(
        sessions: AuthSessionStore,
        auth: AuthFlow,
        @Named("apiOrigin") environment: ApiEnvironment,
    ): FeedbackHttpClient =
        FeedbackHttpClient(
            client = OkHttpClientFactory.createForApiReads(),
            baseUrl = environment.origin,
            sessions = sessions,
            auth = auth,
        )

    @Provides
    @Singleton
    fun vault(@ApplicationContext context: Context): StationFeedbackVault = StationFeedbackVault(
        root = context.noBackupFilesDir.resolve("station-feedback-v1"),
        key = AndroidPhotoKeystoreKeys()::getOrCreateKey,
        removeKey = { alias ->
            val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            store.deleteEntry(alias)
            !store.containsAlias(alias)
        },
    )

    @Provides
    @Singleton
    fun stationDelivery(
        @ApplicationContext context: Context,
        http: FeedbackHttpClient,
        vault: StationFeedbackVault,
        flag: FeedbackFlagProvider,
        cache: FeedbackCacheMemory,
    ): DurableStationFeedback = DurableStationFeedback(
        http, vault,
        enabled = { StationFeedbackWorker.installed && flag.isEnabled() },
        schedule = { StationFeedbackWorker.schedule(context) },
        invalidate = cache::clear,
    )
}
