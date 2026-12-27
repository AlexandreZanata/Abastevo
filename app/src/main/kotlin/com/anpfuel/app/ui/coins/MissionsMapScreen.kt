package com.anpfuel.app.ui.coins

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Layers
import androidx.compose.material.icons.filled.Navigation
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.header.HeaderCoins
import com.anpfuel.app.ui.header.HeaderCoinsPill
import com.anpfuel.app.ui.header.WholeText
import com.anpfuel.app.ui.map.MAP_CONTROL_GAP
import com.anpfuel.app.ui.map.MapDiscoveryViewModel
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.roadcost.TollDetailSheet
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.app.ui.theme.CoinsColors
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentStation
import com.anpfuel.maps.engine.MARKERS_LEAVE_FRAMES
import com.anpfuel.maps.engine.MapCenter
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import com.anpfuel.maps.engine.MarkerTracker
import com.anpfuel.maps.engine.engineVisualScale
import com.anpfuel.maps.engine.rememberMarkerPositions
import com.anpfuel.maps.engine.stationAnchor
import kotlinx.coroutines.delay

internal class MissionsMapActions(
    val onBack: () -> Unit = {},
    /** The wallet or, without one, the invitation. */
    val coins: HeaderCoins? = null,
    val onSelect: (String) -> Unit = {},
    val onInformPrice: (stationId: String?) -> Unit = {},
    val onRoute: (CommunityMission) -> Unit = {},
    val onShowMarkers: () -> Unit = {},
    val onRetry: () -> Unit = {},
    val onDone: () -> Unit = {},
    /** The invitation, from a price that would have earned coins. */
    val onJoin: () -> Unit = {},
)

/** What the layers button turns on and off; the filters of the Mapa tab share them. */
internal class MissionsMapLayers(
    val fuel: Boolean = true,
    val charging: Boolean = true,
    val tolls: Boolean = true,
    val onStations: (fuel: Boolean, charging: Boolean) -> Unit = { _, _ -> },
    val onTolls: (Boolean) -> Unit = {},
)

/** Without a known place for this long, as in a long drag, the engine shows its own pins again. */
private const val PINS_BACK_MILLIS = 1_200L

/** And after this long, as on a map that never rests, a button centres the mission again. */
private const val MARKERS_LOST_MILLIS = 5_000L

/**
 * The missions over the shared map of the app (the host lives under the
 * navigation). [onBottomInset] keeps the recenter control above the sheet and
 * [onHideTabs] gives the sent price the whole screen.
 */
