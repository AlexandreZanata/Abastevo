package com.anpfuel.data.di

import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.notice.EnterpriseNoticeHttpGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object EnterpriseNoticeModule {
    @Provides
    @Singleton
    fun notices(client: CompanyAccessClient): CompanyNoticeGateway = EnterpriseNoticeHttpGateway(client)

    /** Each visible owner is independent and keeps the notices in memory only (B-BR-EMP-844). */
    @Provides
    fun noticeFlow(gateway: CompanyNoticeGateway, fence: EnterpriseSessionFence): CompanyNoticeFlow = CompanyNoticeFlow(gateway, fence)
}
