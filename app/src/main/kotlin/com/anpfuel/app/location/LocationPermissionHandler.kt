package com.anpfuel.app.location

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.os.Build
import android.os.Looper
import com.anpfuel.application.port.CaptureFix
import androidx.core.content.ContextCompat
import com.anpfuel.domain.valueobject.DeviceLocation
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull

/**
 * One-shot device location access for UC-012 onboarding and the UC-015 nearest-station
 * search (coordinates are never persisted, BR-021).
 */
@Singleton
class LocationPermissionHandler @Inject constructor(
    @ApplicationContext private val context: Context,
) {

    fun hasLocationPermission(): Boolean =
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) ==
            PackageManager.PERMISSION_GRANTED ||
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION) ==
            PackageManager.PERMISSION_GRANTED

    /** An approximate position is never close enough to prove a visit (B-BR-COIN-03). */
    fun hasPreciseLocationPermission(): Boolean =
        ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) ==
            PackageManager.PERMISSION_GRANTED

    /**
     * Cached device location from any provider, without requesting a fresh fix.
     * The most recent fix across providers wins; returns null when none exists.
     */
    @SuppressLint("MissingPermission")
    fun getLastKnownLocation(): DeviceLocation? {
        if (!hasLocationPermission()) {
            return null
        }

        val locationManager = context.getSystemService(LocationManager::class.java)
        val location = lastKnownLocationCandidates(locationManager)
            .maxByOrNull { it.time }
            ?: return null

        return DeviceLocation.of(location.latitude, location.longitude)
    }

    /**
     * UC-015 — freshest available device location.
     *
     * Reuses the most recent cached fix across providers when it is fresh enough, otherwise
     * requests a single fresh fix with a bounded timeout. Returns null when no fix can be
     * obtained within [timeoutMillis] (for example, GPS with no sky view and no network
     * location), never blocking indefinitely.
     */
    @SuppressLint("MissingPermission")
    suspend fun getCurrentLocation(timeoutMillis: Long = DEFAULT_FIX_TIMEOUT_MILLIS): DeviceLocation? {
        if (!hasLocationPermission()) {
            return null
        }

        val locationManager = context.getSystemService(LocationManager::class.java)
        lastKnownLocationCandidates(locationManager)
            .maxByOrNull { it.time }
            ?.takeIf { isFresh(it) }
            ?.let { return DeviceLocation.of(it.latitude, it.longitude) }

        val location = withTimeoutOrNull(timeoutMillis) {
            awaitSingleFix(locationManager)
        } ?: return null

        return DeviceLocation.of(location.latitude, location.longitude)
    }

    /** Only an active provider can suggest a station in the foreground. */
    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    suspend fun getFreshStationFix(): CaptureFix? {
        if (!hasLocationPermission()) return null
        val manager = context.getSystemService(LocationManager::class.java)
        val enabled = manager.getProviders(true).filterNot { it == LocationManager.PASSIVE_PROVIDER }
        if (enabled.isEmpty()) return null
        // A two-minute city fix can be several stations behind a moving driver.
        fun usable(location: Location) = location.provider in enabled && location.hasAccuracy() &&
            System.currentTimeMillis() - location.time in 0L..5_000L
        val location = lastKnownLocationCandidates(manager).filter(::usable).minByOrNull { it.accuracy }
            ?: withTimeoutOrNull(DEFAULT_FIX_TIMEOUT_MILLIS) { awaitSingleFix(manager) }?.takeIf(::usable)
            ?: return null
        return CaptureFix(
            location.latitude,location.longitude,location.accuracy.toDouble(),location.time,
            hasLocationPermission(),!location.provider.isNullOrBlank(),
            if(Build.VERSION.SDK_INT>=31) location.isMock else location.isFromMockProvider,
        )
    }

    /** Price camera eligibility keeps accuracy/time/mock metadata in one transient snapshot. */
    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    suspend fun getFreshCaptureFix(): CaptureFix? {
        if (!hasLocationPermission()) return null
        val manager=context.getSystemService(LocationManager::class.java)
        val location=lastKnownLocationCandidates(manager).filter { isFresh(it) }.maxByOrNull { it.time }
            ?: withTimeoutOrNull(DEFAULT_FIX_TIMEOUT_MILLIS) { awaitSingleFix(manager) }
            ?: return null
        if (!isFresh(location) || !location.hasAccuracy()) return null
        return CaptureFix(
            location.latitude,location.longitude,location.accuracy.toDouble(),location.time,
            hasLocationPermission(),!location.provider.isNullOrBlank(),
            if(Build.VERSION.SDK_INT>=31) location.isMock else location.isFromMockProvider,
        )
    }

    /**
     * B-BR-LOC-05: where the driver is now, for the photo receipt. A position
     * of the last seconds serves; otherwise the phone may look for at most
     * [waitMillis], and a fix of the last minute is the last resort. A position
     * too coarse for a receipt never hides a better one.
     */
    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    suspend fun getPresenceFix(waitMillis: Long): CaptureFix? {
        if (!hasLocationPermission()) return null
        val manager = context.getSystemService(LocationManager::class.java)
        fun recent(location: Location, maxAgeMillis: Long) =
            location.hasAccuracy() && location.accuracy <= PRESENCE_ACCURACY_METERS &&
                System.currentTimeMillis() - location.time in 0L..maxAgeMillis
        fun known(maxAgeMillis: Long) = lastKnownLocationCandidates(manager).filter { recent(it, maxAgeMillis) }
        val location = known(5_000L).minByOrNull { it.accuracy }
            ?: withTimeoutOrNull(waitMillis) { awaitSingleFix(manager) }?.takeIf { recent(it, 5_000L) }
            ?: known(60_000L).maxByOrNull { it.time }
            ?: return null
        return CaptureFix(
            location.latitude, location.longitude, location.accuracy.toDouble(), location.time,
            hasLocationPermission(), !location.provider.isNullOrBlank(),
            if (Build.VERSION.SDK_INT >= 31) location.isMock else location.isFromMockProvider,
        )
    }

    /**
     * B-BR-LOC-05: asks each provider for one position while the camera is open,
     * and again [LOOK_AGAIN_MILLIS] after it came, so that [getPresenceFix] finds
     * one of the last minute. Android holds the position; nothing is kept here.
     * It ends when it is cancelled.
     */
    suspend fun keepLooking() {
        if (!hasPreciseLocationPermission()) return
        val manager = context.getSystemService(LocationManager::class.java)
        coroutineScope {
            manager.getProviders(true).filterNot { it == LocationManager.PASSIVE_PROVIDER }.forEach { provider ->
                launch {
                    while (true) {
                        awaitSingleFix(manager, listOf(provider))
                        delay(LOOK_AGAIN_MILLIS)
                    }
                }
            }
        }
    }

    private fun isFresh(location: Location): Boolean =
        (System.currentTimeMillis() - location.time) in 0..FRESH_LAST_KNOWN_MAX_AGE_MILLIS

    private fun lastKnownLocationCandidates(locationManager: LocationManager): List<Location> =
        locationManager.allProviders
            .filterNot { it == LocationManager.PASSIVE_PROVIDER }
            .mapNotNull { provider ->
                try {
                    locationManager.getLastKnownLocation(provider)
                } catch (_: SecurityException) {
                    // Permission may be revoked after the caller check.
                    null
                } catch (_: IllegalArgumentException) {
                    // A provider may disappear between enumeration and read.
                    null
                }
            }

    /**
     * Requests a single fix from every one of [enabledProviders] and resumes with the first one
     * that arrives; all registrations are removed as soon as one fix is delivered.
     */
    @SuppressLint("MissingPermission")
    @Suppress("DEPRECATION")
    private suspend fun awaitSingleFix(
        locationManager: LocationManager,
        enabledProviders: List<String> = locationManager.getProviders(true).filterNot { it == LocationManager.PASSIVE_PROVIDER },
    ): Location? {
        if (enabledProviders.isEmpty()) {
            return null
        }

        return suspendCancellableCoroutine { continuation ->
            val listener = object : LocationListener {
                override fun onLocationChanged(location: Location) {
                    if (continuation.isActive) {
                        runCatching { locationManager.removeUpdates(this) }
                        continuation.resume(location)
                    }
                }
                override fun onProviderEnabled(provider: String) = Unit
                override fun onProviderDisabled(provider: String) = Unit
                @Deprecated("Called by Android 8 and 9")
                override fun onStatusChanged(provider: String?, status: Int, extras: android.os.Bundle?) = Unit
            }
            enabledProviders.forEach { provider ->
                runCatching {
                    locationManager.requestSingleUpdate(provider, listener, Looper.getMainLooper())
                }
            }
            continuation.invokeOnCancellation {
                runCatching { locationManager.removeUpdates(listener) }
            }
        }
    }

    private companion object {
        /** Two positions fit in the minute that a receipt accepts. */
        const val LOOK_AGAIN_MILLIS = 20_000L

        /** The server takes no position with more uncertainty (B-BR-COIN-03). */
        const val PRESENCE_ACCURACY_METERS = 100f

        /**
         * Cached fixes older than this are treated as stale and a fresh fix is requested.
         */
        const val FRESH_LAST_KNOWN_MAX_AGE_MILLIS = 2 * 60 * 1000L

        /**
         * Upper bound for waiting on a fresh fix before giving up (UC-015 must not hang).
         */
        const val DEFAULT_FIX_TIMEOUT_MILLIS = 8_000L
    }
}
