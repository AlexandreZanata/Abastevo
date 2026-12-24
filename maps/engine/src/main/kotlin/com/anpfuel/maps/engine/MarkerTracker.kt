package com.anpfuel.maps.engine

import android.os.SystemClock
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.delay
import kotlin.math.ceil
import kotlin.math.hypot
import kotlin.math.log2
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

/** So many frames before the app makes the map jump, the markers are told: they have to be off the screen first. */
const val MARKERS_LEAVE_FRAMES = 3

/** The camera rests when its centre stayed for this long; a tap acts within it (the engine waits 220 ms for a second one). */
private const val REST_MS = 250L
private const val REST_FRAMES = 3

/** The screen shows a camera some frames after its report, and a slow engine as late as it answers. */
private const val DRAWN_MS = 100L

/** A step without an answer for this long is given up; the next tries wait longer. */
private const val ANSWER_MS = 2_000L

/** Smallest step in pixels, and in degrees: the SDK reports no move of the centre below 1e-5 degrees. */
private const val STEP_PX = 4.0
private const val STEP_DEGREES = 2.2e-5

/** Largest difference, in pixels, between the last two answers of a measure. */
private const val ANSWER_TOLERANCE_PX = 0.05

/** How far, in pixels, a chosen place may rest from its anchor. */
private const val LANDED_PX = 8.0

/** A finger that is not heard of for this long after another one left the map may have left a marker, which keeps its end. */
private const val LAST_FINGER_MS = 2_000L

/** First wait for a centring that does not come, and how often it is asked again. */
private const val MISSED_MS = 1_000L
private const val MISSED_ASKS = 3

/** The next look for an engine that is not there yet. */
private const val NO_ENGINE_MS = 100L

/** The three steps of one measure. Each try takes other ones, so that a late answer to an old step never fits. */
private val STEPS = listOf(
    listOf(1.0, -2.0, 1.0),
    listOf(1.0, -3.0, 2.0),
    listOf(2.0, -3.0, 1.0),
)

/**
 * B-BR-MAP-MISSION-01: where places are on the screen while the map rests, for
 * markers that the app draws over it. A place is unknown rather than wrong.
 *
 * The SDK has no projection. It reports the place in the middle of the surface
 * and a whole draw scale. So, once the camera rests, the map is moved by a few
 * pixels, the other way and back to where it was: how far its middle went on
 * the ground tells the scale and the rotation. The last two answers must
 * agree, which no other movement of the camera does.
 *
 * It reports a camera before it drew it, so a marker that follows a movement
 * runs ahead of the map. Therefore a touch, a camera command and every move
 * make the places unknown until the camera rests and is measured again.
 *
 * [scrollDown] takes the middle of the surface to the place that many pixels
 * below it, as [LiveMapCamera.scrollDown] does.
 */
class MarkerTracker(private val visualScale: Double = 1.35, private val scrollDown: (pixels: Double) -> Unit) {
    /** Mercator degrees; as a scale, what one pixel to the right is worth. */
    private data class Vector(val x: Double, val y: Double) {
        val size get() = hypot(x, y)
        operator fun minus(other: Vector) = Vector(x - other.x, y - other.y)
    }

    private class Measure(val steps: List<Double>, var askedAt: Long) {
        val centers = mutableListOf<Vector>()
    }

    private class Wanted(val place: MapCenter, val anchor: MapPixel, var asked: Int) {
        var epoch: Long? = null
        var askedAt: Long? = null
    }

    private var origin = MapPixel(0.0, 0.0)
    private var view: MapLiveView? = null
    private var finger = false

    /** When one of two fingers left and nothing came after it. */
    private var otherLeftAt: Long? = null

    /** Null while the camera moves, until it is measured. */
    private var pixel: Vector? = null
    private var shown = false

    private var stillSince = 0L
    private var stillFrames = 0

    /** How long the engine takes to answer. */
    private var answerMs = 0L
    private var measure: Measure? = null
    private var failures = 0

    private var wanted: Wanted? = null
    private var missed = false

    /**
     * The engine is asked to put [place] at [anchor]. Told before and after it,
     * because the map may be there before its report: the markers leave first.
     */
    fun centered(place: MapCenter, anchor: MapPixel) {
        val again = wanted?.takeIf { it.place == place && it.anchor == anchor }
        wanted = Wanted(place, anchor, again?.asked ?: 0)
        missed = false
        forget()
    }

    /** True once when the camera rests and the last [centered] did not happen. */
    fun takeMissed(): Boolean = missed.also { missed = false }

    /** One touch, before the engine handles it. */
    fun touch(touch: MapSurfaceTouch) {
        otherLeftAt = null
        when (touch.action) {
            MapSurfaceTouch.Action.DOWN -> {
                finger = true
                wanted = null
            }
            MapSurfaceTouch.Action.UP -> if (touch.points.size == 1) finger = false else otherLeftAt = touch.timeMillis
            MapSurfaceTouch.Action.CANCEL -> finger = false
            MapSurfaceTouch.Action.MOVE -> finger = true
        }
        forget()
    }

