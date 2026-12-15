package com.anpfuel.data.di

import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.fueling.EnterpriseFuelingHttpGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object EnterpriseFuelingModule {
    @Provides
    @Singleton
    fun authorReviews(client: CompanyAccessClient): FuelingAuthorReviewGateway = EnterpriseFuelingHttpGateway(client)
}
