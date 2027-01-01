package com.anpfuel.app.startup

import android.os.Build
import android.os.Debug
import android.os.Handler
import android.os.HandlerThread
import android.os.SystemClock
import android.provider.Settings
import android.util.Log
import android.view.FrameMetrics
import android.view.InputDevice
import android.view.MotionEvent
import android.view.Window
import androidx.activity.ComponentActivity
import androidx.compose.runtime.collectAsState
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.isDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollToIndex
import androidx.compose.ui.test.performTextInput
import androidx.lifecycle.SavedStateHandle
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.AcceptedTermsRule
import com.anpfuel.app.R
import com.anpfuel.app.debug.InstrumentedDbEntryPoint
import com.anpfuel.app.support.InstrumentedAppDataSeeder
import com.anpfuel.app.ui.location.LocationPickerContent
import com.anpfuel.app.ui.location.LocationPickerViewModel
import com.anpfuel.app.ui.occurrence.OccurrenceExplorerScreen
import com.anpfuel.app.ui.occurrence.OccurrenceExplorerViewModel
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.data.local.fts.MunicipalityFtsMatchExpression
import com.anpfuel.data.local.quality.QualityPublicCache
import com.anpfuel.data.remote.occurrence.OccurrenceHttpClient
import dagger.hilt.android.EntryPointAccessors
import java.io.Closeable
import java.io.File
import java.net.InetAddress
import java.net.ServerSocket
import java.net.SocketException
import java.util.concurrent.ConcurrentLinkedQueue
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.rules.TestRule
import org.junit.runners.model.Statement
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-MEX-19. Use scripts/android/exploration_performance.py on a disposable offline AVD. */
@RunWith(AndroidJUnit4::class)
class ExplorationPerformanceTest {
    @get:Rule(order = 0) val disposable = TestRule { base, _ ->
        object : Statement() {
            override fun evaluate() {
                requireFixture()
                base.evaluate()
            }
        }
    }
    @get:Rule(order = 1) val terms = AcceptedTermsRule()
    @get:Rule(order = 2) val compose = createAndroidComposeRule<ComponentActivity>()
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext

    private fun requireFixture() {
        check(Build.VERSION.SDK_INT == 36 && "x86_64" in Build.SUPPORTED_ABIS)
        check(Settings.Global.getInt(context.contentResolver, Settings.Global.AIRPLANE_MODE_ON) == 1)
        check(InstrumentationRegistry.getArguments().getString("explorationFixture") == "disposable-emulator")
    }