    /** Reads the camera; true while [locate] knows where places are. */
    fun frame(live: MapLiveView, surfaceMiddle: MapPixel, now: Long): Boolean {
        val before = view
        val moved = before?.center != live.center
        // Following and the first position of the phone are told before the map goes there.
        val sent = before == null || before.epoch != live.epoch || before.drawScale != live.drawScale || origin != surfaceMiddle ||
            live.follows && !before.follows || before.waits && !live.waits
        view = live
        origin = surfaceMiddle
        if (sent || moved && measure == null) forget()
        wanted?.let { if (it.epoch == null) it.epoch = live.epoch else if (it.epoch != live.epoch) wanted = null }

        otherLeftAt?.let {
            if (now - it >= LAST_FINGER_MS) {
                otherLeftAt = null
                finger = false
            }
        }
        if (moved) stillFrames = 0
        if (stillFrames++ == 0) stillSince = now
        if (pixel == null && !finger) measure(live.center.vector(), moved, now)
        shown = pixel != null && rests(now, max(DRAWN_MS, 2 * answerMs)) && landed(now)
        return shown
    }

    /** Where [place] is on the surface. */
    fun locate(place: MapCenter): MapPixel? = if (shown) pixelOf(place) else null

    private fun pixelOf(place: MapCenter): MapPixel? {
        val scale = pixel ?: return null
        val at = place.vector() - (view ?: return null).center.vector()
        val square = scale.x * scale.x + scale.y * scale.y
        return MapPixel(
            origin.x + (at.x * scale.x + at.y * scale.y) / square,
            origin.y - (at.y * scale.x - at.x * scale.y) / square,
        )
    }

    private fun forget() {
        shown = false
        pixel = null
        measure = null
        stillFrames = 0
    }

    private fun rests(now: Long, rest: Long) = stillFrames > REST_FRAMES && now - stillSince >= rest

    /** False while the engine still has to bring the chosen place to its anchor. */
    private fun landed(now: Long): Boolean {
        val target = wanted ?: return true
        val askedAt = target.askedAt ?: now.also { target.askedAt = it }
        val at = pixelOf(target.place) ?: return false
        if (hypot(at.x - target.anchor.x, at.y - target.anchor.y) <= LANDED_PX) return true
        if (now - askedAt >= MISSED_MS shl target.asked) {
            if (++target.asked > MISSED_ASKS) wanted = null else missed = true
            target.askedAt = now
        }
        return false
    }

    private fun measure(center: Vector, moved: Boolean, now: Long) {
        val running = measure
        if (running == null) {
            if (rests(now, REST_MS shl min(failures, 4))) {
                measure = Measure(STEPS[failures % STEPS.size].map { it * stepUnit() }, now).also { step(it, center, now) }
            }
        } else if (moved) {
            answerMs = max(answerMs.takeIf { running.centers.size > 1 } ?: 0L, now - running.askedAt)
            if (running.centers.size < running.steps.size) return step(running, center, now)
            running.centers += center
            pixel = running.scale()
            measure = null
            failures = if (pixel == null) failures + 1 else 0
        } else if (now - running.askedAt > ANSWER_MS shl min(failures, 3)) {
            // The steps of a whole measure add up to nothing; the ones of a part are taken back.
            if (running.centers.size < running.steps.size) scrollDown(-running.steps.take(running.centers.size).sum())
            failures++
            forget()
        }
    }

    private fun step(running: Measure, center: Vector, now: Long) {
        scrollDown(running.steps[running.centers.size])
        running.centers += center
        running.askedAt = now
    }

    /** One step in pixels, long enough for the SDK to report it. */
    private fun stepUnit(): Double {
        val degreesPerPixel = 360.0 / 2.0.pow((view?.drawScale ?: 1) + 8 + ceil(log2(visualScale)))
        return max(STEP_PX, STEP_DEGREES / degreesPerPixel)
    }

    /** The scale that the second step tells, when the third one fits it. The first may start from a place that was not reported. */
    private fun Measure.scale(): Vector? {
        val second = centers[2] - centers[1]
        val third = centers[3] - centers[2]
        val scale = Vector(-second.y / steps[1], second.x / steps[1])
        val part = steps[2] / steps[1]
        val miss = Vector(third.x - second.x * part, third.y - second.y * part)
        return scale.takeIf { it.size > 0 && miss.size / it.size <= ANSWER_TOLERANCE_PX }
    }

    private fun MapCenter.vector() = Vector(longitude, mercatorY(latitude))
}

/**
 * B-BR-MAP-MISSION-01: where [places] are on the [surface], or null while the
 * map moves. [tracker] is told by the caller when the engine centres one,
 * and [onMissed] asks for that again.
 */
@Composable
fun rememberMarkerPositions(
    places: List<MapCenter>,
    tracker: MarkerTracker,
    surface: IntSize,
    camera: LiveMapCamera?,
    onMissed: () -> Unit,
): State<Map<MapCenter, MapPixel>?> {
    val at = remember(tracker) { mutableStateOf<Map<MapCenter, MapPixel>?>(null) }
    val middle by rememberUpdatedState(MapPixel(surface.width / 2.0, surface.height / 2.0))
    val missed by rememberUpdatedState(onMissed)
    DisposableEffect(tracker, camera) {
        camera?.setSurfaceTouchObserver(tracker::touch)
        onDispose { camera?.setSurfaceTouchObserver(null) }
    }
    LaunchedEffect(tracker, camera, places) {
        if (camera == null) return@LaunchedEffect
        var placed = false
        while (true) {
            // Every frame, because the engine also moves the map by itself; in the background there are none.
            val live = withFrameNanos {
                val view = camera.liveView()
                val known = view != null && tracker.frame(view, middle, SystemClock.uptimeMillis())
                if (!known) at.value = null
                else if (!placed) at.value = places.mapNotNull { place -> tracker.locate(place)?.let { place to it } }.toMap()
                placed = known
                view != null
            }
            if (tracker.takeMissed()) missed()
            if (!live) delay(NO_ENGINE_MS)
        }
    }
    return at
}
