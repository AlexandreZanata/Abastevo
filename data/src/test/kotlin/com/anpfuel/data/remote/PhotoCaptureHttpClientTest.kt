package com.anpfuel.data.remote

import com.anpfuel.application.port.CaptureFix
import io.mockk.*
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class PhotoCaptureHttpClientTest {
    private val station = "d6c74c23-63db-4c24-a2e5-408cb23bad26"
    private val transport = mockk<PhotoProofTransport>()
    private val now = System.currentTimeMillis()
    private fun receipt() = JSONObject().put("capture_id", "589a13ba-1f78-41dc-a4ab-d63a511c73da")
        .put("station_id", station).put("issued_at", Instant.ofEpochMilli(now - 1000).toString())
        .put("camera_expires_at", Instant.ofEpochMilli(now + 119000).toString())
        .put("expires_at", Instant.ofEpochMilli(now + 86399000).toString()).put("policy_version", "photo-capture-community-v2")
    private fun prepare(response: JSONObject) {
        every { transport.origin } returns "https://example.invalid"
        every { transport.ownerScope() } returns "anonymous:synthetic"
        coEvery { transport.identityScope() } returns "anonymous:synthetic"
        coEvery { transport.post(any(), any(), any(), any()) } returns response
    }
    @Test fun `strict signed receipt and transient fix are bound to current owner station origin`() = runTest {
        prepare(receipt())
        val body = slot<JSONObject>()
        coEvery { transport.post("/v1/photo-captures", "capture-client", capture(body)) } returns receipt()
        val client = PhotoCaptureHttpClient(transport)
        val permission = client.authorize(station, "capture-client", CaptureFix(-12.5, -55.7, 10.0, now, true, true, false))
        assertEquals(station, permission.stationId)
        assertTrue(client.isCurrent(permission))
        assertEquals(now, Instant.parse(body.captured.getJSONObject("location").getString("captured_at")).toEpochMilli())
        every { transport.ownerScope() } returns "anonymous:other"
        assertFalse(client.isCurrent(permission))
        every { transport.ownerScope() } returns "anonymous:synthetic"
        every { transport.origin } returns "https://other.invalid"
        assertFalse(client.isCurrent(permission))
    }
    @Test fun `cross station stale longer deadlines changed identity and wrong policy are refused`() = runTest {
        listOf(
            receipt().put("station_id", "e7d85d34-74ec-5d35-b3f6-519dc44ce370"),
            receipt().put("camera_expires_at", Instant.ofEpochMilli(now - 1).toString()),
            receipt().put("camera_expires_at", Instant.ofEpochMilli(now + 120001).toString()),
            receipt().put("expires_at", Instant.ofEpochMilli(now + 86400001).toString()),
            receipt().put("policy_version", "different"),
        ).forEach { response ->
            prepare(response)
            try {
                PhotoCaptureHttpClient(transport).authorize(station, "capture-client", CaptureFix(-12.5,-55.7,10.0,now,true,true,false))
                fail<Unit>("invalid receipt accepted")
            } catch (_: java.io.IOException) { }
        }
        prepare(receipt())
        every { transport.ownerScope() } returns "anonymous:changed"
        try {
            PhotoCaptureHttpClient(transport).authorize(station, "capture-client", CaptureFix(-12.5,-55.7,10.0,now,true,true,false))
            fail<Unit>("changed owner accepted")
        } catch (_: java.io.IOException) { }
    }
    @Test fun `community capture omits GPS and developer preview entirely`() = runTest {
        prepare(receipt())
        val body=slot<JSONObject>()
        coEvery { transport.post("/v1/photo-captures","capture-client",capture(body),"anonymous:synthetic") } returns receipt()
        val permission=PhotoCaptureHttpClient(transport).authorizeCommunity(station,"capture-client")
        assertEquals(station,permission.stationId)
        assertFalse(body.captured.has("location"))
        assertFalse(body.captured.has("development_preview"))
        prepare(receipt().put("policy_version","photo-capture-v1"))
        assertThrows(java.io.IOException::class.java) { kotlinx.coroutines.runBlocking { PhotoCaptureHttpClient(transport).authorizeCommunity(station,"legacy-server") } }
    }


    private fun systemReceipt() = receipt()
        .put("camera_expires_at", Instant.ofEpochMilli(now + 599_000).toString())

    @Test fun `only system camera opt in accepts a ten minute deadline without GPS`() = runTest {
        prepare(systemReceipt())
        val body = slot<JSONObject>()
        coEvery { transport.post("/v1/photo-captures", "system", capture(body), "anonymous:synthetic") } returns systemReceipt()
        val client = PhotoCaptureHttpClient(transport)
        val permission = client.authorizeSystemCamera(station, "system")
        assertTrue(body.captured.getBoolean("system_camera"))
        assertEquals(setOf("system_camera", "client_capture_id", "station_id"), body.captured.keys().asSequence().toSet())
        assertEquals(600_000L, permission.cameraExpiresAtMillis - permission.issuedAtMillis)
        assertEquals(86_400_000L, permission.expiresAtMillis - permission.issuedAtMillis)
        assertTrue(runCatching { client.authorizeCommunity(station, "ordinary") }.exceptionOrNull() is java.io.IOException)
    }

    @Test fun `only explicit unsupported request falls back with same owner and strict ordinary deadline`() = runTest {
        prepare(receipt())
        val requests = mutableListOf<JSONObject>()
        coEvery {
            transport.post("/v1/photo-captures", "fallback", capture(requests), "anonymous:synthetic")
        } throws PhotoOperationRefused(400, "community.capture-invalid") andThen receipt()
        val result = PhotoCaptureHttpClient(transport).authorizeSystemCamera(station, "fallback")
        assertEquals(2, requests.size)
        assertTrue(requests[0].getBoolean("system_camera"))
        assertFalse(requests[1].has("system_camera"))
        assertTrue(requests.all { it.getString("client_capture_id") == "fallback" && it.getString("station_id") == station })
        assertEquals(120_000L, result.cameraExpiresAtMillis - result.issuedAtMillis)

        coEvery { transport.post(any(), "bad-fallback", any(), any()) } throws
            PhotoOperationRefused(400, "community.capture-invalid") andThen systemReceipt()
        assertTrue(runCatching {
            PhotoCaptureHttpClient(transport).authorizeSystemCamera(station, "bad-fallback")
        }.exceptionOrNull() is java.io.IOException)
    }

    @Test fun `uncertain response identity change and policy failures never authorize a second request`() = runTest {
        val failures = listOf(
            PhotoOperationRefused(400, "another.error"),
            PhotoOperationRefused(403, "community.capture-invalid"),
            PhotoOperationRefused(409), PhotoOperationRefused(429), PhotoOperationRefused(503),
            java.io.IOException("offline"),
        )
        failures.forEachIndexed { index, error ->
            prepare(receipt())
            val id = "attempt-$index"
            coEvery { transport.post(any(), id, any(), any()) } throws error
            val client = PhotoCaptureHttpClient(transport)
            assertSame(error, runCatching { client.authorizeSystemCamera(station, id) }.exceptionOrNull())
            coVerify(exactly = 1) { transport.post(any(), id, any(), any()) }
        }
        prepare(receipt())
        every { transport.ownerScope() } returns "another"
        coEvery { transport.post(any(), "changed", any(), any()) } throws PhotoOperationRefused(400, "community.capture-invalid")
        assertTrue(runCatching {
            PhotoCaptureHttpClient(transport).authorizeSystemCamera(station, "changed")
        }.exceptionOrNull() is java.io.IOException)
        coVerify(exactly = 1) { transport.post(any(), "changed", any(), any()) }
    }

    @Test fun `system camera cannot stretch deadline or change owner station or policy`() = runTest {
        listOf(
            systemReceipt().put("camera_expires_at", Instant.ofEpochMilli(now + 599_001).toString()),
            systemReceipt().put("camera_expires_at", Instant.ofEpochMilli(now + 300_000).toString()),
            systemReceipt().put("expires_at", Instant.ofEpochMilli(now + 86_399_001).toString()),
            systemReceipt().put("expires_at", Instant.ofEpochMilli(now + 599_000).toString()),
            systemReceipt().put("station_id", "e7d85d34-74ec-5d35-b3f6-519dc44ce370"),
            systemReceipt().put("policy_version", "photo-capture-ui-test-v1"),
        ).forEachIndexed { index, response ->
            prepare(response)
            val id = "receipt-$index"
            val client = PhotoCaptureHttpClient(transport)
            assertTrue(runCatching { client.authorizeSystemCamera(station, id) }.exceptionOrNull() is java.io.IOException)
            coVerify(exactly = 1) { transport.post(any(), id, any(), any()) }
        }
        prepare(systemReceipt())
        every { transport.ownerScope() } returns "another"
        assertTrue(runCatching {
            PhotoCaptureHttpClient(transport).authorizeSystemCamera(station, "wrong-owner")
        }.exceptionOrNull() is java.io.IOException)
    }

    private val fix = CaptureFix(-12.5, -55.7, 10.0, now, true, true, false)
    private val plain = JSONObject().put("client_capture_id", "id").put("station_id", station)

    @Test fun `a joined account sends its position with both cameras`() = runTest {
        listOf(false, true).forEach { system ->
            prepare(if (system) systemReceipt() else receipt())
            val body = slot<JSONObject>()
            coEvery { transport.post("/v1/photo-captures", "id", capture(body), "anonymous:synthetic") } returns if (system) systemReceipt() else receipt()
            val client = PhotoCaptureHttpClient(transport) { fix }
            val permission = if (system) client.authorizeSystemCamera(station, "id") else client.authorizeCommunity(station, "id")
            assertTrue(permission.locationSent)
            assertEquals(system, permission.forSystemCamera)
            val location = body.captured.remove("location") as JSONObject
            assertEquals(
                setOf(
                    "verdict", "permission_granted", "has_fix", "source_info_present", "simulated", "accuracy_m", "manual",
                    "captured_at", "lat", "lon",
                ),
                location.keySet(),
            )
            assertEquals("VERIFIED", location.getString("verdict"))
            assertEquals(now, Instant.parse(location.getString("captured_at")).toEpochMilli())
            val before = JSONObject(plain.toString()).apply { if (system) put("system_camera", true) }
            assertEquals(before.toString(), body.captured.toString())
            coVerify(exactly = 1) { transport.post(any(), "id", any(), any()) }
            clearMocks(transport)
        }
    }

    @Test fun `without evidence the request stays byte for byte the same`() = runTest {
        prepare(receipt())
        val bodies = mutableListOf<JSONObject>()
        coEvery { transport.post(any(), "id", capture(bodies), any()) } returns receipt()
        assertFalse(PhotoCaptureHttpClient(transport) { null }.authorizeCommunity(station, "id").locationSent)
        assertFalse(PhotoCaptureHttpClient(transport).authorizeCommunity(station, "id").locationSent)
        assertEquals(List(2) { plain.toString() }, bodies.map { it.toString() })
    }

    @Test fun `a server that refuses the position still gives the receipt`() = runTest {
        data class Case(val system: Boolean, val refusals: List<String>, val sent: List<Set<String>>)
        val position = setOf("location"); val camera = setOf("system_camera")
        listOf(
            Case(false, listOf("community.capture-invalid"), listOf(position, emptySet())),
            Case(false, listOf("community.location-forged"), listOf(position, emptySet())),
            Case(true, listOf("community.location-forged"), listOf(position + camera, camera)),
            Case(true, List(2) { "community.capture-invalid" }, listOf(position + camera, camera, emptySet())),
        ).forEach { case ->
            prepare(receipt())
            val bodies = mutableListOf<JSONObject>()
            val left = ArrayDeque(case.refusals)
            coEvery { transport.post(any(), "id", capture(bodies), "anonymous:synthetic") } answers {
                left.removeFirstOrNull()?.let { throw PhotoOperationRefused(400, it) } ?: receipt()
            }
            val client = PhotoCaptureHttpClient(transport) { fix }
            val permission = if (case.system) client.authorizeSystemCamera(station, "id") else client.authorizeCommunity(station, "id")
            assertFalse(permission.locationSent)
            assertEquals(case.sent, bodies.map { it.keySet() - setOf("client_capture_id", "station_id") })
            clearMocks(transport)
        }
    }

    @Test fun `no other failure of a request with a position is written twice`() = runTest {
        listOf(
            PhotoOperationRefused(400, "another.error"), PhotoOperationRefused(403, "community.capture-invalid"),
            PhotoOperationRefused(409), PhotoOperationRefused(429), PhotoOperationRefused(503), java.io.IOException("offline"),
        ).forEachIndexed { index, error ->
            prepare(receipt())
            val id = "position-$index"
            coEvery { transport.post(any(), id, any(), any()) } throws error
            assertSame(error, runCatching { PhotoCaptureHttpClient(transport) { fix }.authorizeSystemCamera(station, id) }.exceptionOrNull())
            coVerify(exactly = 1) { transport.post(any(), id, any(), any()) }
        }
        prepare(receipt())
        every { transport.ownerScope() } returns "another"
        coEvery { transport.post(any(), "changed", any(), any()) } throws PhotoOperationRefused(400, "community.location-forged")
        assertTrue(runCatching { PhotoCaptureHttpClient(transport) { fix }.authorizeCommunity(station, "changed") }.isFailure)
        coVerify(exactly = 1) { transport.post(any(), "changed", any(), any()) }
    }
}
