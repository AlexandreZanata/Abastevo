package com.anpfuel.app.ui.forum

import androidx.activity.compose.BackHandler
import androidx.annotation.StringRes
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.LocalGasStation
import androidx.compose.material.icons.outlined.LocationOn
import androidx.compose.material.icons.outlined.Map
import androidx.compose.material.icons.outlined.WaterDrop
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FormSheet
import com.anpfuel.app.ui.designsystem.SheetActions
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.SheetRow
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.forum.ForumFeedFilters
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct

private enum class FilterPage(@StringRes val title: Int) {
    ALL(R.string.forum_filters_title),
    STATE(R.string.forum_filter_state),
    CITY(R.string.forum_filter_city),
    FUEL(R.string.forum_filter_fuel),
    STATION(R.string.forum_filter_station_label),
}

/** The forum's wire names of the fuels, as the products the app already names. */
internal fun forumFuel(wire: String): FuelProduct? = when (wire) {
    "GLP" -> FuelProduct.LPG_P13
    "GNV" -> FuelProduct.CNG
    else -> FuelProduct.entries.firstOrNull { it.name == wire }
}

/**
 * The forum's four filters. Nothing reaches the feed before "apply" or "clear": closing the sheet
 * drops the draft, and the next opening starts from the active filters again.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ForumFilterSheet(
    active: ForumFeedFilters,
    availableUfs: List<String>,
    availableFuels: List<String>,
    onDismiss: () -> Unit,
    onApply: (ForumFeedFilters) -> Unit,
    viewModel: ForumFilterViewModel = hiltViewModel(),
) {
    var opened by rememberSaveable { mutableStateOf(false) }
    var page by rememberSaveable { mutableStateOf(FilterPage.ALL) }
    LaunchedEffect(Unit) {
        if (!opened) {
            viewModel.open(active)
            opened = true
        }
    }
    val state by viewModel.state.collectAsStateWithLifecycle()
    if (!opened) return
    val back = { page = FilterPage.ALL }

    FormSheet(
        title = stringResource(page.title),
        onDismiss = onDismiss,
        onBack = if (page == FilterPage.ALL) null else back,
        scrollable = page == FilterPage.ALL,
        footer = if (page == FilterPage.ALL) {
            {
                SheetActions(
                    primary = stringResource(R.string.forum_filter_apply_all),
                    onPrimary = { onApply(state.draft) },
                    secondary = stringResource(R.string.forum_filter_clear_all),
                    onSecondary = { onApply(ForumFeedFilters()) },
                    primaryModifier = Modifier.testTag("forum-filter-apply"),
                    secondaryModifier = Modifier.testTag("forum-filter-clear"),
                )
            }
        } else {
            null
        },
    ) {
        BackHandler(enabled = page != FilterPage.ALL, onBack = back)
        when (page) {
            FilterPage.ALL -> FilterRows(state) { next ->
                if (next == FilterPage.CITY) viewModel.openCities()
                if (next == FilterPage.STATION) viewModel.openStations()
                page = next
            }
            FilterPage.STATE -> StatePage(availableUfs, state.draft.uf) { viewModel.selectState(it); back() }
            FilterPage.CITY -> CityPage(state, viewModel::searchCities) { viewModel.selectCity(it); back() }
            FilterPage.FUEL -> FuelPage(availableFuels, state.draft.fuelProduct) { viewModel.selectFuel(it); back() }
            FilterPage.STATION -> StationPage(
                state = state,
                onSearch = viewModel::searchStations,
                onRetry = viewModel::openStations,
                onChooseCity = {
                    viewModel.openCities()
                    page = FilterPage.CITY
                },
                onChoose = { viewModel.selectStation(it); back() },
            )
        }
    }
}

@Composable
private fun ColumnScope.FilterRows(state: ForumFilterUiState, onOpen: (FilterPage) -> Unit) {
    val draft = state.draft
    FilterRow(
        Icons.Outlined.Map, stringResource(R.string.forum_filter_state), "forum-filter-state",
        value = draft.uf?.let { BrazilianState.fromAbbreviation(it)?.displayName ?: it },
        unset = stringResource(R.string.forum_filter_all_ufs),
    ) { onOpen(FilterPage.STATE) }
    FilterRow(
        Icons.Outlined.LocationOn, stringResource(R.string.forum_filter_city), "forum-filter-city",
        value = draft.municipalityIbge?.let { state.cityName ?: it.toString() },
        unset = stringResource(R.string.forum_filter_all_cities),
    ) { onOpen(FilterPage.CITY) }
    FilterRow(
        Icons.Outlined.WaterDrop, stringResource(R.string.forum_filter_fuel), "forum-filter-fuel",
        value = draft.fuelProduct?.let { wire ->
            forumFuel(wire)?.let { stringResource(FuelProductI18n.toStringRes(it)) } ?: wire
        },
        unset = stringResource(R.string.forum_filter_all_fuels),
    ) { onOpen(FilterPage.FUEL) }
    FilterRow(
        Icons.Outlined.LocalGasStation, stringResource(R.string.forum_filter_station_label), "forum-filter-station",
        value = draft.stationId?.let {
            state.stationName?.let(::stationDisplayText) ?: stringResource(R.string.forum_filter_station_chosen)
        },
        unset = stringResource(R.string.forum_filter_all_stations),
    ) { onOpen(FilterPage.STATION) }
}

/** A filter and its value: green when chosen, grey when it lets everything through. */
@Composable
private fun FilterRow(icon: ImageVector, label: String, tag: String, value: String?, unset: String, onClick: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    SheetRow(
        icon = icon,
        label = label,
        modifier = Modifier.testTag(tag).clickable(role = Role.Button, onClick = onClick),
        value = value ?: unset,
        valueColor = if (value != null) colors.secondary else colors.onSurfaceVariant,
    ) {
        Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = colors.onSurface)
    }
}

