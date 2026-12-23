package com.anpfuel.domain.coins

import java.time.Duration
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CoinsMovementsTest {
    private fun daysAgo(days: Long): Instant = NOW.minus(Duration.ofDays(days))
    private fun entry(sequence: Long, kind: CoinsLedgerKind, coins: Int, days: Long, visitId: String? = null, premium: Instant? = null) =
        CoinsLedgerEntry(sequence, kind, coins, 0, visitId, premium, daysAgo(days))

    @Test
    fun `visits and balance changes form one list with the newest first`() {
        val pending = visit(CoinVisitState.PENDING).copy(id = "new")
        val paid = visit(CoinVisitState.CREDITED, at = daysAgo(3)).copy(id = "paid")
        val until = NOW.plus(Duration.ofDays(5))
        val movements = CoinsMovements.of(
            listOf(pending, paid),
            listOf(
                entry(4, CoinsLedgerKind.REVERSAL, -15, 0, "gone"),
                entry(3, CoinsLedgerKind.REDEEM, -100, 2, premium = until),
                entry(2, CoinsLedgerKind.EARN, 20, 1, "paid"),
                entry(1, CoinsLedgerKind.EARN, 10, 100, "forgotten"),
            ),
        )
        assertEquals(
            listOf(
                CoinsMovement.OfVisit(pending),
                CoinsMovement.TakenBack(4, -15, daysAgo(0)),
                CoinsMovement.Exchanged(3, -100, until, daysAgo(2)),
                CoinsMovement.OfVisit(paid),
                CoinsMovement.EarlierVisit(1, 10, daysAgo(100)),
            ),
            movements,
        )
    }

    @Test
    fun `a page read twice and an unknown kind never repeat or invent a row`() {
        val other = entry(9, CoinsLedgerKind.UNKNOWN, 7, 1)
        assertEquals(listOf(CoinsMovement.Other(9, 7, daysAgo(1))), CoinsMovements.of(emptyList(), listOf(other, other)))
        assertEquals(emptyList<CoinsMovement>(), CoinsMovements.of(emptyList(), emptyList()))
    }

    @Test
    fun `the wallet belongs to members and to who left coins in it`() {
        assertTrue(joined().hasWallet)
        assertTrue(CoinsProgram.NotJoined(true, wallet(joined = false)).hasWallet)
        assertFalse(CoinsProgram.NotJoined(true, wallet(joined = false, balance = 0).copy(pendingCoins = 0)).hasWallet)
        assertFalse(CoinsProgram.NotJoined(false).hasWallet)
        assertTrue(CoinsProgram.NotJoined(true, balance = 80, lastKnownAt = NOW).hasWallet, "offline after a restart")
        assertFalse(CoinsProgram.Unavailable.hasWallet)
    }
}
