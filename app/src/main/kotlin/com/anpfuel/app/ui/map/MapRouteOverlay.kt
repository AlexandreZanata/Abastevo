package com.anpfuel.app.ui.map

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.width
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.List
import androidx.compose.material.icons.automirrored.filled.VolumeOff
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Explore
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material.icons.filled.Remove
import androidx.compose.material.icons.filled.Route
import androidx.compose.material.icons.filled.Flag
import androidx.compose.material.icons.filled.RoundaboutRight
import androidx.compose.material.icons.filled.Straight
import androidx.compose.material.icons.filled.TurnLeft
import androidx.compose.material.icons.filled.TurnRight
import androidx.compose.material.icons.filled.UTurnLeft
import androidx.compose.material.icons.filled.UTurnRight
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.delay
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.domain.map.MapRegionCatalog
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.RouteManeuver
import com.anpfuel.maps.engine.GuidanceCameraAction
import java.text.NumberFormat
import kotlin.math.ceil

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
internal fun MapRouteOverlay(
    route: NativeRouteUi,
    guidance: GuidanceUiState,
    onCurrentOrigin: () -> Unit,
    onEdit: () -> Unit,
    onDownloads: () -> Unit,
    onStart: () -> Unit,
    onClose: () -> Unit,
    onInsetChanged: (Dp) -> Unit,
    onGuidanceViewport: (IntRect, IntSize) -> Unit,
    onCameraAction: (GuidanceCameraAction) -> Unit,
    onVoiceMuted: (Boolean) -> Unit,
    loadManeuvers: () -> List<RouteManeuver>,
    tolls: @Composable () -> Unit = {},
) {
    val density = LocalDensity.current
    val controls = route.privateLeg?.takeIf { it.id == guidance.privateLegId }
    val sessionScope = rememberCoroutineScope()
    var saving by remember(controls) { mutableStateOf(false) }
    var failed by remember(controls) { mutableStateOf(false) }
    var stopSaved by remember(controls) { mutableStateOf(false) }
    val markStop: (() -> Unit)? = controls?.let { leg ->
        {
            if (!saving) {
                saving = true
                sessionScope.launch {
                    try {
                        stopSaved = leg.permit.quickStop()
                        failed = !stopSaved
                        delay(1_500)
                        stopSaved = false
                    } finally { saving = false }
                }
            }
        }
    }
    val safeInsets = WindowInsets.safeDrawing
    val direction = LocalLayoutDirection.current
    var surfaceSize by remember { mutableStateOf(IntSize.Zero) }
    val safe = IntRect(
        left = safeInsets.getLeft(density, direction),
        top = safeInsets.getTop(density),
        right = surfaceSize.width - safeInsets.getRight(density, direction),
        bottom = surfaceSize.height - safeInsets.getBottom(density),
    )
    val wide = guidance.active && with(density) {
        safe.width.toDp() >= 480.dp && safe.height.toDp() < 440.dp && safe.width > safe.height
    }
    val panelWidth = if (wide) with(density) { (safe.width.toDp() * .44f).coerceIn(232.dp, 336.dp) } else 0.dp
    var headerHeight by remember(wide) { mutableIntStateOf(0) }
    var cameraHeight by remember(wide) { mutableIntStateOf(0) }
    var footerHeight by remember(wide) { mutableIntStateOf(0) }
    val visible = with(density) {
        measuredDrivingViewport(
            safe, 8.dp.roundToPx(), headerHeight, cameraHeight, footerHeight,
            guidance.cameraZoom, panelWidth.roundToPx(), direction == LayoutDirection.Rtl,
        )
    }
    LaunchedEffect(guidance.active, visible, surfaceSize) {
        if (guidance.active && visible != null) onGuidanceViewport(visible, surfaceSize)
    }
    val preview = route.preview
    val progress = guidance.progress
    val waiting = route.findingOrigin || route.checkingEntrance || route.building || guidance.starting
    var showSteps by remember(preview) { mutableStateOf(false) }
    var guidanceSteps by remember(guidance.active, guidance.routeRevision, guidance.instructionsPaused, preview) { mutableStateOf<List<RouteManeuver>?>(null) }
    val destination = guidance.destinationLabel.ifBlank {
        route.destination?.label.orEmpty().ifBlank { stringResource(R.string.map22_destination) }
    }

    val overlay = Modifier.fillMaxSize().onSizeChanged { surfaceSize = it }
        .safeDrawingPadding().padding(horizontal = 12.dp, vertical = 8.dp).testTag("map-route-overlay")
    if (wide) {
        Box(overlay) {
            Column(
                Modifier.width(panelWidth).fillMaxHeight().testTag("guidance-side-panel"),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Surface(
                    modifier = Modifier.weight(1f).fillMaxWidth().onSizeChanged { headerHeight = it.height },
                    shape = MaterialTheme.shapes.large,
                    color = MaterialTheme.colorScheme.primary,
                    shadowElevation = 4.dp,
                ) {
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        LiveTurnHeader(guidance) { guidanceSteps = loadManeuvers() }
                    }
                }
                Surface(
                    modifier = Modifier.fillMaxWidth().onSizeChanged { size ->
                        footerHeight = size.height
                        onInsetChanged(0.dp)
                    },
                    shape = MaterialTheme.shapes.large,
                    color = MaterialTheme.colorScheme.surfaceContainerHigh,
                    shadowElevation = 6.dp,
                ) {
                    ActiveGuidancePanel(guidance, preview, onClose, onVoiceMuted, markStop, saving, stopSaved, failed, compact = true) {
                        guidanceSteps = loadManeuvers()
                    }
                }
            }
            GuidanceCameraControls(
                progress != null, onCameraAction,
                Modifier.align(Alignment.BottomEnd).fillMaxWidth().padding(start = panelWidth + 8.dp)
                    .onSizeChanged { cameraHeight = it.height }.padding(bottom = 8.dp),
            )
        }
    } else Column(overlay) {
        Surface(
            modifier = Modifier.fillMaxWidth().onSizeChanged { headerHeight = it.height },
            shape = MaterialTheme.shapes.large,
            color = if (guidance.active) MaterialTheme.colorScheme.primary
                else MaterialTheme.colorScheme.surfaceContainerHigh,
            shadowElevation = 4.dp,
        ) {
            if (guidance.active) {
                val room = with(density) {
                    (surfaceSize.height - safeInsets.getTop(density) - safeInsets.getBottom(density)).toDp()
                }
                Column(Modifier.heightIn(max = (room * .33f).coerceAtLeast(76.dp)).verticalScroll(rememberScrollState())) {
                    LiveTurnHeader(guidance) { guidanceSteps = loadManeuvers() }
                }
            } else {
                Row(
                    Modifier.padding(start = 16.dp, end = 8.dp, top = 8.dp, bottom = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            if (guidance.arrived) stringResource(R.string.map_route_arrived) else destination,
                            style = MaterialTheme.typography.titleLarge,
                            maxLines = 2, overflow = TextOverflow.Ellipsis,
                        )
                        if (guidance.arrived) {
                            Text(destination, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        } else {
                            route.origin?.label?.takeIf { it.isNotBlank() }?.let {
                                Text(it, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                        }
                    }
                    IconButton(onClick = onClose, modifier = Modifier.testTag("map-route-close")) {
                        Icon(Icons.Default.Close, contentDescription = stringResource(R.string.action_dismiss))
                    }
                }
            }
        }

        Spacer(Modifier.weight(1f))

        if (guidance.active) {
            GuidanceCameraControls(
                progress != null, onCameraAction,
                Modifier.align(Alignment.End).onSizeChanged { cameraHeight = it.height }.padding(bottom = 8.dp),
            )
        }

        Surface(
            modifier = Modifier.fillMaxWidth().onSizeChanged { size ->
                footerHeight = size.height
                onInsetChanged(with(density) { size.height.toDp() } + 16.dp)
            },
            shape = MaterialTheme.shapes.large,
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
            shadowElevation = 6.dp,
        ) {
            if (guidance.active) {
                ActiveGuidancePanel(guidance, preview, onClose, onVoiceMuted, markStop, saving, stopSaved, failed) { guidanceSteps = loadManeuvers() }
            } else Column(
                Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState()).padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                val estimateMeters = preview?.distanceMeters
                val estimateSeconds = preview?.seconds
                if (!guidance.arrived && estimateMeters != null && estimateSeconds != null) {
                    Text(
                        stringResource(R.string.map_route_estimate, timeLabel(estimateSeconds), distanceLabel(estimateMeters)),
                        style = MaterialTheme.typography.titleLarge,
                        modifier = Modifier.testTag("map-route-estimate"),
                    )
                }
                if (waiting || guidance.recalculating) {
                    Text(stringResource(when {
                        guidance.recalculating -> R.string.map23_recalculating
                        route.findingOrigin -> R.string.map_route_locating
                        route.checkingEntrance -> R.string.map_route_checking_entrance
                        route.building -> R.string.map_route_calculating
                        else -> R.string.map23_start
                    }))
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                }
                when {
                    guidance.arrived -> {
                        if (controls != null) {
                            Text(stringResource(R.string.enterprise_route_arrival_prompt, route.destination?.label.orEmpty()))
                            Button(
                                onClick = {
                                    if (!saving) {
                                        saving = true
                                        sessionScope.launch {
                                            try {
                                                failed = !controls.permit.confirmArrival()
                                                if (!failed) onClose()
                                            } finally { saving = false }
                                        }
                                    }
                                },
                                enabled = !saving && controls.permit.current(),
                                modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("trip-confirm-arrival"),
                            ) { Text(stringResource(R.string.enterprise_route_arrival_confirm)) }
                            if (failed) Text(stringResource(R.string.enterprise_route_entry_failed), color = MaterialTheme.colorScheme.error)
                            OutlinedButton(onClick = onClose, enabled = !saving, modifier = Modifier.fillMaxWidth()) {
                                Text(stringResource(R.string.action_dismiss))
                            }
                        } else Button(onClick = onClose, modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.action_dismiss))
                        }
                    }
                    else -> {
                        val failure = guidance.error ?: route.error
                        failure?.let {
                            Text(
                                stringResource(routeErrorMessage(it, route.missingMaps.isNotEmpty(), guidance.error != null)),
                                color = MaterialTheme.colorScheme.error,
                                modifier = Modifier.testTag("map-route-error")
                                    .semantics { liveRegion = LiveRegionMode.Polite },
                            )
                        }
                        if (route.destination != null && route.origin == null && !waiting &&
                            !guidance.active && !route.tripPreview && failure == null
                        ) {
                            Text(stringResource(R.string.map_route_choose_origin))
                        }
                        if (route.missingMaps.isNotEmpty()) {
                            Text(route.missingMaps.joinToString("\n", transform = MapRegionCatalog::displayName))
                        }
                        if (route.stationSelected && !route.checkingEntrance && route.destination?.approximateEntrance == true) {
                            Text(
                                stringResource(R.string.map_route_approximate),
                                style = MaterialTheme.typography.bodySmall,
                                modifier = Modifier.testTag("map-route-approximate"),
                            )
                        }
                        if (preview?.warnings == true) Text(stringResource(R.string.map22_warnings))
                        if (preview != null && !guidance.starting) tolls()
                        if (preview != null && !guidance.starting && (!route.tripPreview || route.privateLeg != null)) {
                            if (route.tripPreview) Text(stringResource(R.string.enterprise_route_entry_notice))
                            Button(onClick = onStart, modifier = Modifier.fillMaxWidth().testTag("guidance-start")) {
                                Text(stringResource(if (route.tripPreview) R.string.enterprise_route_guide else R.string.map23_start))
                            }
                        }
                        if (!guidance.starting) {
                            ExternalStationAction(route)
                            FlowRow(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                if (!route.tripPreview) {
                                    OutlinedButton(onClick = onEdit, modifier = Modifier.testTag("map-route-edit")) {
                                        Text(stringResource(R.string.map_route_edit))
                                    }
                                }
                                if (preview == null && !waiting) {
                                    TextButton(onClick = onCurrentOrigin, modifier = Modifier.testTag("map-route-current")) {
                                        Text(stringResource(R.string.map22_current))
                                    }
                                }
                                if (route.offerDownloads) {
                                    TextButton(onClick = onDownloads) { Text(stringResource(R.string.map_downloads)) }
                                }
                                if (!preview?.maneuvers.isNullOrEmpty()) {
                                    TextButton(onClick = { showSteps = true }, modifier = Modifier.testTag("map-route-maneuvers")) {
                                        Text(stringResource(R.string.map_route_steps))
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    // The preview card is short, so its turns open in the same sheet as during guidance.
    val shownSteps = guidanceSteps ?: preview?.maneuvers?.takeIf { showSteps && !guidance.active }
    shownSteps?.let { steps ->
        val close = {
            guidanceSteps = null
            showSteps = false
        }
        ModalBottomSheet(onDismissRequest = close) {
            LazyColumn(
                modifier = Modifier.testTag("map-route-maneuvers-list").fillMaxWidth().heightIn(max = 480.dp).padding(horizontal = 20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                item {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(stringResource(R.string.map_route_steps), style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
                        IconButton(onClick = close, modifier = Modifier.testTag("map-route-maneuvers-close")) {
                            Icon(Icons.Default.Close, stringResource(R.string.feed_close))
                        }
                    }
                }
                if (steps.isEmpty()) item { Text(stringResource(R.string.map_no_results)) }
                itemsIndexed(steps) { index, step ->
                    Text("${index + 1}. ${step.instruction}", style = MaterialTheme.typography.bodyLarge)
                }
            }
        }
    }
}

internal val NativeRouteUi.offerDownloads: Boolean
    get() = missingMaps.isNotEmpty() || error == "not-ready" || error?.startsWith("native-") == true

internal fun routeErrorMessage(error: String, missingMaps: Boolean, guidance: Boolean = false): Int = when (error) {
    "no-fix" -> R.string.map22_fix_error
    "no-permission" -> if (guidance) R.string.map23_no_permission else R.string.map_route_denied
    "gps-off" -> R.string.map23_gps_off
    "notification-blocked" -> R.string.map23_notification_blocked
    "invalid" -> R.string.map_route_invalid
    else -> if (missingMaps) R.string.map_route_missing else R.string.map22_error
}

@Composable
private fun ExternalStationAction(route: NativeRouteUi) {
    val handler = LocalUriHandler.current
    var browser by remember(route.destination) { mutableStateOf(false) }
    var unavailable by remember(route.destination) { mutableStateOf(false) }
    val uri = route.externalStationUri(browser) ?: return
    if (unavailable) {
        Text(
            stringResource(R.string.map_route_no_handler),
            color = MaterialTheme.colorScheme.error,
            modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        )
    } else {
        OutlinedButton(
            onClick = {
                try {
                    handler.openUri(uri)
                } catch (_: IllegalArgumentException) {
                    // AndroidUriHandler wraps ActivityNotFoundException. Offer the web option explicitly.
                    if (browser) unavailable = true else browser = true
                } catch (_: SecurityException) {
                    if (browser) unavailable = true else browser = true
                }
            },
            modifier = Modifier.fillMaxWidth().testTag("map-route-external"),
        ) {
            Text(stringResource(if (browser) R.string.map_route_browser else R.string.map_route_external))
        }
    }
}

@Composable
private fun LiveTurnHeader(state: GuidanceUiState, onDirections: () -> Unit) {
    val next = state.progress
    val status = when {
        state.gpsLost -> R.string.map23_gps_lost
        state.gpsPoor -> R.string.map23_gps_poor
        state.rerouteFailed -> R.string.map23_reroute_failed
        state.recalculating -> R.string.map23_recalculating
        next == null -> R.string.map_host_waiting_fix
        else -> null
    }
    if (status != null || next == null) {
        Column(
            Modifier.fillMaxWidth().padding(16.dp).testTag("guidance-status")
                .semantics { liveRegion = LiveRegionMode.Polite },
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                stringResource(status ?: R.string.map_host_waiting_fix),
                style = MaterialTheme.typography.titleMedium,
            )
            if (state.recalculating) LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        return
    }
    val turn = next.turnMeters.takeIf { it.isFinite() && it >= 0.0 }
    val street = next.nextStreet.trim()
    val instruction = state.notifications.firstOrNull { it.isNotBlank() }
        ?: street.ifEmpty { stringResource(R.string.drive_follow) }
    val show = stringResource(R.string.map_route_steps)
    val directionLabel = stringResource(turnText(next.direction))
    Row(
        modifier = Modifier.fillMaxWidth().testTag("guidance-directions")
            .clickable(onClickLabel = show, onClick = onDirections).padding(14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Surface(
            shape = MaterialTheme.shapes.large,
            color = MaterialTheme.colorScheme.onPrimary.copy(alpha = .15f),
            contentColor = MaterialTheme.colorScheme.onPrimary,
        ) {
            Icon(turnIcon(next.direction), contentDescription = directionLabel, modifier = Modifier.padding(6.dp).size(48.dp))
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                when {
                    turn == null -> stringResource(R.string.map23_next)
                    next.direction == "NO_TURN" -> stringResource(R.string.drive_follow)
                    turn < 1 -> stringResource(R.string.drive_now)
                    else -> distanceLabel(turn)
                },
                style = MaterialTheme.typography.headlineMedium,
                fontWeight = FontWeight.Bold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.testTag("guidance-turn-distance"),
            )
            Text(
                instruction, style = MaterialTheme.typography.titleMedium,
                maxLines = 2, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.testTag("guidance-maneuver"),
            )
            val later = state.streetAfterTurn
            val direction = state.directionAfterTurn
            if (!later.isNullOrBlank() && !direction.isNullOrBlank() && direction != "NO_TURN" &&
                turn != null && turn <= 300 && LocalDensity.current.fontScale < 1.5f
            ) {
                Row(
                    Modifier.testTag("guidance-following-turn").padding(top = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Icon(turnIcon(direction), stringResource(turnText(direction)), Modifier.size(18.dp))
                    Text(
                        stringResource(R.string.drive_then, later), style = MaterialTheme.typography.bodyMedium,
                        maxLines = 1, overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

@Composable
private fun ActiveGuidancePanel(
    guidance: GuidanceUiState,
    preview: NativeRoutePreview?,
    onStop: () -> Unit,
    onVoiceMuted: (Boolean) -> Unit,
    markStop: (() -> Unit)?,
    saving: Boolean,
    saved: Boolean,
    failed: Boolean,
    compact: Boolean = LocalConfiguration.current.screenHeightDp < 440,
    onManeuvers: () -> Unit,
) {
    Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        val progress = guidance.progress
        val paused = guidance.instructionsPaused
        if (!paused && progress != null && progress.completionPercent.isFinite()) {
            LinearProgressIndicator(
                progress = { (progress.completionPercent / 100).toFloat().coerceIn(0f, 1f) },
                modifier = Modifier.fillMaxWidth().testTag("guidance-progress-bar"),
            )
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Column(
                Modifier.weight(1f).heightIn(max = if (compact) 56.dp else 104.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                val seconds = progress?.seconds ?: preview?.seconds
                val meters = progress?.remainingMeters ?: preview?.distanceMeters
                if (!paused && seconds != null && seconds >= 0 && meters != null && meters.isFinite() && meters >= 0.0) {
                    Text(
                        stringResource(R.string.map_route_estimate, timeLabel(seconds), distanceLabel(meters)),
                        style = MaterialTheme.typography.titleLarge,
                        fontWeight = FontWeight.Bold,
                        modifier = Modifier.testTag("guidance-progress"),
                    )
                    guidance.etaEpochMillis?.let { arrival ->
                        val format = android.text.format.DateFormat.getTimeFormat(LocalContext.current)
                        Text(
                            stringResource(R.string.drive_arrival, format.format(java.util.Date(arrival))),
                            style = MaterialTheme.typography.bodyMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.testTag("guidance-arrival"),
                        )
                    }
                } else if (guidance.destinationLabel.isNotBlank()) {
                    Text(guidance.destinationLabel, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
                if (guidance.voiceUnavailable) {
                    Text(stringResource(R.string.map23_voice_unavailable), style = MaterialTheme.typography.bodySmall)
                }
            }
            GuidanceIcon(
                if (guidance.voiceMuted || guidance.voiceUnavailable) Icons.AutoMirrored.Filled.VolumeOff else Icons.AutoMirrored.Filled.VolumeUp,
                if (guidance.voiceMuted) R.string.map_guidance_unmute else R.string.map_guidance_mute,
                "guidance-voice-toggle", enabled = !guidance.voiceUnavailable,
            ) { onVoiceMuted(!guidance.voiceMuted) }
            if (compact) {
                GuidanceIcon(Icons.Default.Close, R.string.map23_stop, "guidance-stop", onClick = onStop)
            }
            GuidanceIcon(
                Icons.AutoMirrored.Filled.List, R.string.map_route_steps, "guidance-maneuvers",
                enabled = !paused && progress != null, onClick = onManeuvers,
            )
        }
        if (markStop != null) {
            OutlinedButton(onClick = markStop, enabled = !saving,
                modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("trip-mark-stop")) {
                Text(stringResource(when {
                    failed -> R.string.enterprise_route_entry_failed
                    saved -> R.string.enterprise_route_stop_saved
                    else -> R.string.enterprise_route_quick_stop
                }))
            }
        }
        if (!compact) Button(onClick = onStop, modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("guidance-stop")) {
            Text(stringResource(R.string.map23_stop))
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun GuidanceCameraControls(
    canOrient: Boolean,
    onCameraAction: (GuidanceCameraAction) -> Unit,
    modifier: Modifier = Modifier,
) {
    FlowRow(
        modifier = modifier,
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        GuidanceIcon(Icons.Default.Remove, R.string.map_guidance_zoom_out, "guidance-zoom-out") {
            onCameraAction(GuidanceCameraAction.ZOOM_OUT)
        }
        GuidanceIcon(Icons.Default.Add, R.string.map_guidance_zoom_in, "guidance-zoom-in") {
            onCameraAction(GuidanceCameraAction.ZOOM_IN)
        }
        GuidanceIcon(Icons.Default.Explore, R.string.map_guidance_orientation, "guidance-orientation", enabled = canOrient) {
            onCameraAction(GuidanceCameraAction.ORIENTATION)
        }
        GuidanceIcon(Icons.Default.Route, R.string.map_guidance_overview, "guidance-overview") {
            onCameraAction(GuidanceCameraAction.OVERVIEW)
        }
        GuidanceIcon(Icons.Default.MyLocation, R.string.map_guidance_recenter, "guidance-recenter") {
            onCameraAction(GuidanceCameraAction.RECENTER)
        }
    }
}

@Composable
private fun GuidanceIcon(icon: ImageVector, label: Int, tag: String, enabled: Boolean = true, onClick: () -> Unit) {
    FilledTonalIconButton(onClick = onClick, enabled = enabled, modifier = Modifier.size(48.dp).testTag(tag)) {
        Icon(icon, stringResource(label))
    }
}


@Composable
internal fun distanceLabel(meters: Double): String {
    val locale = LocalConfiguration.current.locales[0]
    val format = NumberFormat.getNumberInstance(locale)
    return if (meters < 1000) {
        format.maximumFractionDigits = 0
        stringResource(R.string.map_route_meters, format.format(meters.coerceAtLeast(0.0)))
    } else {
        format.maximumFractionDigits = 1
        stringResource(R.string.map_route_kilometers, format.format(meters / 1000))
    }
}

@Composable
internal fun timeLabel(seconds: Int): String {
    val minutes = ceil(seconds.coerceAtLeast(0) / 60.0).toInt()
    return if (minutes < 60) stringResource(R.string.map_route_minutes, minutes)
    else stringResource(R.string.map_route_hours_minutes, minutes / 60, minutes % 60)
}

private fun turnText(direction: String?) = when (direction) {
    "TURN_LEFT", "TURN_SHARP_LEFT", "TURN_SLIGHT_LEFT" -> R.string.drive_left
    "TURN_RIGHT", "TURN_SHARP_RIGHT", "TURN_SLIGHT_RIGHT" -> R.string.drive_right
    "EXIT_HIGHWAY_TO_LEFT" -> R.string.drive_exit_left
    "EXIT_HIGHWAY_TO_RIGHT" -> R.string.drive_exit_right
    "U_TURN_LEFT", "U_TURN_RIGHT" -> R.string.drive_uturn
    "ENTER_ROUND_ABOUT", "LEAVE_ROUND_ABOUT", "STAY_ON_ROUND_ABOUT" -> R.string.drive_roundabout
    "REACHED_YOUR_DESTINATION" -> R.string.map_route_arrived
    "GO_STRAIGHT" -> R.string.drive_straight
    else -> R.string.drive_follow
}

private fun turnIcon(direction: String?) = when (direction) {
    "TURN_LEFT", "TURN_SHARP_LEFT", "TURN_SLIGHT_LEFT", "EXIT_HIGHWAY_TO_LEFT" -> Icons.Default.TurnLeft
    "TURN_RIGHT", "TURN_SHARP_RIGHT", "TURN_SLIGHT_RIGHT", "EXIT_HIGHWAY_TO_RIGHT" -> Icons.Default.TurnRight
    "U_TURN_LEFT" -> Icons.Default.UTurnLeft
    "U_TURN_RIGHT" -> Icons.Default.UTurnRight
    "ENTER_ROUND_ABOUT", "LEAVE_ROUND_ABOUT", "STAY_ON_ROUND_ABOUT" -> Icons.Default.RoundaboutRight
    "REACHED_YOUR_DESTINATION" -> Icons.Default.Flag
    else -> Icons.Default.Straight
}
