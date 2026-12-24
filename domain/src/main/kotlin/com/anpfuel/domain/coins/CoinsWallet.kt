package com.anpfuel.domain.coins

import java.time.Instant

/**
 * Abastevo Coins (docs/product/community/coins.md, B-BR-COIN-01..25).
 *
 * The server owns every amount, limit and decision. The app shows its answer
 * and never credits, predicts a review or decides an exchange. A value that
 * this version does not know becomes UNKNOWN and never opens anything.
 */
object CoinsPolicyV1 {
    /** The program terms that the rules inside this app version explain. Joining records it. */
    const val TERMS_VERSION = "coins-terms-v1"
    const val STALE_STATION_COINS = 20
    const val UPDATED_PRICE_COINS = 10
    const val CONFIRMATION_COINS = 5
    const val STATION_STALE_DAYS = 7
    const val RELEASE_HOURS = 48
    const val DAY_VISITS = 3
    const val WEEK_COINS = 100
    const val EXCHANGE_COINS = 100
    const val EXCHANGE_DAYS = 7

    /** B-BR-COIN-03: near for every accuracy that the server accepts, which it adds to this. */
    const val NEAR_METERS = 150.0
}

/** The life of a visit. CREDITED and CLOSED are final. */
enum class CoinVisitState(val wire: String) {
    OPEN("OPEN"),
    PENDING("PENDING"),
    CREDITED("CREDITED"),
    CLOSED("CLOSED"),
    UNKNOWN(""),
    ;

    companion object {
        fun fromWire(raw: String?): CoinVisitState = entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
    }
}

/** Why a visit earned zero coins. */
enum class CoinVisitReason(val wire: String) {
    PRICE_REMOVED("price-removed"),
    SUSPENDED("suspended"),
    BLOCKED("blocked"),
    OWN_STATION("own-station"),
    TOO_FAR("too-far"),
    NO_LOCATION("no-location"),
    RECENT_PRICE("recent-price"),
    DAILY_LIMIT("daily-limit"),
    STATION_LIMIT("station-limit"),
    WEEKLY_LIMIT("weekly-limit"),
    REVIEW_EXPIRED("review-expired"),
    REJECTED("rejected"),
    FRAUD("fraud"),
    EXPIRED("expired"),

    /** A code of a newer server: the visit earned nothing and the app cannot say why. */
    UNKNOWN(""),
    ;

    companion object {
        fun fromWire(raw: String?): CoinVisitReason? = when {
            raw.isNullOrBlank() -> null
            else -> entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
        }
    }
}

/** Why an offer may or may not be exchanged now (B-BR-COIN-15, -16). */
enum class CoinsExchangeReason(val wire: String) {
    OK("ok"),
    OFF("off"),
    SUSPENDED("suspended"),
    FIRST_EXCHANGE("first-exchange"),
    INSUFFICIENT_BALANCE("insufficient-balance"),
    PREMIUM_ACTIVE("premium-active"),
    PREMIUM_BANK_FULL("premium-bank-full"),
    UNKNOWN(""),
    ;

    companion object {
        fun fromWire(raw: String?): CoinsExchangeReason = entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
    }
}

enum class CoinsLedgerKind(val wire: String) {
    EARN("EARN"),
    REDEEM("REDEEM"),
    REVERSAL("REVERSAL"),
    UNKNOWN(""),
    ;

    companion object {
        fun fromWire(raw: String?): CoinsLedgerKind = entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
    }
}

data class CoinsMembership(
    val joined: Boolean,
    val showGuardian: Boolean = false,
    val suspended: Boolean = false,
    /** Null with [suspended] means a suspension without an end. */
    val suspendedUntil: Instant? = null,
)

/** Use of the current coin day and week (B-BR-COIN-09). Pending and credited visits count. */
data class CoinsLimits(
    val dayVisits: Int,
    val dayLimit: Int,
    val dayResetsAt: Instant?,
    val weekCoins: Int,
    val weekLimit: Int,
    val weekResetsAt: Instant?,
) {
    init {
        require(dayVisits >= 0 && dayLimit >= 0 && weekCoins >= 0 && weekLimit >= 0)
    }

    val dayVisitsLeft: Int get() = (dayLimit - dayVisits).coerceAtLeast(0)
    val weekCoinsLeft: Int get() = (weekLimit - weekCoins).coerceAtLeast(0)
}

