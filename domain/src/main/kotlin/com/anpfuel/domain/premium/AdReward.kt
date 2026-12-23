package com.anpfuel.domain.premium

import java.time.DateTimeException
import java.time.Duration
import java.time.Instant

/**
 * Rewarded ads that earn Premium time (docs/product/payments/rewarded-ads.md).
 *
 * The server owns the amount, the limits and every credit (B-BR-ADS-02/03):
 * the client only shows its offer, asks for a one-time ticket and reads the
 * ticket back. The SDK's "reward earned" callback never grants anything.
 */
enum class AdRewardReason(val wire: String) {
    OK("ok"),
    DAILY_LIMIT("daily-limit"),
    BANK_FULL("bank-full"),
    BUSY("busy"),
    OFF("off"),

    /** A value this client does not know; it never allows a request. */
    UNKNOWN("unknown"),
    ;

    companion object {
        fun parse(raw: String): AdRewardReason = entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
    }
}

enum class AdRewardTicketState(val wire: String) {
    OPEN("open"),
    CREDITED("credited"),
    REFUSED("refused"),
    EXPIRED("expired"),
    UNKNOWN("unknown"),
    ;

    companion object {
        fun parse(raw: String): AdRewardTicketState =
            entries.firstOrNull { it != UNKNOWN && it.wire == raw } ?: UNKNOWN
    }
}

/** Lowercase UUIDs, as the server issues ticket and operation IDs. */
object AdRewardIds {
    private val PATTERN = Regex("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")

    fun isValid(id: String): Boolean = PATTERN.matches(id)
}

/** One server ticket, read back after the ad (B-BR-ADS-04). */
data class AdRewardTicket(
    val id: String,
    val state: AdRewardTicketState,
    val creditedMinutes: Int,
) {
    init {
        require(AdRewardIds.isValid(id))
        if (state == AdRewardTicketState.CREDITED) {
            require(creditedMinutes in 1..AdRewardOffer.MAX_MINUTES_PER_AD)
        } else {
            require(creditedMinutes == 0)
        }
    }
}

/** The server's ad offer for the signed-in owner (B-BR-ADS-03/07). */
data class AdRewardOffer(
    val enabled: Boolean,
    val minutesPerAd: Int,
    val dailyLimit: Int,
    val creditedToday: Int,
    val openTickets: Int,
    val canRequest: Boolean,
    val reason: AdRewardReason,
    val earnedUntil: Instant?,
    val dayResetsAt: Instant?,
    val ticket: AdRewardTicket?,
) {
    init {
        val minMinutes = if (enabled) 1 else 0
        val minLimit = if (enabled) 1 else 0
        require(minutesPerAd in minMinutes..MAX_MINUTES_PER_AD)
        require(dailyLimit in minLimit..MAX_DAILY_LIMIT)
        require(creditedToday in 0..MAX_CREDITED_TODAY)
        require(openTickets in 0..MAX_OPEN_TICKETS)
    }

    /** Every field must agree; an unknown reason never opens a request (fail closed). */
    val mayRequest: Boolean
        get() = enabled && canRequest && reason == AdRewardReason.OK

    val remainingToday: Int
        get() = (dailyLimit - creditedToday).coerceAtLeast(0)

    companion object {
        const val MAX_MINUTES_PER_AD: Int = 1440
        const val MAX_DAILY_LIMIT: Int = 48
        const val MAX_CREDITED_TODAY: Int = 1000
        const val MAX_OPEN_TICKETS: Int = 16
    }
}

/** How long the app reads the ticket back after an earned ad (BUC-ADS-04). */
data class AdRewardPollPolicy(val interval: Duration, val attempts: Int) {
    init {
        require(!interval.isNegative && !interval.isZero)
        require(attempts in 1..MAX_ATTEMPTS)
    }

    val total: Duration get() = interval.multipliedBy(attempts.toLong())

    companion object {
        const val MAX_ATTEMPTS: Int = 60
        val DEFAULT = AdRewardPollPolicy(Duration.ofSeconds(2), 10)
    }
}

