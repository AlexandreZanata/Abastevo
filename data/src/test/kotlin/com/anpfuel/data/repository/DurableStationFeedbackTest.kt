package com.anpfuel.data.repository

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.feedback.FeedbackWriteOutcome
import com.anpfuel.application.usecase.feedback.StationFeedbackCommand
import com.anpfuel.application.usecase.feedback.StationFeedbackCommand.Kind
import com.anpfuel.data.local.feedback.StationFeedbackVault
import com.anpfuel.data.remote.FeedbackHttpClient
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.repository.FeedbackRejectKind
import java.nio.file.Files
import java.util.UUID
import javax.crypto.KeyGenerator
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class DurableStationFeedbackTest {
    private val id = "f0000000-1111-4111-8111-000000000001"
    private val author = "f0000000-1111-4111-8111-000000000002"
    private var session: PortableAuth.Session? = PortableAuth.Session("a", author, "synthetic", "unused", 8000L, 9000L)
    private val sessions = object : AuthSessionStore {
        override fun load() = session
        override fun save(session: PortableAuth.Session) { this@DurableStationFeedbackTest.session = session }
        override fun clear() { session = null }
    }
    private val key = KeyGenerator.getInstance("AES").generateKey()
    private val root = Files.createTempDirectory("station-feedback").toFile()
    private val server = MockWebServer()
    private var enabled = true
    private var scheduled = 0
    private var time = 1000000L
    private fun vault(cap: Int = 100) = StationFeedbackVault(root, { key }, { true }, { time }, cap)
    private fun queue(cap: Int = 100) = DurableStationFeedback(
        FeedbackHttpClient(OkHttpClient(), server.url("/").toString(), sessions, { time / 1000 }), vault(cap),
        { enabled }, { scheduled++ }, {},
    )
    private fun command(kind: Kind = Kind.COMMENT) = StationFeedbackCommand(UUID.randomUUID().toString(), kind, id,
        if (kind == Kind.COMMENT) "GASOLINE" else "", if (kind == Kind.COMMENT) 0 else 4,
        when (kind) { Kind.COMMENT -> "Synthetic private text"; Kind.VOTE -> "VALID"; Kind.REPORT -> "spam" })
    private fun response(body: String, code: Int = 200) {
        server.enqueue(MockResponse().setResponseCode(code).setHeader("Content-Type", "application/json")
            .setHeader("Cache-Control", "no-store").setBody(body))
    }
    private fun capable() = response("""{"idempotent_writes":true}""")
    private fun run(block: suspend kotlinx.coroutines.CoroutineScope.() -> Unit) = runBlocking {
        try { block() } finally { server.shutdown(); root.deleteRecursively() }
    }

    @Test fun restartAndAmbiguousReplyReuseExactlyTheSameKey() = run {
        val command = command()
        response("{}", 404)
        assertTrue(queue().submit(author, command) is FeedbackWriteOutcome.Queued)
        assertEquals(1, scheduled)
        assertEquals("/v1/feedback/capabilities", server.takeRequest().path)
        val saved = root.walk().single { it.isFile }
        assertFalse(saved.readText().contains(command.value))
        assertFalse(saved.name.contains(author))
        val original = session!!
        session = original.copy(accountId = id)
        assertTrue(queue().runOnce())
        session = original.copy(familyId = "other")
        assertTrue(queue().runOnce())
        assertEquals(1, server.requestCount)
        session = original
        capable()
        response("{}", 503)
        assertFalse(queue().runOnce())
        server.takeRequest()
        val initial = server.takeRequest()
        assertEquals(command.id, initial.getHeader("Idempotency-Key"))
        capable()
        response("""{"comment":{"id":"$id","revision":1}}""", 201)
        val delivery = queue()
        val one = async { delivery.runOnce() }
        val two = async { delivery.runOnce() }
        assertTrue(one.await() && two.await())
        server.takeRequest()
        val replay = server.takeRequest()
        assertEquals(initial.path, replay.path)
        assertEquals(command.id, replay.getHeader("Idempotency-Key"))
        val body = JSONObject(replay.body.readUtf8())
        assertEquals(command.value, body.getString("text"))
        assertTrue(body.getBoolean("offline"))
        assertFalse(saved.exists())
        assertEquals(5, server.requestCount)
    }

    @Test fun revisionAndTargetAreFrozenAndRefusalsRetireTheCommand() = run {
        for (kind in listOf(Kind.VOTE, Kind.REPORT)) {
            val command = command(kind)
            capable()
            response("""{"error":{"code":"feedback.stale-revision"}}""", 409)
            val result = queue().submit(author, command) as FeedbackWriteOutcome.Rejected
            assertEquals(FeedbackRejectKind.STALE_REVISION, result.kind)
            server.takeRequest()
            val sent = server.takeRequest()
            assertEquals("/v1/feedback/comments/$id/" + if (kind == Kind.VOTE) "votes" else "report", sent.path)
            assertEquals(4, JSONObject(sent.body.readUtf8()).getInt("expected_revision"))
            assertTrue(queue().runOnce())
        }
        assertEquals(4, server.requestCount)
    }

    @Test fun fullStorageDisabledQueueLogoutAndExpiryNeverClaimPublication() = run {
        enabled = false
        assertEquals(FeedbackWriteOutcome.Disabled, queue().submit(author, command()))
        enabled = true
        response("""{"idempotent_writes":false}""")
        assertTrue(queue(1).submit(author, command()) is FeedbackWriteOutcome.Queued)
        assertTrue(queue(1).submit(author, command()) is FeedbackWriteOutcome.Rejected)
        assertEquals(1, server.requestCount)
        assertTrue(vault().erase("account:$author:device"))
        assertTrue(queue().runOnce())
        response("{}", 503)
        assertTrue(queue().submit(author, command()) is FeedbackWriteOutcome.Queued)
        time += 86400001L
        session = session!!.copy(accessExpiresAt = 200000L, absoluteExpiresAt = 300000L)
        assertTrue(queue().runOnce())
        assertEquals(2, server.requestCount)
        val blocked = root.resolve("readonly").apply { writeText("synthetic") }
        val disk = StationFeedbackVault(blocked, { key }, { true }, { time })
        val q = DurableStationFeedback(FeedbackHttpClient(OkHttpClient(), server.url("/").toString(), sessions, { time / 1000 }),
            disk, { true }, {}, {})
        assertTrue(q.submit(author, command()) is FeedbackWriteOutcome.Rejected)
        assertEquals(2, server.requestCount)
    }

    @Test fun confirmedVoteAndReportLeaveNoPendingCopy() = run {
        for (kind in listOf(Kind.VOTE, Kind.REPORT)) {
            capable()
            val command = command(kind)
            if (kind == Kind.VOTE) response("""{"tally":{"comment_id":"$id","revision":4,"valid":7,"invalid":1}}""")
            else response("""{"status":"reported"}""", 202)
            val outcome = queue().submit(author, command)
            if (kind == Kind.VOTE) assertEquals(7L, (outcome as FeedbackWriteOutcome.Voted).tally.valid)
            else assertEquals(FeedbackWriteOutcome.Reported, outcome)
            server.takeRequest()
            val sent = server.takeRequest()
            assertEquals(command.id, sent.getHeader("Idempotency-Key"))
            val payload = JSONObject(sent.body.readUtf8())
            assertTrue(payload.getBoolean("offline"))
            assertEquals(command.value, payload.getString(if (kind == Kind.VOTE) "choice" else "reason"))
            assertTrue(queue().runOnce())
        }
        assertEquals(4, server.requestCount)
    }

    @Test fun wrongOwnerTamperingAndNoCapabilityCannotSend() = run {
        val command = command()
        assertEquals(FeedbackWriteOutcome.LoginRequired, queue().submit(id, command))
        response("""{"idempotent_writes":"true"}""")
        assertTrue(queue().submit(author, command) is FeedbackWriteOutcome.Queued)
        assertTrue(queue().submit(author, command.copy(value = "other")) is FeedbackWriteOutcome.Rejected)
        val saved = root.walk().single { it.isFile }
        saved.writeText("corrupt")
        assertTrue(queue().submit(author, command()) is FeedbackWriteOutcome.Rejected)
        assertEquals(1, root.listFiles()!!.size)
        val result = runCatching { queue().runOnce() }
        assertFalse(result.getOrDefault(false))
        assertEquals(1, server.requestCount)
    }

    @Test fun confirmedWriteSurvivesCacheOrRetirementFailureWithoutAnotherOperation() = run {
        for (failCache in listOf(true, false)) {
            val api = FeedbackHttpClient(OkHttpClient(), server.url("/").toString(), sessions, { time / 1000 })
            val vault = StationFeedbackVault(root, { key }, { true }, { time }, remove = { throw java.io.IOException("disk") })
            val delivery = DurableStationFeedback(api, vault, { true }, {}, { if (failCache) error("cache") })
            val command = command()
            fun success() {
                capable()
                response("""{"comment":{"id":"$id","revision":1}}""", 201)
            }
            success()
            assertTrue(delivery.submit(author, command) is FeedbackWriteOutcome.Commented)
            success()
            assertFalse(delivery.runOnce(), "a worker must retry cleanup without a hot loop")
            success()
            assertTrue(queue().runOnce())
            repeat(3) {
                server.takeRequest()
                assertEquals(command.id, server.takeRequest().getHeader("Idempotency-Key"))
            }
            assertTrue(root.listFiles()!!.isEmpty())
        }
    }

    @Test fun unreadableHeadAfterCommitStaysQueuedWithTheOriginalIdentity() = run {
        var readable = true
        val api = FeedbackHttpClient(OkHttpClient(), server.url("/").toString(), sessions, { time / 1000 })
        val vault = StationFeedbackVault(root, { if (readable) key else null }, { true }, { time })
        val delivery = DurableStationFeedback(api, vault, { true }, { readable = false }, {})
        val command = command()
        val result = delivery.submit(author, command) as FeedbackWriteOutcome.Queued
        assertEquals(command.id, result.op.opId)
        assertTrue(result.op.durable)
        assertFalse(delivery.runOnce())
        val before = session!!
        session = before.copy(accountId = id)
        readable = true
        assertTrue(delivery.runOnce())
        assertEquals(0, server.requestCount)
        session = before
        capable()
        response("""{"comment":{"id":"$id","revision":1}}""", 201)
        assertTrue(delivery.runOnce())
        server.takeRequest()
        assertEquals(command.id, server.takeRequest().getHeader("Idempotency-Key"))
    }
}
