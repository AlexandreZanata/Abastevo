package com.anpfuel.app.di

import com.anpfuel.app.location.LocationPermissionHandler
import com.anpfuel.application.port.CaptureLocationSource
import com.anpfuel.application.port.PresenceFixSource
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
object CaptureLocationModule {
    @Provides
    fun captureLocationSource(handler: LocationPermissionHandler): CaptureLocationSource =
        CaptureLocationSource { handler.getFreshCaptureFix() }

    @Provides
    fun presenceFixSource(handler: LocationPermissionHandler): PresenceFixSource =
        object : PresenceFixSource {
            override suspend fun currentFix(waitMillis: Long) = handler.getPresenceFix(waitMillis)
            override suspend fun keepLooking() = handler.keepLooking()
        }
}
