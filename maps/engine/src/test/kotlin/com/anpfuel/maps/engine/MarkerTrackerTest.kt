package com.anpfuel.maps.engine

import com.anpfuel.maps.engine.MapSurfaceTouch.Action.CANCEL
import com.anpfuel.maps.engine.MapSurfaceTouch.Action.DOWN
import com.anpfuel.maps.engine.MapSurfaceTouch.Action.MOVE
import com.anpfuel.maps.engine.MapSurfaceTouch.Action.UP
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.log2
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin
import kotlin.random.Random

/**
 * B-BR-MAP-MISSION-01: a marker is where its station is on the map that the
 * screen shows, or it is hidden; and it comes back by itself when the map rests.
 */
class MarkerTrackerTest {
    private val middle = MapPixel(540.0, 1200.0)
    private val anchor = MapPixel(540.0, 646.0)
    private val pin = MapCenter(-12.5505, -55.7085)
    private val other = MapCenter(-12.5461, -55.7139)
    private val person = MapCenter(-12.5455, -55.7112)

    private data class Camera(val x: Double, val y: Double, val units: Double, val angle: Double = 0.0) {
        val center get() = MapCenter(latitudeOfMercatorY(y), x)
    }

    /**
     * The CoMaps render thread as its source works. Touches and scrolls wait
     * only for the next frame. A camera command is a message: each frame takes
     * [messages] of them, after it drew, so later touches and scrolls overtake
     * them. A new camera is reported when it differs by 1e-5 degrees, and the
     * UI sees that report [late] frames after it. The map on the screen changes
     * when the engine has drawn the frame, just before it starts the next one.
     */
    private inner class Engine(
        zoom: Double = 15.0,
        angle: Double = 0.0,
        var every: Int = 1,
        var messages: Int = 4,
        private val late: Int = 0,
    ) {
        var now = 1_000L
        private var ticks = 0
        private val events = ArrayDeque<() -> Unit>()
        private val queue = ArrayDeque<() -> Unit>()
        var camera = Camera(0.0, 0.0, unitsAt(zoom), angle)
        private var reported = camera
        private var sent = camera
        private var drawn = camera
        private var onScreen = camera
        private val reports = ArrayDeque<Pair<Int, Camera>>()
        var epoch = 0L
        var follows = false
        var waits = false
        var asleep = false
        var scrolls = 0
        var shownFrames = 0

        /** How far, in pixels, a marker may be from its station on the screen. */
        var slack = 0.5

        /** When the last tap on the compass came, and the turns it still gives: they begin after the wait for a second tap. */
        private var tappedAt: Long? = null
        private var turns = 0
        val tracker = MarkerTracker(VISUAL_SCALE) { pixels ->
            scrolls++
            events += { camera = camera.panned(0.0, pixels); follows = false }
        }

        init {
            camera = camera.with(pin, anchor)
            reported = camera
            sent = camera
            drawn = camera
            onScreen = camera
        }

        val drawScale get() = (log2(360 / (reported.units * TILE))).roundToInt() + (log2(TILE / 256.0 / VISUAL_SCALE)).toInt()

        fun view() = MapLiveView(reported.center, drawScale, epoch, follows, waits)

        fun event(run: () -> Unit) = events.addLast(run)

        fun command(run: () -> Unit) = queue.addLast(run)

        /** `setStationViewport` and what the screen tells the tracker. */
        fun choose(place: MapCenter, happens: Boolean = true) {
            if (happens) command { camera = camera.with(place, anchor) }
            tracker.centered(place, anchor)
        }

        /** The recenter button: another scale, and the person in the free part of the map. */
        fun recenter(zoom: Double = 15.0) {
            epoch++
            command { camera = camera.copy(units = unitsAt(zoom)).with(person, anchor) }
        }

        /** The engine starts to follow the position of the phone, with a scale of its own. */
        fun firstFix(zoom: Double) = command {
            waits = false
            follows = true
            event { camera = camera.copy(units = unitsAt(zoom)).with(person, anchor) }
        }

        /** A tap on the compass turns the map north about the middle of its free part. */
        fun tapCompass() {
            val at = MapPixel(1000.0, 300.0)
            touch(DOWN, at)
            touch(UP, at) { tappedAt = now }
        }

        private fun turnNorth() {
            if (turns > 0) camera = camera.turned(anchor, 1.0, -camera.angle / turns--)
            if (tappedAt?.let { now - it > DOUBLE_TAP_MS } != true) return
            tappedAt = null
            // Below half a degree there is no compass.
            if (abs(camera.angle) > Math.toRadians(0.5)) turns = 10
        }

        fun touch(action: MapSurfaceTouch.Action, vararg points: MapPixel, run: () -> Unit = {}) {
            tracker.touch(MapSurfaceTouch(action, points.toList(), now))
            event(run)
        }

        /** One frame of the UI. A shown marker is always on its station, in what the engine reports and on the screen. */
        fun tick(): Boolean {
            now += 16
            if (ticks++ % every == 0 && !asleep) {
                onScreen = drawn
                while (events.isNotEmpty()) events.removeFirst()()
                turnNorth()
                if (camera.differsFrom(sent)) {
                    sent = camera
                    reports += ticks + late to camera
                }
                drawn = camera
                repeat(messages) { queue.removeFirstOrNull()?.let { command -> events += command } }
            }
            while (reports.isNotEmpty() && reports.first().first <= ticks) reported = reports.removeFirst().second
            val known = tracker.frame(view(), middle, now)
            for (place in listOf(pin, other, person)) {
                val at = tracker.locate(place)
                assertEquals(known, at != null)
                if (at == null) continue
                assertNear(reported.pixelOf(place), at, "marker at ${now}ms")
                assertNear(onScreen.pixelOf(place), at, "marker on the screen at ${now}ms", REPORT_DEGREES / onScreen.units + slack)
            }
            if (known) shownFrames++
            return known
        }

        fun run(frames: Int): Boolean {
            var known = false
            repeat(frames) { known = tick() }
            return known
        }

        /** Frames until the markers are there. */
        fun untilShown(limit: Int = 4_000): Int {
            repeat(limit) { if (tick()) return it + 1 }
            throw AssertionError("the markers never came back")
        }

        /** The markers are there, and stay. */
        fun settle() {
            untilShown()
            assertTrue(run(maxOf(200, 10 * every)))
        }

        fun assertAtRest() {
            assertTrue(run(1), "shown at rest")
            val slack = REPORT_DEGREES / camera.units + 0.5
            assertNear(camera.pixelOf(pin), tracker.locate(pin)!!, "at rest", slack)
        }
    }

