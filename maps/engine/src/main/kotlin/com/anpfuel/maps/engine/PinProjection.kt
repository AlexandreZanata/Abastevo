package com.anpfuel.maps.engine

import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.atan
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.exp
import kotlin.math.hypot
import kotlin.math.max
import kotlin.math.sin

/** A position on the map surface, in pixels, y down. */
data class MapPixel(val x: Double, val y: Double)

/**
 * What the engine shows now: its exact centre, its whole draw scale, and a
 * count of camera commands that may change scale or rotation.
 */
data class MapLiveView(val center: MapCenter, val drawScale: Int, val epoch: Long = 0)

/** One touch as the engine receives it: its first two pointers, in surface pixels. */
data class MapSurfaceTouch(val action: Action, val points: List<MapPixel>, val timeMillis: Long) {
    enum class Action { DOWN, MOVE, UP, CANCEL }
}

/** CoMaps dp::VisualScale on a phone; the engine's touch thresholds grow with it. */
fun engineVisualScale(density: Float): Double = max(1.35, density.toDouble())

/** Inverse of [mercatorY]. */
internal fun latitudeOfMercatorY(y: Double): Double = Math.toDegrees(2 * atan(exp(Math.toRadians(y))) - PI / 2)

// Mirrors CoMaps drape_frontend user_event_stream.cpp and navigator.cpp.
private const val DOUBLE_TAP_MS = 220L
private const val LONG_TAP_MS = 700L
private const val ROTATION_THRESHOLD = 10.0 * PI / 180.0
private const val ROTATION_SCALE_BAND = 1.2

private const val MIN_CALIBRATION_PX = 32.0

/** Below half a degree the engine hides its compass. */
private const val NORTH_UP_TOLERANCE = 0.5 * PI / 180.0

/** Largest disagreement, in pixels, between the model and the engine centre. */
private const val CENTER_TOLERANCE_PX = 24.0

/** Recent pinch predictions the engine centre may still lag behind. */
private const val PREDICTION_WINDOW = 8

/** Frames the engine centre may disagree with a pinch before the price hides. */
private const val PIN_CHECK_FRAMES = 8

/** Frames a finished pinch must agree with the engine before it is trusted. */
private const val PINCH_SETTLE_FRAMES = 3

/** Frames a tap zoom animation may take before the engine must have finished it. */
private const val TAP_ZOOM_FRAMES = 60

/**
 * B-BR-MAP-FOCUS-02: places the focused station on screen while the map
 * moves, so its price follows the pin the engine draws.
 *
 * The SDK has no projection. It reports its exact centre, which sits at the
 * middle of the surface, and an integer draw scale. When the engine centres
 * the station in the area above the panel, those two points fix scale and
 * rotation. A pan keeps both, so the centre alone then places the pin.
 * Gestures that zoom or rotate are replayed with the engine's own rules and
 * checked against its centre and draw scale. Whatever cannot be followed (a
 * compass tap, an unseen zoom, a camera command) invalidates the projection:
 * the price hides rather than point at the wrong place.
 */
class PinProjection(visualScale: Double = 1.35) {
    private val dragThreshold = 10.0 * visualScale
    private val scaleStep = 2.0 * visualScale

    private var unitsPerPixel = 0.0
    private var angle = 0.0
    private var drawScale = 0
    private var epoch = 0L
    private var adoptDrawScale = false

    private enum class Gesture { EMPTY, TAP, WAIT_DOUBLE_TAP, WAIT_DOUBLE_TAP_HOLD, DOUBLE_TAP_HOLD, DRAG, TWO_FINGER_TAP, SCALE }

    private var gesture = Gesture.EMPTY
    private var tapStart = 0L
    private var dragOrigin = MapPixel(0.0, 0.0)
    private var twoFingers: List<MapPixel> = emptyList()
    private var lastPoints: List<MapPixel> = emptyList()
    private var pinch: Pinch? = null
    private var check: PinchCheck? = null
    private var zoom: TapZoom? = null

    private data class Mercator(val x: Double, val y: Double)

    private class Pinch(val start1: MapPixel, val start2: MapPixel, val fixed: Mercator?) {
        var last1 = start1
        var last2 = start2
        var checkRotation = true
        var rotating = false
    }

