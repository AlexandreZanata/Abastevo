package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.FilterChip
import com.anpfuel.app.ui.designsystem.ModalBottomSheet
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.domain.map.MapAssistant
import com.anpfuel.domain.map.MapService
import com.anpfuel.maps.engine.MapOverlayMarker

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MapAssistantSheet(
    ui: MapDiscoveryUi,
    onShare: (AssistantTarget, String) -> Boolean,
    onCopy: (String) -> Boolean,
    onSelect: (MapOverlayMarker) -> Unit,
    onSearchCity: (String) -> Unit,
    onDismiss: () -> Unit,
) {
    var find by remember { mutableStateOf(false) }
    var copied by remember { mutableStateOf(false) }
    var service by remember {
        mutableStateOf(if (ui.showCharging && !ui.showFuel) MapService.CHARGING else MapService.FUEL)
    }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = MaterialTheme.colorScheme.surface,
    ) {
        Row(
            Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                stringResource(R.string.map_assistant_title),
                Modifier.weight(1f),
                style = MaterialTheme.typography.titleLarge,
            )
            IconButton(onClick = onDismiss) {
                Icon(Icons.Default.Close, stringResource(R.string.action_dismiss))
            }
        }
        // A single scroll container keeps the preview and warning ahead of every handoff,
        // including on short landscape screens or with large text and the keyboard visible.
        val scroll = key(find) { rememberScrollState() }
        Column(
            Modifier.fillMaxWidth().imePadding().verticalScroll(scroll)
                .padding(start = 20.dp, end = 20.dp, bottom = 16.dp),
        ) {
            ChoicePair(R.string.map_assistant_ask, R.string.map_assistant_find, find) {
                find = it
                copied = false
            }
            ChoicePair(R.string.map_filter_fuel, R.string.map_filter_charging, service == MapService.CHARGING) {
                service = if (it) MapService.CHARGING else MapService.FUEL
            }
            if (find) {
                AssistantResults(ui, service, copied, onSelect, onSearchCity)
            } else {
                AssistantQuestion(service, ui.municipalityName, onShare, onCopy) { usedClipboard ->
                    copied = usedClipboard
                    find = true
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ChoicePair(first: Int, second: Int, selectedSecond: Boolean, select: (Boolean) -> Unit) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        FilterChip(!selectedSecond, { select(false) }, { Text(stringResource(first)) })
        FilterChip(selectedSecond, { select(true) }, { Text(stringResource(second)) })
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AssistantQuestion(
    service: MapService,
    city: String,
    onShare: (AssistantTarget, String) -> Boolean,
    onCopy: (String) -> Boolean,
    onTransferred: (Boolean) -> Unit,
) {
    var restStop by remember { mutableStateOf(false) }
    var includeCity by remember { mutableStateOf(false) }
    var target by remember { mutableStateOf<AssistantTarget?>(null) }
    var error by remember { mutableStateOf<Int?>(null) }
    val cityInPreview = MapAssistant.city(city, includeCity)
    val preview = listOf(
        stringResource(if (service == MapService.FUEL) R.string.map_assistant_gas else R.string.map_assistant_ev),
        stringResource(if (restStop) R.string.map_assistant_amenities else R.string.map_assistant_when),
        if (cityInPreview == null) stringResource(R.string.map_assistant_no_location)
        else stringResource(R.string.map_assistant_location, cityInPreview),
        stringResource(R.string.map_assistant_format),
    ).joinToString(" ")

    // Consume the grant even on delivery failure. A stale second tap must not reuse it.
    // Capture the reviewed text as a dependency of both button callbacks.
    val transfer: (AssistantTarget?) -> Unit = send@{ app ->
        if (cityInPreview != MapAssistant.city(city, includeCity)) return@send
        includeCity = false
        val ok = if (app == null) onCopy(preview) else onShare(app, preview)
        if (ok) onTransferred(app == null)
        else error = if (app == null) R.string.map_assistant_copy_failed else R.string.map_assistant_failed
    }

    Column(Modifier.fillMaxWidth()) {
        ChoicePair(R.string.map_assistant_open, R.string.map_assistant_break, restStop) { restStop = it }
        MapAssistant.city(city, consent = true)?.let { label ->
            Row(
                Modifier.fillMaxWidth().heightIn(min = 48.dp).testTag("assistant-city")
                    .toggleable(includeCity, role = Role.Checkbox) { includeCity = it },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Checkbox(checked = includeCity, onCheckedChange = null)
                Text(stringResource(R.string.map_assistant_city, label), style = MaterialTheme.typography.bodyMedium)
            }
        }
        Surface(shape = MaterialTheme.shapes.medium, color = MaterialTheme.colorScheme.surfaceContainer) {
            Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(stringResource(R.string.map_assistant_preview), style = MaterialTheme.typography.labelLarge)
                Text(preview, Modifier.testTag("assistant-preview"), style = MaterialTheme.typography.bodyMedium)
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            AssistantTarget.entries.forEach { item ->
                FilterChip(
                    selected = target == item,
                    onClick = {
                        target = item
                        error = null
                    },
                    label = { Text(stringResource(item.label)) },
                    modifier = Modifier.testTag("assistant-" + item.name),
                )
            }
        }
        Text(
            stringResource(R.string.map_assistant_privacy),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        error?.let { Feedback(it, isError = true) }
    }
    Row(Modifier.fillMaxWidth().padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(
            onClick = { transfer(null) },
            modifier = Modifier.weight(1f).testTag("assistant-copy"),
            shape = CircleShape,
        ) { Text(stringResource(R.string.map_assistant_copy)) }
        Button(
            enabled = target != null,
            onClick = { target?.let(transfer) },
            modifier = Modifier.weight(1.4f).testTag("assistant-send"),
            shape = CircleShape,
        ) { Text(stringResource(R.string.map_assistant_share)) }
    }
}

@Composable
private fun AssistantResults(
    ui: MapDiscoveryUi,
    service: MapService,
    copied: Boolean,
    onSelect: (MapOverlayMarker) -> Unit,
    onSearchCity: (String) -> Unit,
) {
    var reply by remember { mutableStateOf("") }
    var tooLong by remember { mutableStateOf(false) }
    var submitted by remember(service) { mutableStateOf(false) }
    val focus = LocalFocusManager.current
    Column(
        Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        if (copied) Feedback(R.string.map_assistant_copied)
        Text(stringResource(R.string.map_assistant_reply), style = MaterialTheme.typography.bodyMedium)
        OutlinedTextField(
            value = reply,
            onValueChange = {
                tooLong = it.length > MapAssistant.MAX_REPLY_LENGTH
                reply = if (tooLong) "" else it
                submitted = false
            },
            label = { Text(stringResource(R.string.map_assistant_name)) },
            modifier = Modifier.fillMaxWidth().testTag("assistant-reply"),
            maxLines = 2,
        )
        Button(
            onClick = {
                focus.clearFocus()
                submitted = true
            },
            modifier = Modifier.fillMaxWidth().testTag("assistant-lookup"),
            shape = CircleShape,
            enabled = reply.isNotBlank(),
        ) { Text(stringResource(R.string.map_assistant_lookup)) }
        if (tooLong) Feedback(R.string.map_assistant_invalid, isError = true)
        if (submitted) {
            // A pasted line often ends with a break. The lookup itself accepts one line only.
            val matches = remember(ui.selectableByUuid, service, reply) { ui.assistantMatches(reply.trim(), service) }
            when {
                matches == null -> Feedback(R.string.map_assistant_invalid, isError = true)
                matches.isEmpty() -> {
                    Feedback(R.string.map_assistant_empty)
                    // The map only loads the pins nearest to its centre.
                    MapAssistant.placeName(reply.trim())?.let { name ->
                        OutlinedButton(
                            onClick = { onSearchCity(name) },
                            modifier = Modifier.fillMaxWidth().testTag("assistant-search-city"),
                        ) { Text(stringResource(R.string.map_assistant_search_city)) }
                    }
                }
                else -> matches.forEachIndexed { index, marker ->
                    OutlinedButton(
                        onClick = { onSelect(marker) },
                        modifier = Modifier.fillMaxWidth().testTag("assistant-match-" + index),
                    ) {
                        Column(Modifier.fillMaxWidth()) {
                            Text(stationDisplayText(marker.title), style = MaterialTheme.typography.titleMedium)
                            if (marker.subtitle.isNotBlank()) {
                                Text(stationDisplayText(marker.subtitle), style = MaterialTheme.typography.bodyMedium)
                            }
                            Text(stringResource(R.string.map_assistant_show), style = MaterialTheme.typography.labelLarge)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Feedback(message: Int, isError: Boolean = false) {
    Text(
        stringResource(message),
        modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        color = if (isError) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurface,
        style = MaterialTheme.typography.bodyMedium,
    )
}
