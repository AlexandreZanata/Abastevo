package com.anpfuel.app.ui.home

import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.usecase.vehicle.VehicleAdmissionStatus
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.rule.DriverEngagement
import java.io.IOException
import java.time.LocalDate
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-STORE-15: who sees the Explorar Premium offer, and what it costs to find out. */
class HomePremiumOfferTest {

    private val today = LocalDate.of(2026, 12, 18)
    private val monthly = StorePlan(
        "abastevo_premium", "monthly", "token", "R$ 9,90",
        StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1), hasOneMonthFreeTrial = true,
    )

    private inner class Fixture(
        var engagement: DriverEngagement = DriverEngagement(visitDays = 4, lastVisit = today),
        var status: () -> VehicleAdmissionStatus = { VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED) },
        var plans: () -> StoreQueryResult<List<StorePlan>> = { StoreQueryResult.Ok(listOf(monthly)) },
    ) {
        val shown = mutableListOf<LocalDate>()
        val closed = mutableListOf<LocalDate>()
        var statusCalls = 0
        var planCalls = 0
        val offer = HomePremiumOffer(
            engagement = { engagement },
            recordShown = { shown += it },
            recordClosed = { closed += it },
            vehicleStatus = { statusCalls++; status() },
            plans = { planCalls++; plans() },
            today = { today },
        )
    }

    @Test
    fun `a single-vehicle driver without Premium gets Play's price and the day is recorded`() = runTest {
        val f = Fixture()
        val teaser = f.offer.load(hasVehicle = true)
        assertEquals("R$ 9,90", teaser?.formattedPrice)
        assertEquals(true, teaser?.freeMonth)
        assertEquals(listOf(today), f.shown)
    }

    @Test
    fun `no vehicle or no due day asks nothing of the server`() = runTest {
        val noVehicle = Fixture()
        assertNull(noVehicle.offer.load(hasVehicle = false))
        assertFalse(noVehicle.offer.mayBeDue(hasVehicle = false))

        val early = Fixture(engagement = DriverEngagement(visitDays = 3, lastVisit = today))
        assertNull(early.offer.load(hasVehicle = true))
        assertFalse(early.offer.mayBeDue(hasVehicle = true))

        for (f in listOf(noVehicle, early)) {
            assertEquals(0, f.statusCalls)
            assertEquals(0, f.planCalls)
            assertTrue(f.shown.isEmpty())
        }
    }

    @Test
    fun `Premium, two vehicles or a full device never see it`() = runTest {
        val cases = listOf(
            VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT),
            VehicleAdmissionStatus(2, AdmissionOutcome.PREMIUM_REQUIRED),
            VehicleAdmissionStatus(0, AdmissionOutcome.ACCEPT),
            VehicleAdmissionStatus(3, AdmissionOutcome.CAPACITY_EXCEEDED),
        )
        for (status in cases) {
            val f = Fixture(status = { status })
            assertNull(f.offer.load(hasVehicle = true), "$status")
            assertEquals(0, f.planCalls, "$status")
            assertTrue(f.shown.isEmpty(), "$status")
        }
    }

    @Test
    fun `without a Play plan the card stays away`() = runTest {
        for (result in listOf<StoreQueryResult<List<StorePlan>>>(StoreQueryResult.Unavailable, StoreQueryResult.Ok(emptyList()))) {
            val f = Fixture(plans = { result })
            assertNull(f.offer.load(hasVehicle = true))
            assertTrue(f.shown.isEmpty())
        }
    }

    @Test
    fun `a failing check shows nothing and records nothing`() = runTest {
        val offline = Fixture(status = { throw IOException("offline") })
        assertNull(offline.offer.load(hasVehicle = true))
        val storeDown = Fixture(plans = { throw IllegalStateException("billing") })
        assertNull(storeDown.offer.load(hasVehicle = true))
        assertTrue(offline.shown.isEmpty() && storeDown.shown.isEmpty())
    }

    @Test
    fun `closing records the day`() {
        val f = Fixture()
        f.offer.close()
        assertEquals(listOf(today), f.closed)
    }
}
