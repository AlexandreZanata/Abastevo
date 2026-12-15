package com.anpfuel.data.di

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.data.remote.DriverDirectoryHttpClient
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.PhotoProofTransport
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object DriverDirectoryModule {
    @Provides
    @Singleton
    fun provideDrivers(proof: PhotoProofTransport, auth: AuthFlow): CommunityDrivers =
        CommunityDrivers(DriverDirectoryHttpClient(proof, auth, OkHttpClientFactory.create(maxRetries = 0)))
}
