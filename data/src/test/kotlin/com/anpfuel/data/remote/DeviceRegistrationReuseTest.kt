package com.anpfuel.data.remote

import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.local.auth.AndroidAnonymousDeviceKeys
import com.anpfuel.data.local.auth.DeviceRegistrationStore
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/**
 * The server allows ten registrations an hour for one key and one address, so a
 * phone registers its key once and not again every time Android starts the app.
 */
class DeviceRegistrationReuseTest {

    /** What the identity module of the server does: it only accepts proofs of keys it knows. */
    private class IdentityServer : Dispatcher() {
        val contributors = mutableMapOf<String, String>()
        var registrations = 0
        var binds = 0
        var acceptsSignedCalls = true
        val paths = mutableListOf<String>()

        override fun dispatch(request: RecordedRequest): MockResponse = synchronized(this) {
            val path = request.requestUrl!!.encodedPath
            paths += path
            val body = request.body.readUtf8()
            when (path) {
                "/v1/identity/challenges" -> JSONObject(body).let {
                    json(201, JSONObject().put("challenge_id", CHALLENGE).put("nonce", "$CHALLENGE.${"1".repeat(32)}")
                        .put("fingerprint", it.getString("fingerprint")).put("purpose", it.getString("purpose")))
                }
                "/v1/contributors" -> {
                    registrations++
                    val fingerprint = JSONObject(body).getJSONObject("public_jwk").getString("x")
                    val contributor = contributors.getOrPut(fingerprint) { "contributor-of-$fingerprint" }
                    json(201, JSONObject().put("contributor_id", contributor).put("key_id", "key-1"))
                }
                "/v1/accounts/bindings/bind" -> {
                    binds++
                    val doc = JSONObject(body)
                    if (contributors[doc.getString("proof").substringBefore('.')] == doc.getString("contributor_id")) {
                        json(200, JSONObject().put("binding", JSONObject()))
                    } else {
                        refusal(401, "account.key-proof-denied")
                    }
                }
                else -> if (acceptsSignedCalls && request.getHeader("Signature-Keyid") in contributors) {
                    json(200, JSONObject().put("ok", true))
                } else {
                    refusal(401, "privacy.auth-required")
                }
            }
        }

        private fun json(status: Int, doc: JSONObject) = MockResponse().setResponseCode(status).setBody(doc.toString())
        private fun refusal(status: Int, code: String) =
            json(status, JSONObject().put("error", JSONObject().put("code", code).put("message", "refused")))
    }

    private val backend = IdentityServer()
    private val server = MockWebServer().apply { dispatcher = backend }
    private val keys = mockk<AndroidAnonymousDeviceKeys>()
    private val auth = mockk<AuthFlow>()
    private var stored: String? = null
    private val registrations get() = DeviceRegistrationStore({ stored }, { stored = it })
    private var fingerprint = "fp:" + "a".repeat(64)

    @BeforeEach
    fun start() {
        server.start()
        every { keys.ensureKey() } returns true
        every { keys.fingerprint() } answers { fingerprint }
        every { keys.publicJwk() } answers { fingerprint to "synthetic-y" }
        every { keys.signDigest(any()) } returns ByteArray(64) { 1 }
        every { keys.signSha256Digest(any()) } returns ByteArray(64) { 1 }
        every { auth.rehydrate() } returns AuthFlow.AuthState.LoggedOut
    }

    @AfterEach
    fun stop() = server.shutdown()

    @Test
    fun `a new process does not register the same key again`() = runTest {
        read(newProcess())
        backend.paths.clear()

        read(newProcess())

        assertEquals(1, backend.registrations)
        assertEquals(listOf("/v1/identity/challenges", READ), backend.paths)
    }

    @Test
    fun `a key the server no longer knows is registered again and the same call succeeds`() = runTest {
        read(newProcess())
        backend.contributors.clear()

        read(newProcess())
        read(newProcess())

        assertEquals(2, backend.registrations)
    }

    @Test
    fun `a refusal that registration does not cure ends after one more attempt`() = runTest {
        read(newProcess())
        backend.acceptsSignedCalls = false
        val process = newProcess()
        backend.paths.clear()

        repeat(3) {
            val refused = runCatching { read(process) }.exceptionOrNull()
            assertEquals(401, (refused as PhotoOperationRefused).status)
        }

        assertEquals(2, backend.registrations)
        assertEquals(4, backend.paths.count { it == READ })
    }