    private class PinchCheck {
        val predictions = ArrayDeque<Mercator>()
        var misses = 0
        var ended = false
        var settled = 0

        fun predict(center: Mercator) {
            if (predictions.size == PREDICTION_WINDOW) predictions.removeFirst()
            predictions.addLast(center)
        }
    }

    private class TapZoom(val factor: Double, val point: MapPixel, val start: Mercator, val startDraw: Int) {
        var frames = 0
        var last: Mercator? = null
    }

    val isValid: Boolean get() = unitsPerPixel > 0.0

    /** True while a gesture, or the engine's answer to one, is in progress. */
    val busy: Boolean get() = gesture != Gesture.EMPTY || check != null || zoom != null

    /** No touch is down and the engine owes no answer: safe to calibrate. */
    val idle: Boolean
        get() = (gesture == Gesture.EMPTY || gesture == Gesture.WAIT_DOUBLE_TAP) && check == null && zoom == null

    /** [anchor] is where the engine centred [pin]; [origin] is the middle of the surface. */
    fun calibrate(pin: MapCenter, view: MapLiveView, origin: MapPixel, anchor: MapPixel): Boolean {
        invalidate()
        val dx = anchor.x - origin.x
        val dy = origin.y - anchor.y
        val pixels = hypot(dx, dy)
        val center = view.center.mercator()
        val mx = pin.longitude - center.x
        val my = mercatorY(pin.latitude) - center.y
        val units = hypot(mx, my)
        if (pixels < MIN_CALIBRATION_PX || units <= 0.0) return false
        unitsPerPixel = units / pixels
        angle = atan2(my, mx) - atan2(dy, dx)
        drawScale = view.drawScale
        epoch = view.epoch
        return true
    }

    fun invalidate() {
        unitsPerPixel = 0.0
        check = null
        zoom = null
        adoptDrawScale = false
    }

    /** Where [pin] is now, or null when the projection cannot know. */
    fun project(pin: MapCenter, view: MapLiveView, origin: MapPixel, nowMillis: Long): MapPixel? {
        expire(nowMillis)
        if (!isValid) return null
        if (view.epoch != epoch) {
            invalidate()
            return null
        }
        val center = view.center.mercator()
        zoom?.let { if (!resolveTapZoom(it, view, center, origin)) return null }
        val pinchCheck = check
        when {
            pinchCheck != null -> {
                if (pinchCheck.predictions.any { distance(it, center) / unitsPerPixel <= CENTER_TOLERANCE_PX }) {
                    pinchCheck.misses = 0
                } else if (++pinchCheck.misses > PIN_CHECK_FRAMES) {
                    invalidate()
                    return null
                }
                if (pinchCheck.ended && pinchCheck.misses == 0 && ++pinchCheck.settled >= PINCH_SETTLE_FRAMES) {
                    check = null
                    drawScale = view.drawScale
                }
            }
            adoptDrawScale -> {
                drawScale = view.drawScale
                adoptDrawScale = false
            }
            gesture != Gesture.SCALE && view.drawScale != drawScale -> {
                invalidate()
                return null
            }
        }
        return toScreen(pin, center, origin)
    }

    /**
     * Another place at the same moment as the last [project]. It never judges
     * the projection by itself: null whenever [project] would not place a pin.
     */
    fun locate(place: MapCenter, view: MapLiveView, origin: MapPixel): MapPixel? =
        if (isValid && zoom == null && view.epoch == epoch) toScreen(place, view.center.mercator(), origin) else null

    private fun toScreen(place: MapCenter, center: Mercator, origin: MapPixel): MapPixel {
        val (sx, sy) = rotate(place.longitude - center.x, mercatorY(place.latitude) - center.y, -angle)
        return MapPixel(origin.x + sx / unitsPerPixel, origin.y - sy / unitsPerPixel)
    }

