package com.anpfuel.app.ui.home

import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.usecase.vehicle.VehicleAdmissionStatus
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.rule.DriverEngagement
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

/** B-BR-STORE-15 on Explorar: one check a day, closing hides it, and it holds the rating request back. */
@OptIn(ExperimentalCoroutinesApi::class)
class HomeViewModelPremiumOfferTest {

    private val dispatcher = StandardTestDispatcher()
    private var hasVehicle = true
    private var engagement = DriverEngagement(visitDays = 4, lastVisit = LocalDate.now())
    private var statusCalls = 0
    private var outcome = AdmissionOutcome.PREMIUM_REQUIRED
    private val closed = mutableListOf<LocalDate>()

    private val monthly = StorePlan(
        "abastevo_premium", "monthly", "token", "R$ 9,90",
        StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1), hasOneMonthFreeTrial = false,
    )

    private val offer = HomePremiumOffer(
        engagement = { engagement },
        recordShown = { engagement = engagement.copy(premiumOfferDays = engagement.premiumOfferDays + 1, premiumOfferLastDay = it) },
        recordClosed = { closed += it; engagement = engagement.copy(premiumOfferClosedOn = it) },
        vehicleStatus = { statusCalls++; VehicleAdmissionStatus(1, outcome) },
        plans = { StoreQueryResult.Ok(listOf(monthly)) },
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
        every { presence.hasVehicle() } answers { hasVehicle }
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
            premiumOfferSource = offer,
        )
    }

    @Test
    fun `shows Play's price and checks once a day`() = runTest(dispatcher) {
        val home = home()
        home.refreshPremiumOffer()
        advanceUntilIdle()
        assertEquals(PremiumTeaser("R$ 9,90", monthly.billingPeriod, freeMonth = false), home.uiState.value.premiumOffer)

        home.refreshPremiumOffer()
        advanceUntilIdle()
        assertEquals(1, statusCalls)
    }

    @Test
    fun `closing hides it and records the day`() = runTest(dispatcher) {
        val home = home()
        home.refreshPremiumOffer()
        advanceUntilIdle()

        home.closePremiumOffer()
        assertNull(home.uiState.value.premiumOffer)
        assertEquals(listOf(LocalDate.now()), closed)
        assertFalse(home.premiumOfferPending())
    }

    @Test
    fun `the check and the card hold the rating request back`() = runTest(dispatcher) {
        val home = home()
        assertFalse(home.premiumOfferPending(), "nothing is pending before the check")
        home.refreshPremiumOffer()
        assertTrue(home.premiumOfferPending(), "while the check runs")
        advanceUntilIdle()
        assertTrue(home.premiumOfferPending(), "while the card shows")
    }

    @Test
    fun `a subscriber is not offered Premium and still gets the rating request`() = runTest(dispatcher) {
        outcome = AdmissionOutcome.ACCEPT
        val home = home()
        home.refreshPremiumOffer()
        advanceUntilIdle()
        assertNull(home.uiState.value.premiumOffer)
        assertFalse(home.premiumOfferPending())

        home.refreshPremiumOffer()
        advanceUntilIdle()
        assertEquals(1, statusCalls, "one status check a day")
        assertFalse(home.premiumOfferPending())
    }

    @Test
    fun `an early driver is never checked`() = runTest(dispatcher) {
        engagement = engagement.copy(visitDays = 3)
        val home = home()
        home.refreshPremiumOffer()
        assertFalse(home.premiumOfferPending())
        advanceUntilIdle()
        assertEquals(0, statusCalls)
    }

    @Test
    fun `no vehicle means no check`() = runTest(dispatcher) {
        hasVehicle = false
        val home = home()
        home.refreshPremiumOffer()
        advanceUntilIdle()
        assertNull(home.uiState.value.premiumOffer)
        assertEquals(0, statusCalls)
        assertFalse(home.premiumOfferPending())
    }
}
