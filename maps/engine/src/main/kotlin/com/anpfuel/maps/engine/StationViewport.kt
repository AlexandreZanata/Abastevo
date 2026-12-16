package com.anpfuel.maps.engine

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp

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

internal fun priceOffset(area: IntRect, price: IntSize, pinClearance: Int, gap: Int): IntOffset? {
    if (price.width > area.width) return null
    val above = area.center.y - pinClearance - price.height
    val below = area.center.y + gap
    val top = when {
        above >= area.top -> above
        below + price.height <= area.bottom -> below
        else -> return null
    }
    return IntOffset(area.center.x - price.width / 2, top)
}

/**
 * Render the exact sheet price only while its station is centered. Bookmark
 * labels disappear below street zoom and imported KML outlives the quote.
 * The sheet retains the accessible full price if enlarged type won't fit.
 */
@Composable
fun StationPriceLabel(price: String, visible: IntRect, modifier: Modifier = Modifier) {
    if (price.isBlank()) return
    val colors = MaterialTheme.colorScheme
    Layout(
        modifier = modifier.clearAndSetSemantics {},
        content = {
            Text(
                text = price,
                color = colors.inverseOnSurface,
                style = MaterialTheme.typography.titleMedium,
                softWrap = false,
                maxLines = 1,
                modifier = Modifier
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
        val offset = priceOffset(visible, size, 48.dp.roundToPx(), 6.dp.roundToPx())
        layout(constraints.maxWidth, constraints.maxHeight) {
            if (offset != null) label.place(offset)
        }
    }
}
