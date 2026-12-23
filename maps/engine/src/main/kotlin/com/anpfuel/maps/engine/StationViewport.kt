package com.anpfuel.maps.engine

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.testTag
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.withTimeoutOrNull

// CoMaps user_event_stream.hpp: kDoNotChangeZoom preserves fractional
// scale. Reading back the integer draw scale would lose that precision.
internal const val KEEP_STATION_ZOOM = -1

internal data class StationViewport(val bounds: IntRect, val center: MapCenter?, val zoom: Int = KEEP_STATION_ZOOM)

internal fun stationViewport(marker: MapOverlayMarker?, visible: IntRect, surface: IntSize): StationViewport? {
    val full = IntRect(IntOffset.Zero, surface)
    val pin = marker?.takeIf { it.canRouteByCoordinates }
    val bounds = if (pin == null) full else full.intersect(visible)
    // The pinned Framework::SetVisibleViewport rejects anything smaller.
    if (bounds.width < 100 || bounds.height < 100) return null
    return StationViewport(bounds, pin?.let { MapCenter(it.latitude, it.longitude) })
}

/** Observe the native surface (including recenter) before it handles a gesture. */
fun Modifier.onMapInteraction(onInteraction: () -> Unit): Modifier = composed {
    val current by rememberUpdatedState(onInteraction)
    pointerInput(Unit) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            current()
        }
    }
}

/**
 * Above the bottom-anchored [pin], or below it when the top is too close. A
 * pin outside [area] (under the panel, off screen) takes its price with it.
 */
internal fun priceOffset(pin: IntOffset, area: IntRect, price: IntSize, pinClearance: Int, gap: Int): IntOffset? {
    if (price.width > area.width || !area.contains(pin)) return null
    val above = pin.y - pinClearance - price.height
    val below = pin.y + gap
    val top = when {
        above >= area.top -> above
        below + price.height <= area.bottom -> below
        else -> return null
    }
    return IntOffset(pin.x - price.width / 2, top)
}

/** Where the engine puts a centred station: the middle of its visible rectangle. */
fun stationAnchor(marker: MapOverlayMarker, visible: IntRect, surface: IntSize): MapPixel? =
    stationViewport(marker, visible, surface)?.bounds?.let {
        MapPixel((it.left + it.right) / 2.0, (it.top + it.bottom) / 2.0)
    }

/** The live camera a focused price follows (B-BR-MAP-FOCUS-02). */
interface LiveMapCamera {
    fun liveView(): MapLiveView?
    fun setSurfaceTouchObserver(observer: ((MapSurfaceTouch) -> Unit)?)

    /** Puts [place] [shift] pixels below the middle of [surface], as [FocusPinTracker] asks. */
    fun nudge(place: MapCenter?, shift: Int, surface: IntSize) = Unit
}

/** The visible part whose middle, where the engine centres, is [shift] pixels below the middle of [surface]. */
internal fun nudgedRect(shift: Int, surface: IntSize) =
    IntRect(0, maxOf(0, 2 * shift), surface.width, surface.height + minOf(0, 2 * shift))

/** Polls for camera commands while nothing touches the map. */
private const val IDLE_POLL_MS = 150L

/**
 * B-BR-MAP-FOCUS-02: the exact price stays on the focused pin while the map
 * is dragged, flung or zoomed, like the pin the engine draws. [tracker] is
 * told by the caller when the engine centres the station.
 */
@Composable
fun FocusedPriceLabel(
    price: String?,
    pin: MapCenter,
    tracker: FocusPinTracker,
    visible: IntRect,
    surface: IntSize,
    camera: LiveMapCamera?,
    modifier: Modifier = Modifier,
) {
    val at by rememberPinPositions(pin, emptyList(), tracker, surface, camera)
    val shown = at?.get(pin)
    if (price != null && shown != null) {
        StationPriceLabel(price, IntOffset(shown.x.roundToInt(), shown.y.roundToInt()), visible, modifier)
    }
}

/**
 * Where [focus] and each of [others] are on the surface now, frame by
 * frame while the map moves. Null while the projection cannot know: nothing
 * is ever drawn away from its place. [tracker] is told by the caller when the
 * engine centres [focus]; [onMissed] tells that the engine did not.
 */
@Composable
fun rememberPinPositions(
    focus: MapCenter,
    others: List<MapCenter>,
    tracker: FocusPinTracker,
    surface: IntSize,
    camera: LiveMapCamera?,
    onMissed: () -> Unit = {},
): State<Map<MapCenter, MapPixel>?> {
    val at = remember(tracker) { mutableStateOf<Map<MapCenter, MapPixel>?>(null) }
    val origin by rememberUpdatedState(MapPixel(surface.width / 2.0, surface.height / 2.0))
    val missed by rememberUpdatedState(onMissed)
    val wake = remember(tracker) { Channel<Unit>(Channel.CONFLATED) }
    DisposableEffect(tracker, camera) {
        camera?.setSurfaceTouchObserver { touch ->
            tracker.touch(touch, camera.liveView(), origin)
            wake.trySend(Unit)
        }
        onDispose { camera?.setSurfaceTouchObserver(null) }
    }
    LaunchedEffect(tracker, camera, focus, others) {
        if (camera == null) return@LaunchedEffect
        while (true) {
            val view = camera.liveView()
            at.value = view?.let { live ->
                tracker.frame(focus, live, origin, SystemClock.uptimeMillis())?.let { pinned ->
                    buildMap {
                        others.forEach { place -> tracker.locate(place, live, origin)?.let { put(place, it) } }
                        put(focus, pinned)
                    }
                }
            }
            if (tracker.takeMissed()) missed()
            // Frame by frame only while the camera may move; never spin without an engine.
            if (view != null && tracker.awake) withFrameNanos { } else withTimeoutOrNull(IDLE_POLL_MS) { wake.receive() }
        }
    }
    return at
}

/**
 * The exact sheet price above its pin. Bookmark labels disappear below
 * street zoom and imported KML outlives the quote, so the app draws it. The
 * sheet retains the accessible full price if enlarged type won't fit.
 */
@Composable
fun StationPriceLabel(price: String, pin: IntOffset, visible: IntRect, modifier: Modifier = Modifier) {
    if (price.isBlank()) return
    val colors = MaterialTheme.colorScheme
    Layout(
        modifier = modifier,
        content = {
            Text(
                text = price,
                color = colors.inverseOnSurface,
                style = MaterialTheme.typography.titleMedium,
                softWrap = false,
                maxLines = 1,
                modifier = Modifier
                    .clearAndSetSemantics { testTag = "map-price-label" }
                    .shadow(4.dp, CircleShape)
                    .background(colors.inverseSurface, CircleShape)
                    .border(2.dp, colors.inverseOnSurface, CircleShape)
                    .padding(horizontal = 12.dp, vertical = 6.dp),
            )
        },
    ) { measurables, constraints ->
        val label = measurables.single().measure(Constraints())
        val size = IntSize(label.width, label.height)
        // The selected bitmap is anchored at its bottom and up to 44 dp high.
        val offset = priceOffset(pin, visible, size, 48.dp.roundToPx(), 6.dp.roundToPx())
        layout(constraints.maxWidth, constraints.maxHeight) {
            if (offset != null) label.place(offset)
        }
    }
}
