package com.anpfuel.app.ui.roadcost

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.theme.AbastevoSpacing
import com.anpfuel.domain.roadcost.RoadCity

/**
 * The chosen city and a search over all municipalities.
 *
 * [cities] is null until the list is loaded; [onLoad] asks for it, also again after it [failed].
 */
@Composable
internal fun CityField(
    label: Int,
    chosen: String?,
    cities: List<RoadCity>?,
    failed: Boolean,
    onLoad: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    onSelect: (RoadCity) -> Unit,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    Text(stringResource(label), style = MaterialTheme.typography.labelLarge)
    OutlinedButton(
        onClick = {
            if (cities == null) onLoad()
            open = true
        },
        modifier = modifier.fillMaxWidth(),
        enabled = enabled,
    ) { Text(chosen ?: stringResource(R.string.road_choose_city), textAlign = TextAlign.Center) }
    if (open) CityDialog(cities, failed, onLoad, onDismiss = { open = false }) { open = false; onSelect(it) }
}

@Composable
private fun CityDialog(
    cities: List<RoadCity>?,
    failed: Boolean,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
    onSelect: (RoadCity) -> Unit,
) {
    var query by rememberSaveable { mutableStateOf("") }
    val search = remember(cities) { cities?.let(::CitySearch) }
    val found = remember(search, query) { search?.find(query).orEmpty() }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.road_choose_city)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.sm)) {
                OutlinedTextField(
                    value = query,
                    onValueChange = { query = it.take(MAX_QUERY_CHARS) },
                    label = { Text(stringResource(R.string.road_search_city)) },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth().testTag("trip-city-search"),
                )
                when {
                    failed -> {
                        Text(stringResource(R.string.road_unavailable), color = MaterialTheme.colorScheme.error)
                        Button(onClick = onRetry, modifier = Modifier.fillMaxWidth()) {
                            Text(stringResource(R.string.driver_hub_retry))
                        }
                    }
                    cities == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                    found.isEmpty() -> Text(stringResource(R.string.road_city_not_found))
                    else -> LazyColumn(
                        Modifier.heightIn(max = 320.dp),
                        verticalArrangement = Arrangement.spacedBy(AbastevoSpacing.xs),
                    ) {
                        items(found, key = { it.ibge }) { city ->
                            OutlinedButton(onClick = { onSelect(city) }, modifier = Modifier.fillMaxWidth()) {
                                Text("${city.name} - ${city.uf}")
                            }
                        }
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

private const val MAX_QUERY_CHARS = 80
