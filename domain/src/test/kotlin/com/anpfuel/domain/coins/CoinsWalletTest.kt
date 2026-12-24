package com.anpfuel.domain.coins

import java.time.Duration
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CoinsWalletTest {
    @Test
    fun `every code of the rules is known and any other code stays closed`() {
        val reasons = listOf(
            "price-removed", "suspended", "blocked", "own-station", "too-far", "no-location", "recent-price", "daily-limit",
            "station-limit", "weekly-limit", "review-expired", "rejected", "fraud", "expired",
        )
        assertEquals(reasons, reasons.map { CoinVisitReason.fromWire(it)?.wire })
        assertEquals(reasons.size + 1, CoinVisitReason.entries.size)
        listOf("OPEN", "PENDING", "CREDITED", "CLOSED").forEach { assertEquals(it, CoinVisitState.fromWire(it).wire) }
        listOf("EARN", "REDEEM", "REVERSAL").forEach { assertEquals(it, CoinsLedgerKind.fromWire(it).wire) }
        listOf("ok", "off", "suspended", "first-exchange", "insufficient-balance", "premium-active", "premium-bank-full")
            .forEach { assertEquals(it, CoinsExchangeReason.fromWire(it).wire) }

        listOf("something-new", "OK", "too far").forEach {
            assertEquals(CoinVisitReason.UNKNOWN, CoinVisitReason.fromWire(it))
            assertEquals(CoinVisitState.UNKNOWN, CoinVisitState.fromWire(it))
            assertEquals(CoinsExchangeReason.UNKNOWN, CoinsExchangeReason.fromWire(it))
            assertEquals(CoinsLedgerKind.UNKNOWN, CoinsLedgerKind.fromWire(it))
        }
        listOf(null, "", " ").forEach {
            assertNull(CoinVisitReason.fromWire(it))
            assertEquals(CoinVisitState.UNKNOWN, CoinVisitState.fromWire(it))
            assertEquals(CoinsExchangeReason.UNKNOWN, CoinsExchangeReason.fromWire(it))
            assertEquals(CoinsLedgerKind.UNKNOWN, CoinsLedgerKind.fromWire(it))
        }
    }

    @Test
    fun `an exchange refusal has one failure and only network failures are transient`() {
        assertNull(CoinsFailure.ofExchange(CoinsExchangeReason.OK))
        assertEquals(
            listOf(
                CoinsFailure.OFF, CoinsFailure.SUSPENDED, CoinsFailure.FIRST_EXCHANGE, CoinsFailure.INSUFFICIENT_BALANCE,
                CoinsFailure.PREMIUM_ACTIVE, CoinsFailure.PREMIUM_BANK_FULL, CoinsFailure.UNAVAILABLE,
            ),
            (CoinsExchangeReason.entries - CoinsExchangeReason.OK).map(CoinsFailure::ofExchange),
        )
        assertEquals(setOf(CoinsFailure.OFFLINE, CoinsFailure.UNAVAILABLE), CoinsFailure.entries.filter { it.transient }.toSet())
    }

    @Test
    fun `program state table`() {
        val on = CoinsResult.Ok(MissionList(20, emptyList()))
        val off = CoinsResult.Ok(MissionList(null, emptyList()))
        val gone = CoinsResult.Failed(CoinsFailure.OFF)
        val offline = CoinsResult.Failed(CoinsFailure.OFFLINE)
        fun current(wallet: CoinsWallet) = CoinsWalletView.Current(wallet)
        fun last(enabled: Boolean, joined: Boolean) =
            CoinsWalletView.LastKnown(CoinsSnapshot("account", enabled, joined, 65, 20, NOW), null, CoinsFailure.OFFLINE)
        data class Case(val name: String, val signedIn: Boolean, val wallet: CoinsWalletView?, val missions: CoinsResult<MissionList>?, val expected: CoinsProgram)
        val here = wallet()
        val left = wallet(joined = false)
        val ended = wallet(enabled = false)
        val leftEnded = wallet(enabled = false, joined = false)
        val empty = wallet(enabled = false, balance = 0).copy(pendingCoins = 0)
        listOf(
            Case("nothing read", false, null, null, CoinsProgram.Unavailable),
            Case("old server", false, null, gone, CoinsProgram.Unavailable),
            Case("signed out, program off", false, null, off, CoinsProgram.Unavailable),
            Case("signed out, program on", false, null, on, CoinsProgram.NotJoined(false)),
            Case("signed out ignores a wallet left behind", false, current(here), off, CoinsProgram.Unavailable),
            Case("signed in, wallet not read", true, null, on, CoinsProgram.Unavailable),
            Case("joined", true, current(here), on, CoinsProgram.Joined(65, 20, here)),
            Case("joined without missions", true, current(here), offline, CoinsProgram.Joined(65, 20, here)),
            Case("turned off with a balance", true, current(ended), off, CoinsProgram.Paused(65, 20, true, ended)),
            Case("turned off, left with coins", true, current(leftEnded), off, CoinsProgram.Paused(65, 20, false, leftEnded)),
            Case("turned off, joined without coins", true, current(empty), off, CoinsProgram.Paused(0, 0, true, empty)),
            Case("turned off, never took part", true, current(empty.copy(membership = CoinsMembership(false))), off, CoinsProgram.Unavailable),
            Case("signed in, not joined", true, current(left), on, CoinsProgram.NotJoined(true, left)),
            Case("offline, joined before", true, last(true, true), offline, CoinsProgram.Joined(65, 20, null, NOW)),
            Case("offline, not joined before", true, last(true, false), offline, CoinsProgram.NotJoined(true, null, 65, 20, NOW)),
            Case("offline, off before", true, last(false, true), offline, CoinsProgram.Paused(65, 20, true, null, NOW)),
            Case("wallet route missing", true, CoinsWalletView.Failed(CoinsFailure.OFF), on, CoinsProgram.Unavailable),
            Case("membership unknown", true, CoinsWalletView.Failed(CoinsFailure.OFFLINE), on, CoinsProgram.Unavailable),
            Case("session ended, on", true, CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED), on, CoinsProgram.NotJoined(false)),
            Case("session ended, off", true, CoinsWalletView.Failed(CoinsFailure.SESSION_REQUIRED), off, CoinsProgram.Unavailable),
        ).forEach { assertEquals(it.expected, CoinsProgram.of(it.signedIn, it.wallet, it.missions), it.name) }
        assertTrue(CoinsProgram.Paused(0, 0, true, null).hasWallet, "B-BR-COIN-19: a member may still leave")
        assertEquals(
            listOf(true, true, false, false),
            listOf(joined(), CoinsProgram.NotJoined(true), CoinsProgram.Paused(65, 20, true, null), CoinsProgram.Unavailable).map { it.isOn },
        )
        assertEquals(NOW, last(true, true).at)
    }

    @Test
    fun `earning room follows suspension then week then day`() {
        listOf(
            wallet() to EarningRoom.Open(2),
            wallet(dayVisits = 3) to EarningRoom.DayFull(NOW.plusSeconds(3600)),
            wallet(dayVisits = 9) to EarningRoom.DayFull(NOW.plusSeconds(3600)),
            wallet(dayVisits = 3, weekCoins = 100) to EarningRoom.WeekFull(NOW.plusSeconds(7200)),
            wallet(weekCoins = 130, suspended = true) to EarningRoom.Suspended,
            // B-BR-COIN-15: a driver blocked by community trust has no suspension of the program.
            wallet(offers = listOf(offer(CoinsExchangeReason.SUSPENDED))) to EarningRoom.Suspended,
            // B-BR-COIN-09: what still settles counts here as on the map and in the wallet.
            wallet(visits = listOf(visit(CoinVisitState.OPEN))) to EarningRoom.Open(1),
            wallet(dayVisits = 0, visits = List(3) { visit(CoinVisitState.OPEN, station = "s$it") }) to EarningRoom.DayFull(NOW.plusSeconds(3600)),
            wallet(dayVisits = 0, visits = List(3) { visit(CoinVisitState.OPEN) }) to EarningRoom.Open(2),
            wallet(dayVisits = 0, visits = List(3) { visit(CoinVisitState.CLOSED) }) to EarningRoom.Open(3),
        ).forEach { (wallet, expected) -> assertEquals(expected, EarningRoom.of(wallet, NOW)) }
    }

    @Test
    fun `stations of today include the ones still settling and stop at the limit`() {
        val open = visit(CoinVisitState.OPEN)
        val yesterday = visit(CoinVisitState.OPEN, at = NOW.minus(Duration.ofDays(1)))
        listOf(
            wallet() to 1,
            wallet(dayVisits = 0, visits = listOf(open, yesterday, visit(station = "another"))) to 1,
            wallet(dayVisits = 2, visits = listOf(open, visit(CoinVisitState.OPEN, station = "another"))) to 3,
            // B-BR-COIN-09: a station pays once a day, whatever the number of photos.
            wallet(dayVisits = 0, visits = listOf(open, open, open)) to 1,
            wallet(visits = listOf(open, visit(CoinVisitState.PENDING))) to 1,
            wallet(visits = listOf(open, visit(CoinVisitState.CREDITED))) to 1,
            wallet(dayVisits = 0, visits = listOf(open, visit(CoinVisitState.CLOSED))) to 1,
            wallet(visits = listOf(open, visit(CoinVisitState.PENDING, station = "another"))) to 2,
        ).forEach { (wallet, expected) -> assertEquals(expected, wallet.stationsToday(NOW)) }
        val far = wallet(dayVisits = 0, visits = listOf(open, visit(CoinVisitState.OPEN, station = "no-location")))
        assertEquals(1, far.stationsToday(NOW, unpaid = setOf("no-location")), "a visit that earns nothing takes no place of the day")
        assertEquals(EarningRoom.Open(2), EarningRoom.of(far, NOW, unpaid = setOf("no-location")))
    }

    @Test
    fun `exchange card lists everything that is missing`() {
        val readyAt = NOW.plus(Duration.ofDays(3)).plusSeconds(1)
        val waiting = CoinsFirstExchange(false, readyAt, 2, 5, 1, 3)
        fun steps(wallet: CoinsWallet) = ExchangeCard.of(wallet, NOW)!!.steps
        fun rich(reason: CoinsExchangeReason, available: Boolean = false) = wallet(balance = 100, offers = listOf(offer(reason, available)))
        listOf(
            wallet() to listOf(ExchangeStep.MissingCoins(35)),
            rich(CoinsExchangeReason.OK, true) to emptyList(),
            wallet(balance = 40, first = waiting, offers = listOf(offer(CoinsExchangeReason.FIRST_EXCHANGE))) to
                listOf(ExchangeStep.MissingCoins(60), ExchangeStep.AccountAge(readyAt, 4), ExchangeStep.Visits(2, 5, 1, 3)),
            wallet(balance = 100, first = waiting.copy(accountReadyAt = NOW, visits = 6, days = 2)) to listOf(ExchangeStep.Visits(6, 5, 2, 3)),
            wallet(balance = 100, first = waiting.copy(visits = 5, days = 3)) to listOf(ExchangeStep.AccountAge(readyAt, 4)),
            rich(CoinsExchangeReason.PREMIUM_ACTIVE) to listOf(ExchangeStep.PremiumActive),
            rich(CoinsExchangeReason.PREMIUM_BANK_FULL) to listOf(ExchangeStep.PremiumBankFull),
            rich(CoinsExchangeReason.SUSPENDED) to listOf(ExchangeStep.Suspended(null)),
            wallet(balance = 100, suspended = true, offers = listOf(offer(CoinsExchangeReason.OK))) to listOf(ExchangeStep.Suspended(null)),
            rich(CoinsExchangeReason.OFF) to listOf(ExchangeStep.ProgramOff),
            wallet(enabled = false, balance = 100, offers = listOf(offer(CoinsExchangeReason.OK))) to listOf(ExchangeStep.ProgramOff),
            rich(CoinsExchangeReason.UNKNOWN) to listOf(ExchangeStep.Unknown),
            rich(CoinsExchangeReason.UNKNOWN, true) to listOf(ExchangeStep.Unknown),
            rich(CoinsExchangeReason.OK, false) to listOf(ExchangeStep.Unknown),
            wallet(balance = 90, offers = listOf(offer(CoinsExchangeReason.OK, true))) to listOf(ExchangeStep.MissingCoins(10)),
        ).forEach { (wallet, expected) ->
            assertEquals(expected, steps(wallet))
            assertEquals(expected.isEmpty(), ExchangeCard.of(wallet, NOW)!!.possible)
        }
    }

    @Test
    fun `progress goes to the cheapest exchange and never past it`() {
        assertNull(ExchangeCard.of(wallet(offers = emptyList()), NOW))
        val two = listOf(offer(coins = 300, id = "premium-30d"), offer())
        val card = ExchangeCard.of(wallet(offers = two), NOW)!!
        assertEquals("premium-7d", card.offer.id)
        assertEquals(35, card.missingCoins)
        assertEquals(0.65f, card.fraction)
        val full = ExchangeCard.of(wallet(balance = 250), NOW)!!
        assertEquals(1f, full.fraction)
        assertEquals(0, full.missingCoins)
        assertEquals(0f, ExchangeCard.of(wallet(balance = 0), NOW)!!.fraction)
    }

    @Test
    fun `each visit tells one story`() {
        listOf(
            visit(CoinVisitState.OPEN) to CoinVisitStory.Checking,
            visit(CoinVisitState.PENDING, inReview = true) to CoinVisitStory.Earned(20, false, true, EarningLine.STALE_STATION),
            visit(CoinVisitState.CREDITED, 10, inReview = true) to CoinVisitStory.Earned(10, true, false, EarningLine.UPDATED_PRICE),
            visit(CoinVisitState.CREDITED, 5) to CoinVisitStory.Earned(5, true, false, EarningLine.CONFIRMATION),
            visit(CoinVisitState.PENDING, 13) to CoinVisitStory.Earned(13, false, false, null),
            visit(CoinVisitState.CLOSED, reason = CoinVisitReason.TOO_FAR) to CoinVisitStory.NoCoins(CoinVisitReason.TOO_FAR),
            visit(CoinVisitState.CLOSED) to CoinVisitStory.NoCoins(CoinVisitReason.UNKNOWN),
            visit(CoinVisitState.UNKNOWN) to CoinVisitStory.Unknown,
        ).forEach { (visit, expected) -> assertEquals(expected, CoinVisitStory.of(visit, NOW)) }
    }

    @Test
    fun `B-BR-COIN-12 coins held after their 48 hours wait for an answer`() {
        fun held(release: Duration, inReview: Boolean = false, state: CoinVisitState = CoinVisitState.PENDING) =
            (CoinVisitStory.of(visit(state, inReview = inReview, releaseAt = NOW.minus(release)), NOW) as CoinVisitStory.Earned).held
        assertFalse(held(Duration.ofHours(-1)))
        assertFalse(held(Duration.ofMinutes(10)), "the server releases once a minute, up to 100 visits")
        assertTrue(held(Duration.ofMinutes(11)))
        assertFalse(held(Duration.ofDays(1), inReview = true), "the review already explains it")
        assertFalse(held(Duration.ofDays(1), state = CoinVisitState.CREDITED))
        val story = CoinVisitStory.of(visit(), NOW) as CoinVisitStory.Earned
        assertFalse(story.held)
    }

    @Test
    fun `only a joined snapshot of the same account counts as joined`() {
        val store = object : CoinsSnapshotStore {
            var kept: CoinsSnapshot? = null
            override fun load(accountId: String) = kept?.takeIf { it.accountId == accountId }
            override fun save(snapshot: CoinsSnapshot) { kept = snapshot }
            override fun clear() { kept = null }
        }
        assertFalse(store.joined("a"))
        store.save(CoinsSnapshot.of("a", wallet(), NOW))
        assertTrue(store.joined("a"))
        assertFalse(store.joined("b"))
        assertFalse(store.joined(null))
        store.save(CoinsSnapshot.of("a", wallet(joined = false), NOW))
        assertFalse(store.joined("a"))
        store.save(CoinsSnapshot.of("a", wallet(enabled = false), NOW))
        assertFalse(store.joined("a"))
        store.clear()
        assertFalse(store.joined("a"))
    }

    @Test
    fun `impossible numbers are refused and the coin day is Brasilia`() {
        listOf<() -> Any>(
            { wallet(balance = -1) }, { wallet(dayVisits = -1) }, { offer(coins = 0) }, { visit(coins = -1) },
            { CoinsLedgerEntry(0, CoinsLedgerKind.EARN, 20, 20, null, null, NOW) },
            { CoinsFirstExchange(false, null, -1, 5, 0, 3) }, { CoinsSnapshot(" ", true, true, 0, 0, NOW) },
        ).forEach { build -> assertThrows(IllegalArgumentException::class.java) { build() } }
        val entry = CoinsLedgerEntry(7, CoinsLedgerKind.REDEEM, -100, 0, null, NOW, NOW)
        assertEquals(7, CoinsLedgerPage(listOf(entry), 7).nextBefore)
        assertEquals(TODAY, coinDay(Instant.parse("2026-12-23T02:59:59Z")))
        assertEquals(TODAY.plusDays(1), coinDay(Instant.parse("2026-12-23T03:00:00Z")))
        assertEquals(0, CoinsRedemption(0, NOW).balance)
    }
}