    private fun Camera.vector(p: MapPixel): Pair<Double, Double> {
        val dx = (p.x - middle.x) * units
        val dy = (middle.y - p.y) * units
        return (dx * cos(angle) - dy * sin(angle)) to (dx * sin(angle) + dy * cos(angle))
    }

    private fun Camera.with(place: MapCenter, at: MapPixel): Camera {
        val (dx, dy) = vector(at)
        return copy(x = place.longitude - dx, y = mercatorY(place.latitude) - dy)
    }

    private fun Camera.panned(right: Double, down: Double): Camera {
        val (dx, dy) = vector(MapPixel(middle.x + right, middle.y + down))
        return copy(x = x + dx, y = y + dy)
    }

    /** Zooms and turns about [at], which keeps its place on the ground. */
    private fun Camera.turned(at: MapPixel, factor: Double, turn: Double): Camera {
        val (dx, dy) = vector(at)
        val next = copy(units = units / factor, angle = angle + turn)
        val (nx, ny) = next.vector(at)
        return next.copy(x = x + dx - nx, y = y + dy - ny)
    }

    private fun Camera.pixelOf(place: MapCenter): MapPixel {
        val dx = place.longitude - x
        val dy = mercatorY(place.latitude) - y
        return MapPixel(
            middle.x + (dx * cos(angle) + dy * sin(angle)) / units,
            middle.y - (dy * cos(angle) - dx * sin(angle)) / units,
        )
    }

