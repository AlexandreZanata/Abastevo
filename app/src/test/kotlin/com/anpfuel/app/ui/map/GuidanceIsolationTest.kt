package com.anpfuel.app.ui.map

import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import io.mockk.every
import io.mockk.mockk
import io.mockk.mockkObject
import io.mockk.unmockkObject
import io.mockk.verify
import java.nio.file.Files
import java.nio.file.Path
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * B-BR-MAP23-03 and BR-ROUTE-015: a position used for guidance stays on the phone. The guidance has no way to a trip,
 * a queue, a saved track or the network, and what it keeps to go on after an interruption is the asked route and its
 * owner. The tracking of a company trip is another service, with its own session.
 */
class GuidanceIsolationTest {
    private val root: Path = generateSequence(Path.of("").toAbsolutePath()) { it.parent }.first { Files.exists(it.resolve("settings.gradle.kts")) }
    private val map = "app/src/main/kotlin/com/anpfuel/app/ui/map"
    private val guidance = listOf(
        "$map/GuidanceControls.kt", "$map/GuidanceRecoveryStore.kt", "$map/GuidanceService.kt", "$map/GuidanceServiceState.kt",
        "$map/GuidanceStart.kt", "$map/GuidanceViewModel.kt", "$map/LocalGuidanceVoice.kt",
        "application/src/main/kotlin/com/anpfuel/application/usecase/guidance/GuidanceRun.kt",
    )

    private fun read(path: String) = String(Files.readAllBytes(root.resolve(path)))

    /** The code of a source, without its comments. */
    private fun code(path: String) = read(path).replace(Regex("""/\*.*?\*/""", RegexOption.DOT_MATCHES_ALL), "")
        .lines().joinToString("\n") { it.substringBefore("//") }

    @AfterEach fun reset() {
        unmockkObject(GuidanceService.Companion)
        GuidanceServiceState.update { GuidanceUiState() }
    }

    @Test fun `guidance reaches no track no queue no telemetry and no network`() {
        val reach = Regex(
            """(?i)tracking|trackrecord|triprecord|savedtrack|enterprise|\w+queue|workmanager|\w+dao\b|telemetry|analytics|crashlytics|""" +
                """okhttp|retrofit|httpurl|java\.net|socket|webview|\w+api\b|\w+client\b|\bLog\.""",
        )
        val leaks = guidance.flatMap { path -> reach.findAll(code(path)).map { "$path: ${it.value}" } }
        assertEquals(emptyList<String>(), leaks)

        val service = code("$map/GuidanceService.kt")
        val given = Regex("""@Inject lateinit var \w+: ([\w.]+)""").findAll(service).map { it.groupValues[1].substringAfterLast('.') }.toList()
        assertEquals(listOf("MapEngine", "AuthSessionStore", "MapPackageRepository", "MapPackageStore"), given)
        // The packages of the map are only held while they are in use, and never asked for over the network from here.
        assertEquals(
            setOf("acquireGenerationLease", "releaseGenerationLease"),
            Regex("""mapRepository\.(\w+)""").findAll(service).map { it.groupValues[1] }.toSet(),
        )
        assertEquals(setOf("activeGeneration"), Regex("""mapStore\.(\w+)""").findAll(service).map { it.groupValues[1] }.toSet())
    }

    @Test fun `only the engine receives the position of the guidance`() {
        val service = code("$map/GuidanceService.kt")
        val taken = Regex("""([\w.]+)\((?:[^()]*\W)?fix\b(?!\s*\.)""").findAll(service).map { it.groupValues[1] }
            .filterNot { it == "applyFeed" }.toSet()
        assertEquals(setOf("current.accept", "engine.feedGuidanceFix"), taken)
        // The rest of the service reads the time and the speed of the fix, never the place.
        assertEquals(
            setOf("elapsedRealtimeNanos", "speedMetersPerSecond"),
            Regex("""\bfix\s*\.(\w+)""").findAll(service).map { it.groupValues[1] }.toSet(),
        )
        for (half in listOf("latitude", "longitude")) {
            assertEquals(1, Regex("""\blocation\.$half\b""").findAll(service).count(), half)
        }
        assertEquals(setOf("onFix"), Regex("""(\w+)\(location\)""").findAll(service).map { it.groupValues[1] }.toSet())
        val engine = "maps/engine/src/main/kotlin/com/anpfuel/maps/engine"
        val network = Regex("""okhttp|HttpURLConnection|java\.net\.|Socket\(""")
        Files.list(root.resolve(engine)).use { files ->
            assertEquals(emptyList<String>(), files.map { root.relativize(it).toString() }
                .filter { it.endsWith(".kt") && network.containsMatchIn(code(it)) }.toList())
        }
    }

