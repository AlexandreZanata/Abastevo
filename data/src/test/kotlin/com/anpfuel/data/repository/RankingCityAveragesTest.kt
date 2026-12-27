package com.anpfuel.data.repository

import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.repository.MunicipalityIbgeLookup
import com.anpfuel.domain.repository.PriceRankingGateway
import com.anpfuel.domain.repository.RankingArea
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.repository.RankingQuery
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.IOException

/** B-BR-APP-SURVEY-07 */
class RankingCityAveragesTest {

    private val week = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
    private val asked = mutableListOf<RankingQuery>()
    private var answer: (RankingQuery) -> RankingPage = { page(area()) }

    private val cities = object : MunicipalityIbgeLookup {
        override suspend fun lookup(stateAbbrev: String, normalizedName: String) =
            "3550308".takeIf { stateAbbrev == "SP" && normalizedName.uppercase() == "SAO PAULO" }

        override suspend fun lookupAnywhere(normalizedName: String): String? = null
    }
    private val averages = RankingCityAverages(
        object : PriceRankingGateway {
            override suspend fun rank(query: RankingQuery, cursor: String?): RankingPage {
                asked += query
                return answer(query)
            }
        },
        cities,
    )

    private suspend fun read(city: String = "São Paulo"): List<AveragePrice> = averages.of(week, BrazilianState.SAO_PAULO, city)

    @Test
    fun theAveragesOfTheCityComeWithTheirWeek() = runTest {
        answer = { if (it.fuel == "CNG") page() else page(area()) }

        val prices = read()

        assertEquals(FuelProduct.entries.filter { it != FuelProduct.CNG }, prices.map { it.fuelProduct })
        assertEquals(listOf(week), prices.map { it.surveyWeek }.distinct())
        with(prices.first()) {
            // 18,695 / 3 = 6,231.67 thousandths.
            assertEquals(listOf("6.23", "5.99", "6.49").map(PriceAmount::of), listOf(average, minimum, maximum))
            assertEquals(3, stationCount)
        }
        assertEquals(FuelProduct.entries.size, asked.size)
        assertEquals(
            listOf("MUNICIPALITY", "SP", "3550308", "AREA_MEAN", "MUNICIPALITY"),
            asked.first().run { listOf(geography, uf, ibgeCode, metric, groupBy) },
        )
    }

    @Test
    fun aServerWithoutTheWeekIsAskedOnce() = runTest {
        answer = { page(area(), start = "2026-06-07", end = "2026-06-13") }

        assertTrue(read().isEmpty())
        assertEquals(1, asked.size)
    }

    @Test
    fun aRowOfAnotherCityOrWeekIsNotShown() = runTest {
        answer = { query ->
            when (query.fuel) {
                "ETHANOL" -> page(area(city = "3509502"))
                "DIESEL_S10" -> page(area(), start = "2026-06-21", end = "2026-06-27")
                else -> page(area())
            }
        }

        assertEquals(
            FuelProduct.entries - setOf(FuelProduct.ETHANOL, FuelProduct.DIESEL_S10),
            read().map { it.fuelProduct },
        )
    }

    @Test
    fun aFailureOrAnUnknownCityLeavesTheScreenAsItIs() = runTest {
        assertTrue(read("Cidade Inventada").isEmpty())
        assertTrue(asked.isEmpty())

        answer = { throw IOException("offline") }
        assertTrue(read().isEmpty())
    }

    private fun page(vararg areas: RankingArea, start: String = "2026-06-14", end: String = "2026-06-20") =
        RankingPage(emptyList(), areas.toList(), null, "revision", "2026-06-23T00:00:00Z", start, end)

    private fun area(city: String = "3550308") =
        RankingArea("MUNICIPALITY", "SP", city, "18695", "3", 5_990, 6_490, 500, 3)
}
