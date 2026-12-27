package com.anpfuel.app.ui.map

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.maps.engine.ComapsMapEngine
import java.io.IOException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executor
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Start in a separate instrumentation process. Never reset the global native framework. */
@RunWith(AndroidJUnit4::class)
class ColdMapStartupTest {
    @Test
    fun mainRemainsResponsiveAcrossSlowConstructionDetachAndReopen() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val context = ApplicationProvider.getApplicationContext<Context>()
        val main = Handler(Looper.getMainLooper())
        val workerStarted = CountDownLatch(1)
        val proceed = CountDownLatch(1)
        val submissions = AtomicInteger()
        val constructions = AtomicInteger()
        val stale = AtomicInteger()
        val current = AtomicInteger()
        val ready = CountDownLatch(2)
        val engine = ComapsMapEngine(startupWorker = Executor { task ->
            submissions.incrementAndGet()
            Thread({
                constructions.incrementAndGet()
                workerStarted.countDown()
                check(proceed.await(30, TimeUnit.SECONDS))
                task.run()
            }, "MapFramework").start()
        })
        var maxWait = 0L
        fun timeMainStep(step: String, action: () -> Unit) {
            val sent = SystemClock.elapsedRealtime()
            action()
            val elapsed = SystemClock.elapsedRealtime() - sent
            assertTrue("$step blocked the UI for ${elapsed}ms", elapsed < 2_000L)
            maxWait = maxOf(maxWait, elapsed)
        }
        fun checkMain() {
            val pulse = CountDownLatch(1)
            val sent = SystemClock.elapsedRealtime()
            main.post { pulse.countDown() }
            assertTrue("UI blocked while SDK starts", pulse.await(2, TimeUnit.SECONDS))
            maxWait = maxOf(maxWait, SystemClock.elapsedRealtime() - sent)
        }
        val start = SystemClock.elapsedRealtime()
        val callback = {
            check(Looper.myLooper() === Looper.getMainLooper())
            current.incrementAndGet()
            ready.countDown()
        }
        val activation = MapEngineActivationObserver(engine)
        try {
            // A publisher wins the first race. No constructor, no waiting on Main, even after re-open.
            runBlocking { activation.beforeActivation() }
            instrumentation.runOnMainSync {
                assertTrue(engine.initialize(context) { stale.incrementAndGet() })
                engine.release()
                assertTrue(engine.initialize(context) { stale.incrementAndGet() })
                assertEquals(0, submissions.get())
            }
            checkMain()
            timeMainStep("Platform startup") { runBlocking { activation.afterActivation() } }
            assertTrue(workerStarted.await(5, TimeUnit.SECONDS))
            assertEquals(1, submissions.get())
            // During real startup the observer must refuse a swap, despite isInitialized being false.
            runBlocking {
                val refusal = runCatching { activation.beforeActivation() }.exceptionOrNull()
                assertTrue(refusal is IOException)
                assertEquals("native-map-readers-busy", refusal?.message)
                activation.afterActivation()
            }
            instrumentation.runOnMainSync { assertFalse(engine.suspendMapReads()) }
            instrumentation.runOnMainSync {
                engine.release()
                assertTrue(engine.initialize(context, callback))
                assertTrue(engine.initialize(context, callback))
                assertFalse(engine.isInitialized())
            }
            // Keep the worker stalled longer than a normal Android input timeout.
            repeat(12) {
                checkMain()
                Thread.sleep(500)
            }
            assertEquals(0, current.get())
        } finally {
            proceed.countDown()
        }
        val launched = SystemClock.elapsedRealtime()
        var livePulses = 0
        // Also time real JNI construction, including the UI publication step.
        do {
            checkMain()
            livePulses++
            assertTrue("real native framework", SystemClock.elapsedRealtime() - launched < 90_000L)
        } while (!ready.await(100, TimeUnit.MILLISECONDS))
        val end = SystemClock.elapsedRealtime()
        timeMainStep("Reopen after activation") {
            runBlocking { activation.beforeActivation() }
            instrumentation.runOnMainSync {
                assertTrue(engine.isInitialized())
                assertFalse(engine.reloadMaps())
                assertTrue(engine.initialize(context, callback))
                assertEquals(2, current.get())
            }
            runBlocking { activation.afterActivation() }
            instrumentation.runOnMainSync { engine.release() }
        }
        assertEquals(1, constructions.get())
        assertEquals(0, stale.get())
        assertEquals(3, current.get())
        android.util.Log.i(
            "ColdMapStartup",
            "pulses=12 livePulses=$livePulses maxWaitMs=$maxWait beforeReleaseMs=${launched - start} nativeMs=${end - launched}",
        )
    }
}
