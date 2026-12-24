package com.anpfuel.app.location

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import androidx.core.content.ContextCompat
import io.mockk.every
import io.mockk.mockk
import io.mockk.mockkStatic
import io.mockk.unmockkStatic
import kotlinx.coroutines.launch
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

class LocationPermissionHandlerTest {

    private val context = mockk<Context>(relaxed = true)
    private lateinit var handler: LocationPermissionHandler

    @BeforeEach
    fun setUp() {
        mockkStatic(ContextCompat::class)
        handler = LocationPermissionHandler(context)
    }

    @AfterEach
    fun tearDown() {
        unmockkStatic(ContextCompat::class, android.os.Looper::class)
    }

    @Test
    fun hasLocationPermissionWhenFineGranted() {
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION)
        } returns PackageManager.PERMISSION_GRANTED
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION)
        } returns PackageManager.PERMISSION_DENIED

        assertTrue(handler.hasLocationPermission())
    }

    @Test
    fun hasLocationPermissionWhenCoarseGranted() {
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION)
        } returns PackageManager.PERMISSION_DENIED
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION)
        } returns PackageManager.PERMISSION_GRANTED

        assertTrue(handler.hasLocationPermission())
    }

    @Test
    fun lacksLocationPermissionWhenBothDenied() {
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION)
        } returns PackageManager.PERMISSION_DENIED
        every {
            ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION)
        } returns PackageManager.PERMISSION_DENIED

        assertFalse(handler.hasLocationPermission())
    }
    @Test
    fun revokedPermissionDuringCachedFixReturnsNoLocation() {
        every { ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) } returns PackageManager.PERMISSION_GRANTED
        val manager = mockk<android.location.LocationManager>()
        every { context.getSystemService(android.location.LocationManager::class.java) } returns manager
        every { manager.allProviders } returns listOf("gps")
        every { manager.getLastKnownLocation("gps") } throws SecurityException("revoked")
        org.junit.jupiter.api.Assertions.assertNull(handler.getLastKnownLocation())
    }
    @Test fun captureSnapshotPreservesAccuracyTimeProviderAndRejectsFutureOrMissingAccuracy() = kotlinx.coroutines.test.runTest {
        every { ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) } returns PackageManager.PERMISSION_GRANTED
        val manager = mockk<android.location.LocationManager>()
        every { context.getSystemService(android.location.LocationManager::class.java) } returns manager
        every { manager.allProviders } returns listOf("gps")
        every { manager.getProviders(true) } returns emptyList()
        val location = mockk<android.location.Location>()
        val now = System.currentTimeMillis()
        every { manager.getLastKnownLocation("gps") } returns location
        every { location.time } returns now
        every { location.hasAccuracy() } returns true
        every { location.latitude } returns -12.5
        every { location.longitude } returns -55.7
        every { location.accuracy } returns 12.0f
        every { location.provider } returns "gps"
        every { location.isFromMockProvider } returns false
        every { location.isMock } returns false
        org.junit.jupiter.api.Assertions.assertNull(handler.getFreshStationFix())
        every { manager.getProviders(true) } returns listOf("gps")
        org.junit.jupiter.api.Assertions.assertEquals(now, handler.getFreshStationFix()?.capturedAtMillis)
        every { manager.getProviders(true) } returns emptyList()
        val fix = handler.getFreshCaptureFix()!!
        org.junit.jupiter.api.Assertions.assertEquals(now, fix.capturedAtMillis)
        org.junit.jupiter.api.Assertions.assertEquals(12.0, fix.accuracyMeters)
        assertTrue(fix.permissionGranted && fix.sourceInfoPresent && !fix.simulated)
        every { location.hasAccuracy() } returns false
        org.junit.jupiter.api.Assertions.assertNull(handler.getFreshCaptureFix())
        every { location.hasAccuracy() } returns true
        every { location.time } returns System.currentTimeMillis() + 60000
        org.junit.jupiter.api.Assertions.assertNull(handler.getFreshCaptureFix())
    }

    /** B-BR-LOC-05: single requests only; the guard of scripts/check-mobile.sh keeps subscriptions out of the app's screens. */
    @Test fun theProvidersWorkOnlyWhileTheCameraIsOpen() = kotlinx.coroutines.test.runTest {
        val manager = mockk<android.location.LocationManager>(relaxed = true)
        every { context.getSystemService(android.location.LocationManager::class.java) } returns manager
        every { manager.getProviders(true) } returns listOf("gps", "network", "passive")
        val asked = mutableListOf<Pair<String, android.location.LocationListener>>()
        every { manager.requestSingleUpdate(any<String>(), any<android.location.LocationListener>(), any()) } answers { asked += firstArg<String>() to secondArg() }
        mockkStatic(android.os.Looper::class)
        every { android.os.Looper.getMainLooper() } returns mockk()
        every { ContextCompat.checkSelfPermission(context, any()) } returns PackageManager.PERMISSION_DENIED
        handler.keepLooking()
        assertTrue(asked.isEmpty())
        every { ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) } returns PackageManager.PERMISSION_GRANTED
        val looking = launch { handler.keepLooking() }
        testScheduler.runCurrent()
        org.junit.jupiter.api.Assertions.assertEquals(listOf("gps", "network"), asked.map { it.first })
        // The quick answer of the network does not end the search of the slower GPS.
        asked[1].second.onLocationChanged(mockk<android.location.Location>())
        testScheduler.advanceTimeBy(19_000)
        testScheduler.runCurrent()
        io.mockk.verify(exactly = 0) { manager.removeUpdates(asked[0].second) }
        org.junit.jupiter.api.Assertions.assertEquals(2, asked.size)
        testScheduler.advanceTimeBy(2_000)
        testScheduler.runCurrent()
        org.junit.jupiter.api.Assertions.assertEquals(listOf("gps", "network", "network"), asked.map { it.first })
        looking.cancel()
        looking.join()
        io.mockk.verify(exactly = 1) { manager.removeUpdates(asked[0].second) }
        io.mockk.verify(exactly = 1) { manager.removeUpdates(asked[2].second) }
        testScheduler.advanceTimeBy(60_000)
        org.junit.jupiter.api.Assertions.assertEquals(3, asked.size)
        io.mockk.verify(exactly = 0) { manager.requestLocationUpdates(any<String>(), any(), any(), any<android.location.LocationListener>(), any()) }
    }

    @Test fun presenceFixPrefersTheLastSecondsThenWaitsThenAcceptsTheLastMinute() = kotlinx.coroutines.test.runTest {
        every { ContextCompat.checkSelfPermission(context, any()) } returns PackageManager.PERMISSION_DENIED
        assertTrue(handler.getPresenceFix(3_000) == null)
        every { ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) } returns PackageManager.PERMISSION_GRANTED
        val manager = mockk<android.location.LocationManager>(relaxed = true)
        every { context.getSystemService(android.location.LocationManager::class.java) } returns manager
        every { manager.allProviders } returns listOf("gps", "network")
        every { manager.getProviders(true) } returns listOf("gps")
        fun location(ageMillis: Long, accuracy: Float) = mockk<android.location.Location>(relaxed = true).also {
            val time = System.currentTimeMillis() - ageMillis
            every { it.time } returns time
            every { it.hasAccuracy() } returns true
            every { it.accuracy } returns accuracy
            every { it.provider } returns "gps"
        }
        fun known(gps: android.location.Location?, network: android.location.Location?) {
            every { manager.getLastKnownLocation("gps") } returns gps
            every { manager.getLastKnownLocation("network") } returns network
        }
        suspend fun accuracy() = handler.getPresenceFix(3_000)?.accuracyMeters

        known(location(2_000, 30f), location(1_000, 8f))
        org.junit.jupiter.api.Assertions.assertEquals(8.0, accuracy())
        // No provider answers in time: the wait is short and only the last minute serves.
        known(location(40_000, 30f), location(50_000, 8f))
        org.junit.jupiter.api.Assertions.assertEquals(30.0, accuracy())
        org.junit.jupiter.api.Assertions.assertEquals(3_000L, testScheduler.currentTime)
        // One that no receipt accepts does not hide one that serves.
        known(location(30_000, 8f), location(1_000, 800f))
        org.junit.jupiter.api.Assertions.assertEquals(8.0, accuracy())
        known(location(70_000, 8f), location(-60_000, 8f))
        org.junit.jupiter.api.Assertions.assertNull(accuracy())
        known(null, null)
        org.junit.jupiter.api.Assertions.assertNull(accuracy())
    }

}