/** Progress of B-BR-COIN-15. */
data class CoinsFirstExchange(
    val ready: Boolean,
    val accountReadyAt: Instant?,
    val visits: Int,
    val visitsNeeded: Int,
    val days: Int,
    val daysNeeded: Int,
) {
    init {
        require(visits >= 0 && visitsNeeded >= 0 && days >= 0 && daysNeeded >= 0)
    }
}

data class CoinsOffer(
    val id: String,
    val coins: Int,
    val premiumDays: Int,
    val available: Boolean,
    val reason: CoinsExchangeReason,
) {
    init {
        require(id.isNotBlank() && coins > 0 && premiumDays > 0)
    }
}

/** One visit of the owner. The station is absent after 90 days (B-BR-COIN-20). */
data class CoinVisit(
    val id: String,
    val stationId: String?,
    val stationName: String?,
    val receivedAt: Instant,
    val state: CoinVisitState,
    val coins: Int,
    val reason: CoinVisitReason?,
    val inReview: Boolean,
    val releaseAt: Instant?,
) {
    init {
        require(id.isNotBlank() && coins >= 0)
    }
}

data class CoinsWallet(
    val enabled: Boolean,
    val currentTermsVersion: String,
    val membership: CoinsMembership,
    val balance: Int,
    val pendingCoins: Int,
    val limits: CoinsLimits,
    val firstExchange: CoinsFirstExchange,
    val offers: List<CoinsOffer>,
    val premiumUntil: Instant?,
    /** Newest first. */
    val visits: List<CoinVisit>,
    /** Stations that the account represents and that pay it nothing (B-BR-COIN-07). */
    val ownStationIds: Set<String> = emptySet(),
) {
    init {
        require(balance >= 0 && pendingCoins >= 0)
    }

    /** The exchange that the app presents: the cheapest one of the server. */
    val mainOffer: CoinsOffer? get() = offers.minByOrNull { it.coins }

    /** By the program, or by community trust, which only the reason of the offers tells (B-BR-COIN-15). */
    val earningSuspended: Boolean get() = membership.suspended || offers.any { it.reason == CoinsExchangeReason.SUSPENDED }

    /**
     * Stations of today's visits that the server received and still settles;
     * [limits] does not count them yet. A station pays once a day, so several
     * photos of it are one, and none where a visit of today earned already.
     */
    fun settlingStations(now: Instant, unpaid: Set<String> = emptySet()): Int {
        val today = visits.filter { coinDay(it.receivedAt) == coinDay(now) }
        val (settling, decided) = today.partition { it.state == CoinVisitState.OPEN }
        val paid = decided.filter { it.state == CoinVisitState.PENDING || it.state == CoinVisitState.CREDITED }.map { it.stationId }.toSet()
        return settling.map { it.stationId }.toSet().count { it !in paid && it !in unpaid && it !in ownStationIds }
    }

    /**
     * Places of the day that are used, up to the limit: the stations that paid
     * and the ones still settling, except those of [unpaid], which this phone
     * knows to earn nothing. Every screen counts the day with this.
     */
    fun stationsToday(now: Instant, unpaid: Set<String> = emptySet()): Int =
        (limits.dayVisits + settlingStations(now, unpaid)).coerceAtMost(limits.dayLimit)
}

/** One immutable change of the balance (B-BR-COIN-14). [sequence] is the cursor. */
data class CoinsLedgerEntry(
    val sequence: Long,
    val kind: CoinsLedgerKind,
    val coins: Int,
    val balanceAfter: Int,
    val visitId: String?,
    val premiumUntil: Instant?,
    val at: Instant,
) {
    init {
        require(sequence >= 1 && balanceAfter >= 0)
    }
}

data class CoinsLedgerPage(val entries: List<CoinsLedgerEntry>, val nextBefore: Long?)

data class CoinsRedemption(val balance: Int, val premiumUntil: Instant)

/**
 * What the phone remembers of the last wallet, for a start without network
 * and for the location rule of the photo (B-BR-COIN-03).
 */
data class CoinsSnapshot(
    val accountId: String,
    val enabled: Boolean,
    val joined: Boolean,
    val balance: Int,
    val pendingCoins: Int,
    val savedAt: Instant,
) {
    init {
        require(accountId.isNotBlank() && balance >= 0 && pendingCoins >= 0)
    }

    companion object {
        fun of(accountId: String, wallet: CoinsWallet, at: Instant) =
            CoinsSnapshot(accountId, wallet.enabled, wallet.membership.joined, wallet.balance, wallet.pendingCoins, at)
    }
}
