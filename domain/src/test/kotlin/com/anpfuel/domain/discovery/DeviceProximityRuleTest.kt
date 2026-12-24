package com.anpfuel.domain.discovery

import com.anpfuel.domain.valueobject.BrazilianState
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-LOC-01 and B-BR-LOC-02: what nearby stations say about where the device is. */
class DeviceProximityRuleTest {

    private var nextId = 0

    private fun nearby(
        distanceMeters: Double,
        quality: StationLocationQuality = StationLocationQuality.REVIEWED,
        municipalityCode: String? = "5107925",
        state: String? = "MT",
        withPoint: Boolean = true,
        latitude: Double = -12.5,
    ): NearbyServerStation {
        nextId += 1
        return NearbyServerStation(
            station = ServerStation.create(
                stationId = "00000000-0000-4000-8000-%012d".format(nextId),
                displayName = "Posto $nextId",
                locationQuality = quality,
                latitude = if (withPoint) latitude else null,
                longitude = if (withPoint) -55.7 else null,
                cnpjNormalized = null,
                municipalityCode = municipalityCode,
                state = state,
                currentRevisionId = null,
            ),
            distanceMeters = distanceMeters,
        )
    }

    @Test
    fun `pre-selects the nearest pinned station within the pre-selection radius`() {
        val far = nearby(180.0)
        val near = nearby(35.0)

        assertEquals(near, DeviceProximityRule.preselectable(listOf(far, near)))
    }

    @Test
    fun `pre-selects nothing when the nearest station is beyond the radius`() {
        assertNull(DeviceProximityRule.preselectable(listOf(nearby(DeviceProximityRule.PRESELECT_MAX_METERS + 1))))
    }

    @Test
    fun `accepts a station exactly at the radius`() {
        val edge = nearby(DeviceProximityRule.PRESELECT_MAX_METERS)

        assertEquals(edge, DeviceProximityRule.preselectable(listOf(edge)))
    }

    @Test
    fun `never pre-selects a station without a real pin`() {
        val centroid = nearby(10.0, quality = StationLocationQuality.CITY_CENTROID)
        val unknown = nearby(12.0, quality = StationLocationQuality.UNKNOWN)
        val pinned = nearby(90.0, quality = StationLocationQuality.ADDRESS_POINT)

        assertEquals(pinned, DeviceProximityRule.preselectable(listOf(centroid, unknown, pinned)))
        assertNull(DeviceProximityRule.preselectable(listOf(centroid, unknown)))
    }

    @Test
    fun `ignores negative or non-finite distances`() {
        assertNull(DeviceProximityRule.preselectable(listOf(nearby(-1.0), nearby(Double.NaN))))
    }

    @Test
    fun `municipality comes from the nearest station that names one`() {
        val unnamed = nearby(20.0, municipalityCode = null)
        val nearest = nearby(400.0, municipalityCode = "5107925", state = "MT")
        val other = nearby(900.0, municipalityCode = "5103403", state = "MT")

        assertEquals(
            StationMunicipality("5107925", BrazilianState.MATO_GROSSO),
            DeviceProximityRule.municipalityOf(listOf(other, unnamed, nearest)),
        )
    }

    @Test
    fun `municipality ignores malformed codes and unknown states`() {
        val malformed = nearby(10.0, municipalityCode = "51079")
        val badState = nearby(20.0, state = "XX")
        val valid = nearby(30.0, municipalityCode = "3550308", state = "SP")

        assertEquals(
            StationMunicipality("3550308", BrazilianState.SAO_PAULO),
            DeviceProximityRule.municipalityOf(listOf(malformed, badState, valid)),
        )
    }

    @Test
    fun `municipality is unknown when every station is beyond the city radius`() {
        assertNull(DeviceProximityRule.municipalityOf(listOf(nearby(DeviceProximityRule.CITY_MAX_METERS + 1))))
        assertNull(DeviceProximityRule.municipalityOf(emptyList()))
    }

    @Test
    fun `municipality may come from a station without a precise pin`() {
        val centroid = nearby(500.0, quality = StationLocationQuality.CITY_CENTROID, municipalityCode = "5107925")

        assertEquals(
            StationMunicipality("5107925", BrazilianState.MATO_GROSSO),
            DeviceProximityRule.municipalityOf(listOf(centroid)),
        )
    }

    private fun page(vararg rows: Pair<Double, String>): List<NearbyServerStation> =
        rows.mapIndexed { index, (distance, code) ->
            nearby(
                distance,
                quality = StationLocationQuality.ANP_REPORTED,
                municipalityCode = code,
                state = if (code.startsWith("52")) "GO" else if (code.startsWith("32")) "ES" else "SP",
                latitude = -23.5 - index / 1_000.0,
            )
        }

    private fun cityOf(stations: List<NearbyServerStation>) = DeviceProximityRule.municipalityOf(stations)?.ibgeCode

    @Test
    fun `stations of other cities misplaced in the centre do not name the city`() {
        // Real pages of 2026-12-24: Praca da Se, with Ribeirao Preto and Cariacica first, and Goiania, with Limeira first.
        val se = page(
            240.0 to "3543402", 392.0 to "3201308", 501.0 to "3550308", 507.0 to "3550308", 535.0 to "3550308",
            657.0 to "3550308", 719.0 to "3550308", 767.0 to "3550308", 870.0 to "3550308", 1_097.0 to "3550308",
        )
        val goiania = page(164.0 to "3526902", 231.0 to "5208707", 266.0 to "5208707", 299.0 to "5208707")

        assertEquals("3550308", cityOf(se))
        assertEquals("3550308", cityOf(se.reversed()))
        assertEquals("5208707", cityOf(goiania))
    }

    @Test
    fun `a city with a second station in the page keeps its name beside a larger one`() {
        val border = page(
            30.0 to "3552809", 276.0 to "3550308", 536.0 to "3550308", 564.0 to "3552809", 758.0 to "3550308",
            784.0 to "3550308", 900.0 to "3550308",
        )

        assertEquals("3552809", cityOf(border))
    }

    @Test
    fun `the only station of a small town names it while the larger city is farther than 3 km`() {
        val radius = DeviceProximityRule.STRAY_CONTRADICTION_METERS
        val town = 300.0 to "3556206"

        assertEquals("3556206", cityOf(page(town, 5_000.0 to "3550308", 5_100.0 to "3550308", 5_200.0 to "3550308")))
        assertEquals("3556206", cityOf(page(town, 900.0 to "3550308", radius to "3550308", radius + 1 to "3550308")))
        assertEquals("3550308", cityOf(page(town, 900.0 to "3550308", 950.0 to "3550308", radius to "3550308")))
    }

    @Test
    fun `stations on the same coordinates count once`() {
        val city = page(700.0 to "3550308", 800.0 to "3550308", 900.0 to "3550308")
        val twins = listOf(nearby(10.0, municipalityCode = "3543402", state = "SP"), nearby(10.0, municipalityCode = "3543402", state = "SP"))
        val sameSpot = List(3) { nearby(700.0, municipalityCode = "3550308", state = "SP", latitude = -23.0) }

        assertEquals("3550308", cityOf(twins + city))
        assertEquals("3543402", cityOf(twins.take(1) + sameSpot))
    }

    @Test
    fun `the nearest station names the city when nothing contradicts it`() {
        assertEquals("3543402", cityOf(page(100.0 to "3543402", 200.0 to "3201308")))
        assertEquals("3543402", cityOf(page(100.0 to "3543402", 200.0 to "3550308", 300.0 to "3550308")))
    }
}
