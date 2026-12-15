package com.anpfuel.app.ui.map

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.BookmarkBorder
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.LocalGasStation
import androidx.compose.material.icons.filled.Navigation
import androidx.compose.material.icons.filled.Storefront
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.components.AnpSourceLink
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.maps.engine.MapStationLocationQuality
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** A non-modal station sheet. The exposed part of the native map stays interactive. */
@Composable
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
internal fun FuelStationPanel(
    ui: MapSheetUi,
    distanceMeters: Int?,
    onDismiss: () -> Unit,
    onSelectSource: (MapPriceSource) -> Unit,
    onRoute: () -> Unit,
    onOpenProfile: () -> Unit,
    onReport: () -> Unit,
    routeError: Boolean,
    onExpand: () -> Unit,
    onOpenList: (() -> Unit)?,
    isFavorite: Boolean,
    onToggleFavorite: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    val marker = ui.marker ?: return
    var expanded by rememberSaveable(marker.uuid) { mutableStateOf(!marker.canRouteByCoordinates) }
    val scroll = rememberScrollState()
    val dragThreshold = with(LocalDensity.current) { 24.dp.toPx() }
    var drag by remember { mutableFloatStateOf(0f) }
    BackHandler {
        if (expanded && marker.canRouteByCoordinates) expanded = false else onDismiss()
    }
    LaunchedEffect(expanded, ui.generation) {
        scroll.scrollTo(0)
        if (expanded) onExpand()
    }

    BoxWithConstraints(modifier.fillMaxWidth()) {
        val compact = maxWidth < 360.dp || LocalDensity.current.fontScale > 1.3f || maxHeight < 440.dp
        val density = LocalDensity.current
        val statusHeight = WindowInsets.statusBars.getTop(density)
        // Keep a full pin above the panel in landscape. CoMaps needs at least 100 px.
        val reserved = with(density) { statusHeight.toDp() + maxOf(96.dp, 100.toDp()) }
        val preferred = maxHeight * if (expanded) .78f else if (compact) .68f else .60f
        val panelLimit = if (marker.canRouteByCoordinates) {
            minOf(preferred, (maxHeight - reserved).coerceAtLeast(176.dp))
        } else preferred
        val surface = MaterialTheme.colorScheme.surfaceContainer
        Surface(
            shape = MaterialTheme.shapes.extraLarge.copy(
                bottomStart = CornerSize(0.dp),
                bottomEnd = CornerSize(0.dp),
            ),
            color = surface,
            shadowElevation = 8.dp,
            modifier = Modifier.fillMaxWidth().heightIn(max = panelLimit)
                .testTag("map-fuel-panel"),
        ) {
            Column(Modifier.navigationBarsPadding().padding(horizontal = 16.dp)) {
                Column(
                    Modifier.fillMaxWidth().draggable(
                        state = rememberDraggableState { drag += it },
                        orientation = Orientation.Vertical,
                        onDragStarted = { drag = 0f },
                        onDragStopped = {
                            when {
                                drag < -dragThreshold -> expanded = true
                                drag > dragThreshold && expanded -> expanded = false
                                drag > dragThreshold -> onDismiss()
                            }
                        },
                    ),
                ) {
                    Box(
                        Modifier.align(Alignment.CenterHorizontally).padding(top = 10.dp, bottom = 4.dp)
                            .size(36.dp, 4.dp).background(MaterialTheme.colorScheme.outlineVariant, CircleShape),
                    )
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            marker.title,
                            style = MaterialTheme.typography.titleMedium,
                            maxLines = if (compact) 1 else 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f).semantics { heading() },
                        )
                        if (onToggleFavorite != null) {
                            IconButton(onToggleFavorite, Modifier.testTag("map-sheet-favorite")) {
                                Icon(
                                    if (isFavorite) Icons.Default.Bookmark else Icons.Default.BookmarkBorder,
                                    stringResource(if (isFavorite) R.string.map25_favorite_remove else R.string.map25_favorite_add),
                                    tint = if (isFavorite) MaterialTheme.colorScheme.secondary else MaterialTheme.colorScheme.primary,
                                )
                            }
                        }
                        if (compact) IconButton({ expanded = !expanded }, Modifier.testTag("map-sheet-expand")) {
                            Icon(
                                if (expanded) Icons.Default.ExpandMore else Icons.Default.ExpandLess,
                                stringResource(if (expanded) R.string.station_collapse else R.string.station_expand),
                            )
                        }
                        IconButton(onDismiss, Modifier.testTag("map-sheet-close")) {
                            Icon(Icons.Default.Close, stringResource(R.string.feed_close))
                        }
                    }
                }
                Column(
                    Modifier.weight(1f, fill = false).fillMaxWidth().verticalScroll(scroll),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    val price = ui.price
                    if (compact && expanded) Text(marker.title, style = MaterialTheme.typography.titleSmall)
                    val brand = (price?.brand ?: ui.details.firstNotNullOfOrNull { it.brand })
                        ?.takeIf { it.isNotBlank() } ?: stringResource(R.string.station_brand_unknown)
                    val distance = distanceMeters?.let { stringResource(R.string.station_straight_line, it) }
                    Text(
                        listOfNotNull(brand, distance).joinToString(" · "),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    if (!expanded && !compact && price == null && marker.subtitle.isNotBlank()) {
                        Text(marker.subtitle, maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall)
                    }
                    val color = MaterialTheme.colorScheme.surfaceContainerHigh
                    Surface(
                        Modifier.fillMaxWidth(),
                        shape = AnpContainerDefaults.containerShape(),
                        color = color,
                        border = AnpContainerDefaults.borderStroke(color),
                    ) {
                        Row(
                            Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            if (!compact) {
                                Icon(
                                    Icons.Default.LocalGasStation,
                                    contentDescription = null,
                                    tint = MaterialTheme.colorScheme.onSecondaryContainer,
                                    modifier = Modifier.background(MaterialTheme.colorScheme.secondaryContainer, CircleShape)
                                        .padding(10.dp).size(22.dp),
                                )
                            }
                            Column(
                                Modifier.weight(1f).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                                verticalArrangement = Arrangement.spacedBy(2.dp),
                            ) {
                                Text(
                                    listOf(localizedMapProductLabel(ui.product.name), sourceName(ui.source)).joinToString(" · "),
                                    style = MaterialTheme.typography.titleSmall,
                                )
                                if (price == null) {
                                    Text(stringResource(when {
                                        ui.loading -> R.string.map_sheet_loading_price
                                        ui.absentReason == "load-failed" -> R.string.map_sheet_price_load_failed
                                        else -> R.string.map_sheet_no_price
                                    }), color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
                                } else {
                                    Text(
                                        "${price.amount} / ${price.unit}",
                                        style = MaterialTheme.typography.headlineSmall,
                                        color = MaterialTheme.colorScheme.primary,
                                        modifier = Modifier.testTag("map-sheet-price"),
                                    )
                                    if (price.isConditional) PriceCondition(price)
                                    PriceDate(price)
                                }
                            }
                        }
                    }
                    if (!marker.canRouteByCoordinates || routeError) {
                        Text(
                            stringResource(if (routeError) R.string.map22_error else R.string.map_sheet_route_unavailable),
                            modifier = Modifier.testTag(if (routeError) "map-sheet-route-error" else "map-sheet-route-unavailable"),
                        )
                    }
                    if (expanded) {
                        marker.legalName?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                        Text(marker.subtitle.ifBlank { stringResource(R.string.station_missing_address) })
                        Text(stringResource(when (marker.locationQuality) {
                            MapStationLocationQuality.REVIEWED -> R.string.map_location_reviewed
                            MapStationLocationQuality.OSM_MAPPED -> R.string.map_location_osm_mapped
                            MapStationLocationQuality.ANP_REPORTED -> R.string.map_location_anp_reported
                            MapStationLocationQuality.ADDRESS_POINT -> R.string.map_location_address_point
                            MapStationLocationQuality.CHARGING_SOURCE -> R.string.map_location_charging_source
                            MapStationLocationQuality.CITY_CENTROID -> R.string.map_location_city_centroid
                            MapStationLocationQuality.UNKNOWN -> R.string.map_location_unknown
                        }), style = MaterialTheme.typography.bodySmall)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            MapPriceSource.entries.forEach { source ->
                                FilterChip(
                                    selected = ui.source == source,
                                    onClick = { onSelectSource(source) },
                                    label = { Text(sourceName(source)) },
                                    modifier = Modifier.heightIn(min = 48.dp).testTag("map-sheet-source-${source.name.lowercase(Locale.ROOT)}"),
                                )
                            }
                        }
                        if (price != null && !price.isConditional) PriceCondition(price)
                        if (ui.source == MapPriceSource.ANP) {
                            price?.surveyWeek?.let { week ->
                                val locale = LocalConfiguration.current.locales[0]
                                Text(stringResource(R.string.station_detail_survey_week, SurveyWeekFormatter.formatRangeCompact(week, locale)))
                            }
                            AnpSourceLink()
                        }
                        OutlinedButton(onReport, Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("map-sheet-report")) {
                            StationActionLabel(Icons.Default.Edit, stringResource(R.string.map_sheet_report))
                        }
                        Text(stringResource(R.string.station_more_prices), style = MaterialTheme.typography.titleSmall)
                        when {
                            ui.detailsLoading -> Text(stringResource(R.string.map_sheet_loading_price))
                            ui.detailsFailed -> Text(stringResource(R.string.map_sheet_price_load_failed))
                            ui.details.isEmpty() -> Text(stringResource(R.string.station_no_other_prices))
                            else -> ui.details.forEach { other ->
                                HorizontalDivider()
                                Text("${localizedMapProductLabel(other.product)} · ${other.amount} / ${other.unit}")
                                PriceCondition(other)
                                PriceDate(other)
                            }
                        }
                        OutlinedButton(onOpenProfile, Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("map-sheet-profile")) {
                            StationActionLabel(Icons.Default.Storefront, stringResource(R.string.map_sheet_profile))
                        }
                        if (onOpenList != null) {
                            OutlinedButton(onOpenList, Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("map-sheet-list")) {
                                Text(stringResource(R.string.vehicle_select_station))
                            }
                        }
                    }
                }
                Row(
                    Modifier.fillMaxWidth().padding(vertical = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (!compact) {
                        OutlinedButton(
                            onClick = { expanded = !expanded },
                            contentPadding = PaddingValues(horizontal = 8.dp),
                            modifier = Modifier.weight(0.42f).heightIn(min = 48.dp).testTag("map-sheet-expand"),
                        ) {
                            StationActionLabel(
                                if (expanded) Icons.Default.ExpandMore else Icons.Default.ExpandLess,
                                stringResource(if (expanded) R.string.station_less else R.string.station_details),
                            )
                        }
                    }
                    Button(
                        onClick = onRoute,
                        enabled = marker.canRouteByCoordinates,
                        contentPadding = PaddingValues(horizontal = 8.dp),
                        modifier = Modifier.weight(0.58f).heightIn(min = 48.dp).testTag("map-sheet-route"),
                    ) {
                        StationActionLabel(Icons.Default.Navigation, stringResource(R.string.station_directions))
                    }
                }
            }
        }
    }
}

@Composable
private fun sourceName(source: MapPriceSource) =
    stringResource(if (source == MapPriceSource.ANP) R.string.map_source_anp else R.string.map_source_community)

@Composable
private fun PriceDate(price: SheetPrice) {
    val locale = LocalConfiguration.current.locales[0]
    val day = price.observedOn
    val date = day?.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale))
        ?: stringResource(R.string.station_date_unknown)
    val warning = when {
        price.stale -> stringResource(R.string.map_sheet_cached_price)
        price.surveyWeek?.endDate?.isBefore(LocalDate.now()) == true -> stringResource(R.string.station_past_survey)
        else -> null
    }
    Text(listOfNotNull(date, warning).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
}

@Composable
private fun PriceCondition(price: SheetPrice) {
    Text(
        localizedMapConditionLabel(price.conditionKind, price.conditionQualifier),
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.testTag("map-sheet-condition"),
    )
}