    private fun Camera.differsFrom(old: Camera) =
        abs(x - old.x) > REPORT_DEGREES || abs(y - old.y) > REPORT_DEGREES || abs(units / old.units - 1) > 1e-4 || abs(angle - old.angle) > 1e-3

    private fun assertNear(expected: MapPixel, actual: MapPixel, what: String, tolerance: Double = 0.5) {
        assertTrue(hypot(expected.x - actual.x, expected.y - actual.y) <= tolerance, "$what: $actual instead of $expected")
    }

    /** One finger drags by [dx], [dy]; the map goes on for [fling] pixels after it. */
    private fun Engine.drag(dx: Double, dy: Double, fling: Double = 0.0, steps: Int = 20) {
        var finger = MapPixel(500.0, 700.0)
        touch(DOWN, finger)
        repeat(steps) {
            finger = MapPixel(finger.x + dx / steps, finger.y + dy / steps)
            touch(MOVE, finger) { camera = camera.panned(-dx / steps, -dy / steps) }
            tick()
        }
        touch(UP, finger)
        repeat(10) {
            event { camera = camera.panned(-fling / 10, 0.0) }
            tick()
        }
    }

    private fun Engine.pinch(factor: Double, turn: Double, steps: Int = 15) {
        val a = MapPixel(400.0, 700.0)
        val b = MapPixel(700.0, 700.0)
        touch(DOWN, a)
        tick()
        touch(DOWN, a, b)
        repeat(steps) {
            touch(MOVE, a, MapPixel(b.x + it, b.y)) { camera = camera.turned(a, factor.pow(1.0 / steps), turn / steps) }
            tick()
        }
        touch(UP, a, b)
        touch(UP, a)
    }

    @Test
    fun `the markers appear when the camera rests, and the map is back where it was`() {
        for (turn in listOf(0.0, 0.7, -2.5)) {
            val engine = Engine(angle = turn)
            val before = engine.camera
            assertTrue(engine.untilShown() < 40)
            assertEquals(3, engine.scrolls)
            assertNear(before.pixelOf(pin), engine.camera.pixelOf(pin), "the map", 0.01)
            assertTrue(engine.run(500))
            assertEquals(3, engine.scrolls, "a known camera is left alone")
        }
    }

    @Test
    fun `a finger on the map hides the markers until the map rests and is measured again`() {
        for (every in listOf(1, 2, 6, 15, 40)) {
            for (late in 0..3) {
                val engine = Engine(angle = 0.4, every = every, late = late)
                engine.settle()
                val shown = engine.shownFrames
                engine.touch(DOWN, middle)
                assertFalse(engine.tick(), "from the touch on, before the map moves")
                assertFalse(engine.run(100), "a finger that stays")
                engine.touch(UP, middle)
                engine.drag(-420.0, 260.0, fling = 300.0)
                assertEquals(shown, engine.shownFrames)
                assertTrue(engine.untilShown() <= 40 + 12 * every + 8 * late)
                engine.assertAtRest()
            }
        }
    }

    @Test
    fun `the markers are back a moment after a drag`() {
        val engine = Engine()
        engine.settle()
        engine.drag(-420.0, 260.0)
        assertTrue(engine.untilShown() * 16 <= 500)
        assertEquals(6, engine.scrolls)
    }

    @Test
    fun `an engine that was slow once is not taken for slow for ever`() {
        val engine = Engine(every = 12)
        engine.settle()
        engine.every = 1
        engine.drag(-420.0, 0.0)
        assertTrue(engine.untilShown() <= 40)
    }

    @Test
    fun `a pinch and a rotation hide the markers until the camera rests`() {
        for ((factor, turn) in listOf(1.9 to 0.0, 0.6 to 0.0, 1.0 to 0.9, 1.15 to -0.3)) {
            val engine = Engine()
            engine.settle()
            engine.touch(DOWN, MapPixel(400.0, 700.0))
            engine.touch(DOWN, MapPixel(400.0, 700.0), MapPixel(700.0, 700.0))
            engine.touch(UP, MapPixel(400.0, 700.0), MapPixel(700.0, 700.0))
            assertFalse(engine.run(100), "one finger is still down")
            engine.touch(UP, MapPixel(400.0, 700.0))
            engine.pinch(factor, turn)
            assertFalse(engine.tick())
            assertTrue(engine.untilShown() < 40)
            engine.assertAtRest()
        }
    }

