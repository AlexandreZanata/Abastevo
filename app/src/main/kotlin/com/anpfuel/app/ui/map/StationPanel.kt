package com.anpfuel.app.ui.map

import androidx.activity.compose.BackHandler
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.CornerSize
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.BookmarkBorder
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Info
import androidx.compose.material.icons.filled.LocalOffer
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material.icons.filled.Navigation
import androidx.compose.material.icons.filled.Place
import androidx.compose.material.icons.filled.Storefront
import androidx.compose.material.icons.outlined.Info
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
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.components.AnpSourceLink
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.maps.engine.MapStationLocationQuality
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** Tabs of the expanded panel (B-BR-MAP-PANEL-01), in display order. */
internal enum class StationTab(val label: Int, val icon: ImageVector, val tag: String) {
    PRICES(R.string.station_tab_prices, Icons.Default.LocalOffer, "map-sheet-tab-prices"),
    PLACE(R.string.station_tab_place, Icons.Default.Place, "map-sheet-tab-place"),
    SOURCE(R.string.station_tab_source, Icons.Default.Info, "map-sheet-tab-source"),
}

/**
 * A non-modal station sheet for fuel, charging and combined stations
 * (B-BR-MAP-PANEL-01). The exposed part of the native map stays interactive.
 * Collapsed, it shows the price and the two main actions; expanded, the
 * details sit in Prices, Location and Source tabs above a fixed action bar.
 */
@Composable
internal fun StationPanel(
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
    onSwitchToCommunity: () -> Unit = { onSelectSource(MapPriceSource.COMMUNITY) },
) {
    val marker = ui.marker ?: return
    val chargingOnly = marker.charging && !marker.fuel
    var expanded by rememberSaveable(marker.uuid) { mutableStateOf(!marker.canRouteByCoordinates) }
    var tab by rememberSaveable(marker.uuid) { mutableIntStateOf(StationTab.PRICES.ordinal) }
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
    LaunchedEffect(tab) { scroll.scrollTo(0) }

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
        Surface(
            shape = MaterialTheme.shapes.extraLarge.copy(
                bottomStart = CornerSize(0.dp),
                bottomEnd = CornerSize(0.dp),
            ),
            color = MaterialTheme.colorScheme.surfaceContainer,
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
                    PanelHeader(
                        title = stationDisplayText(marker.title),
                        subtitle = headerSubtitle(ui, distanceMeters),
                        compact = compact,
                        expanded = expanded,
                        isFavorite = isFavorite,
                        onToggleFavorite = onToggleFavorite,
                        onToggleExpanded = { expanded = !expanded },
                        onDismiss = onDismiss,
                    )
                }
                Column(
                    Modifier.weight(1f, fill = false).fillMaxWidth().verticalScroll(scroll),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    PriceHero(ui, chargingOnly, onSwitchToCommunity)
                    if (!marker.canRouteByCoordinates || routeError) {
                        Text(
                            stringResource(if (routeError) R.string.map22_error else R.string.map_sheet_route_unavailable),
                            style = MaterialTheme.typography.bodySmall,
                            color = if (routeError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.testTag(if (routeError) "map-sheet-route-error" else "map-sheet-route-unavailable"),
                        )
                    }
                    if (expanded) {
                        StationTabs(
                            selected = StationTab.entries[tab],
                            compact = compact,
                            onSelect = { tab = it.ordinal },
                            modifier = Modifier.padding(top = 8.dp, bottom = 4.dp),
                        )
                        when (StationTab.entries[tab]) {
                            StationTab.PRICES -> PricesTab(ui, chargingOnly, onSelectSource)
                            StationTab.PLACE -> PlaceTab(ui, distanceMeters, onOpenList)
                            StationTab.SOURCE -> SourceTab(ui, chargingOnly)
                        }
                    }
                }
                ActionBar(
                    compact = compact,
                    expanded = expanded,
                    canRoute = marker.canRouteByCoordinates,
                    reportLabel = stringResource(if (chargingOnly) R.string.map_sheet_charge_report else R.string.map_sheet_report),
                    onToggleExpanded = { expanded = !expanded },
                    onReport = onReport,
                    onOpenProfile = onOpenProfile,
                    onRoute = onRoute,
                )
            }
        }
    }
}

/**
 * The details switch: one outlined pill whose selected segment is filled
 * black, like every selected segmented button in the design system.
 */
