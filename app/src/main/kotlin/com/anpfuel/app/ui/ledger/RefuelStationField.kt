package com.anpfuel.app.ui.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.capture.SearchStatus
import com.anpfuel.app.capture.StationGroup
import com.anpfuel.app.capture.StationSearchField
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.map.stationDisplayText
import com.anpfuel.app.ui.roadcost.CityField
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.roadcost.RoadCity

internal data class RefuelStationActions(
    val onOpen: () -> Unit = {},
    val onSearch: (String) -> Unit = {},
    val onLoadCities: () -> Unit = {},
    val onCity: (RoadCity) -> Unit = {},
    val onChosen: (ServerStation) -> Unit = {},
    val onName: (String) -> Unit = {},
)

/** B-BR-PR13: where the driver refuelled, by name. Optional, and removed with one tap. */
@Composable
internal fun RefuelStationField(
    stationId: String,
    state: RefuelStationUi,
    actions: RefuelStationActions,
    enabled: Boolean,
    error: @Composable (() -> Unit)?,
    onStationChanged: (String) -> Unit,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    LaunchedEffect(stationId) { actions.onName(stationId) }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(R.string.ledger_entry_station), style = MaterialTheme.typography.labelLarge)
        OutlinedButton(
            onClick = { actions.onOpen(); open = true },
            modifier = Modifier.fillMaxWidth().testTag("refuel-station"),
            enabled = enabled,
        ) {
            Text(
                when {
                    stationId.isBlank() -> stringResource(R.string.ledger_entry_station_choose)
                    else -> state.names[stationId]?.let(::stationDisplayText)
                        ?: stringResource(R.string.ledger_entry_station_saved)
                },
                textAlign = TextAlign.Center,
            )
        }
        if (stationId.isNotBlank()) {
            TextButton(onClick = { onStationChanged("") }, enabled = enabled) {
                Text(stringResource(R.string.ledger_entry_station_remove))
            }
        }
        error?.invoke()
    }
    if (open) {
        StationDialog(state, actions, stationId, onDismiss = { open = false }) { station ->
            open = false
            actions.onChosen(station)
            onStationChanged(station.stationId)
        }
    }
}

@Composable
private fun StationDialog(
    state: RefuelStationUi,
    actions: RefuelStationActions,
    currentId: String,
    onDismiss: () -> Unit,
    onSelect: (ServerStation) -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.ledger_entry_station_choose)) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                CityField(
                    label = R.string.map_city_label,
                    chosen = state.cityName,
                    cities = state.cities,
                    failed = state.citiesFailed,
                    onLoad = actions.onLoadCities,
                    modifier = Modifier.testTag("refuel-station-city"),
                    onSelect = actions.onCity,
                )
                if (state.cityCode != null) {
                    StationSearchField(state.query, enabled = true, onQuery = actions.onSearch)
                    SearchStatus(state.searching, state.failed, state.stations.isEmpty(), state.query) { actions.onSearch(state.query) }
                    StationGroup(state.stations, emptyMap(), currentId) { id ->
                        state.stations.firstOrNull { it.stationId == id }?.let(onSelect)
                    }
                }
            }
        },
        confirmButton = {
            OutlinedButton(onClick = onDismiss, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.action_cancel))
            }
        },
    )
}
