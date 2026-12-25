package com.anpfuel.data.di

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.port.HelpdeskAttachmentFiles
import com.anpfuel.application.usecase.helpdesk.UploadHelpdeskAttachment
import com.anpfuel.data.local.helpdesk.HelpdeskFileStore
import com.anpfuel.data.local.helpdesk.HelpdeskViewPreferences
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.OkHttpClientFactory
import com.anpfuel.data.remote.helpdesk.HelpdeskHttpClient
import com.anpfuel.domain.helpdesk.HelpdeskGateway
import com.anpfuel.domain.helpdesk.HelpdeskViewStore
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Named
import javax.inject.Singleton

/** B-BR-HELP bindings: account transport, private files, the upload use case and the chosen view. */
@Module
@InstallIn(SingletonComponent::class)
object HelpdeskModule {

    @Provides
    @Singleton
    fun helpdeskGateway(
        @Named("apiOrigin") environment: ApiEnvironment,
        auth: AuthFlow,
    ): HelpdeskGateway =
        HelpdeskHttpClient(OkHttpClientFactory.create(maxRetries = 0), environment.origin, auth)

    @Provides
    fun helpdeskFiles(store: HelpdeskFileStore): HelpdeskAttachmentFiles = store

    @Provides
    fun helpdeskViews(preferences: HelpdeskViewPreferences): HelpdeskViewStore = preferences

    @Provides
    fun uploadHelpdeskAttachment(
        gateway: HelpdeskGateway,
        files: HelpdeskAttachmentFiles,
    ): UploadHelpdeskAttachment = UploadHelpdeskAttachment(gateway, files)
}
