package com.anpfuel.maps.engine

import com.anpfuel.maps.engine.MapSurfaceTouch.Action.DOWN
import com.anpfuel.maps.engine.MapSurfaceTouch.Action.MOVE
import com.anpfuel.maps.engine.MapSurfaceTouch.Action.UP
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.cos
import kotlin.math.sin

/**
 * B-BR-MAP-FOCUS-02: the price follows the focused pin like the pin the
 * engine draws, and hides instead of pointing anywhere else.
 */
class PinProjectionTest {
    private val origin = MapPixel(540.0, 1200.0)
    private val anchor = MapPixel(540.0, 700.0)
    private val unit = 1e-5
    private val pin = MapCenter(-25.43, -49.27)

    /** A fake engine camera: a similarity between pixels and mercator. */
    private inner class Camera(var units: Double = unit, var angle: Double = 0.0, var drawScale: Int = 16, var epoch: Long = 0) {
        var centerX = 0.0
        var centerY = 0.0

        init {
            put(pin, anchor)
        }

        fun view() = MapLiveView(MapCenter(latitudeOfMercatorY(centerY), centerX), drawScale, epoch)

        fun mapAt(p: MapPixel): Pair<Double, Double> {
            val dx = p.x - origin.x
            val dy = origin.y - p.y
            return (centerX + (dx * cos(angle) - dy * sin(angle)) * units) to (centerY + (dx * sin(angle) + dy * cos(angle)) * units)
        }

        /** Moves the camera so [place] shows at [at]. */
        fun put(place: MapCenter, at: MapPixel) {
            val dx = at.x - origin.x
            val dy = origin.y - at.y
            centerX = place.longitude - (dx * cos(angle) - dy * sin(angle)) * units
            centerY = mercatorY(place.latitude) - (dx * sin(angle) + dy * cos(angle)) * units
        }

        fun pan(dx: Double, dy: Double) {
            val (x, y) = mapAt(MapPixel(origin.x - dx, origin.y - dy))
            centerX = x
            centerY = y
        }

        /** Scales by [factor] about [at], keeping its map point there. */
        fun zoomAbout(at: MapPixel, factor: Double, turn: Double = 0.0) {
            val (x, y) = mapAt(at)
            units /= factor
            angle += turn
            put(MapCenter(latitudeOfMercatorY(y), x), at)
        }
    }

    private fun touch(action: MapSurfaceTouch.Action, time: Long, vararg points: MapPixel) =
        MapSurfaceTouch(action, points.toList(), time)

    private fun calibrated(camera: Camera = Camera()): Pair<FocusPinTracker, Camera> {
        val tracker = FocusPinTracker()
        tracker.centered(anchor, before = null)
        repeat(4) { tracker.frame(pin, camera.view(), origin, 0) }
        assertAt(anchor, tracker.frame(pin, camera.view(), origin, 0))
        return tracker to camera
    }

    private fun assertAt(expected: MapPixel, actual: MapPixel?, tolerance: Double = 0.5) {
        assertNotNull(actual, "expected the price at $expected")
        assertEquals(expected.x, actual!!.x, tolerance)
        assertEquals(expected.y, actual.y, tolerance)
    }

    @Test
    fun `a drag keeps the price on the pin, also past the screen and back`() {
        val (tracker, camera) = calibrated()
        tracker.touch(touch(DOWN, 1000, MapPixel(300.0, 900.0)), camera.view(), origin)
        var finger = MapPixel(300.0, 900.0)
        for (step in 1..30) {
            finger = MapPixel(finger.x - 20, finger.y + 10)
            tracker.touch(touch(MOVE, 1000L + step * 16, finger), camera.view(), origin)
            camera.pan(-20.0, 10.0)
            assertAt(MapPixel(540.0 - 20 * step, 700.0 + 10 * step), tracker.frame(pin, camera.view(), origin, 1000L + step * 16))
        }
        tracker.touch(touch(UP, 1500, finger), camera.view(), origin)
        // A fling keeps moving the centre without touches.
        camera.pan(-400.0, 0.0)
        assertAt(MapPixel(-460.0, 1000.0), tracker.frame(pin, camera.view(), origin, 1600))
        camera.pan(700.0, -300.0)
        assertAt(MapPixel(240.0, 700.0), tracker.frame(pin, camera.view(), origin, 1700))
    }

