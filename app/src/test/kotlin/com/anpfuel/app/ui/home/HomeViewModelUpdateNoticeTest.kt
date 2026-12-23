package com.anpfuel.app.ui.home

import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-UPDATE-01 on Explorar: one check a day, closing hides it, and it holds the rating request back. */
@OptIn(ExperimentalCoroutinesApi::class)
class HomeViewModelUpdateNoticeTest {

    private val dispatcher = StandardTestDispatcher()
    private var lastShown: LocalDate? = null
    private var checks = 0
    private var available: Int? = 90

    private val source = HomeUpdateNotice(
        lastShown = { lastShown },
        recordShown = { lastShown = it },
        availableCode = { checks++; available },
        highlights = { emptyList() },
        installedCode = 89,
        installedName = "3.1.85",
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun home(): HomeViewModel {
        val presence = mockk<com.anpfuel.data.local.preferences.HomeVehiclePresenceStore>(relaxed = true)
        every { presence.hasVehicle() } returns true
        val benefits = mockk<com.anpfuel.data.local.preferences.HomeBenefitsVisibilityStore>(relaxed = true)
        every { benefits.isVisible() } returns true
        val network = mockk<com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase>()
        every { network.invoke() } returns MutableStateFlow(true)
        val snapshot = mockk<com.anpfuel.domain.community.CommunityFeedLocalSnapshot>()
        coEvery { snapshot.snapshotSummary(any()) } returns null
        val manualSync = mockk<com.anpfuel.data.local.preferences.ManualSyncVerificationStore>(relaxed = true)
        every { manualSync.get() } returns null
        return HomeViewModel(
            getDataReadinessUseCase = mockk(),
            getMunicipalityPricesUseCase = mockk(),
            selectLocationUseCase = mockk(),
            syncPriceTablesUseCase = mockk(),
            listVehiclesUseCase = mockk(),
            getTankFillCostEstimatesUseCase = mockk(),
            homeVehiclePresenceStore = presence,
            homeBenefitsVisibilityStore = benefits,
            manualSyncVerificationStore = manualSync,
            observeNetworkConnectivityUseCase = network,
            communitySummary = mockk(),
            communitySnapshot = snapshot,
            updateNoticeSource = source,
        )
    }

    @Test
    fun `a newer version shows once and closing hides it`() = runTest(dispatcher) {
        val home = home()
        home.refreshUpdateNotice()
        assertTrue(home.updateNoticePending(), "while the check runs")
        advanceUntilIdle()
        assertEquals(90, home.uiState.value.updateNotice?.versionCode)
        assertTrue(home.updateNoticePending(), "while the notice shows")

        home.closeUpdateNotice()
        assertNull(home.uiState.value.updateNotice)
        assertFalse(home.updateNoticePending())
        home.refreshUpdateNotice()
        advanceUntilIdle()
        assertNull(home.uiState.value.updateNotice)
        assertEquals(1, checks)
    }

    @Test
    fun `without a newer version the store is asked once a day and nothing shows`() = runTest(dispatcher) {
        available = 89
        val home = home()
        repeat(3) { home.refreshUpdateNotice(); advanceUntilIdle() }
        assertNull(home.uiState.value.updateNotice)
        assertFalse(home.updateNoticePending())
        assertEquals(1, checks)
    }
}