    @Test
    fun `an outage neither forgets the registration nor repeats the call`() = runTest {
        read(newProcess())
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) =
                if (request.path == READ) MockResponse().setResponseCode(503) else backend.dispatch(request)
        }
        assertEquals(503, (runCatching { read(newProcess()) }.exceptionOrNull() as PhotoOperationRefused).status)
        server.dispatcher = backend

        read(newProcess())

        assertEquals(1, backend.registrations)
    }

    /** A server that cannot look a key up may also answer 401: only a new registration replaces the old one. */
    @Test
    fun `a refusal keeps the record until a new registration succeeded`() = runTest {
        for (refusal in listOf(429, 503, 401)) {
            stored = null
            read(newProcess())
            val record = stored
            val before = backend.registrations
            backend.acceptsSignedCalls = false
            server.dispatcher = refusingRegistrations(refusal)

            val process = newProcess()
            val refused = runCatching { read(process) }.exceptionOrNull()
            assertEquals(401, (refused as? PhotoOperationRefused)?.status, "the caller sees the refusal of its own call: $refused")
            assertEquals(record, stored)

            // The database is back, and the quota of new registrations stays spent.
            backend.acceptsSignedCalls = true
            repeat(3) { read(process) }
            read(newProcess())
            assertEquals(before, backend.registrations)
            server.dispatcher = backend
        }
    }

    @Test
    fun `a refused binding keeps the record until a new registration succeeded`() = runTest {
        signIn("account-a", fingerprint)
        read(newProcess())
        val record = stored
        val known = backend.contributors.toMap()
        backend.contributors.clear()
        server.dispatcher = refusingRegistrations(503)

        val process = newProcess()
        val refused = runCatching { read(process) }.exceptionOrNull()
        assertEquals("account.key-proof-denied", (refused as? AnonymousProofRefused)?.code, "$refused")
        assertEquals(record, stored)

        backend.contributors.putAll(known)
        read(process)
        assertEquals(1, backend.registrations)
    }

    private fun refusingRegistrations(status: Int) = object : Dispatcher() {
        override fun dispatch(request: RecordedRequest) =
            if (request.path == "/v1/contributors") MockResponse().setResponseCode(status) else backend.dispatch(request)
    }

    @Test
    fun `a new key after a reinstall is registered`() = runTest {
        read(newProcess())
        fingerprint = "fp:" + "b".repeat(64)

        read(newProcess())

        assertEquals(2, backend.registrations)
    }

    @Test
    fun `a stored record nobody can read only costs one registration`() = runTest {
        read(newProcess())
        stored = "not a record"

        read(newProcess())
        read(newProcess())

        assertEquals(2, backend.registrations)
    }

    @Test
    fun `another server does not inherit the registration`() {
        registrations.save("https://one.example.invalid", fingerprint, "contributor-1")

        assertNull(registrations.contributorOf("https://two.example.invalid", fingerprint))
        assertEquals("contributor-1", registrations.contributorOf("https://one.example.invalid", fingerprint))
    }

    @Test
    fun `every account keeps the registration of its own key`() = runTest {
        val anonymous = fingerprint
        read(newProcess())
        signIn("account-a", "fp:" + "c".repeat(64))
        read(newProcess())
        fingerprint = anonymous
        every { auth.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        read(newProcess())
        signIn("account-a", "fp:" + "c".repeat(64))
        read(newProcess())

        assertEquals(2, backend.registrations)
        assertEquals(2, backend.binds, "each process of the account confirms its binding")
    }

    @Test
    fun `an account whose key the server forgot registers and binds before it writes`() = runTest {
        signIn("account-a", fingerprint)
        read(newProcess())
        backend.contributors.clear()

        // The caller sends this request itself, so only the binding can discover the lost key.
        val headers = newProcess().postProofHeaders("/v1/community/user-reports", "{}".toByteArray())

        assertEquals(fingerprint, headers["Signature-Keyid"])
        assertEquals(2, backend.registrations)
        assertTrue(fingerprint in backend.contributors)
    }

    @Test
    fun `a session the server refuses does not register the key again`() = runTest {
        signIn("account-a", fingerprint)
        read(newProcess())
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) =
                if (request.path == "/v1/accounts/bindings/bind") {
                    MockResponse().setResponseCode(401).setBody("""{"error":{"code":"account.session-revoked"}}""")
                } else {
                    backend.dispatch(request)
                }
        }

        assertThrows(IOException::class.java) { kotlinx.coroutines.runBlocking { read(newProcess()) } }

        assertEquals(1, backend.registrations)
    }

    private fun signIn(account: String, key: String) {
        fingerprint = key
        val session = PortableAuth.Session("family", account, "access", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
        every { auth.rehydrate() } returns AuthFlow.AuthState.Active(session)
    }

    private suspend fun read(process: PhotoProofTransport) = process.get(READ)

    private fun newProcess(): PhotoProofTransport {
        val origin = server.url("/").toString().trimEnd('/')
        return PhotoProofTransport(keys, AnonymousProofHttpClient(OkHttpClient(), origin), auth, origin, OkHttpClient(), registrations)
    }

    private companion object {
        const val CHALLENGE = "123e4567-e89b-12d3-a456-426614174000"
        const val READ = "/v1/privacy/training-consent"
    }
}