    @Test
    fun `a pinch zoom follows the first finger like the engine`() {
        val (tracker, camera) = calibrated()
        val a = MapPixel(400.0, 1000.0)
        val b = MapPixel(680.0, 1000.0)
        tracker.touch(touch(DOWN, 1000, a), camera.view(), origin)
        tracker.touch(touch(DOWN, 1010, a, b), camera.view(), origin)
        // Fingers spread symmetrically: the engine keeps the first finger's point.
        var time = 1010L
        for (step in 1..14) {
            val a2 = MapPixel(a.x - 10 * step, a.y)
            val b2 = MapPixel(b.x + 10 * step, b.y)
            time += 16
            tracker.touch(touch(MOVE, time, a2, b2), camera.view(), origin)
            if (step >= 3) {
                // The engine begins scaling once a finger passed its drag
                // threshold (step 2); each later step keeps the first
                // finger's map point under it.
                val before = MapPixel(a.x - 10 * (step - 1), a.y)
                val beforeB = MapPixel(b.x + 10 * (step - 1), b.y)
                camera.zoomAbout(before, before.distance(a2, b2, beforeB))
                camera.pan(a2.x - before.x, 0.0)
            }
            tracker.frame(pin, camera.view(), origin, time)
        }
        tracker.touch(touch(UP, time + 16, MapPixel(a.x - 140, a.y), MapPixel(b.x + 140, b.y)), camera.view(), origin)
        tracker.touch(touch(UP, time + 20, MapPixel(b.x + 140, b.y)), camera.view(), origin)
        val expected = pinAt(camera)
        repeat(5) { assertAt(expected, tracker.frame(pin, camera.view(), origin, time + 40 + it * 16), 1.0) }
        assertTrue(expected.y < anchor.y, "zooming in moves the pin away from the fingers")
    }

    @Test
    fun `a pinch the engine stopped following hides the price`() {
        // At the zoom limit the engine refuses the steps: the map stays still.
        val (tracker, camera) = calibrated()
        val a = MapPixel(400.0, 1000.0)
        val b = MapPixel(680.0, 1000.0)
        tracker.touch(touch(DOWN, 1000, a), camera.view(), origin)
        tracker.touch(touch(DOWN, 1010, a, b), camera.view(), origin)
        var time = 1010L
        var shown: MapPixel? = anchor
        for (step in 1..30) {
            time += 16
            tracker.touch(touch(MOVE, time, MapPixel(a.x - 10 * step, a.y), MapPixel(b.x + 10 * step, b.y)), camera.view(), origin)
            shown = tracker.frame(pin, camera.view(), origin, time)
        }
        assertNull(shown)
    }

    @Test
    fun `a double tap zooms about the tapped point and the price waits for the animation`() {
        val (tracker, camera) = calibrated()
        val tap = MapPixel(700.0, 500.0)
        tracker.touch(touch(DOWN, 1000, tap), camera.view(), origin)
        tracker.touch(touch(UP, 1060, tap), camera.view(), origin)
        tracker.touch(touch(DOWN, 1150, tap), camera.view(), origin)
        tracker.touch(touch(UP, 1210, tap), camera.view(), origin)
        val target = Camera().also {
            it.centerX = camera.centerX
            it.centerY = camera.centerY
            it.zoomAbout(tap, 2.0)
        }
        // Mid animation: never a guess.
        camera.zoomAbout(tap, 1.4)
        assertNull(tracker.frame(pin, camera.view(), origin, 1230))
        camera.units = target.units
        camera.centerX = target.centerX
        camera.centerY = target.centerY
        camera.drawScale = 17
        assertNull(tracker.frame(pin, camera.view(), origin, 1400))
        assertAt(pinAt(camera), tracker.frame(pin, camera.view(), origin, 1420))
        assertAt(MapPixel(380.0, 900.0), tracker.frame(pin, camera.view(), origin, 1440))
    }

