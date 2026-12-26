package com.anpfuel.app.capture

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.MyLocation
import androidx.compose.material.icons.filled.PhotoCamera
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.LocationOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.DistanceFormatter
import com.anpfuel.app.ui.accessibility.liveRegionSemantics
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.domain.discovery.ServerStation
import kotlinx.coroutines.launch

/** Rows shown before "Show more stations". */
private const val FIRST_STATIONS = 6

/**
 * Step 1: the station where the driver is comes first with the camera button inside it;
 * the other stations of the city follow in one list, nearest first when a fix exists.
 */
@Composable
internal fun NominalStationPicker(
    viewModel: CaptureOcrViewModel,
    onCamera: () -> Unit,
    onUseMyLocation: () -> Unit,
    scroll: ScrollState,
) {
    val city by viewModel.stationCity.collectAsStateWithLifecycle()
    val query by viewModel.stationQuery.collectAsStateWithLifecycle()
    val stations by viewModel.stationResults.collectAsStateWithLifecycle()
    val selected by viewModel.selectedNominalStation.collectAsStateWithLifecycle()
    val loading by viewModel.stationSearchBusy.collectAsStateWithLifecycle()
    val failed by viewModel.stationSearchFailed.collectAsStateWithLifecycle()
    val busy by viewModel.gateBusy.collectAsStateWithLifecycle()
    val assist by viewModel.locationAssist.collectAsStateWithLifecycle()
    val around by viewModel.stationsAround.collectAsStateWithLifecycle()
    val target by viewModel.target.collectAsStateWithLifecycle()
    val current = selected
    // Opened from a station page or the map: that station only, until the driver changes it.
    val bound = target != null
    val typing = query.isNotBlank()
    var showAll by rememberSaveable(city?.code) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val focus = LocalFocusManager.current
    val choices = (assist as? StationLocationAssist.Choices)?.nearby.orEmpty()
    val distances = (around + choices).associate { it.station.stationId to it.distanceMeters }
    val select: (String) -> Unit = { id ->
        viewModel.selectStation(id)
        if (viewModel.selectedNominalStation.value?.stationId == id) {
            focus.clearFocus()
            if (typing) viewModel.browseStations("")
            scope.launch { scroll.animateScrollTo(0) }
        }
    }
    Text(
        stringResource(if (bound) R.string.capture_confirm_station else R.string.capture_which_station),
        style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Bold,
        modifier = Modifier.semantics { heading() },
    )
    if (!bound) StationSearchField(query, enabled = city != null && !busy, onQuery = viewModel::browseStations)
    if (typing && !bound) {
        SearchStatus(loading, failed, stations.isEmpty(), query) { viewModel.browseStations(query) }
        StationGroup(stations, distances, current?.stationId, enabled = !busy, onChoose = select)
        return
    }
    if (bound && current == null) {
        // The station passed by another screen is still loading, or could not be read.
        SearchStatus(loading = !failed, failed = failed, empty = false, query = query, retry = viewModel::loadStationSearch)
    }
    if (current != null) {
        val suggested = (assist as? StationLocationAssist.Suggested)?.takeIf { it.stationId == current.stationId }
        StationSummary(
            station = current,
            distance = suggested?.distanceMeters ?: distances[current.stationId],
            nearest = suggested != null,
            busy = busy,
            onCamera = onCamera,
            // The top bar already names the city, unless the station is elsewhere.
            withCity = bound || current.municipalityCode != city?.code,
        )
    } else {
        LocationAssistNotice(assist, !busy, onUseMyLocation) {
            viewModel.resumeLocationAssist()
            if (!viewModel.hasLocationPermission()) onUseMyLocation()
        }
        if (choices.isNotEmpty()) {
            StationSectionTitle(stringResource(R.string.capture_around))
            StationGroup(choices.map { it.station }, distances, withCity = true, enabled = !busy, onChoose = select)
        }
    }
    val shownAbove = choices.takeIf { current == null }.orEmpty().map { it.station.stationId } + listOfNotNull(current?.stationId)
    val others = if (bound) emptyList() else stations.filter { it.stationId !in shownAbove }
    if (!bound) {
        if (others.isNotEmpty()) {
            StationSectionTitle(
                stringResource(
                    if (shownAbove.isEmpty()) R.string.capture_city_stations else R.string.capture_other_stations,
                    stationDisplayText(city?.name.orEmpty()),
                ),
            )
        }
        val pending = loading || assist == StationLocationAssist.Locating
        SearchStatus(loading, failed, others.isEmpty() && shownAbove.isEmpty() && !pending && city != null, query) {
            viewModel.browseStations(query)
        }
        StationGroup(if (showAll) others else others.take(FIRST_STATIONS), distances, enabled = !busy, onChoose = select)
        if (!showAll && others.size > FIRST_STATIONS) {
            OutlinedButton({ showAll = true }, Modifier.fillMaxWidth()) { Text(stringResource(R.string.capture_more_stations)) }
        }
    }
    if ((current != null || bound) && others.isEmpty() && !loading) {
        OutlinedButton(
            onClick = { viewModel.changeNominalStation(); viewModel.loadStationSearch() },
            enabled = !busy,
            modifier = Modifier.fillMaxWidth().testTag("change-station"),
        ) { Text(stringResource(R.string.capture_change_station)) }
        Text(stringResource(R.string.capture_photo_tip), style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (distances.isNotEmpty() && assist != StationLocationAssist.Dismissed) {
        Text(stringResource(R.string.capture_gps_live), style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun StationSearchField(query: String, enabled: Boolean, onQuery: (String) -> Unit) {
    val colors = MaterialTheme.colorScheme
    val focus = LocalFocusManager.current
    OutlinedTextField(
        value = query,
        onValueChange = onQuery,
        placeholder = { Text(stringResource(R.string.capture_search_hint)) },
        leadingIcon = { Icon(Icons.Default.Search, null, tint = colors.onSurface) },
        trailingIcon = if (query.isNotEmpty()) {
            { IconButton(onClick = { onQuery("") }) { Icon(Icons.Default.Close, stringResource(R.string.forum_filter_clear)) } }
        } else null,
        singleLine = true,
        shape = CircleShape,
        colors = OutlinedTextFieldDefaults.colors(
            focusedContainerColor = colors.surfaceContainerLow,
            unfocusedContainerColor = colors.surfaceContainerLow,
            disabledContainerColor = colors.surfaceContainerLow,
        ),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(onSearch = { focus.clearFocus() }),
        enabled = enabled,
        modifier = Modifier.fillMaxWidth().testTag("station-query"),
    )
}

@Composable
private fun StationSectionTitle(text: String) {
    Text(text, Modifier.padding(top = 4.dp).semantics { heading() }, style = MaterialTheme.typography.titleMedium,
        fontWeight = FontWeight.Bold)
}

@Composable
internal fun SearchStatus(loading: Boolean, failed: Boolean, empty: Boolean, query: String, retry: () -> Unit) {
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
private fun distanceText(meters: Double): String =
    DistanceFormatter.format(meters, LocalConfiguration.current.locales[0])

/** The chosen station: a 2dp ink outline, where it is and the one action of this step. */
@Composable
internal fun StationSummary(
    station: ServerStation,
    distance: Double?,
    nearest: Boolean,
    busy: Boolean,
    onCamera: () -> Unit,
    withCity: Boolean = false,
) {
    val colors = MaterialTheme.colorScheme
    var expanded by rememberSaveable(station.stationId) { mutableStateOf(false) }
    val details = listOfNotNull(station.secondaryLegalName, station.cnpjNormalized?.let { "CNPJ $it" })
    val place = distance?.let { distanceText(it) }
    val label = if (nearest && place != null) stringResource(R.string.capture_nearest_distance, place)
        else listOfNotNull(stringResource(R.string.capture_station_ready), place).joinToString(" · ")
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = colors.surfaceContainerLow,
        border = BorderStroke(2.dp, colors.primary),
        modifier = Modifier.fillMaxWidth().testTag("station-summary"),
    ) {
        // The information button brings its own 48dp row; without it the text needs the full margin.
        Column(
            Modifier.padding(start = 16.dp, end = 16.dp, top = if (details.isEmpty()) 16.dp else 4.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Icon(if (nearest) Icons.Default.MyLocation else Icons.Default.CheckCircle, null,
                        Modifier.size(18.dp), tint = colors.secondary)
                    Text(label, Modifier.weight(1f), color = colors.secondary, style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.Bold)
                    if (details.isNotEmpty()) {
                        IconButton(onClick = { expanded = !expanded }, modifier = Modifier.offset(x = 12.dp)) {
                            Icon(Icons.Outlined.Info, stringResource(R.string.capture_station_details),
                                Modifier.size(20.dp), tint = colors.onSurfaceVariant)
                        }
                    }
                }
                Text(stationDisplayText(station.displayName), style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.padding(top = if (details.isEmpty()) 8.dp else 0.dp).semantics { heading() }.liveRegionSemantics())
                Text(station.pickerAddress(withCity), Modifier.padding(top = 4.dp), style = MaterialTheme.typography.bodyMedium,
                    color = colors.onSurfaceVariant)
            }
            if (expanded) Text(details.joinToString("\n"), style = MaterialTheme.typography.bodySmall)
            if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            Button(onCamera, Modifier.fillMaxWidth().heightIn(min = 52.dp).testTag("capture-photo"), enabled = !busy) {
                Icon(Icons.Default.PhotoCamera, null, Modifier.padding(end = 10.dp))
                Text(stringResource(R.string.capture_take_photo))
            }
        }
    }
}

/**
 * Street, number and district, enough inside one city. [withCity] adds the municipality and state,
 * for the chosen station and for candidates that may sit across a city border.
 */
@Composable
internal fun ServerStation.pickerAddress(withCity: Boolean = false): String {
    if (addressLine.isBlank()) {
        return listOfNotNull(secondaryLegalName, state, cnpjNormalized).joinToString(" · ")
            .ifBlank { stringResource(R.string.station_missing_address) }
    }
    if (!withCity) return displayAddress.ifBlank { stationDisplayText(addressLine) }
    val line = stationDisplayText(addressLine).replace(" – ", " · ")
    val region = state?.takeUnless { addressLine.endsWith("/$it", ignoreCase = true) }
    return listOfNotNull(line, region).joinToString(" · ")
}

/** Stations as one white card with divided rows: name, address, distance when known. */
@Composable
internal fun StationGroup(
    stations: List<ServerStation>,
    distances: Map<String, Double>,
    currentId: String? = null,
    withCity: Boolean = false,
    enabled: Boolean = true,
    onChoose: (String) -> Unit,
) {
    if (stations.isEmpty()) return
    val colors = MaterialTheme.colorScheme
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = colors.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(colors.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth().testTag("station-results"),
    ) {
        Column {
            stations.forEachIndexed { index, station ->
                if (index > 0) HorizontalDivider(color = colors.outlineVariant)
                StationRow(station, distances[station.stationId], station.stationId == currentId, withCity, enabled, onChoose)
            }
        }
    }
}

@Composable
private fun StationRow(
    station: ServerStation,
    distance: Double?,
    current: Boolean,
    withCity: Boolean,
    enabled: Boolean,
    onChoose: (String) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    val stacked = contributionStacked()
    val away: @Composable () -> Unit = {
        if (distance != null) {
            Text(distanceText(distance), color = colors.secondary, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Bold)
        }
    }
    Surface(
        onClick = { onChoose(station.stationId) },
        enabled = enabled,
        color = colors.surfaceContainerLow,
        modifier = Modifier.fillMaxWidth().semantics { selected = current },
    ) {
        Row(
            Modifier.heightIn(min = 64.dp).padding(start = 16.dp, end = 12.dp, top = 12.dp, bottom = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(stationDisplayText(station.displayName), fontWeight = FontWeight.Bold, style = MaterialTheme.typography.titleSmall)
                Text(station.pickerAddress(withCity), color = colors.onSurfaceVariant, style = MaterialTheme.typography.bodySmall,
                    maxLines = if (stacked || withCity) Int.MAX_VALUE else 2, overflow = TextOverflow.Ellipsis)
                if (stacked) away()
            }
            if (!stacked) away()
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

/** The honest miss: nothing within range, and what to do instead. */
@Composable
internal fun NoStationNearbyNotice() {
    val colors = MaterialTheme.colorScheme
    Surface(
        color = colors.secondaryContainer,
        shape = RoundedCornerShape(14.dp),
        modifier = Modifier.fillMaxWidth().testTag("no-station-nearby").semantics(mergeDescendants = true) {},
    ) {
        Row(
            Modifier.padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Icon(Icons.Outlined.LocationOff, null, Modifier.size(28.dp), tint = colors.secondary)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    stringResource(R.string.capture_station_none_title),
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    color = colors.onSecondaryContainer,
                )
                Text(
                    stringResource(R.string.capture_station_none_body),
                    style = MaterialTheme.typography.bodySmall,
                    color = colors.onSurfaceVariant,
                )
            }
        }
    }
}

/** Location help while no station is selected: progress, permission offer or an honest miss. */
@Composable
private fun LocationAssistNotice(
    assist: StationLocationAssist,
    enabled: Boolean,
    onUseMyLocation: () -> Unit,
    onReturnToLocation: () -> Unit,
) {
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
        StationLocationAssist.NoneNearby -> NoStationNearbyNotice()
        // After a typed search or a rejected station, going back to the location is the driver's move.
        StationLocationAssist.Dismissed -> OutlinedButton(onReturnToLocation, Modifier.fillMaxWidth(), enabled = enabled) {
            Icon(Icons.Default.MyLocation, null, Modifier.padding(end = 8.dp).size(20.dp))
            Text(stringResource(R.string.capture_use_my_location))
        }
        StationLocationAssist.Idle,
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
