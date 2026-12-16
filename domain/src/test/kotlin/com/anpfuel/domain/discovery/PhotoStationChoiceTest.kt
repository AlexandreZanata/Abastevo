package com.anpfuel.domain.discovery

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class PhotoStationChoiceTest {
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Synthetic City")

    private fun row(
        id: Int, meters: Double, name: String = "Posto São João",
        code: String? = city.code, uf: String? = "MT", quality: StationLocationQuality = StationLocationQuality.REVIEWED,
    ) = NearbyServerStation(
        ServerStation.create(
            "00000000-0000-4000-8000-%012d".format(id), name, quality, -12.5, -55.7, null, code, uf, null,
        ),
        meters,
    )

    private data class Case(
        val description: String,
        val stations: List<NearbyServerStation>,
        val expected: NearbyServerStation?,
        val accuracy: Double = 10.0,
        val resolved: FeedCity? = null,
    )

    @Test
    fun `photo association abstains on nearby branches uncertain fixes and conflicting municipalities`() {
        val one = row(1, 24.0)
        val mapped = row(2, 55.0, quality = StationLocationQuality.OSM_MAPPED)
        val page = listOf(
            Case("one nearby and a more distant branch", listOf(one, row(20, 165.0)), one),
            Case("only a distant station", listOf(row(21, 130.0)), null),
            Case("poor accuracy", listOf(one), null, accuracy = 75.0),
            Case("a competitor may overlap", listOf(one, row(22, 108.0)), null),
            Case("single reviewed", listOf(one), one),
            Case("mapped with distant alternate", listOf(mapped, row(3, 500.0)), mapped),
            Case("duplicate UUID", listOf(one, one), one),
            Case("accent variants", listOf(one, row(4, 27.0, "POSTO SAO JOAO")), null),
            Case("branches", listOf(one, row(5, 42.0, "São João II")), null),
            Case("municipal border", listOf(one, row(6, 50.0, code = "5107925")), null),
            Case("same city name in another state", listOf(one), null, resolved = city.copy(code = "3550308", state = BrazilianState.SAO_PAULO)),
            Case("wrong state", listOf(row(7, 29.0, uf = "SP")), null),
            Case("missing code", listOf(row(8, 28.0, code = null)), null),
            Case("uncertain fix", listOf(one), null, accuracy = 300.0),
            Case("outside radius", listOf(row(10, 300.0)), null),
            Case("centroid", listOf(row(11, 15.0, quality = StationLocationQuality.CITY_CENTROID)), null),
        )
        val mistakes = page.filter { case ->
            val suggestion = DeviceProximityRule.photoChoices(case.stations, case.accuracy, case.resolved ?: city).suggestion
            suggestion != case.expected
        }
        assertEquals(emptyList<String>(), mistakes.map { it.description })
    }

    @Test
    fun `accent insensitive search keeps distinct branches within the selected municipality and UF`() {
        val rows = listOf(row(1, 28.0), row(2, 45.0, "POSTO SAO JOAO II"), row(3, 30.0, uf = "SP"), row(4, 31.0, code = "5107925"))
        assertEquals(rows.take(2).map { it.station }, DeviceProximityRule.photoSearch(rows, city, "sao joão"))
        assertEquals(null, DeviceProximityRule.photoChoices(rows.take(1), Double.NaN, city).suggestion)
        assertEquals(null, DeviceProximityRule.photoChoices(rows.take(1), 10.0, null).suggestion)
    }
}