@Composable
private fun StationTabs(
    selected: StationTab,
    compact: Boolean,
    onSelect: (StationTab) -> Unit,
    modifier: Modifier = Modifier,
) {
    Row(
        modifier.fillMaxWidth()
            .border(1.dp, MaterialTheme.colorScheme.outlineVariant, CircleShape)
            .padding(4.dp)
            .selectableGroup(),
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        StationTab.entries.forEach { entry ->
            val active = entry == selected
            val container by animateColorAsState(
                if (active) MaterialTheme.colorScheme.primary else Color.Transparent,
                label = "station-tab-container",
            )
            val content by animateColorAsState(
                if (active) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                label = "station-tab-content",
            )
            Row(
                Modifier.weight(1f).heightIn(min = 44.dp).clip(CircleShape).background(container)
                    .selectable(selected = active, role = Role.Tab, onClick = { onSelect(entry) })
                    .padding(horizontal = 6.dp)
                    .testTag(entry.tag),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (!compact) {
                    Icon(entry.icon, contentDescription = null, tint = content, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                }
                Text(
                    stringResource(entry.label),
                    color = content,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun headerSubtitle(ui: MapSheetUi, distanceMeters: Int?): String {
    val marker = checkNotNull(ui.marker)
    val brand = if (marker.charging && !marker.fuel) {
        stringResource(R.string.map_filter_charging)
    } else {
        (ui.price?.brand ?: ui.details.firstNotNullOfOrNull { it.brand })?.takeIf { it.isNotBlank() }
            ?.let(::stationDisplayText)
            ?: stringResource(R.string.station_brand_unknown)
    }
    val distance = distanceMeters?.let { stringResource(R.string.station_straight_line, it) }
    return listOfNotNull(brand, distance).joinToString(" · ")
}

@Composable
private fun PanelHeader(
    title: String,
    subtitle: String,
    compact: Boolean,
    expanded: Boolean,
    isFavorite: Boolean,
    onToggleFavorite: (() -> Unit)?,
    onToggleExpanded: () -> Unit,
    onDismiss: () -> Unit,
) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.Top) {
        Column(Modifier.weight(1f).padding(top = 6.dp, end = 4.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                title,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.SemiBold,
                maxLines = if (compact) 1 else 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.semantics { heading() },
            )
            Text(
                subtitle,
                style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (onToggleFavorite != null) {
            IconButton(onToggleFavorite, Modifier.testTag("map-sheet-favorite")) {
                Icon(
                    if (isFavorite) Icons.Default.Bookmark else Icons.Default.BookmarkBorder,
                    stringResource(if (isFavorite) R.string.map25_favorite_remove else R.string.map25_favorite_add),
                    tint = if (isFavorite) MaterialTheme.colorScheme.secondary else MaterialTheme.colorScheme.primary,
                )
            }
        }
        // Expanded, the bottom bar holds the actions, so collapsing lives here.
        if (compact || expanded) {
            IconButton(onToggleExpanded, Modifier.testTag("map-sheet-expand")) {
                Icon(
                    if (expanded) Icons.Default.ExpandMore else Icons.Default.ExpandLess,
                    stringResource(if (expanded) R.string.station_collapse else R.string.station_expand),
                )
            }
        }
        IconButton(onDismiss, Modifier.testTag("map-sheet-close")) {
            Icon(Icons.Default.Close, stringResource(R.string.feed_close))
        }
    }
}

/**
 * The price block every state shows, in one outlined container so a missing
 * price keeps the same alignment. ANP never invents an electric tariff
 * (B-BR-MAP-04).
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PriceHero(ui: MapSheetUi, chargingOnly: Boolean, onSwitchToCommunity: () -> Unit) {
    val price = ui.price
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val product = when {
        chargingOnly -> price?.product?.let { localizedMapProductLabel(it) } ?: stringResource(R.string.map_filter_charging)
        else -> localizedMapProductLabel(ui.product.name)
    }
    Surface(
        shape = MaterialTheme.shapes.large,
        color = MaterialTheme.colorScheme.surfaceContainer,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
        modifier = Modifier.fillMaxWidth().padding(top = 4.dp),
    ) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)
                .semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                listOf(product, sourceName(ui.source)).joinToString(" · "),
                style = MaterialTheme.typography.labelLarge,
                color = muted,
            )
            if (price == null) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.padding(vertical = 4.dp),
                ) {
                    Icon(Icons.Outlined.Info, contentDescription = null, tint = muted, modifier = Modifier.size(20.dp))
                    Text(
                        stringResource(when {
                            ui.loading -> R.string.map_sheet_loading_price
                            ui.absentReason == "anp-no-tariff" -> R.string.map_sheet_anp_no_tariff
                            ui.absentReason == "load-failed" -> R.string.map_sheet_price_load_failed
                            else -> R.string.map_sheet_no_price
                        }),
                        style = MaterialTheme.typography.bodyLarge,
                    )
                }
            } else {
                Text(
                    buildAnnotatedString {
                        append(price.amount)
                        withStyle(
                            MaterialTheme.typography.titleMedium.toSpanStyle().copy(color = muted, fontWeight = FontWeight.Normal),
                        ) { append(" / ${price.unit}") }
                    },
                    style = MaterialTheme.typography.headlineMedium,
                    fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.testTag("map-sheet-price"),
                )
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    PriceCondition(price)
                    PriceDate(price)
                }
            }
        }
    }
    if (price == null && ui.absentReason == "anp-no-tariff") {
        TextButton(
            onClick = onSwitchToCommunity,
            modifier = Modifier.heightIn(min = 48.dp).testTag("map-sheet-switch-community"),
        ) { Text(stringResource(R.string.map_sheet_show_community)) }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PricesTab(ui: MapSheetUi, chargingOnly: Boolean, onSelectSource: (MapPriceSource) -> Unit) {
    Column(Modifier.fillMaxWidth().padding(bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                stringResource(R.string.map_filter_source),
                style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.align(Alignment.CenterVertically).padding(end = 4.dp),
            )
            MapPriceSource.entries.forEach { source ->
                FilterChip(
                    selected = ui.source == source,
                    onClick = { onSelectSource(source) },
                    label = { Text(sourceName(source)) },
                    modifier = Modifier.heightIn(min = 48.dp).testTag("map-sheet-source-${source.name.lowercase(Locale.ROOT)}"),
                )
            }
        }
        if (chargingOnly) return@Column
        val price = ui.price
        val rows = buildList {
            if (price != null) add(price)
            addAll(ui.details.filterNot { price != null && it.product == price.product })
        }
        when {
            ui.detailsLoading && rows.isEmpty() -> Text(stringResource(R.string.map_sheet_loading_price))
            ui.detailsFailed && rows.isEmpty() -> Text(stringResource(R.string.map_sheet_price_load_failed))
            rows.isEmpty() -> Text(stringResource(R.string.station_no_other_prices), color = MaterialTheme.colorScheme.onSurfaceVariant)
            else -> rows.forEachIndexed { index, row ->
                if (index > 0) HorizontalDivider(color = MaterialTheme.colorScheme.outlineVariant)
                PriceRow(row)
            }
        }
        if (ui.source == MapPriceSource.ANP) {
            price?.surveyWeek?.let { week ->
                val locale = LocalConfiguration.current.locales[0]
                Text(
                    stringResource(R.string.station_detail_survey_week, SurveyWeekFormatter.formatRangeCompact(week, locale)),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}

@Composable
private fun PriceRow(price: SheetPrice) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp).semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text(localizedMapProductLabel(price.product), style = MaterialTheme.typography.bodyLarge)
            if (price.isConditional) PriceCondition(price)
            PriceDate(price)
        }
        Text(
            "${price.amount} / ${price.unit}",
            style = MaterialTheme.typography.titleMedium,
            textAlign = TextAlign.End,
            modifier = Modifier.widthIn(min = 72.dp),
        )
    }
}

@Composable
private fun PlaceTab(ui: MapSheetUi, distanceMeters: Int?, onOpenList: (() -> Unit)?) {
    val marker = checkNotNull(ui.marker)
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Column(Modifier.fillMaxWidth().padding(bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        val address = stationAddress(marker.subtitle)
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Icon(Icons.Default.LocationOn, null, tint = muted, modifier = Modifier.padding(top = 2.dp).size(20.dp))
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    address?.street ?: stringResource(R.string.station_missing_address),
                    style = MaterialTheme.typography.bodyLarge,
                    modifier = Modifier.testTag("map-sheet-address"),
                )
                address?.locality?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = muted) }
                // Details align with the address text, not with the pin.
                Column(Modifier.padding(top = 6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    marker.legalName?.takeIf { it.isNotBlank() }?.let {
                        Text(stationDisplayText(it), style = MaterialTheme.typography.bodySmall, color = muted)
                    }
                    distanceMeters?.let {
                        Text(stringResource(R.string.station_straight_line, it), style = MaterialTheme.typography.bodySmall, color = muted)
                    }
                    Text(locationQualityLabel(marker.locationQuality), style = MaterialTheme.typography.bodySmall, color = muted)
                }
            }
        }
        if (onOpenList != null) {
            OutlinedButton(onOpenList, Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("map-sheet-list")) {
                Text(stringResource(R.string.vehicle_select_station))
            }
        }
    }
}

@Composable
private fun SourceTab(ui: MapSheetUi, chargingOnly: Boolean) {
    val marker = checkNotNull(ui.marker)
    val price = ui.price
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    val locale = LocalConfiguration.current.locales[0]
    Column(Modifier.fillMaxWidth().padding(bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        // ANP never covers chargers (B-BR-MAP-04): their places come from open sources.
        // For ANP fuel prices the attribution link below already names the source.
        val anpLink = ui.source == MapPriceSource.ANP && !chargingOnly
        if (!chargingOnly && !anpLink) {
            Text(
                stringResource(R.string.map_sheet_source_label, sourceName(ui.source)),
                style = MaterialTheme.typography.titleSmall,
            )
        }
        price?.observedOn?.let { day ->
            Text(
                stringResource(
                    if (price.source == MapPriceSource.ANP) R.string.stations_collected_at_label else R.string.map_sheet_observed_on,
                    day.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale)),
                ),
                style = MaterialTheme.typography.bodySmall,
                color = muted,
            )
        }
        if (price?.stale == true) {
            Text(stringResource(R.string.map_sheet_cached_price), style = MaterialTheme.typography.bodySmall, color = muted)
        }
        if (chargingOnly) {
            Text(
                stringResource(R.string.charging_open_sources),
                style = MaterialTheme.typography.bodySmall,
                color = muted,
                modifier = Modifier.testTag("map-sheet-source-label"),
            )
        }
        if (marker.confirmedByTwoSources) {
            Text(stringResource(R.string.charging_place_two_sources), style = MaterialTheme.typography.bodySmall, color = muted)
        }
        if (anpLink) AnpSourceLink()
    }
}

@Composable
private fun ActionBar(
    compact: Boolean,
    expanded: Boolean,
    canRoute: Boolean,
    reportLabel: String,
    onToggleExpanded: () -> Unit,
    onReport: () -> Unit,
    onOpenProfile: () -> Unit,
    onRoute: () -> Unit,
) {
    Row(
        Modifier.fillMaxWidth().padding(vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (expanded) {
            IconAction(Icons.Default.Edit, reportLabel, "map-sheet-report", onReport)
            IconAction(Icons.Default.Storefront, stringResource(R.string.map_sheet_profile), "map-sheet-profile", onOpenProfile)
        } else if (!compact) {
            OutlinedButton(
                onClick = onToggleExpanded,
                contentPadding = PaddingValues(horizontal = 8.dp),
                modifier = Modifier.weight(0.42f).heightIn(min = 48.dp).testTag("map-sheet-expand"),
            ) {
                StationActionLabel(Icons.Default.ExpandLess, stringResource(R.string.station_details))
            }
        }
        Button(
            onClick = onRoute,
            enabled = canRoute,
            contentPadding = PaddingValues(horizontal = 8.dp),
            modifier = Modifier.weight(0.58f).heightIn(min = 48.dp).testTag("map-sheet-route"),
        ) {
            StationActionLabel(Icons.Default.Navigation, stringResource(R.string.station_directions))
        }
    }
}

@Composable
private fun IconAction(icon: ImageVector, label: String, tag: String, onClick: () -> Unit) {
    OutlinedButton(
        onClick = onClick,
        contentPadding = PaddingValues(0.dp),
        modifier = Modifier.size(48.dp).semantics { contentDescription = label }.testTag(tag),
    ) {
        Icon(icon, contentDescription = null, modifier = Modifier.size(20.dp))
    }
}

@Composable
private fun locationQualityLabel(quality: MapStationLocationQuality): String = stringResource(when (quality) {
    MapStationLocationQuality.REVIEWED -> R.string.map_location_reviewed
    MapStationLocationQuality.OSM_MAPPED -> R.string.map_location_osm_mapped
    MapStationLocationQuality.ANP_REPORTED -> R.string.map_location_anp_reported
    MapStationLocationQuality.ADDRESS_POINT -> R.string.map_location_address_point
    MapStationLocationQuality.CHARGING_SOURCE -> R.string.map_location_charging_source
    MapStationLocationQuality.CITY_CENTROID -> R.string.map_location_city_centroid
    MapStationLocationQuality.UNKNOWN -> R.string.map_location_unknown
})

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
    Text(
        listOfNotNull(date, warning).joinToString(" · "),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}

@Composable
private fun PriceCondition(price: SheetPrice) {
    Text(
        localizedMapConditionLabel(price.conditionKind, price.conditionQualifier),
        style = MaterialTheme.typography.labelMedium,
        color = if (price.isConditional) MaterialTheme.colorScheme.tertiary else MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.testTag("map-sheet-condition"),
    )
}
