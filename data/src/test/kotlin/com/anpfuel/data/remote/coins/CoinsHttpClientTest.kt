package com.anpfuel.data.remote.coins

import com.anpfuel.data.remote.AnonymousProofRefused
import com.anpfuel.data.remote.PhotoOperationRefused
import com.anpfuel.data.remote.coins.CoinsServerFixture.Companion.example
import com.anpfuel.data.remote.premium.StoreSignInRequired
import com.anpfuel.domain.coins.CoinVisitReason
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsExchangeReason
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.MissionQuery
import com.anpfuel.domain.coins.valueOrNull
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.repository.ContributionRateLimited
import java.io.IOException
import java.net.SocketTimeoutException
import java.time.Instant
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.SocketPolicy
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** docs/product/community/coins.md, owner routes. The examples are checked against the contract by the backend. */
class CoinsHttpClientTest {
    private val phone = CoinsServerFixture()
    private val coins = phone.coins

    @AfterEach fun stop() = phone.stop()

    private fun failed(failure: CoinsFailure) = CoinsResult.Failed(failure)

    @Test
    fun `B-BR-COIN-20 the wallet is read with the session in the body and no cache`() = runTest {
        phone.answer(example("coins-wallet-valid"))
        val wallet = coins.wallet("a").valueOrNull()!!
        assertTrue(wallet.enabled)
        assertEquals("coins-terms-v1", wallet.currentTermsVersion)
        assertEquals(CoinsMembership(joined = true), wallet.membership)
        assertEquals(65 to 20, wallet.balance to wallet.pendingCoins)
        assertEquals(listOf(2, 3, 45, 100), wallet.limits.run { listOf(dayVisits, dayLimit, weekCoins, weekLimit) })
        assertEquals(Instant.parse("2026-12-23T03:00:00Z"), wallet.limits.dayResetsAt)
        assertEquals(listOf(3, 5, 2, 3), wallet.firstExchange.run { listOf(visits, visitsNeeded, days, daysNeeded) })
        assertEquals(CoinsExchangeReason.FIRST_EXCHANGE, wallet.offers.single().reason)
        assertNull(wallet.premiumUntil)
        assertEquals(
            listOf(CoinVisitState.OPEN, CoinVisitState.PENDING, CoinVisitState.CREDITED, CoinVisitState.CLOSED, CoinVisitState.CREDITED),
            wallet.visits.map { it.state },
        )
        assertTrue(wallet.visits[1].inReview)
        assertEquals(Instant.parse("2026-12-24T12:00:00Z"), wallet.visits[1].releaseAt)
        assertEquals(CoinVisitReason.NO_LOCATION, wallet.visits[3].reason)
        assertNull(wallet.visits[4].stationId)
        assertEquals(setOf("a0000000-0000-4000-8000-000000000009"), wallet.ownStationIds)

        val sent = phone.server.takeRequest()
        assertEquals("POST /v1/coins/wallet", "${sent.method} ${sent.path}")
        assertEquals("no-store", sent.getHeader("Cache-Control"))
        assertEquals(mapOf("family_id" to "family", "access_token" to "secret-access"), JSONObject(sent.body.readUtf8()).toMap())
        assertTrue(phone.signed.isEmpty())
    }

    @Test
    fun `values and fields of a newer server are not a failure and not a success`() = runTest {
        phone.answer(
            example("coins-wallet-valid").edited {
                put("new_field", JSONObject().put("x", 1))
                getJSONArray("offers").getJSONObject(0).put("reason", "moon-phase").put("available", true)
                getJSONArray("visits").getJSONObject(2).put("state", "FROZEN")
                getJSONArray("visits").getJSONObject(3).put("reason", "other-planet")
            },
        )
        val wallet = coins.wallet("a").valueOrNull()!!
        assertEquals(CoinsExchangeReason.UNKNOWN, wallet.offers.single().reason)
        assertEquals(CoinVisitState.UNKNOWN, wallet.visits[2].state)
        assertEquals(CoinVisitReason.UNKNOWN, wallet.visits[3].reason)
    }

