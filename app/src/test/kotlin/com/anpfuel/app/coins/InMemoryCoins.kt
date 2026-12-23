package com.anpfuel.app.coins

import com.anpfuel.domain.coins.AreaStanding
import com.anpfuel.domain.coins.CityGoal
import com.anpfuel.domain.coins.CoinVisit
import com.anpfuel.domain.coins.CoinVisitReason
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsExchangeReason
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsFirstExchange
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsLimits
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsOffer
import com.anpfuel.domain.coins.CoinsPolicyV1
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.CoinsWallet
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.MissionList
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.MonthlyDriver
import com.anpfuel.domain.coins.MonthlyRanking
import com.anpfuel.domain.coins.OwnGuardianship
import com.anpfuel.domain.coins.OwnStanding
import com.anpfuel.domain.coins.StationGuardian
import com.anpfuel.domain.coins.coinDay
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.FeedCity
import java.time.Duration
import java.time.Instant
import java.time.YearMonth

/**
 * Both gateways of Abastevo Coins in memory, with the example of the approved
 * pictures, for previews and tests only. Every property may be changed before
 * a read, and [failure] makes every call fail.
 */
class InMemoryCoins(private val now: Instant = Instant.parse("2026-12-22T13:00:00Z")) : CoinsGateway, CommunityMissionsGateway {
    private val today = coinDay(now)
    private val month = YearMonth.from(today)
    private val installations = mutableMapOf<String, String>()
    private val redemptions = mutableMapOf<String, CoinsRedemption>()

    var failure: CoinsFailure? = null
    var enabled = true
    var membership = CoinsMembership(joined = true)
    var balance = 65
    var pendingCoins = 20
    var limits = CoinsLimits(1, 3, now.plus(Duration.ofHours(14)), 45, 100, now.plus(Duration.ofDays(6)))
    var firstExchange = CoinsFirstExchange(ready = true, accountReadyAt = null, visits = 5, visitsNeeded = 5, days = 3, daysNeeded = 3)
    var premiumActive = false
    var premiumUntil: Instant? = null
    var ownStations = emptySet<String>()
    var visits = listOf(
        visit(1, "Posto Avenida", 0, CoinVisitState.PENDING, 20),
        visit(2, "Posto Central", 1, CoinVisitState.CREDITED, 10),
        visit(3, "Posto do Trevo", 1, CoinVisitState.CREDITED, 5),
        visit(4, "Posto Industrial", 2, CoinVisitState.CLOSED, 0, CoinVisitReason.NO_LOCATION),
    )
    var ledger = listOf(
        CoinsLedgerEntry(2, CoinsLedgerKind.EARN, 10, 65, visitId(2), null, now.minus(Duration.ofDays(1))),
        CoinsLedgerEntry(1, CoinsLedgerKind.EARN, 5, 55, visitId(3), null, now.minus(Duration.ofDays(1))),
    )
    var missions = listOf(
        mission(1, "Posto Avenida", 350.0, 9),
        mission(2, "Posto do Trevo", 800.0, 12),
        mission(3, "Posto Industrial", 1_400.0, null),
        mission(4, "Posto São Jorge", 2_100.0, 8),
    )
    var stationsWithPrice = 6
    var ranking = listOf("Ana L." to 18, "João P." to 14, "Rui M." to 11, "Caio T." to 9, null to 6, "Bia S." to 5, null to 3)
    var standing = OwnStanding(
        month, AreaStanding(4, 9, 11), AreaStanding(31, 9, 10), AreaStanding(412, 9, 9),
        listOf(OwnGuardianship(stationId(5), "Posto Central", 4)),
    )

    override suspend fun wallet(owner: String) = answer {
        val reason = refusal()
        CoinsWallet(
            enabled, TERMS, membership, balance, pendingCoins, limits, firstExchange,
            listOf(CoinsOffer(OFFER, PRICE, 7, reason == CoinsExchangeReason.OK, reason)), premiumUntil, visits, ownStations,
        )
    }