@Composable
internal fun MissionsMapScreen(
    discovery: MapDiscoveryViewModel,
    mapReady: Boolean,
    mapStartupFailed: Boolean,
    onNavigate: (String) -> Unit,
    onBack: () -> Unit,
    onInformPrice: (String?) -> Unit,
    onRoute: (CommunityMission) -> Unit,
    onClosed: () -> Unit,
    onDone: () -> Unit,
    onHideTabs: (Boolean) -> Unit,
    onBottomInset: (Dp) -> Unit,
    viewModel: MissionsMapViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val map by discovery.ui.collectAsStateWithLifecycle()
    val density = LocalDensity.current
    val closed by rememberUpdatedState(onClosed)
    val hideTabs by rememberUpdatedState(onHideTabs)
    LaunchedEffect(state.closed) { if (state.closed) closed() }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { viewModel.onResumed() }
    val celebrating = state.sent != null
    DisposableEffect(celebrating) {
        hideTabs(celebrating)
        onDispose { hideTabs(false) }
    }

    var visible by remember { mutableStateOf(IntRect.Zero) }
    var surface by remember { mutableStateOf(IntSize.Zero) }
    val tracker = remember { MarkerTracker(engineVisualScale(density.density), discovery::scrollDown) }
    var attempt by remember { mutableIntStateOf(0) }
    val focus = state.focus
    val focusPin = focus?.pin
    val pins = remember(state.board, focus) { markedMissions(state).mapNotNull { it.pin }.distinct() }
    val positions = if (focusPin != null && mapReady) {
        // The engine may drop a centring, as during a fling.
        rememberMarkerPositions(pins, tracker, surface, discovery) { attempt++ }
    } else {
        remember { mutableStateOf<Map<MapCenter, com.anpfuel.maps.engine.MapPixel>?>(null) }
    }
    val placed by remember(positions) { derivedStateOf { positions.value != null } }

    // Selecting a mission centres it once; a drag then leaves the camera to the person.
    LaunchedEffect(focusPin, visible, surface, mapReady, attempt) {
        val marker = focus?.toMarker()
        if (!mapReady || marker == null || visible.width < 100 || visible.height < 100) return@LaunchedEffect
        val anchor = stationAnchor(marker, visible, surface) ?: return@LaunchedEffect
        val pin = MapCenter(marker.latitude, marker.longitude)
        tracker.centered(pin, anchor)
        repeat(MARKERS_LEAVE_FRAMES) { withFrameNanos { } }
        discovery.showStreetsAround(marker.latitude, marker.longitude)
        discovery.setStationViewport(marker, visible, surface)
        tracker.centered(pin, anchor)
    }
    val marked = remember(state.board, focus) { markedMissions(state).map { it.stationId }.toSet() }
    var lost by remember { mutableStateOf(false) }
    LaunchedEffect(placed, marked, focus?.stationId, map.selectedUuid, map.expandedClusterId) {
        map.selectedUuid?.let(viewModel::select)
        if (map.selectedUuid != null || map.expandedClusterId != null) discovery.clearSelection()
        if (!placed) delay(PINS_BACK_MILLIS)
        discovery.showMissions(if (placed) marked else emptySet(), if (placed) null else focus?.toMarker())
        if (!placed) delay(MARKERS_LOST_MILLIS - PINS_BACK_MILLIS)
        lost = !placed && focus?.hasPin == true
    }
    DisposableEffect(discovery) {
        // Open before the city: its other stations load, and the camera stays with the mission.
        discovery.showMissions(emptySet(), null)
        discovery.refreshPreferredMunicipality()
        onDispose {
            discovery.hideMissions()
            discovery.setStationViewport(null, IntRect.Zero, surface)
        }
    }

    MissionsMapContent(
        state = state,
        mapReady = mapReady,
        mapStartupFailed = mapStartupFailed,
        markersLost = lost && mapReady,
        actions = MissionsMapActions(
            onBack = onBack,
            coins = headerCoins(state.program, onNavigate),
            onSelect = viewModel::select,
            onInformPrice = onInformPrice,
            onRoute = {
                discovery.leaveMissionsForRoute()
                onRoute(it)
            },
            onShowMarkers = { attempt++ },
            onRetry = viewModel::load,
            onDone = onDone,
            onJoin = { onNavigate(Routes.COINS_JOIN) },
        ),
        layers = MissionsMapLayers(map.showFuel, map.showCharging, map.showTolls, discovery::onServiceFilter, discovery::onTollFilter),
        onVisibleMap = { rect, size ->
            visible = rect
            surface = size
            onBottomInset(with(density) { (size.height - rect.bottom).toDp() } + MAP_CONTROL_GAP)
        },
    ) {
        MissionMarkers(state, { positions.value }, visible, viewModel::select)
    }
    map.selectedToll?.let { toll -> TollDetailSheet(toll, onDismiss = discovery::clearSelection) }
}

private fun CommunityMission.toMarker(): MapOverlayMarker? = pin?.let {
    MapOverlayMarker(stationId.lowercase(), it.latitude, it.longitude, stationName, locationQuality = MapStationLocationQuality.ANP_REPORTED)
}

private val SheetShape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp)

/** The most of the screen that the sheet takes: enough map stays to see where the station is. */
private const val SHEET_SHARE = 0.52f
private const val SENT_SHEET_SHARE = 0.62f

