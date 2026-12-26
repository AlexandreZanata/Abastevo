package com.anpfuel.data.repository

import android.content.Context
import android.os.Process
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.work.Data
import androidx.work.ListenableWorker
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.TestListenableWorkerBuilder
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.feedback.FeedbackWriteOutcome
import com.anpfuel.application.usecase.feedback.StationFeedbackCommand
import com.anpfuel.data.local.feedback.StationFeedbackVault
import com.anpfuel.data.local.media.AndroidPhotoKeystoreKeys
import com.anpfuel.data.remote.FeedbackHttpClient
import com.anpfuel.data.worker.StationFeedbackWorker
import com.anpfuel.domain.portable.PortableAuth
import java.io.IOException
import java.nio.file.Files
import java.security.KeyStore
import java.util.UUID
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Real Android Keystore and backup-excluded storage. Only synthetic intercepted requests. */
@RunWith(AndroidJUnit4::class)
class StationFeedbackDeviceTest {
    @Test fun theSealedCommandReopensOnlyForTheOriginalMemberAndLogin() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        // Ordinary CI keeps the isolated single-process journey. Direct instrumentation may split
        // it across two invocations without clearing data or passing an identity through arguments.
        val phase = InstrumentationRegistry.getArguments().getString("stationFeedbackPhase")
        require(phase == null || phase == "persist" || phase == "recover")
        val root = if (phase == null) Files.createTempDirectory(context.noBackupFilesDir.toPath(), "feedback-test-").toFile()
            else context.noBackupFilesDir.resolve("station-feedback-process-test")
        val marker = root.resolve("writer.pid")
        val id = if (phase == null) UUID.randomUUID().toString() else "7d000000-1111-4111-8111-000000000001"
        val original = PortableAuth.Session("first", id, "synthetic", "unused", 8000, 9000)
        val sessions = object : AuthSessionStore {
            var current: PortableAuth.Session? = original
            override fun load() = current
            override fun save(session: PortableAuth.Session) { current = session }
            override fun clear() { current = null }
        }
        val command = StationFeedbackCommand("7d000000-1111-4111-8111-000000000002", StationFeedbackCommand.Kind.COMMENT,
            "7d000000-1111-4111-8111-000000000003", "GASOLINE", 0, "Synthetic message")
        var offline = true
        val received = mutableListOf<String?>()
        val http = OkHttpClient.Builder().addInterceptor { chain ->
            if (offline) throw IOException("offline")
            val request = chain.request()
            val response = Response.Builder().request(request).message("OK").protocol(Protocol.HTTP_1_1)
            when (request.url.encodedPath) {
                "/v1/feedback/capabilities" -> response.code(200).body("""{"idempotent_writes":true}""".toResponseBody())
                "/v1/feedback/comments" -> {
                    val sent = JSONObject(Buffer().also { checkNotNull(request.body).writeTo(it) }.readUtf8())
                    assertTrue(sent.getBoolean("offline"))
                    assertEquals(command.value, sent.getString("text"))
                    assertEquals(command.target, sent.getString("station_id"))
                    received += request.header("Idempotency-Key")
                    response.code(201).body("""{"comment":{"id":"$id","revision":1}}""".toResponseBody())
                }
                else -> error("unexpected request")
            }.build()
        }.build()
        fun vault() = StationFeedbackVault(root, AndroidPhotoKeystoreKeys()::getOrCreateKey, { alias ->
            val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
            store.deleteEntry(alias)
            !store.containsAlias(alias)
        })
        fun open() = DurableStationFeedback(FeedbackHttpClient(http, "https://127.0.0.1", sessions, { 1000L }), vault(), { true }, {}, {})
        fun worker() = TestListenableWorkerBuilder<StationFeedbackWorker>(context).setInputData(Data.EMPTY)
            .setWorkerFactory(object : WorkerFactory() {
                override fun createWorker(appContext: Context, workerClassName: String, params: WorkerParameters): ListenableWorker? {
                    if (workerClassName != StationFeedbackWorker::class.java.name) return null
                    return StationFeedbackWorker(appContext, params, open())
                }
            }).build()
        var retained = false
        try {
            runBlocking {
                if (phase == "recover") {
                    assertTrue("Run persist first without clearing its private files", marker.isFile)
                    assertTrue("Recovery must use a different process", marker.readText() != Process.myPid().toString())
                } else {
                    // A repeated manual run owns only its dedicated synthetic directory.
                    if (phase == "persist" && root.exists()) {
                        assertTrue(vault().erase("account:$id:synthetic"))
                        if (marker.exists()) assertTrue(marker.delete())
                    }
                    val pending = open().submit(id, command) as FeedbackWriteOutcome.Queued
                    assertTrue(pending.op.durable)
                    assertEquals(command.id, pending.op.opId)
                }
                val encrypted = root.listFiles()!!.single { it.extension == "cmd" }
                assertFalse(encrypted.readText().contains(command.value))
                assertEquals(ListenableWorker.Result.retry(), worker().doWork())
                if (phase == "persist") {
                    assertTrue(received.isEmpty())
                    marker.writeText(Process.myPid().toString())
                    retained = true
                    return@runBlocking
                }
                sessions.current = original.copy(accountId = "7d000000-1111-4111-8111-000000000004")
                offline = false
                assertEquals(ListenableWorker.Result.success(), worker().doWork())
                assertTrue(received.isEmpty())
                sessions.current = original
                assertEquals(ListenableWorker.Result.success(), worker().doWork())
                assertEquals(ListenableWorker.Result.success(), worker().doWork())
                assertEquals(listOf(command.id), received)
                assertFalse(encrypted.exists())
            }
        } finally {
            if (!retained) {
                assertTrue(vault().erase("account:$id:synthetic"))
                assertTrue(root.deleteRecursively())
            }
        }
    }
}
