package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.radar.CityFuelSurvey
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.IOException
import java.time.LocalDate
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-NOTIF-11: what the latest ANP survey has for a city and a fuel, before any purchase. */
class ReadRadarCoverageUseCaseTest {
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val week = SurveyWeek.fromIsoDates("2026-12-13", "2026-12-19")
    private val cheapest = SurveyedPrice("a", "Posto A", 119_900, LocalDate.parse("2026-12-15"))

    private suspend fun coverage(answer: () -> CityFuelSurvey) =
        ReadRadarCoverageUseCase { asked, fuel ->
            assertEquals(city to FuelProduct.LPG_P13, asked to fuel)
            answer()
        }(city, FuelProduct.LPG_P13)

    @Test
    fun `says how many stations, the lowest price and the survey, or that there is none`() = runTest {
        assertEquals(
            RadarCoverage.Found(stations = 31, lowestMilliBrl = 119_900, survey = week),
            coverage { CityFuelSurvey(week, 31, listOf(cheapest, cheapest.copy(stationId = "b", amountMilliBrl = 121_000))) },
        )
        assertEquals(RadarCoverage.None, coverage { CityFuelSurvey(week, 0, emptyList()) })
    }

    @Test
    fun `an unusable answer is a failure and never an empty survey`() = runTest {
        assertEquals(RadarCoverage.Failed, coverage { throw IOException("offline") })
        assertEquals(RadarCoverage.Failed, coverage { CityFuelSurvey(week, 3, emptyList()) })
        assertThrows<CancellationException> { coverage { throw CancellationException("closed") } }
    }
}