    @Test fun `only a tap starts the guidance and nothing starts it again`() {
        val service = code("$map/GuidanceService.kt")
        assertFalse(Regex("""\bSTART_STICKY|START_REDELIVER_INTENT""").containsMatchIn(service))
        val starters = Files.walk(root.resolve("app/src/main/kotlin")).use { files ->
            files.filter { it.toString().endsWith(".kt") }.map { root.relativize(it).toString() }
                .filter { Regex("""GuidanceService(\.startIntent|\.ACTION_START|::class)""").containsMatchIn(code(it)) }.toList().sorted()
        }
        assertEquals(listOf("$map/GuidanceService.kt", "$map/GuidanceViewModel.kt"), starters)
        val callers = Files.walk(root.resolve("app/src/main/kotlin")).use { files ->
            files.filter { it.toString().endsWith(".kt") }.map { root.relativize(it).toString() }
                .filter { Regex("""\.resumeSaved\(\)""").containsMatchIn(code(it)) }.toList()
        }
        assertEquals(listOf("$map/GuidanceControls.kt"), callers)
        assertTrue(Regex("""onClick = \{ viewModel\.resumeSaved\(\) \}""").containsMatchIn(code("$map/GuidanceControls.kt")))

        val manifest = read("app/src/main/AndroidManifest.xml")
        val declared = Regex("""<service\s[^>]*GuidanceService"[^>]*?/?>""").find(manifest)!!.value
        assertTrue(declared.contains("android:exported=\"false\""), declared)
        assertTrue(declared.trimEnd().endsWith("/>"), "No intent filter may start it")
    }

    private val request = NativeRouteRequest(
        listOf(RoutePoint(-10.0, -50.0, "Synthetic origin"), RoutePoint(-10.1, -50.1, "Synthetic destination")),
        setOf(RoadAvoidance.TOLL), "pt",
    )

    /** Private settings of the app, in memory. */
    private class Phone {
        val values = mutableMapOf<String, String>()
        private val editor = mockk<SharedPreferences.Editor>().also { editor ->
            every { editor.putString(any(), any()) } answers { values[firstArg()] = secondArg(); editor }
            every { editor.remove(any()) } answers { values.remove(firstArg<String>()); editor }
            every { editor.commit() } returns true
        }
        private val prefs = mockk<SharedPreferences>().also { prefs ->
            every { prefs.getString(any(), any()) } answers { values[firstArg()] ?: secondArg() }
            every { prefs.edit() } returns editor
        }
        // Strict: another mode, another file or any other call of the context fails the test.
        val context = mockk<Context>().also { context ->
            every { context.getSharedPreferences(GuidanceRecoveryStore.PREFS, Context.MODE_PRIVATE) } returns prefs
        }
    }

    @Test fun `what stays for later is the asked route and its owner`() {
        val phone = Phone()
        val store = GuidanceRecoveryStore(phone.context)
        assertTrue(store.save("owner-a", request))
        val kept = JSONObject(phone.values.values.single())
        assertEquals(setOf("owner", "language", "avoid", "points"), kept.keySet())
        val points = kept.getJSONArray("points")
        assertEquals(2, points.length())
        assertEquals(setOf("lat", "lon", "label", "approx"), points.getJSONObject(0).keySet())
        assertEquals(GuidanceRecoveryStore.Saved("owner-a", request), store.load())
        store.clear()
        assertNull(store.load())
        assertTrue(phone.values.isEmpty())
    }

    @Test fun `an interrupted trip is offered to its owner and starts only when asked`() {
        val phone = Phone()
        GuidanceRecoveryStore(phone.context).save("owner-a", request)
        every { phone.context.startService(any()) } returns null
        mockkObject(GuidanceService.Companion)
        every { GuidanceService.startIntent(any(), any(), any()) } returns mockk<Intent>()
        var account: String? = "owner-b"
        val sessions = mockk<AuthSessionStore>()
        every { sessions.load() } answers { account?.let { id -> mockk { every { accountId } returns id } } }
        val viewModel = GuidanceViewModel(phone.context, sessions)

        for (other in listOf("owner-b", null)) {
            account = other
            viewModel.refreshResume()
            assertNull(viewModel.resume.value)
            assertFalse(viewModel.resumeSaved())
        }
        account = "owner-a"
        viewModel.refreshResume()
        assertEquals("owner-a", viewModel.resume.value?.owner)
        verify(exactly = 0) { phone.context.startService(any()) }

        // The account can change between the offer and the tap.
        account = null
        assertFalse(viewModel.resumeSaved())
        verify(exactly = 0) { phone.context.startService(any()) }

        account = "owner-a"
        assertTrue(viewModel.resumeSaved())
        verify(exactly = 1) { phone.context.startService(any()) }
        verify { GuidanceService.startIntent(any(), "owner-a", request) }
    }

    @Test fun `the service asks for the owner on every turn of its watch and forgets the route`() {
        val service = code("$map/GuidanceService.kt")
        val watch = service.substringAfter("private val watchSignal").substringBefore("private fun signalLost")
        assertTrue(Regex("""if \(!current\.checkOwner\(\)\) \{\s*stopGuidance\("owner-changed"\)\s*stopSelf\(\)\s*return""").containsMatchIn(watch))
        assertTrue(watch.contains("mainHandler.postDelayed(this, 2_000L)"))
        assertTrue(service.substringAfter("private fun stopGuidance(").substringBefore("override fun onDestroy").contains("recovery.clear()"))
    }
}