    @Test
    fun `a finger that ends on a marker does not hide the markers for ever`() {
        val engine = Engine()
        engine.settle()
        // The second finger is on a marker, so the map hears the first one leave and never the last one.
        engine.touch(DOWN, MapPixel(400.0, 700.0))
        engine.touch(DOWN, MapPixel(400.0, 700.0), MapPixel(700.0, 700.0))
        engine.touch(MOVE, MapPixel(300.0, 700.0), MapPixel(700.0, 700.0)) { engine.camera = engine.camera.turned(middle, 1.4, 0.0) }
        engine.touch(UP, MapPixel(300.0, 700.0), MapPixel(700.0, 700.0))
        assertFalse(engine.run(100), "the other finger may still be there")
        assertTrue(engine.untilShown() < 80)
        engine.assertAtRest()
    }

    @Test
    fun `the finger that stays and moves goes on hiding the markers`() {
        val engine = Engine()
        engine.settle()
        val stays = MapPixel(700.0, 700.0)
        engine.touch(DOWN, MapPixel(400.0, 700.0))
        engine.touch(DOWN, MapPixel(400.0, 700.0), stays)
        engine.touch(UP, MapPixel(400.0, 700.0), stays)
        engine.run(60)
        engine.touch(MOVE, stays)
        assertFalse(engine.run(300), "a finger that was heard of again is still down")
        engine.touch(UP, stays)
        engine.untilShown()
        engine.assertAtRest()
    }

    @Test
    fun `nothing moves the map while a finger is down`() {
        val engine = Engine()
        engine.untilShown()
        engine.touch(DOWN, MapPixel(400.0, 700.0))
        engine.touch(DOWN, MapPixel(400.0, 700.0), MapPixel(700.0, 700.0))
        val scrolls = engine.scrolls
        assertFalse(engine.run(600))
        assertEquals(scrolls, engine.scrolls)
        engine.touch(CANCEL, MapPixel(400.0, 700.0))
        engine.untilShown()
    }

    @Test
    fun `a double tap and a tap on the compass hide the markers`() {
        val engine = Engine()
        engine.settle()
        val at = MapPixel(700.0, 500.0)
        engine.touch(DOWN, at)
        engine.touch(UP, at)
        assertFalse(engine.run(6))
        engine.touch(DOWN, at)
        engine.touch(UP, at) { engine.camera = engine.camera.turned(at, 2.0, 0.0) }
        engine.untilShown()
        engine.assertAtRest()

        for (every in listOf(1, 2, 6, 40)) {
            val turned = Engine(angle = 0.5, every = every)
            turned.settle()
            turned.tapCompass()
            assertFalse(turned.run(20))
            turned.run(30 * every)
            turned.untilShown()
            assertEquals(0.0, turned.camera.angle, 1e-9)
            turned.assertAtRest()
        }
    }

    @Test
    fun `choosing in the list hides the markers until the chosen one is in its place`() {
        val engine = Engine(messages = 1)
        engine.untilShown()
        engine.choose(other)
        assertNull(engine.tracker.locate(pin), "at once, before the map jumps")
        assertTrue(engine.untilShown() <= 40)
        assertNear(anchor, engine.tracker.locate(other)!!, "the chosen one")
        assertFalse(engine.tracker.takeMissed())
    }

