package com.anpfuel.data.coins

import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import javax.inject.Inject

/**
 * Answers like a server without Abastevo Coins, so the app stays as it was.
 * It serves until the HTTP client of these routes exists.
 */
class CoinsOffGateway @Inject constructor() : CoinsGateway, CommunityMissionsGateway {
    private val off = CoinsResult.Failed(CoinsFailure.OFF)

    override suspend fun wallet(owner: String) = off
    override suspend fun ledger(owner: String, before: Long?) = off
    override suspend fun join(owner: String, installationId: String, termsVersion: String) = off
    override suspend fun leave(owner: String) = off
    override suspend fun showGuardian(owner: String, show: Boolean) = off
    override suspend fun redeem(owner: String, offerId: String, operationId: String) = off
    override suspend fun missions(query: MissionQuery) = off
    override suspend fun goal(city: FeedCity) = off
    override suspend fun monthlyRanking(area: DriverRanking) = off
    override suspend fun guardian(stationId: String) = off
    override suspend fun standing(owner: String, city: FeedCity) = off
}