/** Everything over the map. [onVisibleMap] tells the free part of it and the whole surface, in pixels. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MissionsMapContent(
    state: MissionsMapUiState,
    mapReady: Boolean,
    actions: MissionsMapActions,
    mapStartupFailed: Boolean = false,
    markersLost: Boolean = false,
    layers: MissionsMapLayers = MissionsMapLayers(),
    onVisibleMap: (IntRect, IntSize) -> Unit = { _, _ -> },
    markers: @Composable () -> Unit = {},
) {
    BackHandler(onBack = actions.onBack)
    var bar by remember { mutableIntStateOf(0) }
    var sheet by remember { mutableIntStateOf(0) }
    var surface by remember { mutableStateOf(IntSize.Zero) }
    val report by rememberUpdatedState(onVisibleMap)
    LaunchedEffect(bar, sheet, surface) {
        if (bar > 0 && sheet > 0 && surface.height > 0) report(IntRect(0, bar, surface.width, (surface.height - sheet).coerceAtLeast(bar)), surface)
    }
    val density = LocalDensity.current
    BoxWithConstraints(Modifier.fillMaxSize().onSizeChanged { surface = it }) {
        if (mapReady) {
            markers()
        } else if (!mapStartupFailed) {
            Box(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background))
        }
        MapEdge(layers, markersLost, actions.onShowMarkers, bottom = with(density) { sheet.toDp() }, top = with(density) { bar.toDp() })
        Surface(
            Modifier.align(Alignment.BottomCenter).fillMaxWidth().onSizeChanged { sheet = it.height }.testTag("missions-sheet"),
            shape = SheetShape,
            color = MaterialTheme.colorScheme.surface,
            shadowElevation = 16.dp,
        ) {
            val sent = state.sent
            Column(
                Modifier
                    .heightIn(max = maxHeight * if (sent != null) SENT_SHEET_SHARE else SHEET_SHARE)
                    .padding(horizontal = AbastevoSpacing.screenGutter),
            ) {
                Handle()
                when {
                    sent != null -> SentSheet(sent, state, actions)
                    state.selected != null -> MissionSheet(state.selected, state, actions)
                    else -> EmptySheet(state, actions)
                }
            }
        }
        AnpTopAppBar(
            title = {
                val near = state.board.heroIsNearest || state.sent != null && state.board.hero?.distanceMeters != null
                WholeText(
                    stringResource(if (near) R.string.coins_map_title else R.string.coins_missions_title),
                    LocalTextStyle.current,
                    LocalContentColor.current,
                )
            },
            modifier = Modifier.align(Alignment.TopCenter).onSizeChanged { bar = it.height },
            onNavigateUp = actions.onBack,
            actions = {
                // With a large text the invitation would cut the title; it stays in Comunidade.
                actions.coins?.takeIf { state.program.hasWallet || !isLargeText }?.let { HeaderCoinsPill(it) }
                Spacer(Modifier.width(AbastevoSpacing.sm))
            },
        )
    }
}

/** Attribution, layers and the way back to the markers, on the edge of the free map. */
@Composable
private fun MapEdge(layers: MissionsMapLayers, markersLost: Boolean, onShowMarkers: () -> Unit, top: Dp, bottom: Dp) {
    Box(Modifier.fillMaxSize().padding(top = top, bottom = bottom)) {
        if (markersLost) {
            Button(
                onClick = onShowMarkers,
                modifier = Modifier.align(Alignment.TopCenter).padding(AbastevoSpacing.md),
            ) {
                Icon(Icons.Outlined.Map, contentDescription = null, modifier = Modifier.size(18.dp))
                Spacer(Modifier.width(AbastevoSpacing.sm))
                Text(stringResource(R.string.coins_missions_map))
            }
        }
        Surface(
            modifier = Modifier.align(Alignment.BottomStart).padding(start = AbastevoSpacing.md, end = 88.dp, bottom = AbastevoSpacing.xs),
            shape = CircleShape,
            color = MaterialTheme.colorScheme.surface.copy(alpha = 0.9f),
        ) {
            // At a large text it would cover the little map that is left.
            WholeText(
                stringResource(R.string.map_attribution),
                MaterialTheme.typography.labelSmall.growingUpTo(LARGE_TEXT),
                MaterialTheme.colorScheme.onSurfaceVariant,
                Modifier.padding(horizontal = 10.dp, vertical = AbastevoSpacing.xs),
                smallestSize = 8.dp,
            )
        }
        // The recenter control of the host sits one gap above the sheet, and this one above it.
        Box(Modifier.align(Alignment.BottomEnd).padding(end = 16.dp, bottom = MAP_CONTROL_GAP * 2 + 56.dp)) {
            var open by rememberSaveable { mutableStateOf(false) }
            Surface(
                onClick = { open = true },
                shape = CircleShape,
                color = MaterialTheme.colorScheme.surface,
                contentColor = MaterialTheme.colorScheme.onSurface,
                shadowElevation = 6.dp,
                modifier = Modifier.size(56.dp).testTag("missions-layers"),
            ) {
                Box(contentAlignment = Alignment.Center) { Icon(Icons.Default.Layers, contentDescription = stringResource(R.string.map_filters)) }
            }
            DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
                LayerItem(R.string.map_filter_fuel, layers.fuel) { layers.onStations(!layers.fuel, layers.charging) }
                LayerItem(R.string.map_filter_charging, layers.charging) { layers.onStations(layers.fuel, !layers.charging) }
                LayerItem(R.string.road_tolls, layers.tolls) { layers.onTolls(!layers.tolls) }
            }
        }
    }
}

