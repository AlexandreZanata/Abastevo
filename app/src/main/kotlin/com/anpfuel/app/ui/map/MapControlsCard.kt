package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.layout.Spacer
import androidx.compose.ui.draw.shadow
import com.anpfuel.app.ui.theme.AbastevoSpacing
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Bookmark
import androidx.compose.material.icons.filled.Route
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.LocationOn
import androidx.compose.material.icons.filled.Search
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.components.FuelProductIcon
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton

/** Compact overlay; expanding controls never changes the native map bounds. */
@OptIn(ExperimentalLayoutApi::class, androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
internal fun MapControlsCard(
    ui: MapScreenUi,
    municipalityName: String?,
    cityLocationUnknown: Boolean,
    offlineCached: Boolean,
    onOpenCity: () -> Unit,
    onSelectSource: (MapPriceSource) -> Unit,
    searchQuery: String,
    onSearchQueryChanged: (String) -> Unit,
    onSearch: (String) -> Unit,
    searching: Boolean,
    searchStatus: String?,
    onRetry: () -> Unit,
    onOpenDownloads: () -> Unit,
    onOpenRoute: (() -> Unit)?,
    periodContent: @Composable () -> Unit,
    modifier: Modifier = Modifier,
    assistantAction: (@Composable () -> Unit)? = null,
    pinDate: java.time.LocalDate? = null,
    pinFailure: Boolean = false,
    onOpenSaved: (() -> Unit)? = null,
) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    val focusManager = LocalFocusManager.current
    val submitSearch = { focusManager.clearFocus(); onSearch(searchQuery) }
    val sourceLabel = stringResource(if (ui.source == MapPriceSource.ANP) R.string.map_source_anp else R.string.map_source_community)
    val fuelLabel = stringResource(FuelProductI18n.toStringRes(ui.selectedFuelProduct))
    val scheme = MaterialTheme.colorScheme
    // Floating controls over the map: a search pill, then city and price-source
    // chips. Nothing is boxed in a card, so the map stays visible around them.
    Column(
        modifier = modifier.fillMaxWidth().testTag("map-controls-card"),
        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
    ) {
        OutlinedTextField(
            value = searchQuery,
            onValueChange = onSearchQueryChanged,
            placeholder = { Text(stringResource(R.string.map_search_hint), maxLines = 1, overflow = TextOverflow.Ellipsis) },
            leadingIcon = { Icon(Icons.Default.Search, null) },
            trailingIcon = if (searchQuery.isNotBlank()) {
                {
                    Row {
                        IconButton(
                            onClick = {
                                onSearchQueryChanged("")
                                focusManager.clearFocus()
                            },
                            modifier = Modifier.testTag("map-search-clear"),
                        ) {
                            Icon(Icons.Default.Close, stringResource(R.string.map_clear_search))
                        }
                        IconButton(onClick = submitSearch, modifier = Modifier.testTag("map-search-submit")) {
                            Icon(Icons.AutoMirrored.Filled.ArrowForward, stringResource(R.string.map_route_search), tint = scheme.primary)
                        }
                    }
                }
            } else {
                assistantAction
            },
            shape = CircleShape,
            singleLine = true,
            textStyle = MaterialTheme.typography.bodyLarge,
            colors = OutlinedTextFieldDefaults.colors(
                unfocusedContainerColor = scheme.surface,
                focusedContainerColor = scheme.surface,
                unfocusedBorderColor = scheme.outlineVariant,
            ),
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { submitSearch() }),
            modifier = Modifier
                .fillMaxWidth()
                .shadow(FloatingElevation, CircleShape)
                .testTag("map-search-field"),
        )
        // The fuel pill moves below the city when both do not fit on one line.
        FlowRow(
            Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
            verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm),
        ) {
            MapPill(
                onClick = onOpenCity,
                modifier = Modifier.testTag("map-city-chip"),
            ) {
                Icon(Icons.Default.LocationOn, null, Modifier.size(20.dp), tint = scheme.secondary)
                Text(
                    municipalityName ?: stringResource(R.string.map_city_label),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.titleSmall,
                    modifier = Modifier.weight(1f, fill = false).testTag("map-city-label"),
                )
                Icon(Icons.Default.ExpandMore, null, Modifier.size(20.dp))
            }
            MapPill(
                onClick = { expanded = !expanded },
                modifier = Modifier.testTag("map-controls-toggle"),
                contentDescription = stringResource(if (expanded) R.string.map_controls_collapse else R.string.map_controls_expand),
            ) {
                FuelProductIcon(ui.selectedFuelProduct, size = 20.dp, contentDescription = null)
                Text(
                    "$fuelLabel · $sourceLabel",
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.titleSmall,
                    modifier = Modifier.weight(1f, fill = false),
                )
                Icon(if (expanded) Icons.Default.ExpandLess else Icons.Default.ExpandMore, null, Modifier.size(20.dp))
            }
        }
        val snapshotLabel = when {
            pinFailure -> stringResource(R.string.map_pins_unavailable)
            pinDate != null -> stringResource(
                if (offlineCached) R.string.map_pins_offline else R.string.map_pins_edition,
                pinDate.toString(),
            )
            offlineCached -> stringResource(R.string.server_station_cached)
            else -> null
        }
        val statusText = when {
            ui.error != null -> stringResource(R.string.map_unavailable)
            expanded -> null
            snapshotLabel != null && (offlineCached || pinFailure) -> snapshotLabel
            ui.noPackage -> stringResource(R.string.map_no_package)
            cityLocationUnknown -> stringResource(R.string.map_location_unknown)
            else -> null
        }
        val loading = ui.loading || searching
        if (statusText != null || searchStatus != null || loading || expanded) {
            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = MaterialTheme.shapes.large,
                color = scheme.surface,
                shadowElevation = FloatingElevation,
            ) {
                Column(
                    Modifier.padding(horizontal = 14.dp, vertical = AbastevoSpacing.md),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    statusText?.let {
                        Text(it, style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
                    }
                    searchStatus?.let {
                        Text(it, style = MaterialTheme.typography.labelMedium)
                    }
                    if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
                    if (expanded) {
                        Column(
                            Modifier.fillMaxWidth()
                                .heightIn(max = LocalConfiguration.current.screenHeightDp.dp * 0.45f)
                                .verticalScroll(rememberScrollState())
                                .testTag("map-controls-details"),
                            verticalArrangement = Arrangement.spacedBy(16.dp),
                        ) {
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(stringResource(R.string.map_filter_source), style = MaterialTheme.typography.labelMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                                val columns = if (LocalDensity.current.fontScale > 1.3f) 1 else 2
                                MapPriceSource.entries.chunked(columns).forEach { options ->
                                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        options.forEach { source ->
                                            FilterChip(
                                                selected = ui.source == source,
                                                onClick = { onSelectSource(source) },
                                                label = { Text(stringResource(if (source == MapPriceSource.ANP) R.string.map_source_anp else R.string.map_source_community)) },
                                                leadingIcon = if (ui.source == source) { { Icon(Icons.Default.Check, null, Modifier.size(18.dp)) } } else null,
                                                shape = MaterialTheme.shapes.medium,
                                                modifier = Modifier.weight(1f).heightIn(min = 48.dp).testTag("map-source-${source.name.lowercase()}"),
                                            )
                                        }
                                    }
                                }
                            }
                            if (ui.source == MapPriceSource.ANP) {
                                Column(Modifier.fillMaxWidth().testTag("map-survey-period"), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    Text(stringResource(R.string.week_picker_title), style = MaterialTheme.typography.labelMedium,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                                    periodContent()
                                }
                            }
                            if (onOpenRoute != null) {
                                OutlinedButton(
                                    onClick = onOpenRoute,
                                    shape = MaterialTheme.shapes.medium,
                                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("native-route-open"),
                                ) {
                                    Icon(Icons.Default.Route, null, Modifier.size(20.dp))
                                    Spacer(Modifier.size(10.dp))
                                    Text(stringResource(R.string.map22_title))
                                }
                            }
                            if (onOpenSaved != null) {
                                OutlinedButton(
                                    onClick = onOpenSaved,
                                    shape = MaterialTheme.shapes.medium,
                                    modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("map-open-saved"),
                                ) {
                                    Icon(Icons.Default.Bookmark, null, Modifier.size(20.dp))
                                    Spacer(Modifier.size(10.dp))
                                    Text(stringResource(R.string.map25_title))
                                }
                            }
                            if (cityLocationUnknown) {
                                Text(
                                    "${municipalityName.orEmpty()}: ${stringResource(R.string.map_location_unknown)}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            if (snapshotLabel != null) {
                                Text(
                                    snapshotLabel,
                                    style = MaterialTheme.typography.bodySmall,
                                    modifier = Modifier.testTag("map-offline-cache-banner"),
                                )
                            }
                            if (ui.error != null) {
                                TextButton(onClick = onRetry) { Text(stringResource(R.string.map_retry)) }
                            }
                            // The region suggestion card replaces the generic row when shown.
                            if (ui.noPackage && ui.regionSuggestion == null) {
                                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                                    Text(stringResource(R.string.map_no_package), style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                                    TextButton(onClick = onOpenDownloads) { Text(stringResource(R.string.map_download)) }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

private val FloatingElevation = 6.dp

/** Floating pill control over the map (city, price source). */
@Composable
private fun MapPill(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    contentDescription: String? = null,
    content: @Composable RowScope.() -> Unit,
) {
    Surface(
        onClick = onClick,
        shape = CircleShape,
        color = MaterialTheme.colorScheme.surface,
        contentColor = MaterialTheme.colorScheme.onSurface,
        shadowElevation = FloatingElevation,
        modifier = modifier
            .heightIn(min = 48.dp)
            .then(if (contentDescription != null) Modifier.semantics { this.contentDescription = contentDescription } else Modifier),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically,
            content = content,
        )
    }
}