    @Test fun returningCitySearchIncludesDebounceAndRoom() {
        runBlocking { InstrumentedAppDataSeeder.seedAppendixA2PostSyncState(context) }
        val fixture = EntryPointAccessors.fromApplication(context, InstrumentedDbEntryPoint::class.java)
        val db = fixture.database()
        assertEquals(5571, runBlocking { db.municipalityCatalogDao().count() })
        val query = "Curitiba"
        val sql = SystemClock.elapsedRealtime()
        val rows = runBlocking {
            db.municipalityFtsDao().search(MunicipalityFtsMatchExpression.fromUserQuery(query), 100)
        }
        check(rows.any { it.municipality == "CURITIBA" })
        budget("fts_ms", SystemClock.elapsedRealtime() - sql, 250)
        val vm = compose.runOnUiThread {
            LocationPickerViewModel(
                fixture.selectLocation(), fixture.resolveLocation(), fixture.locationPermissions(),
                searchMunicipality = fixture.citySearch(),
            )
        }
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                LocationPickerContent(
                    uiState = vm.uiState.collectAsState().value,
                    onNavigateBack = {}, onStateSelected = vm::onStateSelected, onBackToStates = {},
                    onMunicipalitySelected = {}, onRetry = vm::loadStates,
                    onStateSearchQueryChange = vm::onStateSearchQueryChange,
                    onMunicipalitySearchQueryChange = vm::onMunicipalitySearchQueryChange,
                    onUseCurrentLocation = { error("Location must not be requested") },
                )
            }
        }
        compose.waitUntil(10_000) { vm.uiState.value.states.isNotEmpty() }
        val field = compose.onNode(hasSetTextAction()).assertIsDisplayed()
        field.performClick()
        val start = SystemClock.elapsedRealtime()
        field.performTextInput(query)
        val city = compose.onNodeWithText("CURITIBA")
        compose.waitUntil(5_000) { city.isDisplayed() }
        val elapsed = SystemClock.elapsedRealtime() - start
        assertTrue("City search bypassed debounce", elapsed >= 300)
        budget("keystroke_to_result_ms", elapsed, 3000)
    }

    @Test fun publicWindowOverLoopback() {
        val directory = File(context.cacheDir, "mex-benchmark-" + SystemClock.elapsedRealtimeNanos())
        val cache = QualityPublicCache(directory)
        try {
            PublicFixture().use { server ->
                val requests = AtomicInteger()
                val network = ConcurrentLinkedQueue<Long>()
                val http = OkHttpClient.Builder().addNetworkInterceptor { chain ->
                    val start = SystemClock.elapsedRealtime()
                    requests.incrementAndGet()
                    chain.proceed(chain.request()).also { network.add(SystemClock.elapsedRealtime() - start) }
                }.build()
                val gateway = OccurrenceHttpClient(http, server.url, cache)
                val start = SystemClock.elapsedRealtime()
                val vm = compose.runOnUiThread { OccurrenceExplorerViewModel(SavedStateHandle(), gateway) }
                compose.setContent {
                    AnpFuelTheme(dynamicColor = false) {
                        OccurrenceExplorerScreen(onBack = {}, viewModel = vm)
                    }
                }
                val first = compose.onNodeWithText("Fixture 1")
                compose.waitUntil(10_000) { first.isDisplayed() }
                budget("first_record_ms", SystemClock.elapsedRealtime() - start, 5000)
                val list = compose.onNode(hasScrollToIndexAction())
                val frames = ConcurrentLinkedQueue<Long>()
                val worker = HandlerThread("mex-frame-metrics").apply { start() }
                val listener = Window.OnFrameMetricsAvailableListener { _, metrics, _ ->
                    frames.add(metrics.getMetric(FrameMetrics.TOTAL_DURATION))
                }
                val window = compose.activity.window
                compose.runOnUiThread { window.addOnFrameMetricsAvailableListener(listener, Handler(worker.looper)) }
                try {
                    repeat(3) { scrollWindow(window) }
                    compose.waitUntil(5000) { frames.size >= 20 }
                    assertTrue("The list did not scroll", !first.isDisplayed())
                } finally {
                    compose.runOnUiThread { window.removeOnFrameMetricsAvailableListener(listener) }
                    worker.quitSafely()
                    worker.join(2000)
                }
                val ordered = frames.sorted()
                Log.i("MexPerformance", "frames=" + ordered.size)
                budget("frame_p95_ms", ordered[(ordered.size * 95 - 1) / 100] / 1_000_000, 250)
                list.performScrollToIndex(22)
                compose.onNodeWithText(context.getString(R.string.occurrence_load_more)).performClick()
                compose.waitUntil(5000) { vm.state.value.items.size == 40 }
                list.performScrollToIndex(0)
                compose.onNodeWithText(context.getString(R.string.occurrence_refresh)).performClick()
                compose.waitUntil(5000) { requests.get() >= 6 && !vm.state.value.loading }
                val state = vm.state.value
                assertTrue(!state.stale && !state.unavailable)
                assertEquals(40, state.items.size)
                assertEquals(6, requests.get())
                assertEquals(3, server.conditional.get())
                Log.i("MexPerformance", "requests=6 conditional=3 frames=" + ordered.size)
                budget("loopback_headers_max_ms", network.max(), 2000)
                val before = SystemClock.elapsedRealtime()
                val page = checkNotNull(cache.load(server.url + "v1/quality/actions?limit=20"))
                assertEquals(20, JSONObject(page.body).getJSONArray("items").length())
                budget("cache_read_ms", SystemClock.elapsedRealtime() - before, 500)
                budget("pss_kib", Debug.getPss(), 500 * 1024L)
            }
        } finally {
            directory.deleteRecursively()
        }
    }

    // Compose batches a synthetic swipe on its virtual clock. Use real touch events and
    // one render opportunity per move so the window measures the scroll itself.
    private fun scrollWindow(window: Window) {
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        val (width, height) = compose.runOnUiThread { window.decorView.run { width to height } }
        val down = SystemClock.uptimeMillis()
        fun send(action: Int, y: Float) {
            val event = MotionEvent.obtain(down, SystemClock.uptimeMillis(), action, width * .5f, y, 0)
            event.source = InputDevice.SOURCE_TOUCHSCREEN
            try {
                assertTrue(automation.injectInputEvent(event, true))
            } finally {
                event.recycle()
            }
            compose.mainClock.advanceTimeByFrame()
        }
        send(MotionEvent.ACTION_DOWN, height * .8f)
        for (step in 1..20) {
            SystemClock.sleep(16)
            send(MotionEvent.ACTION_MOVE, height * (.8f - .6f * step / 20))
        }
        send(MotionEvent.ACTION_UP, height * .2f)
        compose.waitForIdle()
    }

    private fun budget(metric: String, value: Long, ceiling: Long) {
        Log.i("MexPerformance", "$metric=$value")
        assertTrue("$metric=$value outside 0..$ceiling", value in 0L..ceiling)
    }
}

