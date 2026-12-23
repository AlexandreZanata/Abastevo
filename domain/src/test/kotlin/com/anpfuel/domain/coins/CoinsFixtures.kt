package com.anpfuel.domain.coins

import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import java.time.Instant
import java.time.LocalDate
import java.time.YearMonth

/** Synthetic program data for the unit tests of this package. */
internal val NOW: Instant = Instant.parse("2026-12-22T15:00:00Z")
internal val TODAY: LocalDate = LocalDate.of(2026, 12, 22)
internal val MONTH: YearMonth = YearMonth.of(2026, 12)
internal val CITY = FeedCity("5107925", BrazilianState.MATO_GROSSO, "Sorriso")

internal fun offer(
    reason: CoinsExchangeReason = CoinsExchangeReason.INSUFFICIENT_BALANCE,
    available: Boolean = reason == CoinsExchangeReason.OK,
    coins: Int = 100,
    id: String = "premium-7d",
) = CoinsOffer(id, coins, 7, available, reason)

internal fun visit(
    state: CoinVisitState = CoinVisitState.PENDING,
    coins: Int = if (state == CoinVisitState.PENDING || state == CoinVisitState.CREDITED) 20 else 0,
    reason: CoinVisitReason? = null,
    inReview: Boolean = false,
    at: Instant = NOW,
    station: String = "station",
    releaseAt: Instant? = null,
) = CoinVisit("visit", station, "Posto", at, state, coins, reason, inReview, releaseAt)

internal fun wallet(
    enabled: Boolean = true,
    joined: Boolean = true,
    balance: Int = 65,
    dayVisits: Int = 1,
    weekCoins: Int = 45,
    suspended: Boolean = false,
    first: CoinsFirstExchange = CoinsFirstExchange(true, null, 5, 5, 3, 3),
    offers: List<CoinsOffer> = listOf(offer()),
    visits: List<CoinVisit> = emptyList(),
    ownStations: Set<String> = emptySet(),
) = CoinsWallet(
    enabled = enabled,
    currentTermsVersion = "coins-terms-1",
    membership = CoinsMembership(joined, suspended = suspended),
    balance = balance,
    pendingCoins = 20,
    limits = CoinsLimits(dayVisits, 3, NOW.plusSeconds(3600), weekCoins, 100, NOW.plusSeconds(7200)),
    firstExchange = first,
    offers = offers,
    premiumUntil = null,
    visits = visits,
    ownStationIds = ownStations,
)

internal fun joined(wallet: CoinsWallet = wallet()) = CoinsProgram.Joined(wallet.balance, wallet.pendingCoins, wallet)

internal fun mission(id: String, distance: Double? = null, name: String = id, last: LocalDate? = null, pin: Boolean = true) =
    CommunityMission(id, name, if (pin) -12.5 else null, if (pin) -55.7 else null, distance, last)

internal fun goal(done: Int, target: Int = 12) = CityGoal(CITY, 48, done, target)

internal fun standing(
    visits: Int? = 10,
    place: Int? = 4,
    above: Int? = 11,
    month: YearMonth = MONTH,
    guardianOf: List<OwnGuardianship> = emptyList(),
) = OwnStanding(month, AreaStanding(place, visits, above), AreaStanding(30, 12), AreaStanding(null, null), guardianOf)

internal fun driver(place: Int, visits: Int) =
    MonthlyDriver(place, visits, DriverProfile("aaaa-bbbb-%04d".format(place), 0, hasPhoto = false))
