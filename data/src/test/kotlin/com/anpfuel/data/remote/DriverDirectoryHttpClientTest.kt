package com.anpfuel.data.remote

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.usecase.community.CommunityDrivers
import com.anpfuel.domain.community.DriverArea
import com.anpfuel.domain.community.DriverPhoto
import com.anpfuel.domain.community.DriverPhotoReason
import com.anpfuel.domain.community.DriverPhotoRemoved
import com.anpfuel.domain.community.DriverPhotoReport
import com.anpfuel.domain.community.DriverProfile
import com.anpfuel.domain.community.DriverRanking
import com.anpfuel.domain.community.DriverSessionRequired
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.valueobject.BrazilianState
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.io.IOException
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class DriverDirectoryHttpClientTest {
    private val auth = mockk<AuthFlow>()
    private val proof = mockk<PhotoProofTransport>()
    private val session = PortableAuth.Session("family", "owner", "synthetic", "fixture", Long.MAX_VALUE, Long.MAX_VALUE)
    private val profile = """{"public_alias":"abcd-efgh-jkmn","contributions":5,"has_photo":false}"""
    private val driver = DriverProfile("abcd-efgh-jkmn", 5, false)
    private val ranking = DriverRanking(DriverArea.BRAZIL, null)
    private val jpeg = DriverPhoto(byteArrayOf(-1, -40, -1, -39), 95, 0.98)

    private fun directory(origin: String = "https://example.invalid"): CommunityDrivers {
        every { proof.origin } returns origin
        return CommunityDrivers(DriverDirectoryHttpClient(proof, auth, OkHttpClient()))
    }

    @Test
    fun publicReadsUseOnlyTheRequestedRegionOrAlias() = runTest {
        MockWebServer().use { server ->
            val api = directory(server.url("/").toString())
            val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
            for ((area, query) in listOf(
                DriverArea.BRAZIL to "",
                DriverArea.STATE to "state=MT&",
                DriverArea.CITY to "state=MT&municipality_code=5103403&",
            )) {
                server.enqueue(MockResponse().setBody("""{"items":[$profile]}"""))
                assertEquals(listOf(driver), api.ranking(DriverRanking(area, city)))
                val call = server.takeRequest()
                assertEquals("/v1/community/drivers/ranking?${query}limit=20", call.path)
                assertNull(call.getHeader("Authorization"))
                assertNull(call.getHeader("Signature"))
                assertEquals("no-store", call.getHeader("Cache-Control"))
            }
            server.enqueue(MockResponse().setBody(profile))
            assertEquals(driver, api.profile(driver))
            assertEquals("/v1/community/drivers/${driver.alias}", server.takeRequest().path)
            verify(exactly = 0) { auth.refreshSession() }
        }
    }

    @Test
    fun theChosenPublicNameIsReadAndAMissingOrNullNameKeepsTheAlias() = runTest {
        MockWebServer().use { server ->
            val api = directory(server.url("/").toString())
            val named = """{"public_alias":"aaaa-efgh-jkmn","public_name":"Marina Souza","contributions":5,"has_photo":false}"""
            val unnamed = """{"public_alias":"abcd-efgh-jkmm","public_name":null,"contributions":5,"has_photo":false}"""
            server.enqueue(MockResponse().setBody("""{"items":[$named,$unnamed,$profile]}"""))
            val rows = api.ranking(ranking)
            assertEquals(listOf("Marina Souza", null, null), rows.map { it.publicName })
            assertEquals(listOf("Marina Souza", "abcd-efgh-jkmm", "abcd-efgh-jkmn"), rows.map { it.shownName })
        }
    }

    @Test
    fun redirectsDuplicateAliasesInvalidPayloadsAndOversizedPhotosFailClosed() = runTest {
        MockWebServer().use { server ->
            val api = directory(server.url("/").toString())
            server.enqueue(MockResponse().setResponseCode(302).addHeader("Location", server.url("/private")))
            assertTrue(runCatching { api.ranking(ranking) }.exceptionOrNull() is IOException)
            for (body in listOf("$profile,$profile", profile.replace("5", "5.1"), profile.replace("abcd", "../x"))) {
                server.enqueue(MockResponse().setBody("""{"items":[$body]}"""))
                assertTrue(runCatching { api.ranking(ranking) }.isFailure)
            }
            server.enqueue(MockResponse().setBody(profile.replace("abcd", "qrst")))
            assertTrue(runCatching { api.profile(driver) }.isFailure)
            server.enqueue(MockResponse().addHeader("Content-Type", "image/jpeg").setBody("a".repeat(DriverPhoto.MAX_BYTES + 1)))
            assertTrue(runCatching { api.photo(driver.copy(hasPhoto = true)) }.isFailure)
            assertEquals(6, server.requestCount)
        }
    }

    @Test
    fun onlyTheSameSignedOwnerCanExplicitlyPublishAndRemoveThePreview() = runTest {
        val api = directory()
        every { auth.refreshSession() } returns AuthApiResult.Ok(null)
        assertTrue(runCatching { api.mine() }.exceptionOrNull() is DriverSessionRequired)
        every { auth.refreshSession() } returns AuthApiResult.Ok(session)
        coEvery { proof.localScope() } returns "account:owner:key"
        val commands = mutableListOf<JSONObject>()
        val paths = mutableListOf<String>()
        coEvery { proof.post(capture(paths), any(), capture(commands), "account:owner:key") } answers {
            JSONObject(profile).put("has_photo", paths.last().endsWith("/photo"))
        }
        val owner = api.mine()
        assertTrue(runCatching { api.publish(owner, jpeg, false) }.isFailure)
        every { auth.refreshSession() } returns AuthApiResult.Ok(session.copy(familyId = "replaced"))
        assertTrue(runCatching { api.publish(owner, jpeg, true) }.isFailure)
        every { auth.refreshSession() } returns AuthApiResult.Ok(session)
        coEvery { proof.localScope() } returns "account:owner:new-key"
        assertTrue(runCatching { api.publish(owner, jpeg, true) }.isFailure)
        coEvery { proof.localScope() } returns "account:owner:key"
        val updated = api.publish(owner, jpeg, true)
        assertTrue(runCatching { api.remove(updated, false) }.isFailure)
        assertFalse(api.remove(updated, true).profile.hasPhoto)
        assertEquals(listOf("/v1/community/drivers/me", "/v1/community/drivers/me/photo",
            "/v1/community/drivers/me/photo/remove"), paths)
        assertTrue(commands.all { it.getString("family_id") == "family" && it.getString("access_token") == "synthetic" })
        assertTrue(commands[1].getBoolean("publish"))
        assertEquals("/9j/2Q==", commands[1].getString("jpeg_base64"))
        assertFalse(commands[2].has("jpeg_base64"))
        assertFalse(commands[2].has("publish"))
    }

    @Test
    fun aSignedReportSendsOnlyTheReasonAndReadsEveryDocumentedOutcome() = runTest {
        val api = directory()
        val shown = driver.copy(hasPhoto = true)
        every { auth.refreshSession() } returns AuthApiResult.Ok(null)
        assertTrue(runCatching { api.report(shown, DriverPhotoReason.HATE) }.exceptionOrNull() is DriverSessionRequired)
        every { auth.refreshSession() } returns AuthApiResult.Ok(session)
        coEvery { proof.localScope() } returns "account:owner:key"
        val path = "/v1/community/drivers/abcd-efgh-jkmn/photo/report"
        val commands = mutableListOf<JSONObject>()
        fun receipt(reason: String, replayed: Boolean) =
            JSONObject("""{"receipt":{"report_id":"r","reason":"$reason","created_at":"2026-12-16T12:00:00Z","replayed":$replayed}}""")
        coEvery { proof.post(path, any(), capture(commands), "account:owner:key") } returnsMany
            listOf(receipt("HATE", false), receipt("SPAM", true))
        assertEquals(DriverPhotoReport.RECEIVED, api.report(shown, DriverPhotoReason.HATE))
        assertEquals(DriverPhotoReport.REPEATED, api.report(shown, DriverPhotoReason.HATE))
        assertEquals(setOf("family_id", "access_token", "reason"), commands.first().keys().asSequence().toSet())
        assertEquals("HATE", commands.first().getString("reason"))

        for ((refused, expected) in listOf(
            PhotoOperationRefused(400, "driver-profile.own-photo") to DriverPhotoReport.OWN,
            PhotoOperationRefused(404, "driver-profile.not-found") to DriverPhotoReport.GONE,
            PhotoOperationRefused(429, "driver-profile.rate-limited", 60) to DriverPhotoReport.LIMIT,
        )) {
            coEvery { proof.post(path, any(), any(), any()) } throws refused
            assertEquals(expected, api.report(shown, DriverPhotoReason.HATE))
        }
        // An unknown answer is a failure, never a false confirmation.
        for (refused in listOf(PhotoOperationRefused(400, "driver-profile.invalid"), PhotoOperationRefused(404), PhotoOperationRefused(503))) {
            coEvery { proof.post(path, any(), any(), any()) } throws refused
            assertTrue(runCatching { api.report(shown, DriverPhotoReason.HATE) }.exceptionOrNull() is IOException)
        }
        coEvery { proof.post(path, any(), any(), any()) } returns JSONObject("{}")
        assertTrue(runCatching { api.report(shown, DriverPhotoReason.HATE) }.isFailure)
    }

    @Test
    fun anImageRemovedByModerationIsNotANetworkFailure() = runTest {
        val api = directory()
        every { auth.refreshSession() } returns AuthApiResult.Ok(session)
        coEvery { proof.localScope() } returns "account:owner:key"
        coEvery { proof.post("/v1/community/drivers/me", any(), any(), any()) } returns JSONObject(profile)
        val owner = api.mine()
        coEvery { proof.post("/v1/community/drivers/me/photo", any(), any(), any()) } throws
            PhotoOperationRefused(409, "driver-profile.photo-removed") andThenThrows
            PhotoOperationRefused(409, "driver-profile.superseded")
        assertTrue(runCatching { api.publish(owner, jpeg, true) }.exceptionOrNull() is DriverPhotoRemoved)
        assertTrue(runCatching { api.publish(owner, jpeg, true) }.exceptionOrNull() is PhotoOperationRefused)
    }
}