    @Test
    fun `a single tap keeps the price unless the compass could turn the map`() {
        val (northUp, camera) = calibrated()
        northUp.touch(touch(DOWN, 1000, MapPixel(900.0, 300.0)), camera.view(), origin)
        northUp.touch(touch(UP, 1050, MapPixel(900.0, 300.0)), camera.view(), origin)
        assertAt(anchor, northUp.frame(pin, camera.view(), origin, 1300))

        // Only a turned map shows the compass, whose tap turns it north.
        val (turned, turnedCamera) = calibrated(Camera(angle = 0.6))
        turned.touch(touch(DOWN, 1000, MapPixel(900.0, 300.0)), turnedCamera.view(), origin)
        turned.touch(touch(UP, 1050, MapPixel(900.0, 300.0)), turnedCamera.view(), origin)
        assertNotNull(turned.frame(pin, turnedCamera.view(), origin, 1100))
        assertNull(turned.frame(pin, turnedCamera.view(), origin, 1300))
    }

    @Test
    fun `a zoom it did not see or a camera command hides the price`() {
        val (zoomed, zoomCamera) = calibrated()
        zoomCamera.drawScale = 15
        assertNull(zoomed.frame(pin, zoomCamera.view(), origin, 0))
        zoomCamera.drawScale = 16
        assertNull(zoomed.frame(pin, zoomCamera.view(), origin, 0))

        val (commanded, commandCamera) = calibrated()
        commandCamera.epoch = 1
        assertNull(commanded.frame(pin, commandCamera.view(), origin, 0))
    }

    @Test
    fun `calibration waits for the engine to apply the centring`() {
        val camera = Camera()
        // The pin starts elsewhere; the engine pans only after a frame or two.
        camera.put(pin, MapPixel(200.0, 300.0))
        val stale = camera.view()
        val tracker = FocusPinTracker()
        tracker.centered(anchor, before = stale.center)
        repeat(3) { assertNull(tracker.frame(pin, stale, origin, 0)) }
        camera.put(pin, anchor)
        repeat(2) { assertNull(tracker.frame(pin, camera.view(), origin, 0)) }
        assertAt(anchor, tracker.frame(pin, camera.view(), origin, 0))
    }

    @Test
    fun `a slow engine that centres late still leaves the price on the pin`() {
        val camera = Camera()
        camera.put(pin, MapPixel(200.0, 300.0))
        val tracker = FocusPinTracker()
        tracker.centered(anchor, before = camera.view().center)
        // Nothing moved for a while: the centring may have been a no-op.
        repeat(40) { tracker.frame(pin, camera.view(), origin, 0) }
        // Then the engine applies it, in two steps, before any touch.
        camera.put(pin, MapPixel(400.0, 600.0))
        repeat(5) { tracker.frame(pin, camera.view(), origin, 0) }
        camera.put(pin, anchor)
        repeat(3) { tracker.frame(pin, camera.view(), origin, 0) }
        assertAt(anchor, tracker.frame(pin, camera.view(), origin, 0))
        tracker.touch(touch(DOWN, 1000, MapPixel(300.0, 900.0)), camera.view(), origin)
        tracker.touch(touch(MOVE, 1016, MapPixel(200.0, 950.0)), camera.view(), origin)
        camera.pan(-100.0, 50.0)
        assertAt(MapPixel(440.0, 750.0), tracker.frame(pin, camera.view(), origin, 1020))
    }

    @Test
    fun `a centring that moves nothing keeps a valid projection`() {
        val (tracker, camera) = calibrated()
        tracker.centered(anchor, before = camera.view().center)
        repeat(40) { assertAt(anchor, tracker.frame(pin, camera.view(), origin, 0)) }
    }