@Composable
private fun LayerItem(label: Int, on: Boolean, onToggle: () -> Unit) = DropdownMenuItem(
    text = { Text(stringResource(label)) },
    onClick = onToggle,
    leadingIcon = { Checkbox(checked = on, onCheckedChange = null) },
    modifier = Modifier.semantics {
        role = Role.Checkbox
        toggleableState = ToggleableState(on)
    },
)

@Composable
private fun Handle() = Box(Modifier.fillMaxWidth().padding(top = 10.dp, bottom = 6.dp), contentAlignment = Alignment.Center) {
    Box(Modifier.size(width = 32.dp, height = 4.dp).background(MaterialTheme.colorScheme.outlineVariant, CircleShape))
}

/** The chosen mission with its two actions, then the other missions; the list is the way without the markers. */
@Composable
private fun ColumnScope.MissionSheet(mission: CommunityMission, state: MissionsMapUiState, actions: MissionsMapActions) {
    val coins = state.board.coins
    val worth = coins?.let { pluralStringResource(R.plurals.coins_worth, it, it) }
    val large = isLargeText
    Column(
        Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(bottom = 14.dp),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md)) {
            Column(Modifier.weight(1f)) {
                Text(
                    stationDisplayText(mission.stationName),
                    style = MaterialTheme.typography.titleLarge.copy(fontSize = 20.sp, lineHeight = 28.sp, fontWeight = FontWeight.Bold).growingUpTo(HEADING_TEXT),
                    maxLines = NAME_LINES,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.semantics { heading() },
                )
                Text(missionLine(mission, state), style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (!mission.hasPin) {
                    Text(stringResource(R.string.coins_no_point), style = CoinsType.support, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (worth != null && !large) {
                Row(
                    Modifier.clearAndSetSemantics { contentDescription = worth },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
                ) {
                    Coin(44.dp)
                    Text("+$coins", style = CoinsType.number.copy(fontSize = 24.sp, lineHeight = 32.sp), maxLines = 1, softWrap = false)
                }
            }
        }
        if (coins != null && worth != null && large) WorthBelow(coins, worth)
        MissionActions(mission, actions)
        val rows = state.next
        if (rows.isNotEmpty()) MissionList(rows, coins, state, actions.onSelect)
    }
}

@Composable
private fun missionLine(mission: CommunityMission, state: MissionsMapUiState) =
    listOfNotNull(missionDistance(mission), missionAge(mission, state.today)).joinToString(" · ").capitalized(appLocale)

@Composable
private fun MissionActions(mission: CommunityMission, actions: MissionsMapActions) {
    val inform: @Composable (Modifier) -> Unit = { modifier ->
        IconButtonLabel(Icons.Default.PhotoCamera, stringResource(R.string.community_hero_cta), { actions.onInformPrice(mission.stationId) }, modifier)
    }
    val route: @Composable (Modifier) -> Unit = { modifier ->
        OutlinedButton(onClick = { actions.onRoute(mission) }, modifier = modifier, contentPadding = PaddingValues(horizontal = AbastevoSpacing.md)) {
            Icon(Icons.Default.Navigation, contentDescription = null, modifier = Modifier.size(18.dp))
            Spacer(Modifier.width(AbastevoSpacing.sm))
            Text(stringResource(R.string.coins_route))
        }
    }
    if (isLargeText || !mission.hasPin) {
        Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
            inform(Modifier.fillMaxWidth())
            // Without a point on the map there is nowhere to lead to.
            if (mission.hasPin) route(Modifier.fillMaxWidth())
        }
    } else {
        Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            inform(Modifier.weight(1f).fillMaxHeight())
            route(Modifier.widthIn(min = 112.dp).width(IntrinsicSize.Max).fillMaxHeight())
        }
    }
}

