package com.anpfuel.application.usecase.directory

import com.anpfuel.application.port.CommunityReadsFlagProvider
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.repository.ServerStationCache
import com.anpfuel.domain.valueobject.GeoCoordinates
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-MAP-ROUTE-04. */
@OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
class FindStationPinUseCaseTest {
    private val cnpj = "04218406000104"
    private val cache = mockk<ServerStationCache>()
    private val resolve = mockk<ResolveStationByCnpjUseCase>()
    private val pin = GeoCoordinates.of(-12.5650, -55.7217)

    private fun useCase(enabled: Boolean = true) = FindStationPinUseCase(
        object : CommunityReadsFlagProvider { override fun isEnabled() = enabled }, cache, resolve)

    private fun station(quality: StationLocationQuality, point: GeoCoordinates? = pin) = ServerStation.create(
        "d6c74c23-63db-4c24-a2e5-408cb23bad26", "Central", quality, point?.latitude, point?.longitude, cnpj, null, null, null)

    @Test fun aStoredPinAnswersWithoutNetwork() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } returns station(StationLocationQuality.ANP_REPORTED)
        assertEquals(pin, useCase()(cnpj))
        assertEquals(pin, useCase().stored(cnpj))
        coVerify(exactly = 0) { resolve(any()) }
    }

    @Test fun aStationMissingFromTheDeviceIsAskedToTheServer() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } returns null
        coEvery { resolve(cnpj) } returns ServerStationDetailOutcome.Fresh(station(StationLocationQuality.REVIEWED))
        assertNull(useCase().stored(cnpj))
        coVerify(exactly = 0) { resolve(any()) }
        assertEquals(pin, useCase()(cnpj))
    }

    @Test fun aCityCentreIsNeverAStationPosition() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } returns station(StationLocationQuality.CITY_CENTROID)
        coEvery { resolve(cnpj) } returns ServerStationDetailOutcome.Fresh(station(StationLocationQuality.UNKNOWN, null))
        assertNull(useCase()(cnpj))
    }

    @Test fun anUnreachableServerGivesNoPosition() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } throws IOException()
        coEvery { resolve(cnpj) } returns ServerStationDetailOutcome.Unavailable(IOException())
        assertNull(useCase()(cnpj))
        coEvery { resolve(cnpj) } throws IOException()
        assertNull(useCase()(cnpj))
    }

    @Test fun aSlowServerIsGivenFiveSeconds() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } returns null
        coEvery { resolve(cnpj) } coAnswers { awaitCancellation() }
        assertNull(useCase()(cnpj))
        assertEquals(5_000L, currentTime)
    }

    @Test fun aCancelledCallerStaysCancelled() = runTest {
        coEvery { cache.loadByCnpj(cnpj) } throws CancellationException("left the screen")
        assertTrue(runCatching { useCase()(cnpj) }.exceptionOrNull() is CancellationException)
    }

    @Test fun disabledCommunityReadsLookNowhere() = runTest {
        assertNull(useCase(enabled = false)(cnpj))
        assertNull(useCase(enabled = false).stored(cnpj))
        coVerify(exactly = 0) { cache.loadByCnpj(any()) }
        coVerify(exactly = 0) { resolve(any()) }
    }
}
