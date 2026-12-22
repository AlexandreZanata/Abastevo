package com.anpfuel.app.ui.roadcost

import com.anpfuel.application.port.TripPlan
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.TripConsumption
import com.anpfuel.domain.roadcost.TripEnergy
import com.anpfuel.domain.roadcost.TripExtras
import java.math.BigDecimal
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class TripPlanInputTest {
    private val plan = TripPlan(highwayConsumption = "12,4", price = "6,199")

    private fun valid(plan: TripPlan) = (plan.read() as TripPlanReading.Valid).values
    private fun invalid(plan: TripPlan) = (plan.read() as TripPlanReading.Invalid).fields

    @Test
    fun `decimals follow the separators people type`() {
        assertEquals(BigDecimal("12.4"), parseDecimal("12,4", 2))
        assertEquals(BigDecimal("12.4"), parseDecimal(" 12.4 ", 2))
        assertEquals(BigDecimal("1234.56"), parseDecimal("1.234,56", 2))
        assertEquals(BigDecimal("1234.56"), parseDecimal("1,234.56", 2))
        // Could be a thousand or three decimals: money refuses it instead of guessing.
        assertNull(parseDecimal("1.200", 2))
        listOf("", "-1", "1e3", "12,", ",5", "abc", "1 0").forEach { assertNull(parseDecimal(it, 3), it) }
    }

    @Test
    fun `empty optional fields add nothing`() {
        val values = valid(plan)

        assertEquals(TripConsumption(TripEnergy.GASOLINE, 124, 124), values.consumption)
        assertEquals(6_199L, values.priceMilli)
        assertEquals(TripExtras(), values.extras)
        assertEquals(1, values.people)
        assertNull(values.tankMilliUnits)
    }

    @Test
    fun `typed values keep their precision`() {
        val values = valid(
            plan.copy(cityConsumption = "9", cityShare = "30", margin = "10", tank = "50,5", food = "1.250,90", people = "4"),
        )

        assertEquals(TripConsumption(TripEnergy.GASOLINE, 90, 124), values.consumption)
        assertEquals(30, values.citySharePercent)
        assertEquals(10, values.marginPercent)
        assertEquals(50_500L, values.tankMilliUnits)
        assertEquals(125_090L, values.extras.food)
        assertEquals(4, values.people)
    }

    @Test
    fun `what cannot be read is pointed out`() {
        assertEquals(setOf(TripField.HIGHWAY_CONSUMPTION, TripField.PRICE), invalid(TripPlan()))
        assertEquals(setOf(TripField.CITY_CONSUMPTION), invalid(plan.copy(cityShare = "10")))
        assertEquals(
            setOf(TripField.CITY_SHARE, TripField.MARGIN, TripField.PEOPLE, TripField.PARKING, TripField.TANK),
            invalid(plan.copy(cityShare = "101", margin = "1,5", people = "0", parking = "x", tank = "0", cityConsumption = "9")),
        )
        assertEquals(setOf(TripField.PRICE), invalid(plan.copy(price = "0")))
    }

    @Test
    fun `a trip only in the city needs only that consumption`() {
        val values = valid(TripPlan(cityConsumption = "8", cityShare = "100", price = "4"))

        assertEquals(TripConsumption(TripEnergy.GASOLINE, 80, 80), values.consumption)
    }

    @Test
    fun `cities are found without accents and by the start first`() {
        val search = CitySearch(
            listOf(RoadCity("1", "Nova São Paulo", "XX"), RoadCity("2", "São Paulo", "SP"), RoadCity("3", "Curitiba", "PR")),
        )

        assertEquals(listOf("2", "1"), search.find("sao pa").map { it.ibge })
        assertEquals(emptyList<String>(), search.find("rio").map { it.ibge })
        assertEquals(3, search.find(" ").size)
    }
}
