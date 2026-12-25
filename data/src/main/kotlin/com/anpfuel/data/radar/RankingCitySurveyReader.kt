package com.anpfuel.data.radar

import com.anpfuel.data.mapper.WireFuelMapper
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.map.MapProduct
import com.anpfuel.domain.radar.CityFuelSurvey
import com.anpfuel.domain.radar.CitySurveyReader
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.repository.PriceRankingGateway
import com.anpfuel.domain.repository.RankingQuery
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.LocalDate
import javax.inject.Inject

/** B-BR-NOTIF-11: the published ranking of one city, without a survey date: the server answers from the latest one. */
class RankingCitySurveyReader @Inject constructor(private val ranking: PriceRankingGateway) : CitySurveyReader {

    override suspend fun latest(city: FeedCity, fuel: FuelProduct): CityFuelSurvey {
        val page = ranking.rank(
            RankingQuery(
                fuel = WireFuelMapper.toWire(fuel),
                unit = MapProduct.entries.first { it.fuelProduct == fuel }.unit.wire,
                geography = "MUNICIPALITY", uf = city.state.abbreviation, ibgeCode = city.code,
                metric = "OBSERVATION_PRICE", groupBy = "STATION", sort = "ASC", limit = STATIONS,
            ),
            cursor = null,
        )
        return CityFuelSurvey(
            week = SurveyWeek.fromIsoDates(requireNotNull(page.surveyWeekStart), requireNotNull(page.surveyWeekEnd)),
            stationsWithPrice = requireNotNull(page.stationsWithPrice),
            prices = page.stations.map {
                SurveyedPrice(it.stationId, requireNotNull(it.name) { "a station without a name" }, it.amountMilliBrl, LocalDate.parse(it.collectedOn))
            },
        )
    }

    private companion object {
        const val STATIONS = 20
    }
}
