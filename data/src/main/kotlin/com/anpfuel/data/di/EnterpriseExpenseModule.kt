package com.anpfuel.data.di

import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.expense.EnterpriseExpenseHttpGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object EnterpriseExpenseModule {
    @Provides
    @Singleton
    fun authorReviews(client: CompanyAccessClient): ExpenseAuthorReviewGateway = EnterpriseExpenseHttpGateway(client)
}
