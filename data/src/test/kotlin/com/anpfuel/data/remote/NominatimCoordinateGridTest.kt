package com.anpfuel.data.remote

import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.cos
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class NominatimCoordinateGridTest {

    @Test
    fun snapsToTheNearestGridLine() {
        assertEquals("-25.42", NominatimCoordinateGrid.snap(-25.4284))
        assertEquals("-49.28", NominatimCoordinateGrid.snap(-49.2733))
        assertEquals("-12.54", NominatimCoordinateGrid.snap(-12.5449))
        assertEquals("-55.72", NominatimCoordinateGrid.snap(-55.7211))
        assertEquals("5.26", NominatimCoordinateGrid.snap(5.2611))
    }

    @Test
    fun writesZeroWithoutASign() {
        assertEquals("0.00", NominatimCoordinateGrid.snap(-0.004))
        assertEquals("0.00", NominatimCoordinateGrid.snap(0.009))
    }

    @Test
    fun pointsInTheSameCellBecomeTheSameValue() {
        val samples = listOf(-23.5505, -23.5421, -23.5599)
        assertEquals(setOf("-23.56", "-23.54"), samples.map(NominatimCoordinateGrid::snap).toSet())
        assertEquals(NominatimCoordinateGrid.snap(-23.5505), NominatimCoordinateGrid.snap(-23.5599))
    }

    @Test
    fun movesAPointByAtMostHalfAStep() {
        var value = -34.0
        while (value <= 6.0) {
            val snapped = NominatimCoordinateGrid.snap(value).toDouble()
            assertTrue(abs(snapped - value) <= NominatimCoordinateGrid.STEP_DEGREES / 2 + 1e-9, "value $value")
            value += 0.0037
        }
    }

    @Test
    fun everyCellInBrazilCoversAtLeastThreeSquareKilometres() {
        // Google Play counts a position as approximate when it only places the
        // user in an area of 3 km² or more. Brazil spans about 5.3° N to 33.8° S.
        val kmPerDegree = 111.32
        val southernmostLatitude = 33.8 * PI / 180
        val cellKm2 = (NominatimCoordinateGrid.STEP_DEGREES * kmPerDegree) *
            (NominatimCoordinateGrid.STEP_DEGREES * kmPerDegree * cos(southernmostLatitude))
        assertTrue(cellKm2 >= 3.0, "cell is $cellKm2 km²")
    }

    @Test
    fun refusesValuesThatAreNotFinite() {
        assertThrows(IllegalArgumentException::class.java) { NominatimCoordinateGrid.snap(Double.NaN) }
        assertThrows(IllegalArgumentException::class.java) { NominatimCoordinateGrid.snap(Double.POSITIVE_INFINITY) }
    }
}
