package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.application.enterprise.fueling.FuelingDirectory
import com.anpfuel.application.enterprise.fueling.FuelingMatches
import com.anpfuel.data.di.EnterpriseFuelingModule
import dagger.Module
import dagger.Provides
import dagger.hilt.components.SingletonComponent
import dagger.hilt.testing.TestInstallIn

@Module
@TestInstallIn(components = [SingletonComponent::class], replaces = [EnterpriseFuelingModule::class])
object EnterpriseFuelingDeviceModule {
    // Keep the general device fixture offline. The picker exercise supplies
    // its own synthetic cities and stations, including the first failed read.
    @Provides
    fun directory() = FuelingDirectory { FuelingMatches() }

    @Provides
    fun reviews() = FuelingAuthorReviewGateway { _, _ -> EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
}
