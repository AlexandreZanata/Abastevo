package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.data.di.EnterpriseNoticeModule
import dagger.Module
import dagger.Provides
import dagger.hilt.components.SingletonComponent
import dagger.hilt.testing.TestInstallIn

/** The validation graph has no company cookie client: the own notices are unavailable. */
@Module
@TestInstallIn(components = [SingletonComponent::class], replaces = [EnterpriseNoticeModule::class])
object EnterpriseNoticeDeviceModule {
    @Provides
    fun notices(): CompanyNoticeGateway = object : CompanyNoticeGateway {
        override suspend fun list(context: EnterpriseContextSummary, unreadOnly: Boolean, cursor: String?) =
            EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
        override suspend fun markRead(context: EnterpriseContextSummary, notice: String, operation: String) =
            EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
    }

    @Provides
    fun noticeFlow(gateway: CompanyNoticeGateway, fence: EnterpriseSessionFence): CompanyNoticeFlow = CompanyNoticeFlow(gateway, fence)
}
