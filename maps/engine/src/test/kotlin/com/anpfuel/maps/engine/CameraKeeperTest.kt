package com.anpfuel.maps.engine

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/**
 * B-BR-MAP-OPEN-01: the asked camera is what the map shows and what the app
 * keeps, whatever the engine reports or loses while it starts.
 */
class CameraKeeperTest {
    private val city = MapCamera(-12.54, -55.71, 13)
    private val lastRun = MapCamera(12.0, -20.0, 2)

    private class Engine(private val restored: MapCamera) {
        var view: MapCamera? = null
        var dropsAfterStart = 0
        var following = false
        private val timers = mutableListOf<Pair<Long, () -> Unit>>()
        private var now = 0L
        val keeper = CameraKeeper(
            send = { camera ->
                when {
                    view == null -> Unit
                    dropsAfterStart > 0 -> dropsAfterStart--
                    else -> view = camera
                }
            },
            shown = { view },
            later = { delay, run -> timers += (now + delay) to run },
            follows = { following },
        )

        fun createSurface() { view = restored }

        fun elapse(millis: Long) {
            val until = now + millis
            while (true) {
                val next = timers.filter { it.first <= until }.minByOrNull { it.first } ?: break
                timers.remove(next)
                now = next.first
                next.second()
            }
            now = until
        }
    }

    /** Views the native engine reported on a cold start, on the way to the city. */
    @Test fun `views on the way are neither believed nor kept`() {
        val engine = Engine(lastRun)
        engine.keeper.ask(city)
        for (view in listOf(null, lastRun, MapCamera(58.44, 126.0, 2), MapCamera(0.0, 0.0, 1))) {
            assertEquals(city, engine.keeper.believe(view), view.toString())
        }
    }

    @Test fun `a camera asked before the surface exists is shown without a tap`() {
        val engine = Engine(lastRun)
        engine.keeper.ask(city)
        engine.elapse(100)
        engine.createSurface()
        engine.elapse(10_000)
        assertEquals(city, engine.view)
        assertNull(engine.keeper.pending)
    }

    @Test fun `commands dropped while the engine starts are sent again`() {
        for (dropped in 1..4) {
            val engine = Engine(lastRun).apply { createSurface(); dropsAfterStart = dropped }
            engine.keeper.ask(city)
            engine.elapse(10_000)
            assertEquals(city, engine.view, "dropped=$dropped")
        }
    }

    @Test fun `once shown the camera is the engine's to report`() {
        val engine = Engine(lastRun).apply { createSurface() }
        engine.keeper.ask(city)
        engine.elapse(10_000)
        val dragged = city.copy(latitude = -13.9)
        engine.view = dragged
        assertEquals(dragged, engine.keeper.believe(dragged))
        engine.elapse(10_000)
        assertEquals(dragged, engine.view, "a moved map is not pulled back")
    }

    @Test fun `a touch ends the claim at once`() {
        val engine = Engine(lastRun)
        engine.keeper.ask(city)
        engine.createSurface()
        engine.keeper.release()
        engine.elapse(10_000)
        assertEquals(lastRun, engine.view)
        assertEquals(lastRun, engine.keeper.believe(engine.view))
    }

    @Test fun `a map that follows the person is not pulled back`() {
        val engine = Engine(lastRun).apply { createSurface() }
        engine.keeper.ask(city)
        val person = city.copy(latitude = -12.60)
        engine.following = true
        engine.view = person
        engine.elapse(10_000)
        assertEquals(person, engine.view)
        assertEquals(person, engine.keeper.believe(engine.view))
        assertNull(engine.keeper.pending)
    }

    @Test fun `a newer camera replaces an owed one`() {
        val engine = Engine(lastRun)
        engine.keeper.ask(city)
        val other = MapCamera(-15.6, -56.1, 13)
        engine.keeper.ask(other)
        engine.createSurface()
        engine.elapse(10_000)
        assertEquals(other, engine.view)
    }

    @Test fun `an engine that never obeys is not asked forever`() {
        val engine = Engine(lastRun).apply { createSurface(); dropsAfterStart = 1_000 }
        engine.keeper.ask(city)
        engine.elapse(60_000)
        assertEquals(995, engine.dropsAfterStart)
        assertNull(engine.keeper.pending)
    }
}