    override suspend fun ledger(owner: String, before: Long?) =
        answer { CoinsLedgerPage(ledger.filter { before == null || it.sequence < before }, null) }

    override suspend fun join(owner: String, installationId: String, termsVersion: String): CoinsResult<CoinsMembership> {
        failure?.let { return CoinsResult.Failed(it) }
        if (!enabled) return CoinsResult.Failed(CoinsFailure.OFF)
        if (termsVersion != TERMS) return CoinsResult.Failed(CoinsFailure.TERMS_OUTDATED)
        if (installations.getOrPut(installationId) { owner } != owner) return CoinsResult.Failed(CoinsFailure.DEVICE_IN_USE)
        return change { copy(joined = true) }
    }

    override suspend fun leave(owner: String) = change { copy(joined = false, showGuardian = false) }

    override suspend fun showGuardian(owner: String, show: Boolean) =
        if (membership.joined) change { copy(showGuardian = show) } else CoinsResult.Failed(CoinsFailure.NOT_JOINED)

    override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> {
        failure?.let { return CoinsResult.Failed(it) }
        redemptions[operationId]?.let { return CoinsResult.Ok(it) }
        CoinsFailure.ofExchange(refusal())?.let { return CoinsResult.Failed(it) }
        balance -= PRICE
        val until = (premiumUntil ?: now).plus(Duration.ofDays(7))
        premiumUntil = until
        return CoinsResult.Ok(CoinsRedemption(balance, until).also { redemptions[operationId] = it })
    }

    override suspend fun missions(query: MissionQuery) = answer {
        MissionList(20.takeIf { enabled }, if (query is MissionQuery.Near) missions else missions.map { it.copy(distanceMeters = null) })
    }

    override suspend fun goal(city: FeedCity) = answer { CityGoal(city, 48, stationsWithPrice, 12) }

    override suspend fun monthlyRanking(area: DriverRanking) = answer {
        MonthlyRanking(
            month,
            ranking.mapIndexed { index, (name, visits) ->
                MonthlyDriver(index + 1, visits, DriverProfile("aaaa-bbbb-%04d".format(index + 1), visits.toLong(), false, name))
            },
        )
    }

    override suspend fun guardian(stationId: String): CoinsResult<StationGuardian?> = answer { null }

    override suspend fun standing(owner: String, city: FeedCity) = answer { standing }

    private fun refusal() = when {
        !enabled -> CoinsExchangeReason.OFF
        membership.suspended -> CoinsExchangeReason.SUSPENDED
        !firstExchange.ready -> CoinsExchangeReason.FIRST_EXCHANGE
        balance < PRICE -> CoinsExchangeReason.INSUFFICIENT_BALANCE
        premiumActive -> CoinsExchangeReason.PREMIUM_ACTIVE
        else -> CoinsExchangeReason.OK
    }

    private fun <T> answer(value: () -> T): CoinsResult<T> = failure?.let { CoinsResult.Failed(it) } ?: CoinsResult.Ok(value())

    private fun change(edit: CoinsMembership.() -> CoinsMembership): CoinsResult<CoinsMembership> =
        answer { membership.edit().also { membership = it } }

    private fun stationId(n: Int) = "00000000-0000-4000-8000-%012d".format(n)
    private fun visitId(n: Int) = "00000000-0000-4000-9000-%012d".format(n)

    private fun mission(n: Int, name: String, meters: Double, days: Long?) =
        CommunityMission(stationId(n), name, -12.55 + n * 0.004, -55.72 + n * 0.003, meters, days?.let(today::minusDays))

    private fun visit(n: Int, name: String, daysAgo: Long, state: CoinVisitState, coins: Int, reason: CoinVisitReason? = null): CoinVisit {
        val at = now.minus(Duration.ofDays(daysAgo))
        return CoinVisit(visitId(n), stationId(n), name, at, state, coins, reason, false, at.plus(Duration.ofHours(48)))
    }

    companion object {
        const val TERMS = CoinsPolicyV1.TERMS_VERSION
        const val OFFER = "premium-7d"
        private const val PRICE = 100
    }
}