@Composable
private fun StatePage(ufs: List<String>, chosen: String?, onChoose: (String?) -> Unit) {
    val states = ufs.mapNotNull(BrazilianState::fromAbbreviation).sortedBy { it.abbreviation }
    LazyColumn {
        item { PickRow(stringResource(R.string.forum_filter_all_ufs), selected = chosen == null) { onChoose(null) } }
        items(states, key = { it.abbreviation }) { state ->
            PickRow(state.displayName, state.abbreviation, selected = chosen == state.abbreviation) {
                onChoose(state.abbreviation)
            }
        }
    }
}

@Composable
private fun FuelPage(fuels: List<String>, chosen: String?, onChoose: (String?) -> Unit) {
    LazyColumn {
        item { PickRow(stringResource(R.string.forum_filter_all_fuels), selected = chosen == null) { onChoose(null) } }
        items(fuels, key = { it }) { wire ->
            val name = forumFuel(wire)?.let { stringResource(FuelProductI18n.toStringRes(it)) } ?: wire
            PickRow(name, selected = chosen == wire) { onChoose(wire) }
        }
    }
}

@Composable
private fun CityPage(state: ForumFilterUiState, onSearch: (String) -> Unit, onChoose: (ForumCity?) -> Unit) {
    SheetSearchField(state.cityQuery, stringResource(R.string.forum_filter_search_city), onSearch)
    if (state.citiesLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
    LazyColumn(Modifier.testTag("forum-filter-cities")) {
        if (state.cityQuery.isBlank()) {
            item {
                PickRow(stringResource(R.string.forum_filter_all_cities), selected = state.draft.municipalityIbge == null) {
                    onChoose(null)
                }
            }
        } else if (!state.citiesLoading && state.cities.isEmpty()) {
            item { SheetNote(stringResource(R.string.forum_filter_no_results)) }
        }
        items(state.cities, key = { it.ibge }) { city ->
            PickRow(city.name, city.state.abbreviation, selected = city.ibge == state.draft.municipalityIbge) {
                onChoose(city)
            }
        }
    }
}

@Composable
private fun StationPage(
    state: ForumFilterUiState,
    onSearch: (String) -> Unit,
    onRetry: () -> Unit,
    onChooseCity: () -> Unit,
    onChoose: (ForumStation?) -> Unit,
) {
    if (state.draft.municipalityIbge == null) {
        SheetNote(stringResource(R.string.forum_filter_city_first))
        Button(onClick = onChooseCity, modifier = Modifier.fillMaxWidth().padding(bottom = AbastevoSpacing.lg)) {
            Text(stringResource(R.string.forum_filter_choose_city))
        }
        return
    }
    SheetSearchField(state.stationQuery, stringResource(R.string.capture_search_hint), onSearch)
    if (state.stationsLoading) LinearProgressIndicator(Modifier.fillMaxWidth())
    if (state.stationsFailed) {
        SheetNote(stringResource(R.string.capture_search_failed))
        OutlinedButton(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.action_retry))
        }
    }
    LazyColumn(Modifier.testTag("forum-filter-stations")) {
        if (state.stationQuery.isBlank()) {
            item {
                PickRow(stringResource(R.string.forum_filter_all_stations), selected = state.draft.stationId == null) {
                    onChoose(null)
                }
            }
        } else if (!state.stationsLoading && !state.stationsFailed && state.stations.isEmpty()) {
            item { SheetNote(stringResource(R.string.forum_filter_no_results)) }
        }
        items(state.stations, key = { it.id }) { station ->
            PickRow(
                stationDisplayText(station.name),
                station.address.takeIf { it.isNotBlank() }?.let(::stationDisplayText),
                selected = station.id == state.draft.stationId,
            ) { onChoose(station) }
        }
    }
}

@Composable
private fun PickRow(label: String, supporting: String? = null, selected: Boolean, onClick: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    Column {
        Row(
            Modifier
                .fillMaxWidth()
                .selectable(selected = selected, role = Role.RadioButton, onClick = onClick)
                .heightIn(min = 56.dp)
                .padding(vertical = AbastevoSpacing.sm),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(AbastevoSpacing.md),
        ) {
            Column(Modifier.weight(1f)) {
                Text(label, style = MaterialTheme.typography.bodyLarge, color = if (selected) colors.secondary else colors.onSurface)
                supporting?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant) }
            }
            if (selected) Icon(Icons.Default.Check, contentDescription = null, tint = colors.secondary, modifier = Modifier.size(20.dp))
        }
        HorizontalDivider(color = colors.outlineVariant)
    }
}

@Composable
private fun SheetSearchField(query: String, hint: String, onQuery: (String) -> Unit) {
    val focus = LocalFocusManager.current
    OutlinedTextField(
        value = query,
        onValueChange = onQuery,
        placeholder = { Text(hint) },
        leadingIcon = { Icon(Icons.Default.Search, contentDescription = null) },
        singleLine = true,
        shape = MaterialTheme.shapes.large,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(onSearch = { focus.clearFocus() }),
        modifier = Modifier.fillMaxWidth().padding(bottom = AbastevoSpacing.sm).testTag("forum-filter-search"),
    )
}

@Composable
private fun SheetNote(text: String) {
    Text(
        text,
        modifier = Modifier.padding(vertical = AbastevoSpacing.lg),
        style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
}