    @Test
    fun `a rotated map calibrates and pans exactly`() {
        val camera = Camera(angle = 0.6)
        val (tracker, _) = calibrated(camera)
        camera.pan(-120.0, 80.0)
        assertAt(MapPixel(420.0, 780.0), tracker.frame(pin, camera.view(), origin, 0))
    }

    @Test
    fun `a pin centred on the surface middle cannot calibrate`() {
        val camera = Camera()
        camera.put(pin, origin)
        val projection = PinProjection()
        assertFalse(projection.calibrate(pin, camera.view(), origin, origin))
        assertNull(projection.project(pin, camera.view(), origin, 0))
    }

    @Test
    fun `other places follow the same camera and hide together with the pin`() {
        val camera = Camera(angle = 0.4)
        val (tracker, _) = calibrated(camera)
        val other = MapCenter(-25.432, -49.268)
        assertAt(pinAt(camera, other), tracker.locate(other, camera.view(), origin))
        camera.pan(-90.0, 35.0)
        tracker.frame(pin, camera.view(), origin, 0)
        assertAt(pinAt(camera, other), tracker.locate(other, camera.view(), origin))
        // A camera command may have changed the scale: no place is known any more.
        camera.epoch++
        assertNull(tracker.locate(other, camera.view(), origin))
        assertNull(tracker.frame(pin, camera.view(), origin, 0))
        assertNull(tracker.locate(other, camera.view(), origin))
        assertNull(FocusPinTracker().locate(other, camera.view(), origin))
    }

    @Test
    fun `centring another station keeps every place on screen and measures again`() {
        val (tracker, camera) = calibrated()
        val next = MapCenter(-25.431, -49.272)
        tracker.centered(anchor, camera.view().center)
        assertAt(pinAt(camera, next), tracker.frame(next, camera.view(), origin, 0))
        camera.put(next, anchor)
        repeat(4) { assertAt(anchor, tracker.frame(next, camera.view(), origin, 0)) }
        assertAt(pinAt(camera, pin), tracker.locate(pin, camera.view(), origin))
    }

    /** An engine that runs its commands in order, [late] frames after they were asked. */
    private inner class Engine(val camera: Camera, var late: Int = 2) {
        val waiting = ArrayDeque<Pair<Int, () -> Unit>>()
        var frame = 0
        var nudges = 0
        val tracker = FocusPinTracker { place, shift ->
            if (place != null) command { nudges++; camera.put(place, MapPixel(origin.x, origin.y + shift)) }
        }

        fun command(run: () -> Unit) = waiting.addLast(frame + late to run)

        fun center(place: MapCenter, applied: Boolean = true) {
            tracker.centered(anchor, camera.view().center)
            if (applied) command { camera.put(place, anchor) }
        }

        /** Never a place away from the pin that the engine draws. */
        fun frames(count: Int, focus: MapCenter = pin): MapPixel? {
            var at: MapPixel? = null
            repeat(count) {
                frame++
                while (waiting.firstOrNull()?.let { it.first <= frame } == true) waiting.removeFirst().second()
                at = tracker.frame(focus, camera.view(), origin, frame * 16L)
                at?.let { assertAt(pinAt(camera, focus), it) }
            }
            return at
        }
    }

    @Test
    fun `a centring that never happened does not calibrate, and is told once`() {
        val engine = Engine(Camera(angle = 0.0))
        engine.camera.put(pin, MapPixel(320.0, 1500.0))
        engine.center(pin, applied = false)
        assertAt(MapPixel(320.0, 1500.0), engine.frames(400))
        assertTrue(engine.tracker.takeMissed())
        assertFalse(engine.tracker.takeMissed())
        engine.center(pin)
        assertAt(anchor, engine.frames(200))
        assertFalse(engine.tracker.takeMissed())
    }