@Composable
private fun MissionList(missions: List<CommunityMission>, coins: Int?, state: MissionsMapUiState, onSelect: (String) -> Unit, border: BorderStroke? = null) {
    CoinsCard(border = border) {
        missions.forEachIndexed { index, mission ->
            if (index > 0) CoinsDivider()
            MissionRow(mission, coins, state.today, onClick = { onSelect(mission.stationId) })
        }
    }
}

/** After a price: what happens to its coins, the day and the next mission. */
@Composable
private fun ColumnScope.SentSheet(sent: SentStation, state: MissionsMapUiState, actions: MissionsMapActions) {
    val next = state.selected
    val scroll = rememberScrollState()
    Column(
        Modifier.weight(1f, fill = false).verticalScroll(scroll).padding(bottom = AbastevoSpacing.xs),
        verticalArrangement = Arrangement.spacedBy(13.dp),
    ) {
        val (title, detail) = sentCoinsText(sent.coins, long = true)
        val join = (sent.coins as? SentCoins.None)?.why == NoCoinsYet.NOT_JOINED
        Row(
            Modifier.then(if (join) Modifier.clickable(role = Role.Button, onClick = actions.onJoin) else Modifier),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            SentCoinsBadge(sent.coins, if (isLargeText) 56.dp else 84.dp)
            RowTexts(
                title,
                detail,
                Modifier.weight(1f),
                titleStyle = MaterialTheme.typography.headlineSmall.copy(fontSize = 23.sp, lineHeight = 30.sp, fontWeight = FontWeight.ExtraBold).growingUpTo(HEADING_TEXT),
            )
            if (join) RowChevron()
        }
        state.day?.let { DayCard(it) }
        if (next != null) {
            SectionTitle(stringResource(R.string.coins_next_mission))
            MissionList(listOf(next), state.board.coins, state, actions.onSelect, BorderStroke(2.dp, MaterialTheme.colorScheme.primary))
        }
    }
    PinnedActions(scroll, Modifier.navigationBarsPadding()) {
        if (next?.hasPin == true) {
            IconButtonLabel(Icons.Default.Navigation, stringResource(R.string.coins_next_go), { actions.onRoute(next) })
        }
        OutlinedButton(onClick = actions.onDone, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.coins_done)) }
    }
}

@Composable
private fun DayCard(day: DayUse) {
    CoinsCard(contentPadding = PaddingValues(14.dp)) {
        Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, horizontalArrangement = Arrangement.SpaceBetween) {
            Text(stringResource(R.string.coins_today), style = CoinsType.rowTitle)
            Text(
                stringResource(R.string.coins_day_use, day.stations, day.limit),
                style = CoinsType.support,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                textAlign = TextAlign.End,
            )
        }
        Row(Modifier.padding(top = 9.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            repeat(day.limit) { index ->
                Box(
                    Modifier.weight(1f).height(8.dp).clip(CircleShape)
                        .background(if (index < day.stations) CoinsColors.current().progress else MaterialTheme.colorScheme.surfaceVariant),
                )
            }
        }
    }
}

@Composable
private fun ColumnScope.EmptySheet(state: MissionsMapUiState, actions: MissionsMapActions) {
    Column(
        Modifier.fillMaxWidth().weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(bottom = 14.dp),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        if (state.loading) {
            CircularProgressIndicator(Modifier.padding(AbastevoSpacing.lg))
            return@Column
        }
        val failure = state.failure
        Text(
            stringResource(if (failure != null) failureText(failure) else R.string.coins_map_empty),
            style = CoinsType.rowTitle,
            textAlign = TextAlign.Center,
            modifier = Modifier.padding(vertical = AbastevoSpacing.sm),
        )
        if (failure != null) {
            OutlinedButton(onClick = actions.onRetry, modifier = Modifier.fillMaxWidth()) { ButtonLabel(stringResource(R.string.feed_retry)) }
        } else {
            IconButtonLabel(Icons.Default.PhotoCamera, stringResource(R.string.community_hero_cta), { actions.onInformPrice(null) })
        }
    }
}