/** Sources that a user paid for or was granted; ads and coins are not (B-BR-ADS-06, B-BR-COIN-16). */
private val paidSources = setOf(PremiumSource.PLAY, PremiumSource.APP_STORE, PremiumSource.WEB, PremiumSource.ADMIN)

/**
 * Active access from a store, the web or a grant. Active access without tier
 * metadata, or from a source this client does not know, counts as paid.
 */
val PremiumStatus.hasPaidSource: Boolean
    get() = canUsePaidCapabilities &&
        (tiers.isEmpty() || tiers.any { it.source in paidSources || it.source == PremiumSource.UNKNOWN })

private val earnedSources = setOf(PremiumSource.ADS, PremiumSource.COINS)

/** Active access that comes only from time earned with ads or coins. */
val PremiumStatus.onlyEarned: Boolean
    get() = canUsePaidCapabilities && tiers.isNotEmpty() && tiers.all { it.source in earnedSources }

/** Active access that comes only from ad-earned time. */
val PremiumStatus.onlyAdEarned: Boolean
    get() = canUsePaidCapabilities && tiers.isNotEmpty() && tiers.all { it.source == PremiumSource.ADS }

/** The end of the ad-earned time while access is active, or null. */
val PremiumStatus.adEarnedUntil: Instant?
    get() {
        if (!canUsePaidCapabilities) return null
        val raw = tiers.firstOrNull { it.source == PremiumSource.ADS }?.validUntil ?: return null
        return try {
            Instant.parse(raw)
        } catch (_: DateTimeException) {
            null
        }
    }

object AdRewardRules {
    /**
     * B-BR-ADS-01/11: the offer appears for a signed-in user, in a build with
     * the AdMob IDs, when the server enables it and no paid source is active.
     */
    fun offerVisible(signedIn: Boolean, buildHasAds: Boolean, status: PremiumStatus?, offer: AdRewardOffer?): Boolean =
        signedIn && buildHasAds && status != null && offer != null && offer.enabled && !status.hasPaidSource

    /** Time a reused ticket must keep for one more ad and its callback (BUC-ADS-02). */
    val REUSE_MARGIN: Duration = Duration.ofMinutes(5)

    /**
     * BUC-ADS-02: the open ticket of an ad that did not play serves the next
     * tap while [REUSE_MARGIN] of it remains, so unplayed ads do not fill the
     * open-ticket limit. The caller still confirms with the server that the
     * ticket is open.
     */
    fun reusable(expiresAt: Instant, now: Instant): Boolean = now.isBefore(expiresAt.minus(REUSE_MARGIN))
}

/** Server answer to an offer read (`POST /v1/premium/ad-rewards/offer`). */
sealed interface AdRewardRead {
    data class Ok(val offer: AdRewardOffer) : AdRewardRead

    /** 401 or no live session. */
    data object SignInRequired : AdRewardRead

    /** The signed-in account changed during the call; the answer is discarded. */
    data object OwnerChanged : AdRewardRead

    /** 403/404: the ticket is not the owner's, or the read is refused. */
    data object Denied : AdRewardRead

    /** 429, 503 or a network failure. */
    data object Unavailable : AdRewardRead

    /** 400 or a malformed answer. */
    data object Invalid : AdRewardRead
}

/** Server answer to a ticket request (`POST /v1/premium/ad-rewards/tickets`). */
sealed interface AdTicketIssue {
    data class Issued(val ticketId: String, val expiresAt: Instant, val offer: AdRewardOffer) : AdTicketIssue {
        init {
            require(AdRewardIds.isValid(ticketId))
        }
    }

    /** 429: a limit of B-BR-ADS-03/04; the offer read tells which one. */
    data class Limited(val retryAfterSeconds: Long?) : AdTicketIssue

    data object SignInRequired : AdTicketIssue

    data object OwnerChanged : AdTicketIssue

    /** 403/409: refused for this account or operation. */
    data object Denied : AdTicketIssue

    /** 503 (channel off or server down) or a network failure. */
    data object Unavailable : AdTicketIssue

    data object Invalid : AdTicketIssue
}