    @Test
    fun `a centring that the engine lost is asked again, a few times only`() {
        val engine = Engine()
        engine.untilShown()
        engine.choose(other, happens = false)
        assertFalse(engine.run(100), "not there yet")
        assertTrue(engine.tracker.takeMissed())
        assertFalse(engine.tracker.takeMissed())
        engine.choose(other)
        engine.run(100)
        assertNear(anchor, engine.tracker.locate(other)!!, "the chosen one")

        engine.choose(pin, happens = false)
        var asked = 0
        repeat(5_000) {
            engine.tick()
            if (engine.tracker.takeMissed()) {
                asked++
                engine.choose(pin, happens = false)
            }
        }
        assertEquals(3, asked)
    }

    @Test
    fun `a map that the person moved is not taken back to the station`() {
        val engine = Engine()
        engine.untilShown()
        engine.choose(other)
        engine.run(3)
        engine.drag(300.0, 100.0)
        repeat(1_000) {
            engine.tick()
            assertFalse(engine.tracker.takeMissed())
        }
    }

    @Test
    fun `the recenter button wins over the measure, however late it is`() {
        for (every in listOf(1, 10, 60, 200)) {
            val engine = Engine(zoom = 15.4, every = every, messages = 1)
            engine.untilShown(20_000)
            engine.recenter()
            assertFalse(engine.tick())
            engine.run(40 * every)
            engine.untilShown(20_000)
            engine.run(5 * every)
            engine.assertAtRest()
            // The steps of a measure may fall on both sides of the command.
            assertNear(anchor, engine.camera.pixelOf(person), "the person", 12.0)
        }
    }

    @Test
    fun `the measure waits until the recenter command has moved the map`() {
        val engine = Engine(zoom = 15.4)
        engine.settle()
        engine.recenter()
        assertFalse(engine.run(8))
        assertEquals(3, engine.scrolls, "a step now would meet the command")
        assertTrue(engine.untilShown() < 60)
        assertEquals(6, engine.scrolls)
        assertNear(anchor, engine.camera.pixelOf(person), "the person", 0.01)
    }

    @Test
    fun `the first position of the phone hides the markers at once, and the chosen station is centred again`() {
        val engine = Engine()
        engine.recenter()
        engine.untilShown()
        engine.choose(other)
        engine.run(100)
        engine.firstFix(15.3)
        engine.run(2)
        assertFalse(engine.tick())
        repeat(200) {
            engine.tick()
            if (engine.tracker.takeMissed()) engine.choose(other)
        }
        assertFalse(engine.follows, "measuring ends the following")
        assertNear(anchor, engine.tracker.locate(other)!!, "the chosen one")
    }

    @Test
    fun `the first position is noticed before the map goes there`() {
        val engine = Engine()
        engine.waits = true
        engine.settle()
        engine.waits = false
        assertFalse(engine.tick())
        engine.command { engine.camera = engine.camera.copy(units = unitsAt(15.2)).with(person, anchor) }
        engine.untilShown()
        engine.assertAtRest()
    }

    @Test
    fun `a map that never rests has no markers, and following goes on`() {
        val engine = Engine()
        engine.settle()
        engine.follows = true
        repeat(1_000) {
            engine.event { engine.camera = engine.camera.panned(1.0, 1.0) }
            assertFalse(engine.tick())
        }
        assertTrue(engine.follows)
        assertEquals(3, engine.scrolls)
        engine.untilShown()
        engine.assertAtRest()
    }

    @Test
    fun `a move that nobody asked for hides the markers until it is measured`() {
        val engine = Engine()
        engine.untilShown()
        engine.run(100)
        engine.event { engine.camera = engine.camera.copy(units = engine.camera.units * 1.1).panned(3.0, 9.0) }
        assertFalse(engine.tick())
        engine.untilShown()
        engine.assertAtRest()
    }

    @Test
    fun `every zoom is measured, although the engine does not report small moves`() {
        for (zoom in listOf(3.0, 9.4, 12.0, 14.51, 15.49, 16.5, 17.0, 17.49, 18.3, 19.4)) {
            for (turn in listOf(0.0, Math.PI / 4)) {
                val engine = Engine(zoom = zoom, angle = turn)
                assertTrue(engine.untilShown() < 80, "zoom $zoom")
                engine.assertAtRest()
            }
        }
    }

