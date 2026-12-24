package com.anpfuel.application.usecase.coins

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.DeviceLocation
import java.time.Duration
import java.time.Instant

/**
 * Missions, city goal, monthly ranking and own standing. Keep one instance
 * per process: the "price sent" screen compares what was read before the send,
 * and a station sent a moment ago stops being a mission. A position is used
 * for one request and never kept.
 */
class CommunityMissions(
    private val gateway: CommunityMissionsGateway,
    private val sessions: AuthSessionStore,
    private val clock: () -> Instant = Instant::now,
) {
    /** [cityCode] is null for a list around a position. */
    private data class Read(val at: Instant, val cityCode: String?, val list: MissionList)

    /** [coins] is null when nothing was told about the visit. */
    private data class Sent(val at: Instant, val coins: SentCoins?)

    private val lock = Any()
    private var read: Read? = null
    private val sentStations = mutableMapOf<String, Sent>()
    private var lastSent: SentStation? = null

    /** Near [position] when there is one, else in the chosen [city]; null when there is neither. */
    suspend fun missions(position: DeviceLocation?, city: FeedCity?): CoinsResult<MissionList>? {
        val query = position?.let { MissionQuery.Near(it.latitude, it.longitude) } ?: city?.let(MissionQuery::InCity) ?: return null
        val answer = gateway.missions(query)
        if (answer is CoinsResult.Ok) synchronized(lock) { read = Read(clock(), city?.code.takeIf { position == null }, answer.value) }
        return answer
    }

    /**
     * The last missions while they still tell the truth about a station. Read
     * them again when a contribution opens: another driver may have been there.
     */
    fun recentMissions(): MissionList? = recent()?.list

    /** Same, only when the list belongs to a person who chose [city]: the one of the city itself, or one around the phone. */
    fun recentMissions(city: FeedCity?): MissionList? = recent()?.takeIf { it.cityCode == null || it.cityCode == city?.code }?.list

    private fun recent(): Read? =
        synchronized(lock) { read?.takeIf { Duration.between(it.at, clock()) in Duration.ZERO..MISSIONS_VALID } }

    /** A price of this phone was accepted for the station. */
    fun markSent(stationId: String) = synchronized(lock) { sentStations[stationId] = Sent(clock(), null) }

    /** Same, with what the "price sent" screen told the person about the visit. */
    fun markSent(station: SentStation) = synchronized(lock) {
        lastSent = station
        sentStations[station.stationId] = Sent(clock(), station.coins)
    }

    /** The last station sent, while it is still one of [sent]. */
    fun lastSent(stationId: String): SentStation? =
        synchronized(lock) { lastSent?.takeIf { it.stationId == stationId && stationId in sent() } }

    /** Stations sent just now, which the server may still list. */
    fun sent(): Set<String> = synchronized(lock) {
        val now = clock()
        sentStations.values.removeAll { Duration.between(it.at, now) > SENT_VALID }
        sentStations.keys.toSet()
    }

    /** Those of [sent] whose visit earns nothing, as the person was told; they take no place of the day (B-BR-COIN-09). */
    fun unpaid(): Set<String> = synchronized(lock) {
        sent().filterTo(mutableSetOf()) { sentStations[it]?.coins is SentCoins.None }
    }

    suspend fun goal(city: FeedCity): CoinsResult<CityGoal?> = gateway.goal(city)

    suspend fun monthlyRanking(area: DriverRanking): CoinsResult<MonthlyRanking> = gateway.monthlyRanking(area)

    suspend fun guardian(stationId: String): CoinsResult<StationGuardian?> = gateway.guardian(stationId)

    suspend fun standing(city: FeedCity): CoinsResult<OwnStanding> {
        val owner = owner() ?: return CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
        val answer = gateway.standing(owner, city)
        return if (owner() == owner) answer else CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
    }

    private fun owner(): String? = sessions.load()?.accountId?.takeIf { it.isNotBlank() }

    companion object {
        val MISSIONS_VALID: Duration = MissionList.VALID
        val SENT_VALID: Duration = Duration.ofHours(1)
    }
}