    @Test
    fun `a wallet that contradicts the rules is unavailable`() = runTest {
        val good = example("coins-wallet-valid")
        fun JSONObject.visit(index: Int) = getJSONArray("visits").getJSONObject(index)
        val bad = listOf<JSONObject.() -> Unit>(
            { put("balance", -1) },
            { put("balance", 1.5) },
            { put("balance", "65") },
            { put("balance", 4_000_000_000L) },
            { put("pending_coins", -1) },
            { remove("balance") },
            { remove("membership") },
            { put("enabled", "true") },
            { put("premium_until", "0001-01-01T00:00:00Z") },
            { put("premium_until", "tomorrow") },
            { getJSONObject("limits").put("day_resets_at", "9999-01-01T00:00:00Z") },
            { visit(1).put("release_at", "2026-12-22T11:59:59Z") },
            { visit(0).put("received_at", JSONObject.NULL) },
            { put("visits", JSONArray(List(21) { visit(2) })) },
            { put("offers", JSONArray(List(9) { getJSONArray("offers").getJSONObject(0) })) },
            { put("visits", JSONArray().put("text")) },
            { remove("own_station_ids") },
            { put("own_station_ids", JSONArray().put(1)) },
            { put("own_station_ids", JSONArray(List(101) { "a0000000-0000-4000-8000-000000000009" })) },
        ).map { good.edited(it).toString() } + listOf("", "[]", "<html>", "{", "{}", " ".repeat(200_000))
        bad.forEach { body ->
            phone.answer(body)
            assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.wallet("a"), body.take(80))
        }
        assertEquals(bad.size, phone.server.requestCount)
    }

    @Test
    fun `B-BR-COIN-14 the ledger is read page by page`() = runTest {
        phone.answer(example("coins-ledger-valid"))
        val page = coins.ledger("a", null).valueOrNull()!!
        assertEquals(listOf(CoinsLedgerKind.REVERSAL, CoinsLedgerKind.REDEEM, CoinsLedgerKind.EARN), page.entries.map { it.kind })
        assertEquals(listOf(-10, -100, 10), page.entries.map { it.coins })
        assertEquals(Instant.parse("2026-12-29T12:00:00Z"), page.entries[1].premiumUntil)
        assertEquals(4L, page.nextBefore)
        phone.answer(JSONObject().put("items", JSONArray()).put("next_before", JSONObject.NULL))
        assertNull(coins.ledger("a", 4).valueOrNull()!!.nextBefore)
        assertFalse(JSONObject(phone.server.takeRequest().body.readUtf8()).has("before"))
        val second = phone.server.takeRequest()
        assertEquals("/v1/coins/ledger", second.path)
        assertEquals(listOf(4, 20), JSONObject(second.body.readUtf8()).run { listOf(getInt("before"), getInt("limit")) })
    }

    @Test
    fun `B-BR-COIN-14 a ledger page that repeats, skips or lies is unavailable`() = runTest {
        val good = example("coins-ledger-valid")
        fun JSONObject.entry(index: Int) = getJSONArray("items").getJSONObject(index)
        listOf<JSONObject.() -> Unit>(
            { entry(1).put("sequence", 9) },
            { entry(0).put("sequence", 0) },
            { put("next_before", 5) },
            { entry(0).put("coins", 10) },
            { entry(1).put("coins", 0) },
            { entry(2).put("coins", -10) },
            { entry(2).put("balance_after", -1) },
            { put("items", JSONArray(List(21) { index -> entry(2).edited { put("sequence", 100 - index) } })) },
        ).forEach {
            phone.answer(good.edited(it))
            assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.ledger("a", null))
        }
        phone.answer(good)
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.ledger("a", 9), "a page must be older than its cursor")
    }

    @Test
    fun `B-BR-COIN-01 commands are signed and each has its own operation`() = runTest {
        val member = example("coins-membership-valid")
        phone.answerSigned(member)
        assertEquals(CoinsResult.Ok(CoinsMembership(joined = true)), coins.join("a", "installation", "coins-terms-v1"))
        phone.answerSigned(member.edited { put("show_guardian", true) })
        assertEquals(CoinsResult.Ok(CoinsMembership(joined = true, showGuardian = true)), coins.showGuardian("a", true))
        phone.answerSigned(member.edited { put("joined", false) })
        assertEquals(CoinsResult.Ok(CoinsMembership(joined = false)), coins.leave("a"))

        assertEquals(listOf("/v1/coins/join", "/v1/coins/settings", "/v1/coins/leave"), phone.signed.map { it.path })
        assertEquals(
            listOf(mapOf("installation_id" to "installation", "terms_version" to "coins-terms-v1"), mapOf("show_guardian" to true), emptyMap()),
            phone.signed.map { it.body.toMap() },
        )
        assertEquals(3, phone.signed.map { UUID.fromString(it.operationId) }.toSet().size)
        assertEquals(0, phone.server.requestCount)
    }

    @Test
    fun `an answer that does not show what the command asked for is no success`() = runTest {
        phone.answerSigned(example("coins-membership-valid"))
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.leave("a"))
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.showGuardian("a", true))
        phone.answerSigned(example("coins-membership-valid").edited { put("joined", false) })
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.join("a", "installation", "coins-terms-v1"))
    }

    @Test
    fun `B-BR-COIN-16 an exchange counts only with its own operation and offer`() = runTest {
        val good = example("coins-redemption-valid")
        val operation = good.getString("operation_id")
        phone.answerSigned(good)
        val done = CoinsResult.Ok(CoinsRedemption(10, Instant.parse("2026-12-29T12:00:00Z")))
        assertEquals(done, coins.redeem("a", "premium-7d", operation))
        assertEquals(done, coins.redeem("a", "premium-7d", operation), "a repetition returns the first result")
        assertEquals(CoinsServerFixture.Signed("/v1/coins/redeem", operation, "a", phone.signed[0].body), phone.signed[0])
        assertEquals(mapOf("operation_id" to operation, "offer" to "premium-7d"), phone.signed[1].body.toMap())
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.redeem("a", "premium-7d", UUID.randomUUID().toString()))
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.redeem("a", "premium-30d", operation))
        listOf<JSONObject.() -> Unit>(
            { put("balance", -1) },
            { put("premium_until", JSONObject.NULL) },
            { put("premium_until", "2026-12-22T12:00:00Z") },
            { remove("offer") },
        ).forEach {
            phone.answerSigned(good.edited(it))
            assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.redeem("a", "premium-7d", operation))
        }
    }

    @Test
    fun `every stable code has its failure and an unknown one decides nothing`() = runTest {
        val codes = mapOf(
            "coins.off" to (503 to CoinsFailure.OFF), "coins.auth-required" to (401 to CoinsFailure.SESSION_REQUIRED),
            "coins.device-in-use" to (409 to CoinsFailure.DEVICE_IN_USE), "coins.terms-outdated" to (409 to CoinsFailure.TERMS_OUTDATED),
            "coins.not-joined" to (409 to CoinsFailure.NOT_JOINED), "coins.first-exchange" to (409 to CoinsFailure.FIRST_EXCHANGE),
            "coins.insufficient" to (409 to CoinsFailure.INSUFFICIENT_BALANCE), "coins.premium-active" to (409 to CoinsFailure.PREMIUM_ACTIVE),
            "coins.premium-bank-full" to (409 to CoinsFailure.PREMIUM_BANK_FULL), "coins.suspended" to (409 to CoinsFailure.SUSPENDED),
            "coins.invalid" to (400 to CoinsFailure.UNAVAILABLE), "coins.conflict" to (409 to CoinsFailure.UNAVAILABLE),
            "coins.quota" to (429 to CoinsFailure.UNAVAILABLE), "coins.unavailable" to (503 to CoinsFailure.UNAVAILABLE),
            "coins.from-the-future" to (409 to CoinsFailure.UNAVAILABLE), "driver-profile.unauthorized" to (401 to CoinsFailure.SESSION_REQUIRED),
        )
        codes.forEach { (code, expected) ->
            val (status, failure) = expected
            phone.refuse(status, code)
            assertEquals(failed(failure), coins.wallet("a"), code)
            phone.signedError = PhotoOperationRefused(status, code, null)
            assertEquals(failed(failure), coins.redeem("a", "premium-7d", "op"), code)
        }
        assertEquals(codes.size, phone.server.requestCount, "no refusal is repeated")
    }

    @Test
    fun `B-BR-COIN-19 a server without the routes answers off, and other answers decide nothing`() = runTest {
        mapOf(
            404 to CoinsFailure.OFF, 405 to CoinsFailure.OFF, 401 to CoinsFailure.SESSION_REQUIRED, 403 to CoinsFailure.UNAVAILABLE,
            204 to CoinsFailure.UNAVAILABLE, 429 to CoinsFailure.UNAVAILABLE, 500 to CoinsFailure.UNAVAILABLE, 502 to CoinsFailure.UNAVAILABLE,
        ).forEach { (status, failure) ->
            phone.server.enqueue(MockResponse().setResponseCode(status).apply { if (status != 204) setBody("404 page not found") })
            assertEquals(failed(failure), coins.wallet("a"), "$status")
        }
    }

    @Test
    fun `every route of an older server answers off`() = runTest {
        phone.signedError = PhotoOperationRefused(404, null, null)
        repeat(7) { phone.answer("404 page not found", 404) }
        listOf<CoinsResult<*>>(
            coins.wallet("a"), coins.ledger("a", null), coins.join("a", "id", "terms"), coins.leave("a"),
            coins.showGuardian("a", true), coins.redeem("a", "offer", "op"), phone.community.missions(MissionQuery.InCity(CITY)),
            phone.community.goal(CITY), phone.community.monthlyRanking(DriverRanking(DriverArea.CITY, CITY)),
            phone.community.guardian(STATION), phone.community.standing("a", CITY),
        ).forEach { assertEquals(failed(CoinsFailure.OFF), it) }
        assertEquals(7, phone.server.requestCount)
    }

    @Test
    fun `a redirect is not followed`() = runTest {
        phone.server.enqueue(MockResponse().setResponseCode(307).setHeader("Location", phone.server.url("/elsewhere")))
        assertEquals(failed(CoinsFailure.UNAVAILABLE), coins.wallet("a"))
        assertEquals(1, phone.server.requestCount)
    }

    @Test
    fun `failures on the phone and on the network have their own answers`() = runTest {
        mapOf(
            StoreSignInRequired() to CoinsFailure.SESSION_REQUIRED,
            IOException("photo.identity-changed") to CoinsFailure.SESSION_REQUIRED,
            AnonymousProofRefused(401, "account.session-expired") to CoinsFailure.SESSION_REQUIRED,
            AnonymousProofRefused(404, null) to CoinsFailure.UNAVAILABLE,
            ContributionRateLimited(60) to CoinsFailure.UNAVAILABLE,
            IOException("photo.unavailable") to CoinsFailure.UNAVAILABLE,
            IllegalStateException("keystore") to CoinsFailure.UNAVAILABLE,
            SocketTimeoutException("timeout") to CoinsFailure.OFFLINE,
        ).forEach { (error, failure) ->
            phone.signedError = error
            assertEquals(failed(failure), coins.redeem("a", "premium-7d", "op"), error.toString())
        }
        phone.server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
        assertEquals(failed(CoinsFailure.OFFLINE), coins.wallet("a"))
        assertEquals(1, phone.server.requestCount, "a broken connection is not repeated")
        phone.stop()
        assertEquals(failed(CoinsFailure.OFFLINE), coins.wallet("a"))
    }

    @Test
    fun `an answer that arrives after the account changed is dropped`() = runTest {
        phone.answerSigned(example("coins-redemption-valid"))
        phone.beforeAnswer = { phone.active = "b" }
        assertEquals(failed(CoinsFailure.SESSION_REQUIRED), coins.redeem("a", "premium-7d", example("coins-redemption-valid").getString("operation_id")))
        assertEquals(failed(CoinsFailure.SESSION_REQUIRED), coins.wallet("a"))
        assertEquals(failed(CoinsFailure.SESSION_REQUIRED), coins.wallet(""))
        assertEquals(0, phone.server.requestCount, "nothing is asked for an account that left")
    }

    @Test
    fun `cancellation passes through and closes the call`() = runBlocking {
        phone.server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE))
        val reading = async(Dispatchers.IO) { coins.wallet("a") }
        phone.server.takeRequest(5, TimeUnit.SECONDS)
        val started = System.nanoTime()
        reading.cancelAndJoin()
        assertTrue(TimeUnit.NANOSECONDS.toSeconds(System.nanoTime() - started) < 5)
        phone.signedError = CancellationException("closed")
        assertThrows<CancellationException> { runBlocking { coins.leave("a") } }
        Unit
    }

    @Test
    fun `errors never carry the session`() {
        val texts = listOf(CoinsRefused(CoinsFailure.OFF), CoinsMalformed("balance")).map(Any::toString)
        texts.forEach { assertFalse("secret" in it || "/v1/" in it, it) }
        assertNotEquals(texts[0], texts[1])
    }
}
