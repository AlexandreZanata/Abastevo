package com.anpfuel.data.radar

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.radar.CityFuelSurvey
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.repository.PriceRankingGateway
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.repository.RankingQuery
import com.anpfuel.domain.repository.RankingStation
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-NOTIF-11: the latest ANP survey of one city and fuel, by the published ranking. */
class RankingCitySurveyReaderTest {
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val station = RankingStation("7b0e2a54-0000-4000-8000-000000000001", 5_490, "2026-12-15", "MT", "5103403", "Posto Alfa")
    private val page = RankingPage(
        listOf(station), emptyList(), null, "revision", "2026-12-24T12:00:00Z",
        surveyWeekStart = "2026-12-13", surveyWeekEnd = "2026-12-19", stationsWithPrice = 31,
    )
    private val asked = mutableListOf<RankingQuery>()

    private fun reader(answer: RankingPage) = RankingCitySurveyReader(
        object : PriceRankingGateway {
            override suspend fun rank(query: RankingQuery, cursor: String?): RankingPage {
                assertEquals(null, cursor)
                asked += query
                return answer
            }
        },
    )

    @Test
    fun `asks for the cheapest stations of the city in the unit of the fuel`() = runTest {
        FuelProduct.entries.forEach { reader(page).latest(city, it) }

        assertEquals(
            RankingQuery(
                fuel = "ETHANOL", unit = "L", geography = "MUNICIPALITY", uf = "MT", ibgeCode = "5103403",
                metric = "OBSERVATION_PRICE", groupBy = "STATION", sort = "ASC", limit = 20,
            ),
            asked.first(),
        )
        assertEquals(
            mapOf(
                "ETHANOL" to "L", "GASOLINE_REGULAR" to "L", "GASOLINE_ADDITIVED" to "L", "DIESEL_S500" to "L", "DIESEL_S10" to "L",
                "CNG" to "M3", "LPG_P13" to "KG_13", "GASOLINE_PREMIUM_GRADE" to "L",
            ),
            asked.associate { it.fuel to it.unit },
        )
    }

    @Test
    fun `gives the survey, its coverage and the named stations`() = runTest {
        val week = SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19")
        assertEquals(
            CityFuelSurvey(week, 31, listOf(SurveyedPrice(station.stationId, "Posto Alfa", 5_490, LocalDate.parse("2026-12-15")))),
            reader(page).latest(city, FuelProduct.GASOLINE_REGULAR),
        )
        assertEquals(
            CityFuelSurvey(week, 0, emptyList()),
            reader(page.copy(stations = emptyList(), stationsWithPrice = 0)).latest(city, FuelProduct.CNG),
        )
    }

    @Test
    fun `an answer without names, survey or coverage is a failure`() = runTest {
        listOf(
            page.copy(stations = listOf(station, station.copy(name = null))),
            page.copy(surveyWeekStart = null),
            page.copy(surveyWeekEnd = null),
            page.copy(surveyWeekEnd = "2026-12-01"),
            page.copy(stationsWithPrice = null),
        ).forEach { answer -> assertThrows<Exception> { reader(answer).latest(city, FuelProduct.CNG) } }
    }
}