    @Test
    fun `a slow engine is waited for, and its late answers never fit`() {
        for (every in listOf(5, 20, 60, 150, 260, 400)) {
            val engine = Engine(every = every, messages = 1)
            engine.untilShown(60_000)
            engine.choose(other)
            engine.run(6 * every)
            engine.pinch(1.4, 0.3)
            engine.untilShown(60_000)
            engine.run(4 * every)
            engine.untilShown(60_000)
            engine.assertAtRest()
        }
    }

    @Test
    fun `an engine that stops as the measure ends leaves the markers one small step away at most`() {
        val engine = Engine()
        while (engine.scrolls < 3) engine.tick()
        engine.tick()
        engine.every = 60
        engine.slack = 4.5
        engine.settle()
        engine.assertAtRest()
    }

    @Test
    fun `an engine that sleeps is asked rarely, and the markers come back with it`() {
        val engine = Engine()
        engine.asleep = true
        assertFalse(engine.run(7_500))
        assertTrue(engine.scrolls in 2..30, "asked ${engine.scrolls} times in two minutes")
        engine.asleep = false
        engine.untilShown()
        engine.run(300)
        engine.assertAtRest()
        assertNear(anchor, engine.camera.pixelOf(pin), "the map", 0.01)
    }

    @Test
    fun `another size of the surface is measured again`() {
        val tracker = MarkerTracker(VISUAL_SCALE) { }
        val view = MapLiveView(pin, 15)
        assertFalse(tracker.frame(view, middle, 0))
        assertNull(tracker.locate(pin))

        val engine = Engine()
        engine.untilShown()
        assertNotNull(engine.tracker.locate(pin))
        assertFalse(engine.tracker.frame(engine.view(), MapPixel(1200.0, 540.0), engine.now))
        assertNull(engine.tracker.locate(pin))
    }

    @Test
    fun `whatever happens in whatever order, a shown marker is right and all of them come back`() {
        repeat(100) { seed ->
            val random = Random(seed)
            val engine = Engine(
                zoom = random.nextDouble(12.0, 17.4),
                angle = if (random.nextBoolean()) 0.0 else random.nextDouble(-3.0, 3.0),
                every = listOf(1, 1, 2, 6, 12, 40, 280)[random.nextInt(7)],
                messages = random.nextInt(1, 4),
                late = random.nextInt(4),
            )
            try {
                repeat(12) {
                    when (random.nextInt(9)) {
                        0, 1 -> engine.drag(random.nextDouble(-500.0, 500.0), random.nextDouble(-400.0, 400.0), random.nextDouble(-600.0, 600.0))
                        2 -> engine.pinch(random.nextDouble(0.6, 1.7), random.nextDouble(-0.8, 0.8))
                        3 -> engine.choose(if (random.nextBoolean()) pin else other, happens = random.nextInt(4) > 0)
                        4 -> engine.recenter()
                        5 -> engine.firstFix(random.nextDouble(14.0, 17.0))
                        6 -> if (seed % 2 == 0) engine.every = listOf(1, 3, 25)[random.nextInt(3)]
                        7 -> engine.tapCompass()
                        else -> Unit
                    }
                    if (engine.tracker.takeMissed()) engine.choose(pin)
                    engine.run(random.nextInt(1, 60))
                }
                engine.touch(DOWN, middle)
                engine.touch(UP, middle)
                engine.run(100 * engine.every)
                engine.untilShown(60_000)
                engine.run(10 * engine.every)
                engine.untilShown(60_000)
                engine.assertAtRest()
            } catch (error: AssertionError) {
                throw AssertionError("seed $seed: ${error.message}", error)
            }
        }
    }

    private companion object {
        const val VISUAL_SCALE = 3.0
        const val TILE = 1024.0
        const val REPORT_DEGREES = 1e-5

        /** user_event_stream.cpp */
        const val DOUBLE_TAP_MS = 220L

        /** df::GetScreenScale: the size of a pixel at a zoom of the engine. */
        fun unitsAt(zoom: Double) = 360.0 / 2.0.pow(zoom) / TILE
    }
}
