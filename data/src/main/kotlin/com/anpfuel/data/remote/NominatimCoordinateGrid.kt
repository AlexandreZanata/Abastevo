package com.anpfuel.data.remote

import java.math.BigDecimal

/**
 * BR-021 / ADR-003: the public Nominatim service only ever receives an
 * approximate position. Each coordinate is snapped to a 0.02° grid, so the
 * point moves by at most 0.01° on each axis (about 1.1 km) and every cell
 * covers at least 3 km² anywhere in Brazil, Google Play's floor for
 * approximate location. The same grid keys the local reverse-geocode cache.
 */
object NominatimCoordinateGrid {

    const val STEP_DEGREES = 0.02
    private val STEP = BigDecimal("0.02")

    /** The grid line nearest to [value], written with two decimals ("-25.42"). */
    fun snap(value: Double): String {
        require(value.isFinite()) { "coordinate must be finite" }
        val steps = Math.round(value / STEP_DEGREES)
        return BigDecimal.valueOf(steps).multiply(STEP).setScale(2).toPlainString()
    }
}