    /** Replays the engine's touch handling; [view] is the engine as the touch arrives. */
    fun touch(touch: MapSurfaceTouch, view: MapLiveView?, origin: MapPixel) {
        expire(touch.timeMillis)
        val points = touch.points
        if (points.isEmpty()) return
        when (touch.action) {
            MapSurfaceTouch.Action.DOWN -> down(points, touch.timeMillis, view, origin)
            MapSurfaceTouch.Action.MOVE -> move(points, view, origin)
            MapSurfaceTouch.Action.UP -> up(points, view, origin)
            MapSurfaceTouch.Action.CANCEL -> {
                if (gesture == Gesture.SCALE) endPinch(points, origin)
                gesture = Gesture.EMPTY
            }
        }
        lastPoints = points
    }

    private fun down(points: List<MapPixel>, time: Long, view: MapLiveView?, origin: MapPixel) {
        // A touch while a tap zoom animates leaves the engine somewhere between.
        if (zoom != null) invalidate()
        if (check?.ended == true) acceptPinch()
        if (points.size == 1) {
            when {
                gesture == Gesture.WAIT_DOUBLE_TAP && time - tapStart <= DOUBLE_TAP_MS ->
                    gesture = Gesture.WAIT_DOUBLE_TAP_HOLD
                gesture == Gesture.EMPTY -> {
                    gesture = Gesture.TAP
                    tapStart = time
                    dragOrigin = points[0]
                }
                else -> Unit
            }
            return
        }
        when (gesture) {
            Gesture.EMPTY, Gesture.TAP, Gesture.WAIT_DOUBLE_TAP, Gesture.WAIT_DOUBLE_TAP_HOLD -> {
                gesture = Gesture.TWO_FINGER_TAP
                twoFingers = points.take(2)
            }
            Gesture.DOUBLE_TAP_HOLD, Gesture.DRAG -> beginPinch(points, view, origin)
            else -> Unit
        }
    }

    private fun move(points: List<MapPixel>, view: MapLiveView?, origin: MapPixel) {
        when (gesture) {
            Gesture.EMPTY -> if (points.size == 1) {
                if (dragged(points[0])) startDrag()
            } else {
                beginPinch(points, view, origin)
            }
            Gesture.TWO_FINGER_TAP -> if (
                points.size == 2 &&
                (twoFingers[0].distanceTo(points[0]) > dragThreshold || twoFingers[1].distanceTo(points[1]) > dragThreshold)
            ) {
                beginPinch(points, view, origin)
            }
            Gesture.TAP, Gesture.WAIT_DOUBLE_TAP -> if (dragged(points[0])) gesture = Gesture.EMPTY
            Gesture.WAIT_DOUBLE_TAP_HOLD -> if (dragged(points[0])) {
                // One-finger zoom follows a curve tied to the surface height; not followed.
                gesture = Gesture.DOUBLE_TAP_HOLD
                invalidate()
            }
            Gesture.DOUBLE_TAP_HOLD -> Unit
            Gesture.DRAG -> if (points.size > 1) gesture = Gesture.EMPTY
            Gesture.SCALE -> if (points.size < 2) endPinch(lastPoints, origin) else stepPinch(points[0], points[1], origin)
        }
    }

    private fun up(points: List<MapPixel>, view: MapLiveView?, origin: MapPixel) {
        when (gesture) {
            Gesture.TAP -> gesture = if (points.size == 1) Gesture.WAIT_DOUBLE_TAP else Gesture.EMPTY
            Gesture.TWO_FINGER_TAP -> if (points.size == 2) {
                gesture = Gesture.EMPTY
                tapZoom(0.5, origin, view)
            }
            Gesture.WAIT_DOUBLE_TAP_HOLD -> {
                gesture = Gesture.EMPTY
                tapZoom(2.0, points[0], view)
            }
            Gesture.DOUBLE_TAP_HOLD, Gesture.DRAG -> gesture = Gesture.EMPTY
            Gesture.SCALE -> endPinch(if (points.size < 2) lastPoints else points, origin)
            Gesture.EMPTY, Gesture.WAIT_DOUBLE_TAP -> Unit
        }
    }

    private fun expire(now: Long) {
        if (gesture == Gesture.WAIT_DOUBLE_TAP && now - tapStart > DOUBLE_TAP_MS) {
            gesture = Gesture.EMPTY
            // Only a turned map shows the compass, whose tap turns it north.
            if (abs(Math.IEEEremainder(angle, 2 * PI)) > NORTH_UP_TOLERANCE) invalidate()
        } else if (gesture == Gesture.TAP && now - tapStart > LONG_TAP_MS) {
            gesture = Gesture.EMPTY
        }
    }