    @Test
    fun `a slow engine never makes the price rest away from its pin`() {
        for (late in listOf(1, 12, 25, 60, 120)) {
            val engine = Engine(Camera(angle = 0.0), late)
            engine.camera.put(pin, MapPixel(200.0, 300.0))
            engine.center(pin)
            engine.frames(1_200)
            // An engine that is later than the wait loses the centring; the caller asks again.
            if (engine.tracker.takeMissed()) engine.center(pin)
            assertAt(anchor, engine.frames(1_200), 0.5)
        }
    }

    @Test
    fun `a camera command during a centring is not taken for it, and the price comes back by itself`() {
        val engine = Engine(Camera(angle = 0.0), late = 8)
        engine.camera.put(pin, MapPixel(200.0, 300.0))
        engine.center(pin)
        engine.frames(3)
        // The first position of the phone: the camera goes there with another scale.
        engine.camera.epoch++
        engine.command {
            engine.camera.units = unit * 1.3
            engine.camera.put(MapCenter(-25.4375, -49.2745), anchor)
        }
        val expected = engine.frames(400)
        assertNotNull(expected)
        assertFalse(engine.tracker.takeMissed(), "the person asked for that camera")
    }

    @Test
    fun `after a gesture that cannot be followed the camera is measured, also turned`() {
        val engine = Engine(Camera(angle = 0.0))
        engine.center(pin)
        engine.frames(120)
        val finger = MapPixel(300.0, 900.0)
        engine.tracker.touch(touch(DOWN, 5_000, finger), engine.camera.view(), origin)
        engine.camera.zoomAbout(finger, 2.6, turn = 0.7)
        engine.camera.drawScale = 17
        val before = engine.nudges
        assertNull(engine.frames(200), "a finger is down")
        assertEquals(before, engine.nudges, "the camera belongs to the finger")
        engine.tracker.touch(touch(UP, 9_000, finger), engine.camera.view(), origin)
        val resting = engine.camera.view().center
        assertNotNull(engine.frames(120))
        assertEquals(resting.longitude, engine.camera.view().center.longitude, 1e-9)
        assertEquals(resting.latitude, engine.camera.view().center.latitude, 1e-9)
        // Known again, it rests: no more commands.
        val settled = engine.nudges
        engine.frames(300)
        assertEquals(settled, engine.nudges)
        assertFalse(engine.tracker.awake)
    }

    @Test
    fun `an engine that does not answer is asked a few times only`() {
        val engine = Engine(Camera(angle = 0.0), late = 1_000_000)
        engine.camera.put(pin, MapPixel(200.0, 300.0))
        engine.center(pin)
        assertNull(engine.frames(3_000))
        assertFalse(engine.tracker.awake)
    }

    @Test
    fun `the nudged part of the map has its middle at the shift`() {
        val surface = androidx.compose.ui.unit.IntSize(1080, 2400)
        for (shift in listOf(NUDGE_PX, -NUDGE_PX, 0)) {
            val rect = nudgedRect(shift, surface)
            assertEquals(1200.0 + shift, (rect.top + rect.bottom) / 2.0)
            assertTrue(rect.top >= 0 && rect.bottom <= surface.height)
        }
    }

    private fun pinAt(camera: Camera, place: MapCenter = pin): MapPixel {
        val dx = place.longitude - camera.centerX
        val dy = mercatorY(place.latitude) - camera.centerY
        val sx = (dx * cos(-camera.angle) - dy * sin(-camera.angle)) / camera.units
        val sy = (dx * sin(-camera.angle) + dy * cos(-camera.angle)) / camera.units
        return MapPixel(origin.x + sx, origin.y - sy)
    }

    /** The engine's scale ratio for one step from ([this], [lastB]) to ([a], [b]). */
    private fun MapPixel.distance(a: MapPixel, b: MapPixel, lastB: MapPixel): Double =
        kotlin.math.hypot(b.x - a.x, b.y - a.y) / kotlin.math.hypot(lastB.x - x, lastB.y - y)
}
