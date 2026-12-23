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
    private data class Read(val at: Instant, val list: MissionList)

    private val lock = Any()
    private var read: Read? = null
    private val sentAt = mutableMapOf<String, Instant>()
    private var lastSent: SentStation? = null

    /** Near [position] when there is one, else in the chosen [city]; null when there is neither. */
    suspend fun missions(position: DeviceLocation?, city: FeedCity?): CoinsResult<MissionList>? {
        val query = position?.let { MissionQuery.Near(it.latitude, it.longitude) } ?: city?.let(MissionQuery::InCity) ?: return null
        val answer = gateway.missions(query)
        if (answer is CoinsResult.Ok) synchronized(lock) { read = Read(clock(), answer.value) }
        return answer
    }

    /**
     * The last missions while they still tell the truth about a station. Read
     * them again when a contribution opens: another driver may have been there.
     */
    fun recentMissions(): MissionList? =
        synchronized(lock) { read?.takeIf { Duration.between(it.at, clock()) in Duration.ZERO..MISSIONS_VALID }?.list }

    /** A price of this phone was accepted for the station. */
    fun markSent(stationId: String) = synchronized(lock) { sentAt[stationId] = clock() }

    /** Same, with what the "price sent" screen told the person about the visit. */
    fun markSent(station: SentStation) = synchronized(lock) {
        lastSent = station
        markSent(station.stationId)
    }

    /** The last station sent, while it is still one of [sent]. */
    fun lastSent(stationId: String): SentStation? =
        synchronized(lock) { lastSent?.takeIf { it.stationId == stationId && stationId in sent() } }

    /** Stations sent just now, which the server may still list. */
    fun sent(): Set<String> = synchronized(lock) {
        val now = clock()
        sentAt.values.removeAll { Duration.between(it, now) > SENT_VALID }
        sentAt.keys.toSet()
    }

    suspend fun goal(city: FeedCity): CoinsResult<CityGoal> = gateway.goal(city)

    suspend fun monthlyRanking(area: DriverRanking): CoinsResult<MonthlyRanking> = gateway.monthlyRanking(area)

    suspend fun guardian(stationId: String): CoinsResult<StationGuardian?> = gateway.guardian(stationId)

    suspend fun standing(city: FeedCity): CoinsResult<OwnStanding> {
        val owner = owner() ?: return CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
        val answer = gateway.standing(owner, city)
        return if (owner() == owner) answer else CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED)
    }

    private fun owner(): String? = sessions.load()?.accountId?.takeIf { it.isNotBlank() }

    companion object {
        val MISSIONS_VALID: Duration = Duration.ofMinutes(10)
        val SENT_VALID: Duration = Duration.ofHours(1)
    }
}
