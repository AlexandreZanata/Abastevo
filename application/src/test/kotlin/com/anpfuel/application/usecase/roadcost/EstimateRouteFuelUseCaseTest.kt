package com.anpfuel.application.usecase.roadcost

import com.anpfuel.application.port.EstimatedEfficiencyStore
import com.anpfuel.application.usecase.vehicle.GetTankFillCostEstimatesUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.vehicle.TankFillCostEstimatesResult
import com.anpfuel.application.usecase.vehicle.VehicleTankFillCostEstimate
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.TankFillCostEstimate
import com.anpfuel.domain.model.TankFillCostUnitPriceSource
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class EstimateRouteFuelUseCaseTest {
    private val vehicle = mockk<Vehicle> {
        every { id } returns DomainId.from("eeeeeeee-5555-4555-8555-000000000001")
        every { displayName } returns "Carro"
        every { fuelProduct } returns FuelProduct.GASOLINE_REGULAR
        every { consumption } returns null
    }
    private val listVehicles = mockk<ListVehiclesUseCase> { coEvery { this@mockk.invoke() } returns listOf(vehicle) }
    private val efficiency = mockk<EstimatedEfficiencyStore> {
        every { this@mockk.get(any()) } returns "12.5"
    }
    private val fillCosts = mockk<GetTankFillCostEstimatesUseCase>()
    private val estimate = EstimateRouteFuelUseCase(listVehicles, efficiency, fillCosts)

    @Test
    fun `fuel uses the saved consumption and the published price`() = runTest {
        givenPrice(gasolineAt620())

        val fuel = estimate(100_000.0)

        assertEquals(4_960L, fuel?.centavos)
        assertEquals("12.5", fuel?.kmPerLitre)
        assertEquals("Curitiba", fuel?.municipality)
    }

    @Test
    fun `the car's own table answers when nothing was measured`() = runTest {
        givenPrice(gasolineAt620())
        every { efficiency.get(any()) } returns null
        every { vehicle.consumption } returns VehicleConsumption(
            ethanol = RoadEfficiency(83, 102),
            gasoline = RoadEfficiency(121, 147),
        )

        val trip = estimate(100_000.0)
        assertEquals("14.7", trip?.kmPerLitre)
        assertEquals(RouteFuelBasis.HIGHWAY, trip?.basis)
        assertEquals("12.1" to "14.7", trip?.cityKmPerLitre to trip?.highwayKmPerLitre)
        // 100 km / 14.7 km/l x R$ 6.20
        assertEquals(4_218L, trip?.centavos)

        val errand = estimate(30_000.0)
        assertEquals("12.1", errand?.kmPerLitre)
        assertEquals(RouteFuelBasis.CITY, errand?.basis)
    }

    @Test
    fun `one published road answers for the other and a measured value wins`() = runTest {
        givenPrice(gasolineAt620())
        every { vehicle.consumption } returns VehicleConsumption(gasoline = RoadEfficiency(121, null))
        assertEquals("12.5" to RouteFuelBasis.MEASURED, estimate(100_000.0)?.let { it.kmPerLitre to it.basis })

        every { efficiency.get(any()) } returns null
        assertEquals("12.1" to RouteFuelBasis.CITY, estimate(100_000.0)?.let { it.kmPerLitre to it.basis })

        // The table has ethanol only, and the car runs on gasoline.
        every { vehicle.consumption } returns VehicleConsumption(ethanol = RoadEfficiency(83, 102))
        assertNull(estimate(100_000.0))
    }

    @Test
    fun `a missing fact keeps the fuel unknown`() = runTest {
        givenPrice(null)
        assertNull(estimate(100_000.0))
        assertNull(estimate(Double.NaN))

        coEvery { fillCosts(any(), any(), any(), any()) } throws DomainException("Preferred state is not set")
        assertNull(estimate(100_000.0))

        every { efficiency.get(any()) } returns null
        assertNull(estimate(100_000.0))
        every { efficiency.get(any()) } returns "zero"
        assertNull(estimate(100_000.0))
    }

    private fun gasolineAt620() = TankFillCostEstimate(
        vehicleId = vehicle.id,
        displayName = "Carro",
        tankCapacity = mockk<TankCapacity>(),
        fuelProduct = FuelProduct.GASOLINE_REGULAR,
        unitPrice = PriceAmount.of("6.20"),
        totalCost = PriceAmount.of("310.00"),
        unitPriceSource = TankFillCostUnitPriceSource.AVERAGE_MINIMUM,
    )

    private fun givenPrice(price: TankFillCostEstimate?) {
        coEvery { fillCosts(any(), any(), any(), any()) } returns TankFillCostEstimatesResult(
            surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
            state = BrazilianState.PARANA,
            municipality = "Curitiba",
            items = listOf(VehicleTankFillCostEstimate(vehicle, price)),
        )
    }
}
