package com.anpfuel.app.ui.home

import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.vehicleeconomy.OfficialModel
import com.anpfuel.domain.vehicleeconomy.OwnCarVerdict
import com.anpfuel.domain.vehicleeconomy.ParityPrices
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import java.math.BigDecimal
import java.util.Locale
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-ROAD-07: which car answers, and when the 70% reference stays. */
class OwnCarParityUiModelTest {

    private val prices = ParityPrices(BigDecimal("4.32"), BigDecimal("6.00"))
    private val flex = VehicleConsumption(
        ethanol = RoadEfficiency(100, 100), gasoline = RoadEfficiency(130, 130),
        official = OfficialModel("x", "FIAT ARGO", "2026"),
    )

    private fun car(name: String, consumption: VehicleConsumption?) = TankFillCostEstimateUiModel(
        vehicleId = DomainId.generate(), displayName = name, tankCapacityLiters = 50, tankCapacityLitersLabel = "50",
        fuelProduct = FuelProduct.GASOLINE_REGULAR, totalCostFormatted = null, stationDisplayName = null,
        stationNavigationQuery = null, unitPriceSource = null, consumption = consumption,
    )

    @Test
    fun `the selected car answers with its own numbers`() {
        val argo = car("Argo", flex)
        val model = requireNotNull(OwnCarParityUiModel.from(prices, argo, listOf(argo)))

        assertEquals("Argo", model.vehicleName)
        assertEquals(flex.official, model.official)
        // 72.0% of the price against 76.9% of the km/l: the 70% rule would have said gasoline.
        assertEquals(OwnCarVerdict.ETHANOL, model.parity.verdict)
    }

    @Test
    fun `another car never answers for the selected one`() {
        assertNull(OwnCarParityUiModel.from(prices, car("Gol", null), listOf(car("Argo", flex))))
    }

    @Test
    fun `without a selected car the first complete one in the garage answers`() {
        val garage = listOf(car("Gol", null), car("Argo", flex))
        assertEquals("Argo", OwnCarParityUiModel.from(prices, null, garage)?.vehicleName)
        assertNull(OwnCarParityUiModel.from(prices, null, listOf(car("Gol", null))))
        assertNull(OwnCarParityUiModel.from(null, null, garage))
    }

    @Test
    fun `percentages show the decimal the comparison used`() {
        assertEquals("76,9%", formatParityPercent(769, Locale("pt", "BR")).replace("\u00A0", ""))
        assertEquals("70.0%", formatParityPercent(700, Locale.US))
    }
}
