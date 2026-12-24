package com.anpfuel.app.ui.coins

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.rotate
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anpfuel.app.R
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AbastevoAccent
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.LocalAbastevoChromeColors
import com.anpfuel.app.ui.theme.LocalAnpDarkTheme
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.maps.engine.MapCenter
import com.anpfuel.maps.engine.MapPixel
import kotlin.math.roundToInt

internal val CommunityMission.pin: MapCenter?
    get() = latitude?.let { lat -> longitude?.let { lon -> MapCenter(lat, lon) } }

/** The stations that the missions map marks, the selected one last so that it stays on top. */
internal fun markedMissions(state: MissionsMapUiState): List<CommunityMission> {
    val focus = state.focus
    return (state.board.all.filter { it.hasPin && it.stationId != focus?.stationId } + listOfNotNull(focus?.takeIf { it.hasPin }))
}

/**
 * The coin markers over the map while it rests. The engine only draws the pins
 * of its symbol atlas, so a MarkerTracker finds the places of these
 * (B-BR-MAP-MISSION-01). [positions] is read while placing: a new place only
 * places again. A station without a known position has no marker.
 */
@Composable
internal fun MissionMarkers(
    state: MissionsMapUiState,
    positions: () -> Map<MapCenter, MapPixel>?,
    visible: IntRect,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val coins = state.board.coins
    val missions = markedMissions(state)
    Layout(
        modifier = modifier.fillMaxSize(),
        content = {
            missions.forEach { mission ->
                val sent = mission.stationId == state.sent?.stationId
                MissionMarker(mission, coins, selected = mission.stationId == state.focus?.stationId, sent = sent) {
                    if (!sent) onSelect(mission.stationId)
                }
            }
        },
    ) { measurables, constraints ->
        val placeables = measurables.map { it.measure(Constraints()) }
        layout(constraints.maxWidth, constraints.maxHeight) {
            val at = positions() ?: return@layout
            missions.forEachIndexed { index, mission ->
                val pin = at[mission.pin] ?: return@forEachIndexed
                val point = IntOffset(pin.x.roundToInt(), pin.y.roundToInt())
                val marker = placeables[index]
                // Its station left the visible map: under the sheet or off the screen there is no marker.
                if (visible.contains(point)) marker.place(point.x - marker.width / 2, point.y - marker.height)
            }
        }
    }
}

private val TIP = 6.dp

/** Black pill with the coin and, while the person can earn it, its amount; larger when selected, a green check after the price was sent. */
@Composable
internal fun MissionMarker(mission: CommunityMission, coins: Int?, selected: Boolean, sent: Boolean, onClick: () -> Unit) {
    val chrome = LocalAbastevoChromeColors.current
    val name = stationDisplayText(mission.stationName)
    val label = if (sent) stringResource(R.string.coins_sent_marker) else coins?.let { "+$it" }
    val description = listOfNotNull(name, if (sent) label else coins?.let { pluralStringResource(R.plurals.coins_worth, it, it) }).joinToString()
    // On the dark map the black point needs the white line of the pill around it.
    val outlined = LocalAnpDarkTheme.current
    Box(
        Modifier
            .heightIn(min = AbastevoSpacing.controlMinHeight)
            .clickable(remember { MutableInteractionSource() }, indication = null, onClick = onClick)
            .clearAndSetSemantics {
                contentDescription = description
                role = Role.Button
                this.selected = selected
                onClick { onClick(); true }
            },
        contentAlignment = Alignment.BottomCenter,
    ) {
        Row(
            Modifier
                .drawWithContent {
                    val center = Offset(this.size.width / 2, this.size.height - TIP.toPx() - 1.dp.toPx())
                    fun point(color: Color, side: Float) = rotate(45f, center) {
                        drawRect(color, Offset(center.x - side / 2, center.y - side / 2), Size(side, side))
                    }
                    if (outlined) point(MARKER_BORDER, 14.dp.toPx())
                    drawContent()
                    point(chrome.container, 10.dp.toPx())
                }
                .padding(bottom = TIP)
                .shadow(4.dp, CircleShape)
                .background(chrome.container, CircleShape)
                .border(2.dp, MARKER_BORDER, CircleShape)
                .height(if (selected) 42.dp else 34.dp)
                .padding(start = if (selected) 5.dp else 4.dp, end = if (label == null) 4.dp else if (selected) 13.dp else 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(if (sent) 6.dp else AbastevoSpacing.xs),
        ) {
            if (sent) RoundBadge(Icons.Default.Check, size = 30.dp, container = AbastevoAccent.Light.accent, content = MARKER_BORDER)
            else Coin(if (selected) 32.dp else 26.dp)
            if (label != null) Text(
                label,
                // A marker is part of the drawing of the map: it grows with the text only a little.
                style = MaterialTheme.typography.titleSmall
                    .copy(fontSize = if (selected) 17.sp else 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Bold).growingUpTo(LARGE_TEXT),
                color = chrome.content,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

/** White on the light and on the dark map, as the pins of the engine. */
private val MARKER_BORDER = Color.White