/** Real HTTP on the emulator's loopback only. The cache must revalidate each unique public URL. */
private class PublicFixture : Closeable {
    private val server = ServerSocket(0, 8, InetAddress.getByName("127.0.0.1"))
    val url = "http://127.0.0.1:" + server.localPort + "/"
    val conditional = AtomicInteger()
    private val worker = thread(name = "mex-fixture", isDaemon = true) {
        while (!server.isClosed) {
            val socket = try { server.accept() } catch (error: SocketException) {
                if (server.isClosed) break else throw error
            }
            socket.use {
                it.soTimeout = 5000
                val reader = it.getInputStream().bufferedReader()
                val path = requireNotNull(reader.readLine()).split(" ")[1]
                val headers = generateSequence { reader.readLine() }.takeWhile { line -> line.isNotEmpty() }.toList()
                val cached = headers.any { line -> line.equals("If-None-Match: \"mex\"", ignoreCase = true) }
                if (cached) conditional.incrementAndGet()
                val status = if (cached) "304 Not Modified" else "200 OK"
                val body = if (cached) ByteArray(0) else response(path).toByteArray()
                val head = "HTTP/1.1 $status\r\nETag: \"mex\"\r\nContent-Length: " + body.size + "\r\nConnection: close\r\n\r\n"
                it.getOutputStream().apply { write(head.toByteArray()); write(body); flush() }
            }
        }
    }

    private fun response(path: String): String {
        val lease = JSONObject().put("source", "enforcement").put("stream", "enforcement-v1")
            .put("revision_id", "aaaaaaaa-1111-4111-8111-000000000001").put("edition", "test")
            .put("available", true).put("revision_status", "published").put("stale", false)
        val result = JSONObject().put("lease", lease)
        if (path.startsWith("/v1/quality/actions/coverage?")) {
            return result.put("observations", 40).put("cases", 40).put("date_basis", "document_day").toString()
        }
        check(path.startsWith("/v1/quality/actions?"))
        val second = "cursor=next" in path
        if (!second) result.put("next_cursor", "next")
        val items = JSONArray()
        repeat(20) {
            val id = it + if (second) 21 else 1
            items.put(JSONObject().put("id", "aaaaaaaa-1111-4111-8111-" + id.toString().padStart(12, '0'))
                .put("native_key", "test-$id").put("source_profile", "anp-enforcement-xlsx-2019-v1")
                .put("subject_kind", "other").put("uf", "PR").put("municipality", "Example")
                .put("segment", "example").put("document_day", "2019-01-01").put("date_basis", "document_day")
                .put("document_number", "test-$id").put("procedure", "sample").put("result", "Fixture $id")
                .put("evidence_ref", "fixture-$id"))
        }
        return result.put("items", items).toString()
    }

    override fun close() {
        server.close()
        worker.join(5000)
    }
}
