package com.anpfuel.app.location

import android.content.Context
import com.anpfuel.application.port.CaptureFix
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.valueobject.DeviceLocation
import com.anpfuel.maps.engine.MapPosition
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

internal interface RouteOrigin {
    suspend fun find(label: String, mapLocation: () -> MapPosition?): RoutePoint?
    fun error(): String
}

internal const val DEFAULT_FIX_TIMEOUT_MILLIS = 8_000L

interface DeviceLocations {
    fun hasLocationPermission(): Boolean
    fun hasPreciseLocationPermission(): Boolean
    fun getLastKnownLocation(): DeviceLocation?
    suspend fun getCurrentLocation(timeoutMillis: Long = DEFAULT_FIX_TIMEOUT_MILLIS): DeviceLocation?
    suspend fun getFreshStationFix(): CaptureFix?
    suspend fun getFreshCaptureFix(): CaptureFix?
    suspend fun getPresenceFix(waitMillis: Long): CaptureFix?
    suspend fun keepLooking()
}

/** One-shot locations for onboarding, nearby stations and evidence. Never records a route. */
@Singleton
class LocationPermissionHandler internal constructor(source: DeviceLocations) : DeviceLocations by source {
    @Inject constructor(@ApplicationContext context: Context) : this(AndroidDeviceLocations(context))
}
