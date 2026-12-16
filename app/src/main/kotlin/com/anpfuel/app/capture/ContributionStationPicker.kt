package com.anpfuel.app.capture

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.discovery.ServerStation
import kotlin.math.roundToInt

@Composable
internal fun NominalStationPicker(
    viewModel: CaptureOcrViewModel,
    onCamera: () -> Unit,
    onChooseCity: () -> Unit,
    onUseMyLocation: () -> Unit,
) {
    val city by viewModel.stationCity.collectAsStateWithLifecycle()
    val query by viewModel.stationQuery.collectAsStateWithLifecycle()
    val stations by viewModel.stationResults.collectAsStateWithLifecycle()
    val selected by viewModel.selectedNominalStation.collectAsStateWithLifecycle()
    val loading by viewModel.stationSearchBusy.collectAsStateWithLifecycle()
    val failed by viewModel.stationSearchFailed.collectAsStateWithLifecycle()
    val busy by viewModel.gateBusy.collectAsStateWithLifecycle()
    val assist by viewModel.locationAssist.collectAsStateWithLifecycle()
    val current = selected
    var choosing by rememberSaveable { mutableStateOf(false) }
    var near by rememberSaveable { mutableStateOf(false) }
    val open: (Boolean) -> Unit = { nearby ->
        near = nearby
        choosing = true
        viewModel.compareStations(nearby)
        if (nearby && !viewModel.hasLocationPermission()) onUseMyLocation()
    }
    val close: () -> Unit = {
        choosing = false
        if (current != null) viewModel.enterManualMode()
        else if (near) {
            viewModel.compareStations(false)
            if (viewModel.hasLocationPermission()) viewModel.resumeLocationAssist()
        }
    }
    val select: (String) -> Unit = { id ->
        viewModel.selectStation(id)
        if (viewModel.selectedNominalStation.value?.stationId == id) choosing = false
    }
    val chooseCity: () -> Unit = {
        choosing = false
        viewModel.changeNominalStation()
        onChooseCity()
    }
    val cityName = city?.let { "${it.name} · ${it.state.abbreviation}" }
    val distances = (assist as? StationLocationAssist.Choices)?.nearby.orEmpty()
        .associate { it.station.stationId to it.distanceMeters }
    if (current != null) {
        val suggested = (assist as? StationLocationAssist.Suggested)?.takeIf { it.stationId == current.stationId }
        StationSummary(current, suggested?.distanceMeters, busy, onCamera, { open(false) })
    } else {
        Text(stringResource(R.string.capture_choose_title), style = MaterialTheme.typography.headlineSmall,
            fontWeight = FontWeight.Bold, modifier = Modifier.semantics { heading() })
        StationActions(onName = { open(false) }, onNear = { open(true) })
        LocationAssistNotice(assist, !busy, onUseMyLocation)
        CityAction(cityName, chooseCity)
        SearchStatus(loading, failed, stations.isEmpty() && city != null, query) { viewModel.searchStations(query) }
        stations.take(4).forEach { station ->
            StationChoice(station, distances[station.stationId], onChoose = select)
        }
        if (stations.size > 4) {
            OutlinedButton({ open(false) }, Modifier.fillMaxWidth()) { Text(stringResource(R.string.capture_all_stations)) }
        }
    }
    if (choosing) {
        ContributionSheet(stringResource(R.string.capture_choose_title), close) {
            LazyColumn(
                Modifier.fillMaxWidth().fillMaxHeight(0.91f).testTag("station-results"),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(bottom = 20.dp),
            ) {
                item {
                    StationActions({ open(false) }, { open(true) }, near)
                }
                if (near) {
                    item {
                        LocationAssistNotice(assist, true, onUseMyLocation)
                        if (assist is StationLocationAssist.Choices) {
                            Text(stringResource(R.string.capture_gps_live), style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                } else {
                    item {
                        CityAction(cityName, chooseCity)
                    }
                    item {
                        OutlinedTextField(
                            value = query,
                            onValueChange = viewModel::filterComparison,
                            placeholder = { Text(stringResource(R.string.capture_search_hint)) },
                            leadingIcon = { Icon(Icons.Default.Search, null) },
                            trailingIcon = if (query.isNotEmpty()) {
                                { IconButton(onClick = { viewModel.filterComparison("") }) {
                                    Icon(Icons.Default.Close, stringResource(R.string.forum_filter_clear))
                                } }
                            } else null,
                            singleLine = true,
                            shape = RoundedCornerShape(24.dp),
                            enabled = city != null,
                            modifier = Modifier.fillMaxWidth().testTag("station-query"),
                        )
                    }
                    item {
                        SearchStatus(loading, failed, stations.isEmpty() && city != null, query) {
                            viewModel.filterComparison(query)
                        }
                    }
                }
                val visible = if (near) stations.filter { it.stationId in distances } else stations
                items(visible, key = { it.stationId }) { station ->
                    StationChoice(station, distances[station.stationId], current?.stationId == station.stationId, select)
                }
            }
        }
    }
}

@Composable
private fun SearchStatus(loading: Boolean, failed: Boolean, empty: Boolean, query: String, retry: () -> Unit) {
    when {
        loading -> LinearProgressIndicator(Modifier.fillMaxWidth())
        failed -> {
            Text(stringResource(R.string.capture_search_failed), color = MaterialTheme.colorScheme.error)
            OutlinedButton(retry, Modifier.fillMaxWidth()) { Text(stringResource(R.string.action_retry)) }
        }
        empty -> Text(
            stringResource(if (query.trim().length == 1) R.string.capture_search_short else R.string.capture_search_empty),
            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
internal fun StationActions(onName: () -> Unit, onNear: () -> Unit, nearby: Boolean? = null) {
    Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        listOf(false, true).forEach { near ->
            val label = stringResource(if (near) R.string.capture_around else R.string.capture_by_name)
            val action = if (near) onNear else onName
            val active = nearby == near
            val colors = MaterialTheme.colorScheme
            Surface(
                onClick = action,
                shape = RoundedCornerShape(16.dp),
                color = if (active) colors.primary else colors.surfaceContainerLow,
                contentColor = if (active) colors.onPrimary else colors.onSurface,
                border = if (active) null else BorderStroke(1.dp, colors.outlineVariant),
                modifier = Modifier.weight(1f).fillMaxHeight().semantics { selected = active }.testTag(if (near) "by-gps" else "by-name"),
            ) {
                Column(
                    Modifier.padding(10.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Icon(if (near) Icons.Default.MyLocation else Icons.Default.Search, null,
                        tint = if (active) colors.onPrimary else colors.secondary)
                    Text(label, style = MaterialTheme.typography.labelLarge, textAlign = TextAlign.Center)
                }
            }
        }
    }
}

@Composable
internal fun CityAction(cityName: String?, onChooseCity: () -> Unit) {
    val stacked = LocalDensity.current.fontScale >= 1.3f || LocalConfiguration.current.screenWidthDp < 350
    val label: @Composable (Modifier) -> Unit = { modifier ->
        Row(modifier, verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Default.LocationOn, null, tint = MaterialTheme.colorScheme.secondary, modifier = Modifier.size(20.dp))
            Text(cityName.orEmpty(), Modifier.padding(horizontal = 6.dp), style = MaterialTheme.typography.titleSmall,
                fontWeight = FontWeight.Bold)
        }
    }
    val change: @Composable (Modifier) -> Unit = { modifier ->
        OutlinedButton(onChooseCity, modifier, contentPadding = PaddingValues(horizontal = 12.dp)) {
            Text(stringResource(R.string.capture_choose_city), textAlign = TextAlign.Center)
        }
    }
    if (stacked) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            label(Modifier.fillMaxWidth())
            change(Modifier.fillMaxWidth())
        }
    } else {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            label(Modifier.weight(1f))
            change(Modifier)
        }
    }
}

@Composable
internal fun StationSummary(
    station: ServerStation,
    distance: Double?,
    busy: Boolean,
    onCamera: () -> Unit,
    onChange: () -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    var expanded by rememberSaveable(station.stationId) { mutableStateOf(false) }
    val details = listOfNotNull(station.secondaryLegalName, station.cnpjNormalized?.let { "CNPJ $it" })
    Column(Modifier.fillMaxWidth().testTag("station-summary"), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Surface(
            shape = AnpContainerDefaults.containerShape(), color = colors.surfaceContainerLow,
            border = AnpContainerDefaults.borderStroke(colors.surfaceContainerLow), modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    PumpBadge()
                    Text(
                        text = if (distance != null) stringResource(R.string.capture_near_you_distance, distance.roundToInt())
                            else stringResource(R.string.capture_station_ready),
                        color = colors.secondary, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold,
                    )
                }
                Text(station.displayName, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold,
                    modifier = Modifier.semantics { heading() }.liveRegionSemantics())
                Text(station.shortAddress(), style = MaterialTheme.typography.bodyLarge, color = colors.onSurfaceVariant)
                if (details.isNotEmpty()) {
                    if (expanded) Text(details.joinToString("\n"), style = MaterialTheme.typography.bodySmall)
                    OutlinedButton(onClick = { expanded = !expanded }, contentPadding = PaddingValues(horizontal = 12.dp)) {
                        Text(stringResource(R.string.capture_station_details))
                        Icon(if (expanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown, null)
                    }
                }
            }
        }
        if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
        Button(onCamera, Modifier.fillMaxWidth().heightIn(min = 54.dp).testTag("capture-photo"), enabled = !busy) {
            Icon(Icons.Default.PhotoCamera, null, Modifier.padding(end = 10.dp))
            Text(stringResource(R.string.capture_take_photo))
        }
        OutlinedButton(onChange, Modifier.fillMaxWidth(), enabled = !busy) {
            Icon(Icons.Default.Search, null, Modifier.padding(end = 10.dp))
            Text(stringResource(R.string.capture_change_station))
        }
        Text(stringResource(R.string.capture_photo_tip), style = MaterialTheme.typography.bodyMedium,
            color = colors.onSurfaceVariant, modifier = Modifier.padding(horizontal = 4.dp))
        if (distance != null) Text(stringResource(R.string.capture_gps_live), style = MaterialTheme.typography.bodySmall,
            color = colors.onSurfaceVariant)
    }
}

@Composable
internal fun ServerStation.shortAddress(): String {
    val line = addressLine.ifBlank { stringResource(R.string.station_missing_address) }
    val region = state?.takeUnless { line.endsWith("/$it", ignoreCase = true) }
    return listOfNotNull(line, region).joinToString(" · ")
}

@Composable
private fun ServerStation.comparisonAddress(): String = if (addressLine.isNotBlank() && !addressLine.endsWith("/$state")) {
    listOfNotNull(shortAddress(), secondaryLegalName ?: cnpjNormalized).joinToString(" · ")
} else addressLine.ifBlank {
    listOfNotNull(secondaryLegalName, state, cnpjNormalized).joinToString(" · ").ifBlank {
        stringResource(R.string.station_missing_address)
    }
}

@Composable
private fun PumpBadge() {
    Surface(shape = CircleShape, color = MaterialTheme.colorScheme.secondaryContainer,
        contentColor = MaterialTheme.colorScheme.onSecondaryContainer, modifier = Modifier.size(40.dp)) {
        Box(contentAlignment = Alignment.Center) { Icon(Icons.Default.LocalGasStation, null, Modifier.size(22.dp)) }
    }
}

@Composable
internal fun StationChoice(
    station: ServerStation,
    distance: Double?,
    current: Boolean = false,
    onChoose: (String) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    Surface(
        onClick = { onChoose(station.stationId) },
        shape = AnpContainerDefaults.containerShape(),
        color = colors.surfaceContainerLow,
        border = if (current) BorderStroke(2.dp, colors.primary) else AnpContainerDefaults.borderStroke(colors.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth().semantics { selected = current },
    ) {
        Row(Modifier.padding(14.dp), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            PumpBadge()
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                if (distance != null) Text(stringResource(R.string.capture_near_you_distance, distance.roundToInt()),
                    color = colors.secondary, style = MaterialTheme.typography.labelLarge)
                Text(station.displayName, fontWeight = FontWeight.Bold, style = MaterialTheme.typography.titleMedium)
                Text(station.comparisonAddress(), color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
            }
            Icon(if (current) Icons.Default.CheckCircle else Icons.AutoMirrored.Filled.KeyboardArrowRight, null)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ContributionSheet(title: String, onClose: () -> Unit, content: @Composable () -> Unit) {
    ModalBottomSheet(
        onDismissRequest = onClose,
        containerColor = MaterialTheme.colorScheme.surface,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Column(Modifier.padding(horizontal = 20.dp).imePadding().testTag("contribution-sheet"),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(title, Modifier.weight(1f).semantics { heading() },
                    style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                IconButton(onClick = onClose) { Icon(Icons.Default.Close, stringResource(R.string.feed_close)) }
            }
            content()
        }
    }
}

/** Location help while no station is selected: progress, permission offer or an honest miss. */
@Composable
private fun LocationAssistNotice(assist: StationLocationAssist, enabled: Boolean, onUseMyLocation: () -> Unit) {
    when (assist) {
        StationLocationAssist.Locating -> Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.fillMaxWidth().liveRegionSemantics(),
        ) {
            CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
            Text(
                text = stringResource(R.string.capture_locating_station),
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        is StationLocationAssist.PermissionDenied -> LocationAssistCard(
            message = stringResource(R.string.capture_location_rationale),
            action = stringResource(
                if (assist.canAskAgain) R.string.capture_use_my_location else R.string.capture_open_location_settings,
            ),
            enabled = enabled,
            onAction = onUseMyLocation,
        )
        StationLocationAssist.Unavailable -> LocationAssistCard(
            message = stringResource(R.string.capture_location_unavailable),
            action = stringResource(R.string.action_retry),
            enabled = enabled,
            onAction = onUseMyLocation,
        )
        is StationLocationAssist.Choices -> Text(
            text = stringResource(R.string.capture_verify_station_city),
            style = MaterialTheme.typography.bodyMedium,
            modifier = Modifier.liveRegionSemantics(),
        )
        StationLocationAssist.NoneNearby -> Text(
            text = stringResource(R.string.capture_station_none),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        StationLocationAssist.Idle,
        StationLocationAssist.Dismissed,
        is StationLocationAssist.Suggested,
        -> Unit
    }
}

/**
 * Location help as a compact card: a black location badge, one short bold
 * line and a full-width filled action (the card's only action, so it is the
 * filled button of the design system, never bare text).
 */
@Composable
private fun LocationAssistCard(message: String, action: String, enabled: Boolean, onAction: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    val containerColor = scheme.surfaceContainerLow
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = containerColor,
        border = AnpContainerDefaults.borderStroke(containerColor),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Surface(shape = CircleShape, color = scheme.primary, contentColor = scheme.onPrimary, modifier = Modifier.size(40.dp)) {
                    Box(contentAlignment = Alignment.Center) { Icon(Icons.Default.MyLocation, null, Modifier.size(20.dp)) }
                }
                Text(
                    text = message,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    color = scheme.onSurface,
                    modifier = Modifier.weight(1f),
                )
            }
            Button(onClick = onAction, enabled = enabled, modifier = Modifier.fillMaxWidth()) {
                Text(action)
            }
        }
    }
}