    private fun dragged(point: MapPixel) = dragOrigin.distanceTo(point) > dragThreshold

    private fun startDrag() {
        gesture = Gesture.DRAG
        if (check?.ended == true) acceptPinch()
    }

    private fun acceptPinch() {
        check = null
        adoptDrawScale = isValid
    }

    private fun beginPinch(points: List<MapPixel>, view: MapLiveView?, origin: MapPixel) {
        gesture = Gesture.SCALE
        if (check?.ended == true) acceptPinch()
        if (points.size < 2) return
        if (isValid && view == null) invalidate()
        val center = view?.center?.mercator()
        val fixed = if (isValid && center != null) toMap(points[0], center, origin) else null
        pinch = Pinch(points[0], points[1], fixed)
        if (fixed != null && center != null) check = PinchCheck().apply { predict(center) }
    }

    /** Navigator::DoScale: the first finger keeps its map point; rotation only past a threshold. */
    private fun stepPinch(p1: MapPixel, p2: MapPixel, origin: MapPixel) {
        val current = pinch ?: return
        if (p1.distanceTo(current.last1) < scaleStep && p2.distanceTo(current.last2) < scaleStep) return
        if (p1 == p2) return
        if (current.checkRotation) {
            val ratio = p1.distanceTo(p2) / current.start1.distanceTo(current.start2)
            val turn = angleTo(p1, p2) - angleTo(current.start1, current.start2)
            if (ratio > 1 / ROTATION_SCALE_BAND && ratio < ROTATION_SCALE_BAND) {
                if (abs(turn) > ROTATION_THRESHOLD) {
                    current.rotating = true
                    current.checkRotation = false
                }
            } else {
                current.rotating = false
                current.checkRotation = false
            }
        }
        val fixed = current.fixed
        if (fixed != null && isValid) {
            unitsPerPixel *= current.last1.distanceTo(current.last2) / p1.distanceTo(p2)
            if (current.rotating) angle += angleTo(p1, p2) - angleTo(current.last1, current.last2)
            check?.predict(centerFor(fixed, p1, origin, unitsPerPixel))
        }
        current.last1 = p1
        current.last2 = p2
    }

    private fun endPinch(points: List<MapPixel>, origin: MapPixel) {
        if (points.size >= 2) stepPinch(points[0], points[1], origin)
        gesture = Gesture.EMPTY
        pinch = null
        check?.ended = true
    }

    private fun tapZoom(factor: Double, point: MapPixel, view: MapLiveView?) {
        if (!isValid) return
        if (view == null) {
            invalidate()
            return
        }
        zoom = TapZoom(factor, point, view.center.mercator(), view.drawScale)
    }

    /** True once the engine finished a tap zoom the way the model expects. */
    private fun resolveTapZoom(pending: TapZoom, view: MapLiveView, center: Mercator, origin: MapPixel): Boolean {
        pending.frames++
        val stable = pending.last == center
        pending.last = center
        val expected = pending.startDraw + if (pending.factor > 1) 1 else -1
        if (view.drawScale == expected && stable) {
            val fixed = toMap(pending.point, pending.start, origin)
            val scaled = unitsPerPixel / pending.factor
            if (distance(centerFor(fixed, pending.point, origin, scaled), center) / scaled > CENTER_TOLERANCE_PX) {
                invalidate()
                return false
            }
            unitsPerPixel = scaled
            drawScale = view.drawScale
            zoom = null
            return true
        }
        if (pending.frames <= TAP_ZOOM_FRAMES) return false
        // At its zoom limit the engine does not move: the old projection holds.
        if (view.drawScale == pending.startDraw && distance(pending.start, center) / unitsPerPixel <= CENTER_TOLERANCE_PX) {
            zoom = null
            return true
        }
        invalidate()
        return false
    }

    private fun toMap(point: MapPixel, center: Mercator, origin: MapPixel): Mercator {
        val (mx, my) = rotate(point.x - origin.x, origin.y - point.y, angle)
        return Mercator(center.x + mx * unitsPerPixel, center.y + my * unitsPerPixel)
    }

