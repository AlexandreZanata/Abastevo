package com.anpfuel.data.local.auth

import com.anpfuel.application.usecase.privacy.AccountArchive
import com.anpfuel.application.usecase.privacy.ArchiveState
import com.anpfuel.application.usecase.privacy.ArchiveState.Ready
import com.anpfuel.domain.portable.PortableAuth
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.security.MessageDigest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class AccountArchiveTest {
    private val owner = "account-a"
    private val family = "family-a"
    private val exportId = "aaaaaaaa-1111-4111-8111-111111111111"
    private val payload = """{"format":"account-export-v1","profile":{}}"""
    private val hash = MessageDigest.getInstance("SHA-256").digest(payload.toByteArray()).joinToString("") { "%02x".format(it) }
    private val first = PortableAuth.Session(
        accountId = owner, familyId = family, accessToken = "synthetic-proof", refreshToken = "not-on-wire",
        accessExpiresAt = 1000L, absoluteExpiresAt = 2000L,
    )
    @Volatile private var current: PortableAuth.Session? = first

    private fun metadata(status: String, size: Int = payload.length) = MockResponse().setBody(
        """{"export":{"id":"$exportId","status":"$status","format":"account-export-v1","size_bytes":$size,"sha256":"$hash"}}""",
    )
    private fun download(bytes: String = payload) = MockResponse().setBody(bytes)
        .addHeader("Content-Type", "application/json").addHeader("X-Content-SHA256", hash)
    private fun missing() = MockResponse().setResponseCode(404)
        .setBody("""{"error":{"code":"account.export-not-found"}}""")

    private fun scenario(test: MockWebServer.(AccountArchive) -> Unit) = MockWebServer().use { server ->
        server.start()
        val client = AccountArchiveHttp(OkHttpClient(), server.url("/").toString())
        server.test(AccountArchive(client) { current })
    }

    @Test
    fun onlyTheTypedEmptyStatusOrValidMetadataEnableTheService() = scenario { archive ->
        for ((response, expected) in listOf(
            MockResponse().setResponseCode(404) to ArchiveState.Off,
            MockResponse().setResponseCode(404).setBody("""{"error":{"code":"other"}}""") to ArchiveState.Off,
            missing() to ArchiveState.Available,
            MockResponse().setResponseCode(401) to ArchiveState.SignIn,
            MockResponse().setResponseCode(429) to ArchiveState.Limited,
            MockResponse().setResponseCode(503) to ArchiveState.Unavailable,
            metadata("REQUESTED") to ArchiveState.Pending,
            metadata("EXPIRED") to ArchiveState.Expired,
            metadata("FAILED") to ArchiveState.Failed,
            metadata("UNKNOWN") to ArchiveState.Unavailable,
            metadata("READY", 33 * 1024 * 1024) to ArchiveState.Unavailable,
        )) {
            enqueue(response)
            assertEquals(expected, archive.status(owner)?.state)
            assertEquals("/v1/accounts/exports/status", takeRequest().path)
        }
    }

    @Test
    fun requestCheckAndDownloadValidateOwnershipHeadersAndContent() = scenario { archive ->
        enqueue(missing())
        val initial = checkNotNull(archive.status(owner))
        val status = takeRequest()
        assertEquals("no-store", status.getHeader("Cache-Control"))
        assertEquals("POST", status.method)
        assertEquals(setOf("family_id", "access_token"), JSONObject(status.body.readUtf8()).keySet())
        enqueue(metadata("REQUESTED").setResponseCode(202))
        val pending = checkNotNull(archive.request(initial))
        assertEquals(ArchiveState.Pending, pending.state)
        assertEquals("/v1/accounts/exports", takeRequest().path)
        enqueue(metadata("READY"))
        val ready = checkNotNull(archive.status(owner))
        assertTrue(ready.state is Ready)
        takeRequest()
        enqueue(download())
        val output = ByteArrayOutputStream()
        assertEquals(ArchiveState.Saved, archive.save(ready, { output }).state)
        assertEquals(payload, output.toString("UTF-8"))
        val request = takeRequest()
        assertEquals("/v1/accounts/exports/download", request.path)
        assertEquals(exportId, JSONObject(request.body.readUtf8()).getString("export_id"))
    }

    @Test
    fun shortMismatchedReplacedOrExpiredFilesDoNotOpenTheDestination() = scenario { archive ->
        enqueue(metadata("READY"))
        val ready = checkNotNull(archive.status(owner))
        for ((response, expected) in listOf(
            download(payload.dropLast(1)) to ArchiveState.Unavailable,
            download(payload.replace("profile", "changed")) to ArchiveState.Unavailable,
            download().setHeader("X-Content-SHA256", "0".repeat(64)) to ArchiveState.Unavailable,
            MockResponse().setResponseCode(410) to ArchiveState.Expired,
            MockResponse().setResponseCode(401) to ArchiveState.SignIn,
            MockResponse().setResponseCode(302).addHeader("Location", url("/redirect")) to ArchiveState.Unavailable,
        )) {
            enqueue(response)
            assertEquals(expected, archive.save(ready, { throw AssertionError("unexpected write") }).state)
        }
        assertEquals(7, requestCount)
        enqueue(download())
        assertEquals(ArchiveState.Unavailable, archive.save(ready, { throw IOException("full") }).state)
    }

    @Test
    fun expiredAndReplacedSessionCannotUseAFilePickerOrAnExistingRequest() = scenario { archive ->
        enqueue(missing())
        val available = checkNotNull(archive.status(owner))
        enqueue(metadata("READY"))
        val ready = checkNotNull(archive.status(owner))
        for (replacement in listOf(null, first.copy(accountId = "account-b"), first.copy(familyId = "other"))) {
            current = replacement
            assertEquals(ArchiveState.SignIn, archive.save(ready, { throw AssertionError("unexpected write") }).state)
            assertEquals(null, archive.request(available))
        }
        assertEquals(2, requestCount)
    }

    @Test
    fun changeDuringDownloadAbortsBeforeSavingAndSuppressesStaleMetadata() = scenario { archive ->
        enqueue(metadata("READY"))
        val ready = checkNotNull(archive.status(owner))
        enqueue(download())
        val result = archive.save(ready, { throw AssertionError("unexpected write") }) {
            current = null
            true
        }
        assertEquals(ArchiveState.SignIn, result.state)
        assertEquals(null, archive.status(owner))
    }

    @Test
    fun sessionSwitchInsideARealNetworkExchangeDiscardsStatusAndReadyData() {
        for (responseDuringSwitch in listOf(metadata("READY"), missing())) {
            current = first
            scenario { archive ->
                dispatcher = object : okhttp3.mockwebserver.Dispatcher() {
                    override fun dispatch(request: okhttp3.mockwebserver.RecordedRequest): MockResponse {
                        current = first.copy(accountId = "other")
                        return responseDuringSwitch
                    }
                }
                assertEquals(null, archive.status(owner))
                assertEquals(1, requestCount)
            }
        }
    }

    @Test
    fun failedProbeCannotPretendToOfferARequest() = scenario { archive ->
        for (status in listOf(409, 410)) {
            enqueue(MockResponse().setResponseCode(status))
            val unavailable = checkNotNull(archive.status(owner))
            assertEquals(ArchiveState.Unavailable, unavailable.state)
            assertEquals(null, archive.request(unavailable))
        }
        assertEquals(2, requestCount)
    }

    @Test
    fun lateAccountSwitchAbortsTheRemainingWrites() = scenario { archive ->
        val bytes = "x".repeat(900_000)
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes.toByteArray()).joinToString("") { "%02x".format(it) }
        val body = """{"export":{"id":"$exportId","status":"READY","format":"account-export-v1","size_bytes":${bytes.length},"sha256":"$digest"}}"""
        enqueue(MockResponse().setBody(body))
        val ready = checkNotNull(archive.status(owner))
        enqueue(download(bytes).setHeader("X-Content-SHA256", digest))
        val out = object : ByteArrayOutputStream() {
            override fun write(b: ByteArray, off: Int, len: Int) {
                super.write(b, off, len)
                current = first.copy(familyId = "other")
            }
        }
        assertEquals(ArchiveState.SignIn, archive.save(ready, { out }).state)
        assertTrue(out.size() in 1 until bytes.length)
    }
}
