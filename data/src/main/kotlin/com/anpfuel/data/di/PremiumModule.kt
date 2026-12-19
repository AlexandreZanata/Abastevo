package com.anpfuel.data.di

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.data.remote.premium.AdRewardHttpClient
import com.anpfuel.data.remote.premium.PremiumStatusHttpClient
import com.anpfuel.data.remote.premium.PublicStoreCatalogHttpClient
import com.anpfuel.domain.repository.AdRewardGateway
import com.anpfuel.domain.repository.PremiumStatusGateway
import com.anpfuel.domain.repository.PublicStoreCatalogGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Named
import javax.inject.Singleton

/**
 * MEX-16 verified Premium status transport, the B-BR-STORE-14 public catalog
 * and the rewarded-ad offer and tickets (B-BR-ADS-02/04).
 */
@Module
@InstallIn(SingletonComponent::class)
object PremiumModule {

    @Provides
    @Singleton
    fun providePremiumStatusClient(
        @Named("apiOrigin") environment: ApiEnvironment,
    ): PremiumStatusHttpClient =
        PremiumStatusHttpClient(OkHttpClientFactory.create(maxRetries = 0), environment.origin)

    @Provides
    @Singleton
    fun providePremiumStatusGateway(client: PremiumStatusHttpClient): PremiumStatusGateway = client

    @Provides
    @Singleton
    fun providePublicStoreCatalogGateway(
        @Named("apiOrigin") environment: ApiEnvironment,
    ): PublicStoreCatalogGateway =
        PublicStoreCatalogHttpClient(OkHttpClientFactory.create(maxRetries = 0), environment.origin)

    @Provides
    @Singleton
    fun provideAdRewardGateway(
        @Named("apiOrigin") environment: ApiEnvironment,
        proof: PhotoProofTransport,
        auth: AuthFlow,
    ): AdRewardGateway =
        AdRewardHttpClient.create(OkHttpClientFactory.create(maxRetries = 0), environment.origin, proof, auth)
}
