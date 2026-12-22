package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.application.enterprise.expense.OwnReimbursementFlow
import com.anpfuel.application.enterprise.expense.OwnReimbursementGateway
import com.anpfuel.data.di.EnterpriseExpenseModule
import com.anpfuel.domain.enterprise.expense.ExpenseCorrection
import dagger.Module
import dagger.Provides
import dagger.hilt.components.SingletonComponent
import dagger.hilt.testing.TestInstallIn

/** The Compose validation graph has no company session. The native integration graph uses the real gateway. */
@Module
@TestInstallIn(components = [SingletonComponent::class], replaces = [EnterpriseExpenseModule::class])
object EnterpriseExpenseDeviceModule {
    @Provides
    fun reviews(): ExpenseAuthorReviewGateway = object : ExpenseAuthorReviewGateway {
        override suspend fun read(context: EnterpriseContextSummary, expenseId: String) =
            EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
        override suspend fun resubmit(context: EnterpriseContextSummary, request: ExpenseCorrection) =
            EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
    }

    @Provides
    fun reimbursements() = OwnReimbursementGateway { _, _, _ -> EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }

    @Provides
    fun reimbursementFlow(gateway: OwnReimbursementGateway, fence: EnterpriseSessionFence): OwnReimbursementFlow = OwnReimbursementFlow(gateway, fence)
}
