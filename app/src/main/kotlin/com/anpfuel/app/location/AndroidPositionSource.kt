package com.anpfuel.app.location

import android.annotation.SuppressLint
import android.content.Context
import android.location.Location
import android.location.LocationManager
import android.os.Build
import android.os.Looper
import androidx.core.location.LocationCompat
import androidx.core.location.LocationListenerCompat
import androidx.core.location.LocationManagerCompat
import androidx.core.location.LocationRequestCompat

/** Android adapter. Callers still own their distinct permission and foreground-service gates. */
internal class AndroidPositionSource(context: Context) : PositionSource {
    private val manager = context.getSystemService(LocationManager::class.java)

    private fun provider(manager: LocationManager, mode: PositionMode): String = when {
        mode != PositionMode.COARSE -> LocationManager.GPS_PROVIDER
        Build.VERSION.SDK_INT >= 31 && manager.allProviders.contains(LocationManager.FUSED_PROVIDER) ->
            LocationManager.FUSED_PROVIDER
        else -> LocationManager.NETWORK_PROVIDER
    }

    override fun available(mode: PositionMode): Boolean {
        val service = manager ?: return false
        return try {
            LocationManagerCompat.isLocationEnabled(service) && service.isProviderEnabled(provider(service, mode))
        } catch (_: SecurityException) { false }
        catch (_: IllegalArgumentException) { false }
    }

    @SuppressLint("MissingPermission")
    override fun listen(mode: PositionMode, onStatus: (Boolean) -> Unit, onPoint: (PositionSample) -> Unit): AutoCloseable? {
        val service = manager ?: return null
        if (!available(mode)) return null
        val priority = if (mode == PositionMode.COARSE) LocationRequestCompat.QUALITY_BALANCED_POWER_ACCURACY
            else LocationRequestCompat.QUALITY_HIGH_ACCURACY
        val request = LocationRequestCompat.Builder(mode.intervalMillis)
            .setMinUpdateIntervalMillis(mode.intervalMillis).setQuality(priority).build()
        val active = java.util.concurrent.atomic.AtomicBoolean(true)
        val listener = object : LocationListenerCompat {
            override fun onLocationChanged(location: Location) {
                if (active.get()) onPoint(PositionSample(
                    location.latitude, location.longitude, location.accuracy.takeIf { location.hasAccuracy() },
                    location.speed.takeIf { location.hasSpeed() }, location.bearing.takeIf { location.hasBearing() },
                    location.altitude.takeIf { location.hasAltitude() }, location.time, location.elapsedRealtimeNanos,
                    LocationCompat.isMock(location),
                ))
            }
            override fun onProviderDisabled(provider: String) { if (active.get()) onStatus(false) }
            override fun onProviderEnabled(provider: String) { if (active.get()) onStatus(true) }
        }
        return try {
            var selected = provider(service, mode)
            if (mode == PositionMode.GUIDE && Build.VERSION.SDK_INT >= 31 && service.isProviderEnabled(LocationManager.FUSED_PROVIDER)) {
                selected = LocationManager.FUSED_PROVIDER
            }
            try {
                LocationManagerCompat.requestLocationUpdates(service, selected, request, listener, Looper.getMainLooper())
            } catch (error: IllegalArgumentException) {
                if (mode != PositionMode.GUIDE || selected == LocationManager.GPS_PROVIDER) throw error
                LocationManagerCompat.requestLocationUpdates(service, LocationManager.GPS_PROVIDER, request, listener, Looper.getMainLooper())
            }
            AutoCloseable {
                if (active.getAndSet(false)) {
                    try { LocationManagerCompat.removeUpdates(service, listener) } catch (_: SecurityException) { }
                }
            }
        } catch (_: SecurityException) { null }
        catch (_: IllegalArgumentException) { null }
    }

    fun distanceMetres(a: PositionSample, b: PositionSample): Double {
        val result = FloatArray(1)
        Location.distanceBetween(a.latitude, a.longitude, b.latitude, b.longitude, result)
        return result[0].toDouble()
    }
}