    /** The engine centre that keeps [fixed] under [point] at [scale]. */
    private fun centerFor(fixed: Mercator, point: MapPixel, origin: MapPixel, scale: Double): Mercator {
        val (mx, my) = rotate(point.x - origin.x, origin.y - point.y, angle)
        return Mercator(fixed.x - mx * scale, fixed.y - my * scale)
    }

    private fun MapCenter.mercator() = Mercator(longitude, mercatorY(latitude))

    private fun distance(a: Mercator, b: Mercator) = hypot(a.x - b.x, a.y - b.y)

    private fun MapPixel.distanceTo(other: MapPixel) = hypot(x - other.x, y - other.y)

    /** ang::AngleTo in surface pixels, y down. */
    private fun angleTo(from: MapPixel, to: MapPixel) = atan2(to.y - from.y, to.x - from.x)

    private fun rotate(x: Double, y: Double, by: Double): Pair<Double, Double> =
        (x * cos(by) - y * sin(by)) to (x * sin(by) + y * cos(by))
}

/** Frames read after the camera stops, so a fling or a late engine frame is not missed. */
private const val QUIET_FRAMES = 30

/** Frames without movement after which a centring counts as already applied. */
private const val CENTERING_FRAMES = 20

/** Frames a centring stays open for a late engine after it settled. */
private const val CENTERING_OPEN_FRAMES = 90

/**
 * Feeds [PinProjection] for one focused station: calibrates once the engine
 * has centred it, and says when frames must be read.
 *
 * The engine applies a centring on its own render thread, sometimes many
 * frames later. Until the first touch, every move the engine makes alone is
 * that centring, so each settled move recalibrates. A centring that moves
 * nothing keeps a projection that is already valid: a pan never breaks it.
 */
class FocusPinTracker(visualScale: Double = 1.35) {
    private val projection = PinProjection(visualScale)
    private var request: Centering? = null
    private var quietFrames = QUIET_FRAMES
    private var lastCenter: MapCenter? = null

    private class Centering(val anchor: MapPixel, var last: MapCenter?) {
        var frames = 0
        var stable = 0
        var moved = false
        var settled = false
    }

    /** Read every frame while true; otherwise a slow poll catches camera commands. */
    val awake: Boolean get() = request != null || projection.busy || quietFrames < QUIET_FRAMES

    /** The engine was asked to put the station at [anchor]; [before] is its centre at that moment. */
    fun centered(anchor: MapPixel, before: MapCenter?) {
        request = Centering(anchor, before)
        quietFrames = 0
    }

    fun touch(touch: MapSurfaceTouch, view: MapLiveView?, origin: MapPixel) {
        // From the first touch on, moves are the user's, not the centring's.
        if (touch.action == MapSurfaceTouch.Action.DOWN) request = null
        projection.touch(touch, view, origin)
        quietFrames = 0
    }

    /** Places next to the focused one, right after [frame] with the same [view]. */
    fun locate(place: MapCenter, view: MapLiveView, origin: MapPixel): MapPixel? = projection.locate(place, view, origin)

    fun frame(pin: MapCenter, view: MapLiveView, origin: MapPixel, nowMillis: Long): MapPixel? {
        quietFrames = if (view.center == lastCenter) quietFrames + 1 else 0
        lastCenter = view.center
        request?.let { centering ->
            if (view.center != centering.last) {
                centering.moved = true
                centering.settled = false
                centering.stable = 0
                centering.frames = 0
            } else {
                centering.stable++
                centering.frames++
            }
            centering.last = view.center
            when {
                centering.settled -> if (centering.frames > CENTERING_OPEN_FRAMES) request = null
                !projection.idle -> Unit
                centering.moved && centering.stable >= 2 -> {
                    projection.calibrate(pin, view, origin, centering.anchor)
                    centering.settled = true
                }
                !centering.moved && centering.frames > CENTERING_FRAMES -> {
                    if (!projection.isValid) projection.calibrate(pin, view, origin, centering.anchor)
                    centering.settled = true
                }
            }
        }
        return projection.project(pin, view, origin, nowMillis)
    }
}
