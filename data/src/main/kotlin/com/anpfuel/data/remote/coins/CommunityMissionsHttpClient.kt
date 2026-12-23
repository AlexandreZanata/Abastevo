package com.anpfuel.data.remote.coins

import com.anpfuel.data.remote.coins.CoinsHttpClient.Companion.read
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import java.math.BigDecimal
import java.math.RoundingMode

/**
 * Community reads of docs/product/community/coins.md. All but the own standing
 * are anonymous. The contract takes the position of the missions only in the
 * query, like the nearby read of stations. It is sent only for
 * [MissionQuery.Near], rounded to about ten metres, and kept nowhere.
 */
class CommunityMissionsHttpClient internal constructor(
    private val http: CoinsHttp,
    private val proofs: CoinsOwnerProofs,
) : CommunityMissionsGateway {
    override suspend fun missions(query: MissionQuery): CoinsResult<MissionList> = coinsResult {
        val place = when (query) {
            is MissionQuery.Near -> mapOf("lat" to rounded(query.latitude), "lon" to rounded(query.longitude), "radius_m" to RADIUS_METERS)
            is MissionQuery.InCity -> cityQuery(query.city)
        }
        CoinsJson.missions(http.get("/v1/community/missions", place + ("limit" to "${CoinsJson.MAX_MISSIONS}")), near = query is MissionQuery.Near)
    }

    override suspend fun goal(city: FeedCity): CoinsResult<CityGoal?> =
        coinsResult { CoinsJson.goal(http.get("/v1/community/goal", cityQuery(city)), city) }

    override suspend fun monthlyRanking(area: DriverRanking): CoinsResult<MonthlyRanking> = coinsResult {
        val query = listOfNotNull(area.stateCode?.let { "state" to it }, area.cityCode?.let { "municipality_code" to it }, "limit" to "${DriverRanking.LIMIT}")
        // An older server takes "monthly" for the alias of a driver, who has no query, and answers 400.
        CoinsJson.ranking(http.get("/v1/community/drivers/monthly", query.toMap(), older = setOf(400)), DriverRanking.LIMIT)
    }

    override suspend fun guardian(stationId: String): CoinsResult<StationGuardian?> = coinsResult {
        // A station outside the directory of the server has no guardian there.
        if (STATION.matches(stationId)) CoinsJson.guardian(http.get("/v1/stations/$stationId/guardian")) else null
    }

    override suspend fun standing(owner: String, city: FeedCity): CoinsResult<OwnStanding> = CoinsHttpClient.ownedResult(proofs, owner) {
        proofs.read(owner) { body ->
            cityQuery(city).forEach { (name, value) -> body.put(name, value) }
            CoinsJson.standing(http.post("/v1/community/drivers/standing", body))
        }
    }

    private fun cityQuery(city: FeedCity) = mapOf("state" to city.state.abbreviation, "municipality_code" to city.code)

    private fun rounded(degrees: Double): String = BigDecimal(degrees).setScale(4, RoundingMode.HALF_EVEN).toPlainString()

    private companion object {
        /** The widest search of the contract: the nearest station comes first anyway. */
        const val RADIUS_METERS = "15000"
        val STATION = Regex("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}")
    }
}
