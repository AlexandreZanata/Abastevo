package com.anpfuel.domain.coins

import java.time.Instant

/** One row of the wallet: a visit, or a change of the balance that no listed visit explains. */
sealed interface CoinsMovement {
    val at: Instant

    data class OfVisit(val visit: CoinVisit) : CoinsMovement {
        override val at: Instant get() = visit.receivedAt
        fun story(now: Instant): CoinVisitStory = CoinVisitStory.of(visit, now)
    }

    /** Coins earned by a visit that the wallet no longer lists. */
    data class EarlierVisit(val sequence: Long, val coins: Int, override val at: Instant) : CoinsMovement
    data class Exchanged(val sequence: Long, val coins: Int, val premiumUntil: Instant?, override val at: Instant) : CoinsMovement
    data class TakenBack(val sequence: Long, val coins: Int, override val at: Instant) : CoinsMovement

    /** A kind of a newer server. */
    data class Other(val sequence: Long, val coins: Int, override val at: Instant) : CoinsMovement
}

object CoinsMovements {
    /** Newest first. A visit tells its own coins, so its ledger entry never gives a second row. */
    fun of(visits: List<CoinVisit>, entries: List<CoinsLedgerEntry>): List<CoinsMovement> {
        val listed = visits.mapTo(mutableSetOf()) { it.id }
        val changes = entries.distinctBy { it.sequence }.mapNotNull { entry ->
            with(entry) {
                when (kind) {
                    CoinsLedgerKind.EARN -> if (visitId in listed) null else CoinsMovement.EarlierVisit(sequence, coins, at)
                    CoinsLedgerKind.REDEEM -> CoinsMovement.Exchanged(sequence, coins, premiumUntil, at)
                    CoinsLedgerKind.REVERSAL -> CoinsMovement.TakenBack(sequence, coins, at)
                    CoinsLedgerKind.UNKNOWN -> CoinsMovement.Other(sequence, coins, at)
                }
            }
        }
        return (visits.map(CoinsMovement::OfVisit) + changes).sortedByDescending { it.at }
    }
}
