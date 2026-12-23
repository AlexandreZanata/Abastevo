package com.anpfuel.data.remote.coins

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthKeyStore
import com.anpfuel.application.portable.AuthPorts
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.portable.AuthWallClock
import com.anpfuel.application.portable.PortableNonceSource
import com.anpfuel.data.local.auth.AccountHttpApi
import com.anpfuel.data.local.auth.SerializedAuthOperations
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.data.remote.coins.CoinsServerFixture.Companion.example
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.mockk
import java.time.Instant
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** The owner reads with the real session code, in front of a server that has its own clock. */
class CoinsSessionTest {
    private val phoneNow = System.currentTimeMillis() / 1000

    /** How far the phone is ahead of the server. */
    private var ahead = 0L
    private var issued = 0
    private var refreshAnswer: MockResponse? = null
    private var current: PortableAuth.Session? = null
    private val asked = mutableListOf<String>()

    private val server = MockWebServer().apply {
        dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = synchronized(asked) { answer(request) }
        }
        start()
    }
    private val sessions = object : AuthSessionStore {
        @Volatile var kept: PortableAuth.Session? = null
        override fun save(session: PortableAuth.Session) { kept = session }
        override fun load() = kept
        override fun clear() { kept = null }
    }
    private val keys = object : AuthKeyStore {
        override fun saveKey(backup: AuthFlow.KeyBackup) = Unit
        override fun loadKey(): AuthFlow.KeyBackup? = null
        override fun clearKey() = Unit
    }
    private val origin = server.url("/").toString()
    private val auth = AuthFlow(
        AuthPorts(sessions, keys, AuthWallClock { phoneNow }, PortableNonceSource { "nonce" }, AccountHttpApi(OkHttpClient(), origin), SerializedAuthOperations()),
    )
    private val coins = CoinsHttpClient(CoinsHttp(OkHttpClient(), origin), AccountCoinsProofs(mockk<PhotoProofTransport>(), auth))

    @AfterEach fun stop() = server.shutdown()

    /** A session that the server issued [age] seconds ago. */
    private fun issue(age: Long = 0) = PortableAuth.Session(
        "family", "a", "access-${++issued}", "refresh-$issued", phoneNow - ahead - age + 900, phoneNow - ahead - age + 2_592_000,
    ).also { current = it }

    private fun answer(request: RecordedRequest): MockResponse {
        val path = request.path!!.also { asked += it }
        val body = JSONObject(request.body.readUtf8())
        if (path == "/v1/accounts/sessions/refresh") {
            refreshAnswer?.let { return it }
            val next = issue()
            val json = JSONObject().put("family_id", next.familyId).put("account_id", next.accountId).put("access_token", next.accessToken)
                .put("refresh_token", next.refreshToken).put("access_expires_at", Instant.ofEpochSecond(next.accessExpiresAt).toString())
                .put("absolute_expires_at", Instant.ofEpochSecond(next.absoluteExpiresAt).toString())
            return MockResponse().setBody(JSONObject().put("session", json).toString())
        }
        val live = current?.takeIf { it.accessToken == body.getString("access_token") && phoneNow - ahead < it.accessExpiresAt }
        if (live == null) return refused(401, "coins.auth-required")
        return MockResponse().setBody(example(if (path == "/v1/coins/wallet") "coins-wallet-valid" else "coins-ledger-valid").toString())
    }

    private fun refused(status: Int, code: String) =
        MockResponse().setResponseCode(status).setBody("""{"error":{"code":"$code","message":"m","trace_id":"t"}}""")

    private fun count(path: String) = asked.count { it == path }

    @Test
    fun `without a network an old session is offline like a new one`() = runBlocking {
        server.shutdown()
        for (age in listOf(0L, 3600L)) {
            sessions.kept = issue(age)
            assertEquals(CoinsResult.Failed(CoinsFailure.OFFLINE), coins.wallet("a"), "session of $age s")
            assertEquals(CoinsResult.Failed(CoinsFailure.OFFLINE), coins.ledger("a", null), "session of $age s")
        }
        // A command needs the session first, so it says the same.
        assertEquals(CoinsResult.Failed(CoinsFailure.OFFLINE), coins.leave("a"))
        assertEquals("access-2", sessions.kept?.accessToken, "the session stays")
    }

    @Test
    fun `a server that cannot renew the session is not a missing network`() = runBlocking {
        sessions.kept = issue(3600)
        refreshAnswer = MockResponse().setResponseCode(503).setBody("<html>")
        assertEquals(CoinsResult.Failed(CoinsFailure.UNAVAILABLE), coins.wallet("a"))
    }

    @Test
    fun `a phone clock one hour ahead still reads the wallet`() = runBlocking {
        ahead = 3600
        sessions.kept = issue()
        repeat(3) { assertTrue(coins.wallet("a") is CoinsResult.Ok) }
        assertEquals(3 to 1, count("/v1/coins/wallet") to count("/v1/accounts/sessions/refresh"))
    }

    @Test
    fun `a phone clock one hour behind renews the session that the server refuses`() = runBlocking {
        ahead = -3600
        sessions.kept = issue(age = 1200)
        val answers = listOf(async { coins.wallet("a") }, async { coins.ledger("a", null) }, async { coins.wallet("a") }).awaitAll()
        assertTrue(answers.all { it is CoinsResult.Ok }, "$asked")
        assertEquals(1, count("/v1/accounts/sessions/refresh"), "one renewal for all of them")
        asked.clear()
        assertTrue(coins.wallet("a") is CoinsResult.Ok)
        assertEquals(listOf("/v1/coins/wallet"), asked.toList())
    }

    @Test
    fun `a session that the server ended is asked about once and then gone`() = runBlocking {
        sessions.kept = issue()
        current = null
        refreshAnswer = refused(401, "account.session-revoked")
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), coins.wallet("a"))
        assertEquals(listOf("/v1/coins/wallet", "/v1/accounts/sessions/refresh"), asked.toList())
        assertNull(sessions.kept)
    }

    @Test
    fun `a renewed session that is refused too is not renewed again`() = runBlocking {
        sessions.kept = issue()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = synchronized(asked) {
                if (request.path == "/v1/coins/wallet") refused(401, "coins.auth-required").also { asked += request.path!! } else answer(request)
            }
        }
        assertEquals(CoinsResult.Failed(CoinsFailure.SESSION_REQUIRED), coins.wallet("a"))
        assertEquals(2 to 1, count("/v1/coins/wallet") to count("/v1/accounts/sessions/refresh"))
    }
}
