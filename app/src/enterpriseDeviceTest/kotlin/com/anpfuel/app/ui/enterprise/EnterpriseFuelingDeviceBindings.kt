package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.data.di.EnterpriseFuelingModule
import dagger.Module
import dagger.Provides
import dagger.hilt.components.SingletonComponent
import dagger.hilt.testing.TestInstallIn

@Module
@TestInstallIn(components = [SingletonComponent::class], replaces = [EnterpriseFuelingModule::class])
object EnterpriseFuelingDeviceModule {
    @Provides
    fun reviews() = FuelingAuthorReviewGateway { _, _ -> EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
}
