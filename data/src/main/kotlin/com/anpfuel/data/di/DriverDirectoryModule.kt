package com.anpfuel.data.di

import android.content.Context
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.local.media.CachedDriverDirectory
import com.anpfuel.data.local.media.DriverPhotoCache
import com.anpfuel.data.local.media.DriverPhotoLocalErasure
import com.anpfuel.data.remote.DriverDirectoryHttpClient
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.PhotoProofTransport
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.io.File
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object DriverDirectoryModule {
    @Provides
    @Singleton
    fun provideDriverPhotoCache(@ApplicationContext context: Context): DriverPhotoCache =
        DriverPhotoCache(File(context.noBackupFilesDir, "driver_profile_photo"))

    @Provides
    @Singleton
    fun provideDriverPhotoErasure(cache: DriverPhotoCache): DriverPhotoLocalErasure =
        DriverPhotoLocalErasure { cache.clearAll() }

    @Provides
    @Singleton
    fun provideDrivers(
        proof: PhotoProofTransport,
        auth: AuthFlow,
        cache: DriverPhotoCache,
        sessions: AuthSessionStore,
    ): CommunityDrivers = CommunityDrivers(
        CachedDriverDirectory(
            remote = DriverDirectoryHttpClient(proof, auth, OkHttpClientFactory.create(maxRetries = 0)),
            cache = cache,
            sessions = sessions,
        ),
    )
}
