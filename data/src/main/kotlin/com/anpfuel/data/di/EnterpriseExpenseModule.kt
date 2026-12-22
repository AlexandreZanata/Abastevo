package com.anpfuel.data.di

import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.application.enterprise.expense.OwnReimbursementFlow
import com.anpfuel.application.enterprise.expense.OwnReimbursementGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.expense.EnterpriseExpenseHttpGateway
import com.anpfuel.data.enterprise.expense.EnterpriseReimbursementHttpGateway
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

    @Provides
    @Singleton
    fun reimbursements(client: CompanyAccessClient): OwnReimbursementGateway = EnterpriseReimbursementHttpGateway(client)

    /** Each visible owner is independent and keeps the balances in memory only (B-BR-EMP-780). */
    @Provides
    fun reimbursementFlow(gateway: OwnReimbursementGateway, fence: EnterpriseSessionFence): OwnReimbursementFlow = OwnReimbursementFlow(gateway, fence)
}
