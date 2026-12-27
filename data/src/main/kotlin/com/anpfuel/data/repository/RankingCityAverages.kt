package com.anpfuel.data.repository

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.map.MapProduct
import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.repository.MunicipalityIbgeLookup
import com.anpfuel.domain.repository.PriceRankingGateway
import com.anpfuel.domain.repository.PublishedCityAverages
import com.anpfuel.domain.repository.RankingArea
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.repository.RankingQuery
import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.math.BigDecimal
import java.math.RoundingMode
import javax.inject.Inject

/**
 * Reads the published price ranking, one request per fuel. The first answer tells which survey the server has, so a
 * server without the week costs one request.
 */
class RankingCityAverages @Inject constructor(
    private val ranking: PriceRankingGateway,
    private val cities: MunicipalityIbgeLookup,
) : PublishedCityAverages {

    override suspend fun of(week: SurveyWeek, state: BrazilianState, municipality: String): List<AveragePrice> = try {
        val city = cities.lookup(state.abbreviation, MunicipalitySearchTextNormalizer.normalize(municipality))
        if (city == null) emptyList() else read(week, state, municipality, city)
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        // The last good week of the phone is on the screen anyway.
        emptyList()
    }

    private suspend fun read(week: SurveyWeek, state: BrazilianState, municipality: String, city: String) = coroutineScope {
        val fuels = FuelProduct.entries
        val first = page(fuels.first(), state, city)
        if (!first.isOf(week)) return@coroutineScope emptyList()
        val pages = listOf(first) + fuels.drop(1).map { fuel -> async { page(fuel, state, city) } }.awaitAll()
        fuels.zip(pages).mapNotNull { (fuel, page) ->
            val area = page.areas.singleOrNull { page.isOf(week) && it.ibgeCode == city } ?: return@mapNotNull null
            AveragePrice.create(
                priceSurveyId = DomainId.forSurveyWeek(week),
                surveyWeek = week,
                state = state,
                municipality = municipality,
                fuelProduct = fuel,
                stationCount = area.observations.toInt(),
                average = area.mean(),
                minimum = amount(area.minMilliBrl),
                maximum = amount(area.maxMilliBrl),
            )
        }
    }

    private suspend fun page(fuel: FuelProduct, state: BrazilianState, city: String): RankingPage = ranking.rank(
        RankingQuery(
            fuel = WireFuelMapper.toWire(fuel),
            unit = MapProduct.entries.first { it.fuelProduct == fuel }.unit.wire,
            geography = "MUNICIPALITY", uf = state.abbreviation, ibgeCode = city,
            metric = "AREA_MEAN", groupBy = "MUNICIPALITY", sort = "ASC", limit = 1,
        ),
        cursor = null,
    )

    private fun RankingPage.isOf(week: SurveyWeek) =
        surveyWeekStart == week.startDate.toString() && surveyWeekEnd == week.endDate.toString()

    private fun RankingArea.mean() =
        PriceAmount.of(BigDecimal(meanNumerator).movePointLeft(3).divide(BigDecimal(meanDenominator), 2, RoundingMode.HALF_UP))

    private fun amount(milliBrl: Long) = PriceAmount.of(BigDecimal.valueOf(milliBrl, 3))
}
